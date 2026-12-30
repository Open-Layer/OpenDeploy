import { useId, type ClipboardEvent, type ReactNode } from 'react'
import { cx } from '../../lib/cx.ts'
import { CloseIcon, PlusIcon } from '../icons.tsx'
import { Button, IconButton } from './Button.tsx'
import { Select } from './Field.tsx'

const input =
  'h-9 w-full min-w-0 rounded-lg border bg-surface px-2.5 text-sm text-ink placeholder:text-faint ' +
  'focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-accent disabled:bg-raised disabled:text-muted'

interface CellProps {
  label: string
  value: string
  onChange: (value: string) => void
  /** What is wrong with it. */
  error: string | undefined
  /** What the person has to know about it, when nothing is wrong. */
  note?: ReactNode
  placeholder?: string
  /** The identifier of a list of suggestions. */
  list?: string
  className?: string
  mono?: boolean
  /** Leaves out the name above the field. An empty field shows its placeholder or, without one, its name. */
  bare?: boolean
  autoFocus?: boolean
  onPaste?: (event: ClipboardEvent<HTMLInputElement>) => void
}

/** A field in a line of a list. */
export function Cell({ label, value, onChange, error, note, placeholder, list, className, mono, bare, autoFocus, onPaste }: CellProps) {
  const id = useId()
  return (
    <div className={cx('min-w-0', className)}>
      {!bare && (
        <label htmlFor={`${id}-input`} className="mb-1 block truncate text-xs text-muted">
          {label}
        </label>
      )}
      <input
        id={`${id}-input`}
        aria-label={bare ? label : undefined}
        aria-invalid={error ? true : undefined}
        aria-describedby={error || note ? id : undefined}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onPaste={onPaste}
        placeholder={placeholder ?? (bare ? label : undefined)}
        list={list}
        autoFocus={autoFocus}
        spellCheck={false}
        autoCapitalize="none"
        autoComplete="off"
        className={cx(input, error ? 'border-danger' : 'border-line-strong', mono && 'font-mono')}
      />
      {(error || note) && (
        <p id={id} className={cx('mt-1 text-xs wrap-anywhere', error ? 'text-danger' : 'text-muted')}>
          {error || note}
        </p>
      )}
    </div>
  )
}

interface PickProps<Value extends string> {
  label: string
  value: Value
  options: readonly { value: Value; label: string }[]
  onChange: (value: Value) => void
  className?: string
  /** Leaves out the name above the field. */
  bare?: boolean
}

export function Pick<Value extends string>({ label, value, options, onChange, className, bare }: PickProps<Value>) {
  const id = useId()
  return (
    <div className={cx('min-w-0', className)}>
      {!bare && (
        <label htmlFor={id} className="mb-1 block truncate text-xs text-muted">
          {label}
        </label>
      )}
      <Select
        id={id}
        aria-label={bare ? label : undefined}
        value={value}
        onChange={(event) => onChange(event.target.value as Value)}
        className={cx(input, 'border-line-strong')}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </Select>
    </div>
  )
}

interface RowsProps<Item extends { key: number }> {
  rows: Item[]
  onChange: (rows: Item[]) => void
  /** A new and empty line. */
  create: () => Item
  add: string
  empty: string
  remove: string
  /** The fields do not have their names above them, or only the ones of the first line do. */
  bare?: boolean | 'after-first'
  children: (row: Item, change: (part: Partial<Item>) => void, index: number) => ReactNode
}

/** A list of lines that a person adds and removes. */
export function Rows<Item extends { key: number }>({ rows, onChange, create, add, empty, remove, bare, children }: RowsProps<Item>) {
  return (
    <div>
      {rows.length === 0 && <p className="text-sm text-muted">{empty}</p>}
      <ul className="flex flex-col gap-2.5">
        {rows.map((row, index) => (
          <li key={row.key} className="flex items-start gap-2 rounded-lg max-sm:bg-raised max-sm:p-2.5">
            <div className="flex min-w-0 flex-1 flex-wrap items-start gap-2">
              {children(row, (part) => onChange(rows.map((other) => (other.key === row.key ? { ...other, ...part } : other))), index)}
            </div>
            <IconButton label={remove} onClick={() => onChange(rows.filter((other) => other.key !== row.key))} className={bare === true || (bare === 'after-first' && index > 0) ? undefined : 'mt-5'}>
              <CloseIcon className="size-[18px]" />
            </IconButton>
          </li>
        ))}
      </ul>
      <Button size="sm" onClick={() => onChange([...rows, create()])} className="mt-3">
        <PlusIcon className="size-4" />
        {add}
      </Button>
    </div>
  )
}
