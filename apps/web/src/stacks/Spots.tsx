import type { RefObject } from 'react'
import { AlertIcon } from '../components/icons.tsx'
import type { EditorHandle } from '../editor/CodeEditor.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { Spot } from './problems.ts'

/** What is wrong in a text. A click goes to the line. */
export function Spots({ id, spots, editor }: { id: string; spots: readonly Spot[]; editor: RefObject<EditorHandle | null> }) {
  const { t } = useI18n()
  if (spots.length === 0) {
    return null
  }
  return (
    <ul id={id} role="alert" className="flex max-h-60 scroll-mb-20 flex-col gap-2 overflow-y-auto rounded-lg bg-danger-soft px-3 py-2.5 text-[13px] text-danger">
      {spots.map((spot, index) => (
        <li key={index} className="flex items-start gap-2">
          <AlertIcon className="mt-0.5 size-4 shrink-0" />
          <div className="min-w-0">
            <p>
              {spot.line !== undefined && (
                <>
                  <button type="button" onClick={() => editor.current?.goTo(spot.line ?? 1)} className="cursor-pointer rounded font-medium underline underline-offset-2">
                    {t('editor.line', { line: spot.line })}
                  </button>
                  {' · '}
                </>
              )}
              {spot.message}
            </p>
            {(spot.field !== '' || spot.detail) && (
              <p className="mt-0.5 font-mono text-xs break-words whitespace-pre-wrap">{[spot.field, spot.detail].filter(Boolean).join(': ')}</p>
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

/** The lines of a text that have something wrong. */
export function linesOf(spots: readonly Spot[]): number[] {
  return spots.flatMap((spot) => (spot.line === undefined ? [] : [spot.line]))
}
