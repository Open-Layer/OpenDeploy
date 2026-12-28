import { push, pushText, type Token } from './tokens.ts'

// The parts of a YAML text, for the editor. It is not a parser: the server
// has the one that decides. This one reads line by line, never fails, and
// knows enough for the colors and for finding a field.

/** What a line leaves for the next one. */
interface State {
  /** The indentation of the field whose text is the lines below, as after "|". */
  block: number | undefined
  /** The quote that a text of several lines has open. */
  quote: '"' | "'" | undefined
  /** How many "{" and "[" are open. */
  flow: number
}

/** A field or an item of a list, where a line starts it. */
export interface Entry {
  line: number
  column: number
  /** The name of the field. An item of a list has none. */
  name: string | undefined
}

const literal = /^(?:true|false|yes|no|on|off|null|~|[-+]?(?:\d[\d_]*)?\.?\d+(?:e[-+]?\d+)?|0x[\da-f]+|0o[0-7]+)$/i
const blockStart = /^[|>][-+\d]*(?=\s*(?:#.*)?$)/

function indentation(line: string): number {
  return line.length - line.trimStart().length
}

/** Returns where a text between quotes ends, or -1 when it goes on in the next line. */
function closing(text: string, quote: string, from: number): number {
  for (let at = from; at < text.length; at++) {
    if (quote === '"' && text[at] === '\\') {
      at++
    } else if (text[at] === quote) {
      if (quote === "'" && text[at + 1] === "'") {
        at++
        continue
      }
      return at + 1
    }
  }
  return -1
}

/**
 * Finds the name of a field at the start of a text: what goes before a colon
 * with a space, or the end of the line, after it. It looks at each letter
 * once, because a line can be as long as the file.
 */
function keyOf(text: string): { name: string; space: string } | undefined {
  const first = text[0]
  let end: number
  let colon: number
  if (first === '"' || first === "'") {
    end = closing(text, first, 1)
    if (end < 0) {
      return undefined
    }
    colon = end
    while (/\s/.test(text[colon] ?? '')) {
      colon++
    }
    if (text[colon] !== ':' || /\S/.test(text[colon + 1] ?? '')) {
      return undefined
    }
  } else {
    if (first === undefined || '#{}[],&*!|>%@`:'.includes(first)) {
      return undefined
    }
    colon = text.search(/:(?:\s|$)|\s#/)
    if (text[colon] !== ':') {
      return undefined
    }
    end = text.slice(0, colon).trimEnd().length
  }
  return { name: text.slice(0, end), space: text.slice(end, colon) }
}

function unquoted(name: string): string {
  const quote = name[0]
  return (quote === '"' || quote === "'") && name.length > 1 ? name.slice(1, -1) : name
}

/** Reads the value of a field, or an item, from a position of a line. */
function readValue(text: string, start: number, column: number, state: State, out: Token[]): void {
  let at = start
  while (at < text.length) {
    const rest = text.slice(at)
    const space = /^\s+/.exec(rest)?.[0]
    if (space !== undefined) {
      push(out, 'plain', space)
      at += space.length
      continue
    }
    const char = rest[0] ?? ''
    if (char === '#' && (at === 0 || /\s/.test(text[at - 1] ?? ''))) {
      push(out, 'comment', rest)
      return
    }
    if (char === '"' || char === "'") {
      const key = state.flow > 0 ? keyOf(rest) : undefined
      if (key) {
        push(out, 'key', key.name)
        push(out, 'plain', key.space)
        push(out, 'mark', ':')
        at += key.name.length + key.space.length + 1
        continue
      }
      const end = closing(rest, char, 1)
      pushText(out, 'string', end < 0 ? rest : rest.slice(0, end))
      if (end < 0) {
        state.quote = char
        return
      }
      at += end
      continue
    }
    if (state.flow === 0) {
      const block = blockStart.exec(rest)?.[0]
      if (block !== undefined) {
        push(out, 'mark', block)
        state.block = column
        at += block.length
        continue
      }
    }
    if ('{[]},'.includes(char) && (state.flow > 0 || char === '{' || char === '[')) {
      state.flow = Math.max(0, state.flow + ('{['.includes(char) ? 1 : char === ',' ? 0 : -1))
      push(out, 'mark', char)
      at++
      continue
    }
    const reference = /^(?:[&*][^\s,[\]{}]+|![^\s,[\]{}]*)/.exec(rest)?.[0]
    if (reference !== undefined) {
      push(out, 'mark', reference)
      at += reference.length
      continue
    }
    // A text without quotes: until a comment, or until what ends it inside
    // "{ }" and "[ ]". A variable can have those signs too.
    const plain = (state.flow > 0 ? /^(?:\$\{[^}]*\}?|(?!\s#|:(?:\s|$))[^,[\]{}])+/ : /^(?:(?!\s#).)+/).exec(rest)?.[0]
    if (plain === undefined) {
      push(out, 'mark', char)
      at++
      continue
    }
    const value = plain.trimEnd()
    if (state.flow > 0 && /^:(?:\s|$)/.test(rest.slice(plain.length))) {
      push(out, 'key', value)
      push(out, 'plain', plain.slice(value.length))
      push(out, 'mark', ':')
      at += plain.length + 1
      continue
    }
    if (value.length < 40 && literal.test(value)) {
      push(out, 'literal', value)
    } else {
      pushText(out, 'plain', value)
    }
    push(out, 'plain', plain.slice(value.length))
    at += plain.length
  }
}

function readLine(text: string, number: number, state: State, entries: Entry[]): Token[] {
  const out: Token[] = []
  if (state.block !== undefined) {
    if (text.trim() === '' || indentation(text) > state.block) {
      pushText(out, 'string', text)
      return out
    }
    state.block = undefined
  }
  if (state.quote !== undefined) {
    const end = closing(text, state.quote, 0)
    if (end < 0) {
      pushText(out, 'string', text)
      return out
    }
    state.quote = undefined
    pushText(out, 'string', text.slice(0, end))
    readValue(text, end, indentation(text), state, out)
    return out
  }
  if (state.flow > 0) {
    readValue(text, 0, indentation(text), state, out)
    return out
  }
  if (/^(?:---|\.\.\.)(?:\s|$)/.test(text)) {
    push(out, 'mark', text.slice(0, 3))
    readValue(text, 3, 0, state, out)
    return out
  }

  let at = indentation(text)
  push(out, 'plain', text.slice(0, at))
  let column = at
  // "- - name: value" starts two items and a field.
  for (;;) {
    const dash = /^-(\s+|$)/.exec(text.slice(at))
    if (!dash) {
      break
    }
    entries.push({ line: number, column: at, name: undefined })
    push(out, 'mark', '-')
    push(out, 'plain', dash[1] ?? '')
    column = at
    at += dash[0].length
  }
  const rest = text.slice(at)
  const key = keyOf(rest)
  if (key) {
    column = at
    entries.push({ line: number, column, name: unquoted(key.name) })
    push(out, 'key', key.name)
    push(out, 'plain', key.space)
    push(out, 'mark', ':')
    at += key.name.length + key.space.length + 1
  }
  readValue(text, at, column, state, out)
  return out
}

function read(text: string): { lines: Token[][]; entries: Entry[] } {
  const state: State = { block: undefined, quote: undefined, flow: 0 }
  const entries: Entry[] = []
  const lines = text.split('\n').map((line, index) => readLine(line, index + 1, state, entries))
  return { lines, entries }
}

/** The parts of each line of a YAML text. */
export function yamlTokens(text: string): Token[][] {
  return read(text).lines
}

/**
 * Finds the line of a field, as "services.web.ports[0].target". When the text
 * does not have it, or has it in the same line as others, it is the line of
 * the closest one that contains it.
 */
export function lineOfField(text: string, field: string): number | undefined {
  const { entries } = read(text)
  let from = 0
  let to = entries.length
  let rest = field
  let found: number | undefined
  while (rest !== '' && from < to) {
    const column = entries[from]?.column
    const position = /^\[(\d+)\]\.?/.exec(rest)
    let chosen = -1
    let taken = 0
    let items = 0
    for (let index = from; index < to; index++) {
      const entry = entries[index]
      if (entry === undefined || entry.column !== column) {
        continue
      }
      if (position) {
        if (entry.name === undefined && items++ === Number(position[1])) {
          chosen = index
          taken = position[0].length
          break
        }
      } else if (entry.name !== undefined && rest.startsWith(entry.name) && entry.name.length >= taken) {
        // A name can have dots, so the longest one that fits wins.
        const next = rest[entry.name.length]
        if (next === undefined || next === '.' || next === '[') {
          chosen = index
          taken = entry.name.length + (next === '.' ? 1 : 0)
        }
      }
    }
    const entry = entries[chosen]
    if (entry === undefined) {
      break
    }
    found = entry.line
    rest = rest.slice(taken)
    // What is inside it goes until the next entry that is not deeper. The
    // items of a list can be in the same column as the name of the list.
    from = chosen + 1
    let end = from
    while (end < to) {
      const inside = entries[end]
      if (inside === undefined || inside.column < entry.column || (inside.column === entry.column && (entry.name === undefined || inside.name !== undefined))) {
        break
      }
      end++
    }
    to = end
  }
  return found
}
