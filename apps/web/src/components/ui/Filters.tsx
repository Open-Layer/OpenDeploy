import type { ReactNode } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { SearchIcon } from '../icons.tsx'

/** The controls above a list, to find something in it. */
export function Toolbar({ children }: { children: ReactNode }) {
  return <div className="mb-4 flex flex-wrap items-center gap-3">{children}</div>
}

interface SearchFieldProps {
  value: string
  onChange: (value: string) => void
  /** What it looks for, as "Search by name or image". */
  label: string
  /** Whether it is the first row of the list, and has no border of its own. */
  inside?: boolean
  autoFocus?: boolean
}

export function SearchField({ value, onChange, label, inside = false, autoFocus }: SearchFieldProps) {
  return (
    <div className={cx('relative min-w-0 flex-1', !inside && 'basis-60 sm:max-w-sm')}>
      <SearchIcon className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
      <input
        type="search"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        aria-label={label}
        placeholder={label}
        spellCheck={false}
        autoCapitalize="none"
        autoFocus={autoFocus}
        className={cx(
          'w-full bg-surface pr-3 pl-9 text-sm text-ink placeholder:text-faint focus-visible:outline-2 focus-visible:outline-accent',
          inside ? 'h-10 focus-visible:-outline-offset-2' : 'h-9 rounded-lg border border-line-strong focus-visible:outline-offset-0',
        )}
      />
    </div>
  )
}

interface ChoicesProps<Value extends string> {
  /** What it chooses, as "State". */
  label: string
  options: readonly { value: Value; label: string; count?: number }[]
  value: Value
  onChange: (value: Value) => void
}

/** A few choices next to each other, where only one is active. */
export function Choices<Value extends string>({ label, options, value, onChange }: ChoicesProps<Value>) {
  return (
    <div role="group" aria-label={label} className="flex rounded-lg border border-line bg-surface p-0.5">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
          className={cx(
            'cursor-pointer rounded-md px-2.5 py-1 text-sm font-medium transition-colors',
            option.value === value ? 'bg-raised text-ink' : 'text-muted hover:text-ink',
          )}
        >
          {option.label}
          {option.count !== undefined && <span className="ml-1.5 text-faint tabular-nums">{option.count}</span>}
        </button>
      ))}
    </div>
  )
}

/** Says that nothing of a list matches what the person looks for. */
export function NoMatches({ onClear }: { onClear: () => void }) {
  const { t } = useI18n()
  return (
    <p className="py-10 text-center text-sm text-muted">
      {t('common.noMatches')}{' '}
      <button type="button" onClick={onClear} className="cursor-pointer font-medium text-accent hover:underline">
        {t('common.clearFilters')}
      </button>
    </p>
  )
}

/** Says whether some of the texts has what a person looks for, without caring about capitals. */
export function matches(search: string, ...texts: (string | undefined)[]): boolean {
  const wanted = search.trim().toLowerCase()
  return wanted === '' || texts.some((text) => text?.toLowerCase().includes(wanted))
}
