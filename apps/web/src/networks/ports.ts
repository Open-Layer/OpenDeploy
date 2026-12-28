import type { Port } from '../api/schema.ts'

/** Says how many ports of a server have more than one container that asks for them. */
export function clashesIn(ports: readonly Port[]): number {
  return new Set(ports.filter((port) => port.clashesWith.length > 0).map((port) => `${port.port}/${port.protocol}`)).size
}
