// The screen of the terminal, with xterm.js. It is in a file of its own so
// the browser only downloads it when somebody opens a terminal.

import { Terminal, type ITerminalOptions } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'

/**
 * Makes an element that takes the place of a "style" one, for xterm.js.
 *
 * xterm.js writes its colors in "style" elements, and the content security
 * policy of the panel does not allow them: it is what keeps a page safe when
 * somebody manages to write HTML in it. The style sheets that a script builds
 * are allowed. So this element is empty, and what xterm.js writes in it goes
 * to one of those.
 */
function styleElement(create: Document['createElement']): HTMLElement {
  const sheet = new CSSStyleSheet()
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet]
  const element = create.call(document, 'span')
  element.hidden = true
  Object.defineProperty(element, 'textContent', { set: (css: string) => sheet.replaceSync(css), get: () => '' })
  element.remove = () => {
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter((other) => other !== sheet)
    HTMLElement.prototype.remove.call(element)
  }
  return element
}

/**
 * Opens a terminal in a box. xterm.js creates all its elements meanwhile, so
 * the document gives it the ones above only for this moment.
 */
function openWithStyles(terminal: Terminal, box: HTMLElement): void {
  const create = Document.prototype.createElement
  document.createElement = ((name: string, options?: ElementCreationOptions) =>
    name === 'style' ? styleElement(create) : create.call(document, name, options)) as Document['createElement']
  try {
    terminal.open(box)
  } finally {
    // The one of the prototype is the one of the document again.
    delete (document as Partial<Document>).createElement
  }
}

const options: ITerminalOptions = {
  cursorBlink: true,
  fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
  fontSize: 13,
  scrollback: 5000,
  theme: {
    background: '#10131a',
    foreground: '#e3e6ee',
    cursor: '#a5adff',
    cursorAccent: '#10131a',
    selectionBackground: '#3b4270',
    black: '#2a2f3c',
    red: '#f47c7c',
    green: '#7fd1a0',
    yellow: '#e6c07b',
    blue: '#7aa7f7',
    magenta: '#c79bf2',
    cyan: '#6fcbd6',
    white: '#c9cedb',
    brightBlack: '#6b7284',
    brightRed: '#ff9b9b',
    brightGreen: '#9fe3ba',
    brightYellow: '#f3d79c',
    brightBlue: '#9dc0ff',
    brightMagenta: '#dcb9ff',
    brightCyan: '#97e1ea',
    brightWhite: '#ffffff',
  },
}

export interface Screen {
  /** Writes what came from the container. */
  write: (data: Uint8Array | string) => void
  /** Makes the terminal as large as its box, and returns its size in characters. */
  fit: () => { cols: number; rows: number }
  focus: () => void
  dispose: () => void
}

/** Draws a terminal in a box. onType receives what the person writes. */
export function openScreen(box: HTMLElement, label: string, onType: (data: string) => void): Screen {
  const terminal = new Terminal(options)
  openWithStyles(terminal, box)
  terminal.textarea?.setAttribute('aria-label', label)
  terminal.onData(onType)
  return {
    write: (data) => terminal.write(data),
    fit: () => {
      // The size of a character is the one of the screen divided by its
      // columns and its rows.
      const screen = box.querySelector<HTMLElement>('.xterm-screen')
      const width = screen ? screen.offsetWidth / terminal.cols : 0
      const height = screen ? screen.offsetHeight / terminal.rows : 0
      const style = getComputedStyle(box)
      const inner = {
        width: box.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight) - 14,
        height: box.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom),
      }
      if (width > 0 && height > 0 && inner.width > 0 && inner.height > 0) {
        const cols = Math.min(Math.max(Math.floor(inner.width / width), 10), 500)
        const rows = Math.min(Math.max(Math.floor(inner.height / height), 3), 200)
        if (cols !== terminal.cols || rows !== terminal.rows) {
          terminal.resize(cols, rows)
        }
      }
      return { cols: terminal.cols, rows: terminal.rows }
    },
    focus: () => terminal.focus(),
    dispose: () => terminal.dispose(),
  }
}
