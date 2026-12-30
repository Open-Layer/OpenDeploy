import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { Backup, BackupFields, BackupPlaceName, StackSummary, Volume } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { CheckField, FormError, SelectField, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { LinesSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { formatUtc, nextOf, parseCron, presets, scheduleText } from './schedule.ts'

const fields = ['name', 'kind', 'stack', 'volumes', 'places', 'mode', 'keep', 'exclude', 'schedule'] as const

interface FormProps {
  /** The plan to change. Without it, the form adds one. */
  plan?: Backup
  /** What a new plan copies at first. */
  start?: Pick<BackupFields, 'kind' | 'stack' | 'volumes'>
  onClose: () => void
  onDone: () => void
}

/** Adds a plan of copies, or changes one. */
export function PlanForm(props: FormProps) {
  const { call } = useServer()
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [stacks, volumes, places] = await Promise.all([call('stacksList'), call('volumesList'), call('backupsPlaces')])
      return { stacks, volumes, places }
    }, [call]),
  )
  if (!data) {
    return <ModalBody>{error ? <LoadError plain error={error} onRetry={reload} /> : <LinesSkeleton />}</ModalBody>
  }
  return <Fields {...props} {...data} />
}

interface ChecksProps<Value> {
  label: string
  options: readonly { value: Value; label: string; detail?: string }[]
  chosen: readonly Value[]
  onChange: (chosen: Value[]) => void
  error: string | undefined
}

/** When a plan runs, as a line of cron. It says what the line means while somebody writes it. */
function ScheduleField({ value, onChange, error }: { value: string; onChange: (value: string) => void; error: string | undefined }) {
  const { t, locale } = useI18n()
  const cron = parseCron(value)
  const next = cron && nextOf(cron, new Date())
  const text = scheduleText(locale, value)
  return (
    <div className="flex flex-col gap-2">
      <TextField
        label={t('backups.form.schedule')}
        name="schedule"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        error={error}
        help={
          !next ? (
            t(value.trim() === '' ? 'backups.schedule.manual' : 'backups.form.scheduleHelp')
          ) : (
            <FactLine>
              {'params' in text && text.key !== 'line' && t(`backups.schedule.${text.key}`, text.params)}
              {t('backups.nextAt', { when: formatUtc(locale, next) })}
            </FactLine>
          )
        }
        placeholder="* * * * *"
        maxLength={256}
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        className="font-mono"
        optional
      />
      <div role="group" aria-label={t('backups.form.presets')} className="flex flex-wrap gap-1.5">
        {(['hour', 'day', 'week', 'month'] as const).map((name) => (
          <Button key={name} size="sm" onClick={() => onChange(presets[name])}>
            {t(`backups.form.periods.${name}`)}
          </Button>
        ))}
        <Button size="sm" onClick={() => onChange('')}>
          {t('backups.form.periods.never')}
        </Button>
      </div>
    </div>
  )
}

/** A list where several can be chosen. */
function Checks<Value extends string | number>({ label, options, chosen, onChange, error }: ChecksProps<Value>) {
  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1.5 text-sm font-medium text-ink">{label}</legend>
      <ul className="max-h-56 divide-y divide-line overflow-y-auto rounded-lg border border-line-strong">
        {options.map((option) => (
          <li key={option.value}>
            <label className="flex cursor-pointer items-center gap-3 px-3 py-2 text-sm text-ink hover:bg-raised">
              <input
                type="checkbox"
                checked={chosen.includes(option.value)}
                onChange={(event) => onChange(event.target.checked ? [...chosen, option.value] : chosen.filter((value) => value !== option.value))}
                className="size-4 shrink-0 cursor-pointer accent-accent"
              />
              <span className="min-w-0 flex-1 break-all">{option.label}</span>
              {option.detail && <span className="shrink-0 text-xs text-muted">{option.detail}</span>}
            </label>
          </li>
        ))}
      </ul>
      {error && <p className="text-sm text-danger">{error}</p>}
    </fieldset>
  )
}

function Fields({ plan, start, stacks, volumes, places, onClose, onDone }: FormProps & { stacks: readonly StackSummary[]; volumes: readonly Volume[]; places: readonly BackupPlaceName[] }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call, can, server } = useServer()
  const toast = useToast()
  const access = can('host.access')

  const managed = stacks.filter((stack) => stack.managed && !stack.self).map((stack) => stack.name)
  const useful = volumes.filter((volume) => !volume.internal && !volume.anonymous && (access || !volume.onHost)).map((volume) => volume.name)
  // What a plan has stays as a choice, also when it is not there now.
  const names = [...new Set([...(plan?.volumes ?? start?.volumes ?? []), ...useful])]
  const stackNames = [...new Set([...(plan?.stack ? [plan.stack] : []), ...managed])]
  const kinds = [
    ...(stackNames.length > 0 ? (['stack'] as const) : []),
    'volumes' as const,
    ...(access || plan?.kind === 'server' ? (['server'] as const) : []),
    ...((access && server.local) || plan?.kind === 'panel' ? (['panel'] as const) : []),
  ]

  const [kind, setKind] = useState<Backup['kind']>(plan?.kind ?? start?.kind ?? kinds[0] ?? 'volumes')
  const [stack, setStack] = useState(plan?.stack || start?.stack || stackNames[0] || '')
  const [chosen, setChosen] = useState<string[]>(plan?.volumes ?? start?.volumes ?? [])
  const [where, setWhere] = useState<number[]>(plan?.places ?? (places.length === 1 && places[0] ? [places[0].id] : []))
  const [schedule, setSchedule] = useState<string>(plan ? (plan.enabled ? (plan.schedule ?? '') : '') : presets.day)
  const [mode, setMode] = useState<Backup['mode']>(plan?.mode ?? 'versions')
  const [keep, setKeep] = useState(String(plan?.keep || 7))
  const [stop, setStop] = useState(plan?.stop ?? true)
  const [exclude, setExclude] = useState((plan?.exclude ?? []).join('\n'))
  // From a container, what the person wants is a copy.
  const [now, setNow] = useState(start !== undefined)
  // The name follows what the plan copies until somebody writes one.
  const [name, setName] = useState(plan?.name)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const suggested = kind === 'stack' ? stack : kind === 'volumes' ? (chosen[0] ?? '') : t(`backups.what.${kind}`)
  const missing = where.filter((id) => !places.some((place) => place.id === id))

  const save = async (event: FormEvent) => {
    event.preventDefault()
    const line = schedule.trim()
    const body: BackupFields = {
      name: (name ?? suggested).trim(),
      kind,
      ...(kind === 'stack' && { stack }),
      ...(kind === 'volumes' && { volumes: chosen }),
      places: where,
      mode,
      ...(mode === 'versions' && { keep: /^\d+$/.test(keep.trim()) ? Number(keep) : 0 }),
      exclude: exclude.split('\n').map((line) => line.trim()).filter(Boolean),
      stop: kind !== 'panel' && stop,
      enabled: line !== '',
      ...(line !== '' && { every: 'cron', schedule: line }),
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      const saved = plan ? await call('backupsUpdate', { path: { id: plan.id }, body }) : await call('backupsCreate', { body })
      toast.success(t(plan ? 'backups.updated' : 'backups.added', { name: saved.name }))
      if (!plan && now) {
        // The plan is there, also when its first copy cannot start.
        await call('backupsRun', { path: { id: saved.id } }).catch((error: unknown) => toast.failure(error))
      }
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, fields, { problem: i18n.problem, fieldProblem: (field, code) => i18n.fieldProblem(`plan${field.charAt(0).toUpperCase()}${field.slice(1)}`, code) }))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <SelectField
          label={t('backups.form.what')}
          value={kind}
          onChange={setKind}
          options={kinds.map((value) => ({ value, label: t(`backups.form.kinds.${value}`) }))}
          help={t(`backups.form.kindHelp.${kind}`)}
          error={errors.fields.kind}
          data-autofocus
        />
        {kind === 'stack' && <SelectField label={t('backups.form.stack')} value={stack} onChange={setStack} options={stackNames.map((value) => ({ value, label: value }))} error={errors.fields.stack} />}
        {kind === 'volumes' &&
          (names.length === 0 ? (
            <p className="text-sm text-muted">{t('backups.form.noVolumes')}</p>
          ) : (
            <Checks label={t('backups.form.volumes')} options={names.map((value) => ({ value, label: value }))} chosen={chosen} onChange={setChosen} error={errors.fields.volumes} />
          ))}
        <Checks
          label={t('backups.form.places')}
          options={[...places.map((place) => ({ value: place.id, label: place.name, detail: t(`backups.places.kindShort.${place.kind}`) })), ...missing.map((id) => ({ value: id, label: t('backups.form.otherPlace') }))]}
          chosen={where}
          onChange={setWhere}
          error={errors.fields.places}
        />
        <ScheduleField
          value={schedule}
          onChange={(value) => {
            setSchedule(value)
            // What the new line means takes the place of what was wrong.
            setErrors(({ fields: { schedule: _, ...rest }, ...before }) => ({ ...before, fields: rest }))
          }}
          error={errors.fields.schedule}
        />
        {mode === 'versions' && (
          <TextField label={t('backups.form.keep')} name="keep" type="number" min={1} max={1000} inputMode="numeric" value={keep} onChange={(event) => setKeep(event.target.value)} error={errors.fields.keep} help={t('backups.form.keepHelp')} />
        )}
        {kind !== 'panel' && <CheckField label={t('backups.form.stop')} help={t('backups.form.stopHelp')} checked={stop} onChange={(event) => setStop(event.target.checked)} />}
        {!plan && <CheckField label={t('backups.form.now')} checked={now} onChange={(event) => setNow(event.target.checked)} />}
        <TextField label={t('backups.form.name')} name="name" value={name ?? suggested} onChange={(event) => setName(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
        <details open={Boolean(errors.fields.mode || errors.fields.exclude) || undefined}>
          <summary className="cursor-pointer rounded text-sm font-medium text-ink">{t('backups.form.advanced')}</summary>
          <div className="mt-4 flex flex-col gap-4">
            <SelectField
              label={t('backups.form.mode')}
              value={mode}
              onChange={setMode}
              options={(['versions', 'mirror'] as const).map((value) => ({ value, label: t(`backups.form.modes.${value}`) }))}
              help={t(`backups.form.modeHelp.${mode}`)}
              error={errors.fields.mode}
            />
            <TextAreaField label={t('backups.form.exclude')} name="exclude" rows={3} value={exclude} onChange={(event) => setExclude(event.target.value)} error={errors.fields.exclude} placeholder={'*.log\ncache/'} optional />
          </div>
        </details>
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'common.saving' : plan ? 'common.save' : 'backups.form.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
