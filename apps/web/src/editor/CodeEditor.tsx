import { memo, useId, useImperativeHandle, useMemo, useRef, type KeyboardEvent, type ReactNode, type Ref } from 'react'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { indent, newLine, outdent, type Edit } from './edits.ts'
import { envTokens } from './env.ts'
import type { Token, TokenKind } from './tokens.ts'
import { yamlTokens } from './yaml.ts'

const colors: Record<TokenKind, string | undefined> = {
  plain: undefined,
  key: 'text-accent',
  string: 'text-ok',
  literal: 'text-info',
  comment: 'text-muted italic',
  mark: 'text-muted',
  variable: 'text-warn',
}

const readers = { yaml: yamlTokens, env: envTokens }

/** A longer text has no colors, so that writing in it is never slow. */
const mostColored = 100_000

/** The height of a line, as the classes "leading-5" and "leading-6" say: the second one is for a phone. */
const lineHeight = () => (matchMedia('(pointer: coarse)').matches ? 24 : 20)

/** What other parts of the page can do with an editor. */
export interface EditorHandle {
  /** Puts the cursor at the start of a line, and shows it. */
  goTo: (line: number) => void
}

interface CodeEditorProps {
  label: string
  language: keyof typeof readers
  value: string
  onChange: (value: string) => void
  /** The lines that have something wrong. */
  marked: readonly number[]
  /** The element that says what is wrong, for a screen reader. */
  describedBy?: string
  invalid?: boolean
  /** The classes for the height of the editor. */
  className?: string
  placeholder?: string
  /** What goes at the end of the header, as a button. */
  aside?: ReactNode
  /** Keeps the label only for a screen reader, when the page already shows it. */
  hideLabel?: boolean
  /** Gives the label the height of one with buttons, to stand beside it. */
  level?: boolean
  help?: ReactNode
  handle?: Ref<EditorHandle>
}

const Line = memo(function Line({ tokens, marked }: { tokens: readonly Token[]; marked: boolean }) {
  return (
    <div className={cx('min-h-5 pr-6 pl-3', marked && 'bg-danger-soft')}>
      {tokens.map((token, index) => (
        <span key={index} className={colors[token.kind]}>
          {token.text}
        </span>
      ))}
    </div>
  )
}, sameLine)

function sameLine(before: { tokens: readonly Token[]; marked: boolean }, after: { tokens: readonly Token[]; marked: boolean }): boolean {
  return (
    before.marked === after.marked &&
    before.tokens.length === after.tokens.length &&
    before.tokens.every((token, index) => token.kind === after.tokens[index]?.kind && token.text === after.tokens[index]?.text)
  )
}

/** Changes the text as if the person had written it, so the browser can undo it. */
function write(field: HTMLTextAreaElement, edit: Edit): void {
  field.setSelectionRange(edit.from, edit.to)
  if (!document.execCommand('insertText', false, edit.text)) {
    field.setRangeText(edit.text, edit.from, edit.to, 'end')
    field.dispatchEvent(new Event('input', { bubbles: true }))
  }
  field.setSelectionRange(edit.start, edit.end)
}

/**
 * An editor for a file, with colors and numbers of line.
 *
 * It is a text area of the browser, with its cursor, its selection and its
 * history. Its letters are transparent, and the same text with colors is over
 * them. Both have the same size, and what scrolls is what contains them.
 */
export function CodeEditor({ label, language, value, onChange, marked, describedBy, invalid = false, className, placeholder, aside, hideLabel = false, level = false, help, handle }: CodeEditorProps) {
  const { t } = useI18n()
  const id = useId()
  const field = useRef<HTMLTextAreaElement>(null)
  const scroller = useRef<HTMLDivElement>(null)
  // After Escape, the tabulator goes to the next control, as in the rest of
  // the page. Without it, a person with only a keyboard could not leave.
  const leaving = useRef(false)
  const lines = useMemo<Token[][]>(
    () => (value.length > mostColored ? value.split('\n').map((text) => [{ kind: 'plain', text }]) : readers[language](value)),
    [value, language],
  )

  useImperativeHandle(handle, () => ({
    goTo: (line) => {
      const area = field.current
      const box = scroller.current
      if (!area || !box) {
        return
      }
      const at = area.value.split('\n').slice(0, line - 1).reduce((sum, text) => sum + text.length + 1, 0)
      area.focus({ preventScroll: true })
      area.setSelectionRange(at, at)
      box.scrollTo({ top: Math.max(0, line * lineHeight() - box.clientHeight / 2), left: 0 })
      box.scrollIntoView({ block: 'nearest' })
    },
  }))

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    const area = event.currentTarget
    const { selectionStart: start, selectionEnd: end } = area
    if (event.key === 'Escape') {
      leaving.current = true
      return
    }
    const plain = !event.ctrlKey && !event.metaKey && !event.altKey && !event.nativeEvent.isComposing
    if (event.key === 'Tab' && plain && !leaving.current) {
      event.preventDefault()
      const edit = event.shiftKey ? outdent(area.value, start, end) : indent(area.value, start, end)
      if (edit) {
        write(area, edit)
      }
    } else if (event.key === 'Enter' && plain && !event.shiftKey && language === 'yaml') {
      event.preventDefault()
      write(area, newLine(area.value, start, end))
    }
    if (event.key !== 'Shift') {
      leaving.current = false
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <div className={cx('flex flex-wrap items-center justify-between gap-2', hideLabel && 'sr-only', (level || Boolean(aside)) && 'min-h-8')}>
        <label htmlFor={id} className="text-sm font-medium text-ink">
          {label}
        </label>
        {aside && <div className="flex flex-wrap items-center gap-1">{aside}</div>}
      </div>
      <div
        ref={scroller}
        className={cx(
          'isolate overflow-auto overscroll-contain rounded-lg border bg-surface font-mono text-sm leading-5 text-ink pointer-coarse:text-base pointer-coarse:leading-6',
          'has-[textarea:focus-visible]:outline-2 has-[textarea:focus-visible]:outline-accent',
          invalid ? 'border-danger' : 'border-line-strong',
          className,
        )}
      >
        <div className="grid min-h-full w-max min-w-full grid-cols-[auto_1fr]">
          <div aria-hidden="true" className="sticky left-0 z-10 border-r border-line bg-canvas py-3 text-right text-faint tabular-nums select-none">
            {lines.map((_, index) => (
              <div key={index} className={cx('min-w-10 px-2.5', marked.includes(index + 1) && 'bg-danger-soft font-medium text-danger')}>
                {index + 1}
              </div>
            ))}
          </div>
          <div className="relative grid">
            <textarea
              ref={field}
              id={id}
              value={value}
              onChange={(event) => onChange(event.target.value)}
              onKeyDown={onKeyDown}
              onBlur={() => {
                leaving.current = false
              }}
              wrap="off"
              spellCheck={false}
              autoCapitalize="none"
              autoComplete="off"
              autoCorrect="off"
              placeholder={placeholder}
              aria-invalid={invalid || undefined}
              aria-describedby={cx(`${id}-help`, describedBy)}
              className="col-start-1 row-start-1 block size-full resize-none overflow-hidden bg-transparent py-3 pr-6 pl-3 whitespace-pre text-transparent caret-ink outline-none placeholder:text-faint forced-colors:text-[CanvasText]"
            />
            <pre aria-hidden="true" className="pointer-events-none relative col-start-1 row-start-1 py-3 font-mono whitespace-pre forced-colors:invisible">
              {lines.map((tokens, index) => (
                <Line key={index} tokens={tokens} marked={marked.includes(index + 1)} />
              ))}
            </pre>
          </div>
        </div>
      </div>
      <p id={`${id}-help`} className="text-sm text-muted">
        {help && <>{help} </>}
        <span className="sr-only">{t('editor.leave')}</span>
      </p>
    </div>
  )
}
