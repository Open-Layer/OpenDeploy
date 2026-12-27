/** An environment variable as a person writes it. */
export interface EnvEntry {
  name: string
  value: string
}

/**
 * Reads the text of a ".env" file, or lines that somebody copied: one
 * "NAME=value" on each line. It ignores the empty lines and the comments.
 */
export function parseEnvText(text: string): EnvEntry[] {
  const out: EnvEntry[] = []
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim().replace(/^export\s+/, '')
    const equals = line.indexOf('=')
    if (line === '' || line.startsWith('#') || equals <= 0) {
      continue
    }
    const name = line.slice(0, equals).trim()
    let value = line.slice(equals + 1).trim()
    const quote = value[0]
    if ((quote === '"' || quote === "'") && value.length >= 2 && value.endsWith(quote)) {
      value = value.slice(1, -1)
      if (quote === '"') {
        value = value.replaceAll('\\n', '\n').replaceAll('\\"', '"')
      }
    }
    out.push({ name, value })
  }
  return out
}
