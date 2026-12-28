// What the keys of the editor change in the text. Each function says which
// part of the text to replace, with what, and what is selected after it.

export interface Edit {
  from: number
  to: number
  text: string
  /** The selection after the edit. */
  start: number
  end: number
}

const step = '  '

function startOfLine(text: string, at: number): number {
  return text.lastIndexOf('\n', at - 1) + 1
}

function endOfLine(text: string, at: number): number {
  const end = text.indexOf('\n', at)
  return end < 0 ? text.length : end
}

/** The key of a tabulator: spaces, because YAML does not accept tabs. */
export function indent(text: string, start: number, end: number): Edit {
  if (!text.slice(start, end).includes('\n')) {
    const column = start - startOfLine(text, start)
    const spaces = ' '.repeat(step.length - (column % step.length))
    return { from: start, to: end, text: spaces, start: start + spaces.length, end: start + spaces.length }
  }
  return changeLines(text, start, end, (line) => (line === '' ? line : step + line))
}

/** The key of a tabulator with the one of capitals: a step less of indentation. */
export function outdent(text: string, start: number, end: number): Edit | undefined {
  const edit = changeLines(text, start, end, (line) => line.replace(/^(?: {1,2}|\t)/, ''))
  return edit.text === text.slice(edit.from, edit.to) ? undefined : edit
}

function changeLines(text: string, start: number, end: number, change: (line: string) => string): Edit {
  const from = startOfLine(text, start)
  // A selection that ends at the start of a line does not include that line.
  const last = end > start && text[end - 1] === '\n' ? end - 1 : end
  const to = endOfLine(text, last)
  const lines = text.slice(from, to).split('\n')
  const changed = lines.map(change)
  const first = (changed[0] ?? '').length - (lines[0] ?? '').length
  const result = changed.join('\n')
  const grown = result.length - (to - from)
  return { from, to, text: result, start: Math.max(from, start + first), end: Math.max(from, end + grown) }
}

/** The key of a new line: it keeps the indentation, and adds a step after a name without a value. */
export function newLine(text: string, start: number, end: number): Edit {
  const line = text.slice(startOfLine(text, start), start)
  const spaces = /^ */.exec(line)?.[0] ?? ''
  const opens = /^[^#]*:\s*(?:[|>][-+\d]*\s*)?$/.test(line)
  // The fields of an item are under the first one, and not under its dash.
  const item = opens || /^ *- +[^\s#][^#]*:\s/.test(line) ? (/^ *((?:- +)*)/.exec(line)?.[1]?.length ?? 0) : 0
  const added = `\n${spaces}${' '.repeat(item)}${opens ? step : ''}`
  return { from: start, to: end, text: added, start: start + added.length, end: start + added.length }
}
