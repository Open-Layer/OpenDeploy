import type { ContainerSummary, Project, StackSummary } from '../api/schema.ts'

export type ItemKind = 'stack' | 'container'

/** Finds the project of each thing. One that is in a stack goes with it. */
export function finderOf(list: readonly Project[]) {
  const stacks = new Map(list.flatMap((project) => project.stacks.map((name) => [name, project] as const)))
  const containers = new Map(list.flatMap((project) => project.containers.map((name) => [name, project] as const)))
  const ofStack = (name: string): Project | undefined => stacks.get(name)
  const ofContainer = (container: Pick<ContainerSummary, 'name' | 'stack'>): Project | undefined =>
    container.stack === '' ? containers.get(container.name) : stacks.get(container.stack)
  return { ofStack, ofContainer }
}

/** What a list shows: nothing for everything, "none" for what is in no project, or the identifier of one. */
export function isIn(chosen: string, project: Project | undefined): boolean {
  return chosen === '' || (chosen === 'none' ? project === undefined : String(project?.id) === chosen)
}

export interface Health {
  total: number
  running: number
  /** The ones that need somebody: they answer badly, or they start again and again. */
  failing: number
}

/** How the containers of a project are, with the ones of its stacks. */
export function healthOf(project: Project, containers: readonly ContainerSummary[]): Health {
  const { ofContainer } = finderOf([project])
  const own = containers.filter((container) => ofContainer(container) !== undefined)
  return {
    total: own.length,
    running: own.filter((container) => container.state === 'running').length,
    failing: own.filter((container) => (container.state === 'running' && container.health === 'unhealthy') || container.state === 'restarting' || container.state === 'dead').length,
  }
}

export interface Item {
  kind: ItemKind
  name: string
  /** The networks of a container. */
  networks?: readonly string[]
}

/** Whether a container can enter a network: it is not there, and it has a network of its own. */
export function canJoin(networks: readonly string[] | undefined, network: string): boolean {
  return network !== '' && networks !== undefined && networks.length > 0 && !networks.some((name) => name === network || name === 'host' || name === 'none')
}

/** What can go in a project: the stacks, and the containers that are of none. */
export function itemsOf(stacks: readonly StackSummary[], containers: readonly ContainerSummary[]): Item[] {
  return [
    ...stacks.map((stack): Item => ({ kind: 'stack', name: stack.name })),
    ...containers.filter((container) => container.stack === '').map((container): Item => ({ kind: 'container', name: container.name, networks: container.networks })),
  ]
}
