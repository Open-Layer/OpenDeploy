import type { RepositoryLook } from '../api/schema.ts'
import { everybody } from '../stacks/install.ts'

/** What makes the images of an application: a Compose file of its code, or who builds the code. */
export interface Way {
  /** The Compose file, from its folder. Without one, the panel has the file. */
  file: string
  /** Who builds it. Empty for the Dockerfile that the file of the stack says. */
  builder: string
}

/** The ones that build code without a Dockerfile, with the best one first. */
export const builders = ['railpack', 'heroku'] as const

/**
 * The ways to build some code, with the best guess first. now is the one of a
 * stack that exists, and it is always there.
 */
export function waysOf({ compose, dockerfile, builders: known }: Pick<RepositoryLook, 'compose' | 'dockerfile' | 'builders'>, now?: Way): Way[] {
  // The panel only looks at the names of the files: another one can still know the code.
  const all = [...new Set([...known, ...builders])]
  const files = [...new Set([now?.file ?? '', compose])].filter((file) => file !== '')
  // The file of a stack that exists can have Dockerfiles in other folders.
  const first = [...(dockerfile || now ? [''] : []), ...(now?.file === '' ? [now.builder] : [])]
  return [
    // A service of that file can have no Dockerfile either.
    ...files.map((file) => ({ file, builder: now ? now.builder : (all[0] ?? '') })),
    ...[...new Set([...first, ...all])].map((builder) => ({ file: '', builder })),
  ]
}

/** What tells a way from the other ones, for a list. */
export function wayKey({ file, builder }: Way): string {
  return file === '' ? `builder:${builder}` : `file:${file}`
}

/** The port that an application gets when nothing says another one. */
const usualPort = 8080

/** The port where the application listens, as far as its Dockerfile says. */
export function firstPort({ ports }: Pick<RepositoryLook, 'ports'>): number {
  return ports[0] ?? usualPort
}

/** A free port of the server for the one of an application. */
export function freePort(port: number, used: ReadonlySet<number>): number {
  // The first ones are for the web server that comes before the applications.
  let free = port < 1024 ? usualPort : port
  while (used.has(free) && free < 65535) {
    free++
  }
  return free
}

/** Reads a port that a person wrote. */
export function readPort(text: string): number | undefined {
  const port = /^\s*\d{1,5}\s*$/.test(text) ? Number(text) : 0
  return port >= 1 && port <= 65535 ? port : undefined
}

/** The name of the service of the file that the panel writes. */
export const appService = 'app'

export interface Application {
  /** The port where it listens. Without one, nobody enters it. */
  port: number | undefined
  /** The port of the server that takes to it. Without one, only a domain does. */
  hostPort?: number
  /** The address of the server where that port is. */
  hostIp?: string
}

/**
 * Writes the Compose file of an application with one service. A person can
 * change it afterwards, as to add a database.
 *
 * With init, an application that does not listen to the signals of Docker
 * also stops at once, so a deployment does not wait for it.
 */
export function composeFor({ port, hostPort, hostIp = everybody }: Application): string {
  const lines = ['services:', `  ${appService}:`, '    build: .', '    init: true', '    restart: unless-stopped', '    env_file: .env']
  if (port !== undefined) {
    const address = hostIp === everybody ? '' : `${hostIp.includes(':') && !hostIp.startsWith('[') ? `[${hostIp}]` : hostIp}:`
    lines.push('    environment:', `      PORT: "${port}"`, ...(hostPort === undefined ? ['    expose:', `      - "${port}"`] : ['    ports:', `      - "${address}${hostPort}:${port}"`]))
  }
  return `${lines.join('\n')}\n`
}

/** The name of a repository, without who has it. */
export function repositoryName(path: string): string {
  return path.split('/').at(-1) ?? path
}

/** The folders to choose from: the ones above of the one that is chosen, itself, and the ones inside. */
export function foldersOf(folder: string, inside: readonly string[]): string[] {
  const parts = folder === '' ? [] : folder.split('/')
  const above = parts.map((_, index) => parts.slice(0, index + 1).join('/'))
  return ['', ...above, ...inside.map((name) => (folder === '' ? name : `${folder}/${name}`))]
}
