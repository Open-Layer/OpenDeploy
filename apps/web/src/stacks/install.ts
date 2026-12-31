import type { ContainerSummary, TemplateText } from '../api/schema.ts'
import { nameIn } from '../projects/names.ts'

/** The addresses that a port can have, for the ones that have a name. */
export const everybody = '0.0.0.0'
export const onlyServer = '127.0.0.1'

/** What the file of a stack says about the application, in the language of the person. */
export function textIn(locale: 'en' | 'es', text: TemplateText): string {
  return text[locale] || text.en
}

/**
 * Turns the name of a repository or of a file into one that a stack can have.
 * In a project, it is what goes after its prefix.
 */
export function stackNameFrom(name: string, taken: ReadonlySet<string>, prefix = ''): string {
  let plain = name
    .normalize('NFD')
    .toLowerCase()
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+/, '')
  if (prefix !== '' && `${plain}-`.startsWith(`${prefix}-`)) {
    // The code of a project often has its name.
    plain = plain.slice(prefix.length + 1)
  }
  const base = plain.slice(0, 58 - (prefix === '' ? 0 : prefix.length + 1)).replace(/-+$/, '') || 'app'
  let out = base
  for (let next = 2; taken.has(nameIn(prefix, out)); next++) {
    out = `${base}-${next}`
  }
  return out
}

/** Which container uses each port of the server. */
export function portsInUse(containers: readonly ContainerSummary[]): ReadonlyMap<number, string> {
  const out = new Map<number, string>()
  for (const container of containers) {
    for (const port of container.ports) {
      if (port.hostPort !== 0) {
        out.set(port.hostPort, container.name)
      }
    }
  }
  return out
}
