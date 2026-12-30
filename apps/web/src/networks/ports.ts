import type { Port } from '../api/schema.ts'

/** Says how many ports of a server have more than one container that asks for them. */
export function clashesIn(ports: readonly Port[]): number {
  return new Set(ports.filter((port) => port.clashesWith.length > 0).map((port) => `${port.port}/${port.protocol}`)).size
}

const everyAddress = ['', '0.0.0.0', '::', '[::]']

/** Whether two addresses of a server cannot have the same port. One can be all of them. */
export function meets(one: string, other: string): boolean {
  const [a, b] = [one.trim(), other.trim()]
  return everyAddress.includes(a) || everyAddress.includes(b) || a === b
}
