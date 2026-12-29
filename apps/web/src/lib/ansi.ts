// The colors that programs write in their logs, as codes between the text.
// This keeps the ones about the style of the text and leaves out the rest.

export interface StyledText {
  text: string
  /** The classes of the style, which index.css defines. */
  className: string
  /** Colors outside of the sixteen basic ones. */
  color?: string
  background?: string
}

// Codes that start with "ESC [", texts for the title of a window, and the
// rest of the codes of two characters.
// eslint-disable-next-line no-control-regex
const codes = /\u001b\[([0-9;:]*)([A-Za-z])|\u001b\][^\u0007\u001b]*(?:\u0007|\u001b\\)|\u001b[@-Z\\-_()][0-9A-Za-z]?|[\u0000-\u0008\u000b-\u001f\u007f]/g

interface Style {
  bold: boolean
  dim: boolean
  italic: boolean
  underline: boolean
  color: string
  background: string
}

const plain: Style = { bold: false, dim: false, italic: false, underline: false, color: '', background: '' }

/** One of the 256 colors: "3" for a basic one, or "rgb(...)". */
function paletteColor(index: number): string {
  if (index < 16) {
    return String(index)
  }
  if (index >= 232) {
    const gray = 8 + (index - 232) * 10
    return `rgb(${gray} ${gray} ${gray})`
  }
  const level = (value: number) => (value === 0 ? 0 : 55 + value * 40)
  const cube = index - 16
  return `rgb(${level(Math.floor(cube / 36))} ${level(Math.floor(cube / 6) % 6)} ${level(cube % 6)})`
}

function apply(style: Style, parameters: string): Style {
  const next = { ...style }
  const values = parameters === '' ? [0] : parameters.split(/[;:]/).map(Number)
  for (let i = 0; i < values.length; i++) {
    const code = values[i] ?? 0
    if (code === 0) {
      Object.assign(next, plain)
    } else if (code === 1) {
      next.bold = true
    } else if (code === 2) {
      next.dim = true
    } else if (code === 3) {
      next.italic = true
    } else if (code === 4) {
      next.underline = true
    } else if (code === 22) {
      next.bold = false
      next.dim = false
    } else if (code === 23) {
      next.italic = false
    } else if (code === 24) {
      next.underline = false
    } else if (code === 38 || code === 48) {
      let color = ''
      if (values[i + 1] === 5) {
        color = paletteColor(Math.min(values[i + 2] ?? 0, 255))
        i += 2
      } else if (values[i + 1] === 2) {
        const channel = (at: number) => Math.min(values[i + at] ?? 0, 255)
        color = `rgb(${channel(2)} ${channel(3)} ${channel(4)})`
        i += 4
      }
      next[code === 38 ? 'color' : 'background'] = color
    } else if (code >= 30 && code <= 37) {
      next.color = String(code - 30)
    } else if (code === 39) {
      next.color = ''
    } else if (code >= 40 && code <= 47) {
      next.background = String(code - 40)
    } else if (code === 49) {
      next.background = ''
    } else if (code >= 90 && code <= 97) {
      next.color = String(code - 90 + 8)
    } else if (code >= 100 && code <= 107) {
      next.background = String(code - 100 + 8)
    }
  }
  return next
}

function styled(text: string, style: Style): StyledText {
  const classes = [
    style.bold && 'font-semibold',
    style.dim && 'opacity-60',
    style.italic && 'italic',
    style.underline && 'underline',
    /^\d+$/.test(style.color) && `ansi-fg-${style.color}`,
    /^\d+$/.test(style.background) && `ansi-bg-${style.background}`,
  ]
  const out: StyledText = { text, className: classes.filter(Boolean).join(' ') }
  if (style.color.startsWith('rgb')) {
    out.color = style.color
  }
  if (style.background.startsWith('rgb')) {
    out.background = style.background
  }
  return out
}

/** Divides a line of a log in parts with one style each. */
export function parseAnsi(line: string): StyledText[] {
  const out: StyledText[] = []
  let style = plain
  let from = 0
  const push = (text: string) => {
    if (text !== '') {
      out.push(styled(text, style))
    }
  }
  for (const match of line.matchAll(codes)) {
    push(line.slice(from, match.index))
    from = match.index + match[0].length
    if (match[2] === 'm') {
      style = apply(style, match[1] ?? '')
    }
  }
  push(line.slice(from))
  return out
}

/** The text of a line, without its codes. */
export function stripAnsi(line: string): string {
  return line.replace(codes, '')
}
