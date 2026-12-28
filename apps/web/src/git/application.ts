import type { RepositoryLook } from '../api/schema.ts'
import { everybody } from '../catalog/install.ts'

/** How the images of a repository are made. */
export type Method = 'compose' | 'dockerfile' | 'buildpacks'

/** What the panel can do with a repository. The first one is the best guess. */
export function methodsOf({ compose, dockerfile }: Pick<RepositoryLook, 'compose' | 'dockerfile'>): Method[] {
  // Without a Dockerfile, Buildpacks look at the code by themselves.
  return [...(compose === '' ? [] : ['compose' as const]), dockerfile ? 'dockerfile' : 'buildpacks']
}

/** The names of the languages that the panel recognizes. They are the same in every language of the interface. */
export const languageNames: Record<Exclude<RepositoryLook['language'], ''>, string> = {
  go: 'Go',
  python: 'Python',
  ruby: 'Ruby',
  php: 'PHP',
  java: 'Java',
  scala: 'Scala',
  node: 'Node.js',
  dotnet: '.NET',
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

export interface Application {
  /** The port where it listens. Without one, nobody enters it. */
  port: number | undefined
  /** The port of the server that takes to it. */
  hostPort: number
  /** The address of the server where that port is. */
  hostIp: string
}

/**
 * Writes the Compose file of an application with one service. A person can
 * change it afterwards, as to add a database.
 *
 * With init, an application that does not listen to the signals of Docker
 * also stops at once, so a deployment does not wait for it.
 */
export function composeFor({ port, hostPort, hostIp }: Application): string {
  const lines = ['services:', '  app:', '    build: .', '    init: true', '    restart: unless-stopped', '    env_file: .env']
  if (port !== undefined) {
    const address = hostIp === everybody ? '' : `${hostIp.includes(':') && !hostIp.startsWith('[') ? `[${hostIp}]` : hostIp}:`
    lines.push('    environment:', `      PORT: "${port}"`, '    ports:', `      - "${address}${hostPort}:${port}"`)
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
