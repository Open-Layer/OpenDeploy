// A command as people write it, with quotes, and as Docker wants it: a list
// of words. No shell takes part: "$HOME" and "*" are only text.

/** Divides a command into words. It returns undefined when a quote does not end. */
export function splitCommand(text: string): string[] | undefined {
  const words: string[] = []
  let word = ''
  let started = false
  let quote = ''
  for (let i = 0; i < text.length; i++) {
    const char = text[i] ?? ''
    if (quote === "'") {
      if (char === "'") {
        quote = ''
      } else {
        word += char
      }
    } else if (quote === '"') {
      const next = text[i + 1]
      if (char === '"') {
        quote = ''
      } else if (char === '\\' && (next === '"' || next === '\\')) {
        word += next
        i++
      } else {
        word += char
      }
    } else if (char === "'" || char === '"') {
      quote = char
      started = true
    } else if (char === '\\' && i + 1 < text.length) {
      word += text[i + 1]
      started = true
      i++
    } else if (/\s/.test(char)) {
      if (started) {
        words.push(word)
      }
      word = ''
      started = false
    } else {
      word += char
      started = true
    }
  }
  if (quote !== '') {
    return undefined
  }
  if (started) {
    words.push(word)
  }
  return words
}

/** Writes the words of a command so that splitCommand gives them back. */
export function joinCommand(words: readonly string[]): string {
  return words
    .map((word) => (/^[\w@%+=:,./-]+$/.test(word) ? word : `'${word.replaceAll("'", "'\\''")}'`))
    .join(' ')
}
