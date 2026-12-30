// The names of what somebody creates in a project start with the one of the
// project. The server gives the prefix, and the interface writes the whole name.

/** The whole name of something new, in a project or without one. */
export function nameIn(prefix: string, name: string): string {
  return prefix === '' ? name : `${prefix}-${name}`
}

/** A name like another one, with the first number that makes it free. */
export function freeName(name: string, isTaken: (name: string) => boolean): string {
  if (!isTaken(name)) {
    return name
  }
  const base = name.replace(/-\d+$/, '')
  let next = 2
  while (isTaken(`${base}-${next}`)) {
    next++
  }
  return `${base}-${next}`
}

/**
 * The name of the volume that a new container uses. One that exists keeps its
 * name, and a new one is of the project. Without knowing the ones that exist,
 * it is what the person wrote.
 */
export function volumeIn(prefix: string, name: string, existing: ReadonlySet<string> | undefined): string {
  return prefix === '' || name === '' || !existing || existing.has(name) || name.startsWith(`${prefix}-`) ? name : nameIn(prefix, name)
}
