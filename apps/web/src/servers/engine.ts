import type { Server } from '../api/schema.ts'

/** The engine of a server, as its texts call it. Until the panel knows it, it is Docker. */
export function engineName(engine: Server['engine']): string {
  return engine === 'podman' ? 'Podman' : 'Docker'
}

/** The network where the engine puts a container that says nothing about networks. */
export function mainNetwork(engine: Server['engine']): string {
  return engine === 'podman' ? 'podman' : 'bridge'
}

/**
 * The command that starts an engine that is installed, for a user of the
 * server. A Podman that is not the one of root also has to go on when its user
 * leaves.
 */
export function startCommand(engine: Server['engine'], username: string): string {
  if (engine !== 'podman') {
    return 'sudo systemctl enable --now docker'
  }
  return username === 'root'
    ? 'systemctl enable --now podman.socket'
    : `sudo loginctl enable-linger ${username}\nsystemctl --user enable --now podman.socket`
}

/** The command that installs an engine, for a user whose sudo asks for a password. The panel only finds what its own user can use. */
export function installCommand(engine: 'docker' | 'podman', locale: string): string {
  const folder = locale === 'es' ? 'es/' : ''
  return `curl -fsSL https://open-layer.github.io/OpenDeploy/${folder}install.sh | sudo sh -s -- --only-engine ${engine}`
}

/** The engine of a server, or the one that the panel is installing there. */
export function engineOf({ engine, connection }: Pick<Server, 'engine' | 'connection'>): Server['engine'] {
  return engine || (connection?.installation?.engine ?? '')
}

/** Says whether a server can have a terminal. On its own server, the panel opens it with its engine, and one without root cannot. */
export function hasTerminal({ local, rootless }: Pick<Server, 'local' | 'rootless'>): boolean {
  return !local || !rootless
}

/** Says whether the panel can ask a server to restart. An engine without root cannot. */
export function canRestart({ state, engineState, rootless }: Pick<Server, 'state' | 'engineState' | 'rootless'>): boolean {
  return state === 'connected' && engineState === 'ready' && !rootless
}
