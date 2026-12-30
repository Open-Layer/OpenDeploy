import { useId, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { EyeIcon, EyeOffIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CodeEditor, type EditorHandle } from '../editor/CodeEditor.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { parseEnvText } from '../lib/envText.ts'
import type { Spot } from './problems.ts'
import { linesOf, Spots } from './Spots.tsx'

interface VariablesProps {
  /** The identifier of what says what is wrong. */
  id: string
  value: string
  onChange: (value: string) => void
  spots: readonly Spot[]
  help: string
  placeholder: string
  editor: RefObject<EditorHandle | null>
}

/** The variables of a stack. They stay hidden until somebody wants to see them, or one is wrong. */
export function Variables({ id, value, onChange, spots, help, placeholder, editor }: VariablesProps) {
  const { t } = useI18n()
  const panel = useId()
  const [wanted, setWanted] = useState(false)
  const count = useMemo(() => parseEnvText(value).length, [value])
  const open = wanted || spots.length > 0
  // The editor is large, so the page goes to it.
  const box = useRef<HTMLDivElement>(null)
  const [asked, setAsked] = useState(0)
  useLayoutEffect(() => {
    if (asked > 0) {
      box.current?.scrollIntoView({ block: 'start' })
    }
  }, [asked])
  return (
    <div ref={box} className="flex scroll-mt-20 flex-col gap-2">
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-2">
        <p className="text-sm">
          <span className="font-medium text-ink">{t('stacks.form.variables')}</span>
          {count > 0 && <span className="ml-1.5 text-faint tabular-nums">{count}</span>}
        </p>
        <Button
          size="sm"
          aria-label={t(open ? 'stacks.form.hideVariablesLabel' : 'stacks.form.showVariablesLabel')}
          aria-expanded={open}
          aria-controls={panel}
          disabled={spots.length > 0}
          onClick={() => {
            setWanted(!open)
            setAsked((times) => (open ? times : times + 1))
          }}
        >
          {open ? <EyeOffIcon className="size-4" /> : <EyeIcon className="size-4" />}
          {t(open ? 'stacks.form.hideVariables' : 'stacks.form.showVariables')}
        </Button>
      </div>
      <div id={panel} className="flex flex-col gap-2 empty:hidden">
        {open && (
          <>
            <CodeEditor
              label={t('stacks.form.variables')}
              hideLabel
              language="env"
              value={value}
              onChange={(next) => {
                // The box stays when what was wrong is not there anymore.
                setWanted(true)
                onChange(next)
              }}
              marked={linesOf(spots)}
              invalid={spots.length > 0}
              describedBy={spots.length > 0 ? id : undefined}
              className="h-[55dvh] min-h-64"
              placeholder={placeholder}
              help={help}
              handle={editor}
            />
            <Spots id={id} spots={spots} editor={editor} />
          </>
        )}
      </div>
    </div>
  )
}
