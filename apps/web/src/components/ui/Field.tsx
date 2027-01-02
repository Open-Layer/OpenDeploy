import { useId, useState, type ComponentProps, type ReactNode } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { AlertIcon, ChevronDownIcon, EyeIcon, EyeOffIcon } from '../icons.tsx'

export const control =
  'h-10 w-full rounded-lg border bg-surface px-3 text-sm text-ink placeholder:text-faint ' +
  'focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-accent disabled:bg-raised disabled:text-muted'

function border(invalid: boolean): string {
  return invalid ? 'border-danger' : 'border-line-strong'
}

interface FrameProps {
  id: string
  label: string
  help?: ReactNode
  error?: ReactNode
  optional?: boolean
  children: ReactNode
}

/** The label, the help and the error of a field, around its control. */
function Frame({ id, label, help, error, optional, children }: FrameProps) {
  const { t } = useI18n()
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-sm font-medium text-ink">
        {label}
        {optional && <span className="font-normal text-faint"> ({t('common.optional')})</span>}
      </label>
      {children}
      {error ? (
        <p id={`${id}-error`} className="text-sm text-danger">
          {error}
        </p>
      ) : (
        help && (
          <p id={`${id}-help`} className="text-sm text-muted">
            {help}
          </p>
        )
      )}
    </div>
  )
}

function describedBy(id: string, help: ReactNode, error: ReactNode): string | undefined {
  if (error) {
    return `${id}-error`
  }
  return help ? `${id}-help` : undefined
}

interface TextFieldProps extends Omit<ComponentProps<'input'>, 'id'> {
  label: string
  help?: ReactNode
  error?: ReactNode
  optional?: boolean
  /** What goes before the text and nobody writes, as the start of a name. */
  before?: string
  /** A button for what is written, next to it. */
  action?: ReactNode
}

export function TextField({ label, help, error, optional, before, action, className, ...props }: TextFieldProps) {
  const id = useId()
  return (
    <Frame id={id} label={label} help={help} error={error} optional={optional}>
      <div className="flex gap-2">
        <div className="flex min-w-0 flex-1">
          {before !== undefined && (
            <span id={`${id}-before`} title={before} className={cx('h-10 max-w-1/2 shrink-0 truncate rounded-l-lg border border-r-0 bg-raised px-3 text-sm leading-[2.375rem] text-muted pointer-coarse:text-base', border(Boolean(error)))}>
              {before}
            </span>
          )}
          <input
            id={id}
            aria-invalid={error ? true : undefined}
            aria-describedby={[before !== undefined && `${id}-before`, describedBy(id, help, error)].filter(Boolean).join(' ') || undefined}
            className={cx(control, border(Boolean(error)), 'min-w-0', before !== undefined && 'rounded-l-none', className)}
            {...props}
          />
        </div>
        {action}
      </div>
    </Frame>
  )
}

interface TextAreaFieldProps extends Omit<ComponentProps<'textarea'>, 'id'> {
  label: string
  help?: ReactNode
  error?: string
  optional?: boolean
}

/** A field for the text of a file, as a certificate. */
export function TextAreaField({ label, help, error, optional, className, ...props }: TextAreaFieldProps) {
  const id = useId()
  return (
    <Frame id={id} label={label} help={help} error={error} optional={optional}>
      <textarea
        id={id}
        rows={5}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, help, error)}
        autoCapitalize="none"
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        className={cx(control, border(Boolean(error)), 'h-auto resize-y py-2 font-mono text-xs leading-5', className)}
        {...props}
      />
    </Frame>
  )
}

/** A field for a password, with a button to see what was typed. */
export function PasswordField({ label, help, error, optional, className, ...props }: Omit<TextFieldProps, 'type' | 'action'>) {
  const { t } = useI18n()
  const id = useId()
  const [visible, setVisible] = useState(false)
  return (
    <Frame id={id} label={label} help={help} error={error} optional={optional}>
      <div className="relative">
        <input
          id={id}
          type={visible ? 'text' : 'password'}
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy(id, help, error)}
          autoCapitalize="none"
          spellCheck={false}
          className={cx(control, border(Boolean(error)), 'pr-11', className)}
          {...props}
        />
        <button
          type="button"
          aria-label={t(visible ? 'common.hidePassword' : 'common.showPassword')}
          aria-pressed={visible}
          onClick={() => setVisible((value) => !value)}
          className="absolute inset-y-1 right-1 flex w-9 cursor-pointer items-center justify-center rounded-md text-faint hover:bg-raised hover:text-ink"
        >
          {visible ? <EyeOffIcon className="size-[18px]" /> : <EyeIcon className="size-[18px]" />}
        </button>
      </div>
    </Frame>
  )
}

/** A list to choose from, with the arrow of the panel in the place of the one of each browser. */
export function Select({ className, ...props }: ComponentProps<'select'>) {
  return (
    <span className="relative block">
      <select className={cx('cursor-pointer appearance-none pr-9', className)} {...props} />
      <ChevronDownIcon className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-faint" />
    </span>
  )
}

interface SelectFieldProps<Value extends string> extends Omit<ComponentProps<'select'>, 'id' | 'value' | 'onChange'> {
  label: string
  help?: ReactNode
  error?: string
  value: Value
  options: readonly { value: Value; label: string }[]
  onChange: (value: Value) => void
}

export function SelectField<Value extends string>({
  label,
  help,
  error,
  value,
  options,
  onChange,
  className,
  ...props
}: SelectFieldProps<Value>) {
  const id = useId()
  return (
    <Frame id={id} label={label} help={help} error={error}>
      <Select
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value as Value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, help, error)}
        className={cx(control, border(Boolean(error)), className)}
        {...props}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </Select>
    </Frame>
  )
}

interface CheckFieldProps extends Omit<ComponentProps<'input'>, 'id' | 'type'> {
  label: string
  help?: ReactNode
  error?: string
}

/** A choice between yes and no. */
export function CheckField({ label, help, error, className, ...props }: CheckFieldProps) {
  const id = useId()
  return (
    <div className="flex gap-3">
      <input
        id={id}
        type="checkbox"
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, help, error)}
        className={cx('mt-0.5 size-4 shrink-0 cursor-pointer accent-accent', className)}
        {...props}
      />
      <div className="flex flex-col gap-0.5">
        <label htmlFor={id} className="cursor-pointer text-sm font-medium text-ink">
          {label}
        </label>
        {error ? (
          <p id={`${id}-error`} className="text-sm text-danger">
            {error}
          </p>
        ) : (
          help && (
            <p id={`${id}-help`} className="text-sm text-muted">
              {help}
            </p>
          )
        )}
      </div>
    </div>
  )
}

interface FormErrorProps {
  message: string | undefined
  /** What Docker said, when it explains the message. */
  detail?: string
}

/** The error of a whole form, as a wrong password. A screen reader announces it. */
export function FormError({ message, detail }: FormErrorProps) {
  if (!message) {
    return null
  }
  return (
    <div role="alert" className="flex items-start gap-2 rounded-lg bg-danger-soft px-3 py-2.5 text-sm text-danger">
      <AlertIcon className="mt-px size-4 shrink-0" />
      <div className="min-w-0">
        <p>{message}</p>
        {detail && <p className="mt-1 font-mono text-xs break-words whitespace-pre-wrap">{detail}</p>}
      </div>
    </div>
  )
}
