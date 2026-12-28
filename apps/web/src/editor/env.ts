import { push, pushText, type Token } from './tokens.ts'

/** The parts of each line of a ".env" file, for the editor. */
export function envTokens(text: string): Token[][] {
  // The quote that a value of several lines has open.
  let quote: string | undefined
  return text.split('\n').map((line) => {
    const out: Token[] = []
    const readQuoted = (value: string, open: string, from: number) => {
      let end = value.indexOf(open, from)
      while (open === '"' && end > 0 && value[end - 1] === '\\') {
        end = value.indexOf(open, end + 1)
      }
      const inside = end < 0 ? value : value.slice(0, end + 1)
      // The panel does not look for variables between single quotes.
      if (open === '"') {
        pushText(out, 'string', inside)
      } else {
        push(out, 'string', inside)
      }
      quote = end < 0 ? open : undefined
      push(out, 'comment', value.slice(inside.length))
    }
    if (quote !== undefined) {
      readQuoted(line, quote, 0)
      return out
    }
    if (/^\s*#/.test(line)) {
      push(out, 'comment', line)
      return out
    }
    const [, start = '', name = '', sign = ''] = /^(\s*(?:export\s+)?)([^\s=:]+)(\s*[=:]\s*)/.exec(line) ?? []
    if (name === '') {
      push(out, 'plain', line)
      return out
    }
    push(out, 'plain', start)
    push(out, 'key', name)
    push(out, 'mark', sign)
    const value = line.slice(start.length + name.length + sign.length)
    if (value.startsWith('"') || value.startsWith("'")) {
      readQuoted(value, value[0] ?? '', 1)
      return out
    }
    const comment = value.search(/(?:^|\s)#/)
    pushText(out, 'plain', comment < 0 ? value : value.slice(0, comment))
    push(out, 'comment', comment < 0 ? '' : value.slice(comment))
    return out
  })
}
