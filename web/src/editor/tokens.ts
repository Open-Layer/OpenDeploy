// What the parts of a text are, for the colors of the editor.

export type TokenKind = 'plain' | 'key' | 'string' | 'literal' | 'comment' | 'mark' | 'variable'

/** A part of a line. The parts of a line, one after another, are the line. */
export interface Token {
  kind: TokenKind
  text: string
}

/** Adds a part to a line. Two parts of the same kind become one. */
export function push(line: Token[], kind: TokenKind, text: string): void {
  if (text === '') {
    return
  }
  const last = line.at(-1)
  if (last?.kind === kind) {
    last.text += text
  } else {
    line.push({ kind, text })
  }
}

/** ${NAME}, with whatever it has inside, and $NAME. "$$" is the sign itself. */
const variable = /\$\$|\$\{[^}]*\}?|\$[A-Za-z_]\w*/g

/** Adds a text that can have variables. */
export function pushText(line: Token[], kind: TokenKind, text: string): void {
  let from = 0
  for (const match of text.matchAll(variable)) {
    if (match[0] === '$$') {
      continue
    }
    push(line, kind, text.slice(from, match.index))
    push(line, 'variable', match[0])
    from = match.index + match[0].length
  }
  push(line, kind, text.slice(from))
}
