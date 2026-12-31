import { useRef, useState, type ReactNode, type RefObject } from 'react'
import { Button } from '../components/ui/Button.tsx'
import { SelectField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { freeName, nameIn } from './names.ts'
import type { ProjectsState } from './state.tsx'

interface ProjectPickerProps {
  projects: ProjectsState
  /** The identifier of the project, or nothing. */
  value: string
  onChange: (value: string) => void
}

/** Chooses the project of something new, or creates one for it. */
export function ProjectPicker({ projects, value, onChange }: ProjectPickerProps) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const [name, setName] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const create = async () => {
    setBusy(true)
    setErrors(noErrors)
    try {
      const project = await call('projectsCreate', { body: { name: (name ?? '').trim() } })
      projects.reload()
      setName(undefined)
      onChange(String(project.id))
    } catch (error) {
      setErrors(formErrors(error, ['name'], i18n))
    }
    setBusy(false)
  }
  return (
    <>
      <SelectField
        label={t('projects.one')}
        value={name === undefined ? value : 'new'}
        onChange={(next) => {
          setErrors(noErrors)
          setName(next === 'new' ? '' : undefined)
          if (next !== 'new') {
            onChange(next)
          }
        }}
        options={[
          { value: '', label: t('projects.none') },
          ...projects.list.map((project) => ({ value: String(project.id), label: project.name })),
          { value: 'new', label: t('projects.create') },
        ]}
      />
      {name !== undefined && (
        <TextField
          label={t('projects.form.projectName')}
          name="project"
          value={name}
          onChange={(event) => setName(event.target.value)}
          onKeyDown={(event) => {
            // The form around this one is not ready to be sent.
            if (event.key === 'Enter') {
              event.preventDefault()
              void create()
            }
          }}
          error={errors.fields.name ?? errors.form}
          maxLength={64}
          autoComplete="off"
          autoFocus
          action={
            <Button className="h-10 shrink-0" disabled={busy || name.trim() === ''} onClick={() => void create()}>
              {t(busy ? 'common.saving' : 'projects.form.submit')}
            </Button>
          }
        />
      )}
    </>
  )
}

interface NameFieldProps {
  label: string
  value: string
  onChange: (value: string) => void
  /** What the name starts with, or nothing. */
  prefix: string
  /** The whole names that somebody has. */
  taken: ReadonlySet<string> | undefined
  error?: string
  help?: ReactNode
  /** Writes it in lower case, for a name that cannot have other letters. */
  lower?: boolean
  /** How long the whole name can be. */
  maxLength?: number
  field?: RefObject<HTMLInputElement | null>
  'data-autofocus'?: boolean
}

/** The name of something new, after the one of its project. When somebody has it, it offers a free one. */
export function NameField({ label, value, onChange, prefix, taken, error, help, lower, maxLength, field, ...props }: NameFieldProps) {
  const { t } = useI18n()
  const own = useRef<HTMLInputElement>(null)
  const input = field ?? own
  const isTaken = (name: string) => taken?.has(nameIn(prefix, name)) ?? false
  const free = value !== '' && isTaken(value) ? freeName(value, isTaken) : undefined
  const offer = free !== undefined && (
    <button
      type="button"
      onClick={() => {
        onChange(free)
        // This button goes away.
        input.current?.focus()
      }}
      className="cursor-pointer rounded font-medium text-ink underline underline-offset-2"
    >
      {t('projects.name.use', { name: nameIn(prefix, free) })}
    </button>
  )
  return (
    <TextField
      label={label}
      name="name"
      ref={input}
      before={prefix === '' ? undefined : `${prefix}-`}
      value={value}
      onChange={(event) => {
        const { target } = event
        if (lower && target.value !== target.value.toLowerCase()) {
          // Writing in the field keeps the cursor where it was.
          const at = target.selectionStart
          target.value = target.value.toLowerCase()
          target.setSelectionRange(at, at)
        }
        onChange(target.value)
      }}
      error={
        error && (
          <>
            {error} {offer}
          </>
        )
      }
      help={
        offer ? (
          <span className="text-warn">
            {t('projects.name.taken', { name: nameIn(prefix, value) })} {offer}
          </span>
        ) : (
          help
        )
      }
      maxLength={maxLength === undefined || prefix === '' ? maxLength : maxLength - prefix.length - 1}
      autoComplete="off"
      autoCapitalize="none"
      spellCheck={false}
      {...props}
    />
  )
}
