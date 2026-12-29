import type { ImageUpdate, ImageUser } from '../api/schema.ts'

/** A container whose image has a newer one. */
export interface OldContainer {
  id: string
  name: string
  image: string
  /** Whether the server has the newest image already. */
  downloaded: boolean
}

/** What a person updates at once: a stack of the panel, or some containers. */
export type Target = { kind: 'stack'; name: string } | { kind: 'containers'; name: string; containers: readonly OldContainer[] }

/** What is old in a server. managed are the stacks that the panel deploys. */
export function oldOf(images: readonly ImageUpdate[], managed: ReadonlySet<string>) {
  const users = new Map<string, OldContainer & { stack: string; self: boolean }>()
  for (const image of images) {
    for (const user of image.containers) {
      if (user.outdated) {
        users.set(user.id, { id: user.id, name: user.name, image: image.image, downloaded: image.downloaded, stack: user.stack, self: user.self })
      }
    }
  }
  const all = [...users.values()]
  const one = ({ id, name, image, downloaded }: OldContainer): OldContainer => ({ id, name, image, downloaded })

  const container = (id: string): boolean => users.has(id)
  const stack = (name: string): boolean => all.some((user) => user.stack === name)
  /** What updates a container: its stack when the panel has it. The container of the panel has nothing. */
  const targetOf = (id: string): Target | undefined => {
    const user = users.get(id)
    if (!user || user.self) {
      return undefined
    }
    return managed.has(user.stack) ? { kind: 'stack', name: user.stack } : { kind: 'containers', name: user.name, containers: [one(user)] }
  }
  const targetOfStack = (name: string): Target | undefined => {
    const own = all.filter((user) => user.stack === name && !user.self)
    if (own.length === 0) {
      return undefined
    }
    return managed.has(name) ? { kind: 'stack', name } : { kind: 'containers', name, containers: own.map(one) }
  }
  return { container, stack, targetOf, targetOfStack }
}

export type Old = ReturnType<typeof oldOf>

/** What updates the containers of an image, each stack only once. */
export function targetsOf(users: readonly ImageUser[], old: Old): Target[] {
  const out = new Map<string, Target>()
  for (const user of users) {
    const target = user.outdated ? old.targetOf(user.id) : undefined
    if (target) {
      out.set(`${target.kind}/${target.name}`, target)
    }
  }
  return [...out.values()]
}

/** The images to download for some containers, each one once. */
export function toDownload(containers: readonly OldContainer[]): string[] {
  return [...new Set(containers.filter((container) => !container.downloaded).map((container) => container.image))]
}

/** Whose images somebody checks: the ones of a container, by its identifier, or of a stack. */
export type About = { container: string } | { stack: string }

/** The states, from the one that needs somebody. */
const byNeed = ['outdated', 'unknown', 'waiting', 'current'] as const

/** What the panel knows about the images of a container or a stack, as one answer. Without images of a registry, nothing. */
export function knownOf(images: readonly ImageUpdate[], about: About) {
  const uses = (user: ImageUser) => ('container' in about ? user.id === about.container : user.stack === about.stack)
  const own = images.filter((image) => image.containers.some(uses))
  // An image can be old only for the containers of others.
  const states = own.map((image) => (image.state === 'outdated' && !image.containers.some((user) => uses(user) && user.outdated) ? 'current' : image.state))
  const state = byNeed.find((one) => states.includes(one))
  if (!state) {
    return undefined
  }
  return {
    state,
    /** The oldest answer. */
    checkedAt: own.flatMap((image) => image.checkedAt ?? []).sort((a, b) => Date.parse(a) - Date.parse(b))[0],
    problems: own.flatMap(({ image, problem }) => (problem === '' ? [] : [{ image, problem }])),
    /** Whether it has one image, so nobody needs its name. */
    single: own.length === 1,
  }
}
