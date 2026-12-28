import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { Backup, BackupFields, BackupPlaceName, StackSummary, Volume } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { hourFrom, ownZone, timeOf, weekdayName, type Period } from './schedule.ts'

const fields = ['name', 'kind', 'stack', 'volumes', 'places', 'mode', 'keep', 'exclude', 'bandwidth', 'every', 'hour', 'minute', 'day', 'zone'] as const
const periods: readonly Period[] = ['', 'hour', 'day', 'week', 'month']

interface FormProps {
  /** The plan to change. Without it, the form adds one. */
  plan?: Backup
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
    return <ModalBody>{error ? <LoadError error={error} onRetry={reload} /> : <CardSkeleton />}</ModalBody>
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

/** A list where several can be chosen. */
function Checks<Value extends string | number>({ label, options, chosen, onChange, error }: ChecksProps<Value>) {
  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1.5 text-[13px] font-medium text-ink">{label}</legend>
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
      {error && <p className="text-[13px] text-danger">{error}</p>}
    </fieldset>
  )
}

function Fields({ plan, stacks, volumes, places, onClose, onDone }: FormProps & { stacks: readonly StackSummary[]; volumes: readonly Volume[]; places: readonly BackupPlaceName[] }) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const { call, can, server } = useServer()
  const toast = useToast()
  const access = can('host.access')

  const managed = stacks.filter((stack) => stack.managed && !stack.self).map((stack) => stack.name)
  const useful = volumes.filter((volume) => !volume.internal && !volume.anonymous && (access || !volume.onHost)).map((volume) => volume.name)
  // What a plan has stays as a choice, also when it is not there now.
  const names = [...new Set([...(plan?.volumes ?? []), ...useful])]
  const stackNames = [...new Set([...(plan?.stack ? [plan.stack] : []), ...managed])]
  const kinds = [
    ...(stackNames.length > 0 ? (['stack'] as const) : []),
    'volumes' as const,
    ...(access || plan?.kind === 'server' ? (['server'] as const) : []),
    ...((access && server.local) || plan?.kind === 'panel' ? (['panel'] as const) : []),
  ]

  const [kind, setKind] = useState<Backup['kind']>(plan?.kind ?? kinds[0] ?? 'volumes')
  const [stack, setStack] = useState(plan?.stack || stackNames[0] || '')
  const [chosen, setChosen] = useState<string[]>(plan?.volumes ?? [])
  const [where, setWhere] = useState<number[]>(plan?.places ?? (places.length === 1 && places[0] ? [places[0].id] : []))
  const [every, setEvery] = useState<Period>(plan ? (plan.enabled ? (plan.every ?? '') : '') : 'day')
  const [time, setTime] = useState(plan ? timeOf(plan) : '03:00')
  const [minute, setMinute] = useState(String(plan?.minute ?? 0))
  const [weekday, setWeekday] = useState(String(plan?.weekday ?? 0))
  const [day, setDay] = useState(String(plan?.day || 1))
  const [zone, setZone] = useState(plan?.zone || ownZone())
  const [mode, setMode] = useState<Backup['mode']>(plan?.mode ?? 'versions')
  const [keep, setKeep] = useState(String(plan?.keep || 7))
  const [stop, setStop] = useState(plan?.stop ?? true)
  const [exclude, setExclude] = useState((plan?.exclude ?? []).join('\n'))
  const [bandwidth, setBandwidth] = useState(plan?.bandwidth ? String(plan.bandwidth) : '')
  const [compress, setCompress] = useState(plan?.compress ?? false)
  // The name follows what the plan copies until somebody writes one.
  const [name, setName] = useState(plan?.name)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const suggested = kind === 'stack' ? stack : kind === 'volumes' ? (chosen[0] ?? '') : t(`backups.what.${kind}`)
  const picked = places.filter((place) => where.includes(place.id))
  const lost = picked.filter((place) => place.owners === 'lost')
  const onlyStorage = picked.length > 0 && picked.every((place) => place.kind === 's3')
  const missing = where.filter((id) => !places.some((place) => place.id === id))

  const save = async (event: FormEvent) => {
    event.preventDefault()
    const at = every === 'hour' ? { hour: 0, minute: Number(minute) } : hourFrom(time)
    if (!at) {
      setErrors({ form: undefined, fields: { time: t('backups.form.timeWrong') } })
      return
    }
    const body: BackupFields = {
      name: (name ?? suggested).trim(),
      kind,
      ...(kind === 'stack' && { stack }),
      ...(kind === 'volumes' && { volumes: chosen }),
      places: where,
      mode,
      ...(mode === 'versions' && { keep: /^\d+$/.test(keep.trim()) ? Number(keep) : 0 }),
      exclude: exclude.split('\n').map((line) => line.trim()).filter(Boolean),
      bandwidth: /^\d+$/.test(bandwidth.trim()) ? Number(bandwidth) : 0,
      compress,
      stop: kind !== 'panel' && stop,
      enabled: every !== '',
      every,
      ...at,
      weekday: Number(weekday),
      day: every === 'month' ? Number(day) : 0,
      zone,
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      const saved = plan ? await call('backupsUpdate', { path: { id: plan.id }, body }) : await call('backupsCreate', { body })
      toast.success(t(plan ? 'backups.updated' : 'backups.added', { name: saved.name }))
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
            <p className="text-[13px] text-muted">{t('backups.form.noVolumes')}</p>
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
        {lost.length > 0 && kind !== 'panel' && <p className="rounded-lg bg-warn-soft px-4 py-3 text-[13px] text-warn">{t('backups.form.lost', { names: lost.map((place) => place.name).join(', ') })}</p>}
        <SelectField label={t('backups.form.when')} value={every} onChange={setEvery} options={periods.map((value) => ({ value, label: t(`backups.form.periods.${value || 'never'}`) }))} error={errors.fields.every} />
        {every !== '' && (
          <div className="grid grid-cols-2 items-start gap-3">
            {every === 'week' && (
              <SelectField label={t('backups.form.weekday')} value={weekday} onChange={setWeekday} options={[1, 2, 3, 4, 5, 6, 0].map((value) => ({ value: String(value), label: weekdayName(locale, value) }))} />
            )}
            {every === 'month' && (
              <SelectField
                label={t('backups.form.day')}
                value={day}
                onChange={setDay}
                options={Array.from({ length: 31 }, (_, index) => ({ value: String(index + 1), label: index === 30 ? t('backups.form.lastDay') : String(index + 1) }))}
                error={errors.fields.day}
              />
            )}
            {every === 'hour' ? (
              <TextField label={t('backups.form.minute')} name="minute" type="number" min={0} max={59} value={minute} onChange={(event) => setMinute(event.target.value)} error={errors.fields.minute} />
            ) : (
              <TextField label={t('backups.form.time')} name="time" type="time" value={time} onChange={(event) => setTime(event.target.value)} error={errors.fields.time ?? errors.fields.hour} help={zone} />
            )}
          </div>
        )}
        {mode === 'versions' && (
          <TextField label={t('backups.form.keep')} name="keep" type="number" min={1} max={1000} inputMode="numeric" value={keep} onChange={(event) => setKeep(event.target.value)} error={errors.fields.keep} help={t(onlyStorage ? 'backups.form.keepStorage' : 'backups.form.keepHelp')} />
        )}
        {kind !== 'panel' && <CheckField label={t('backups.form.stop')} help={t(onlyStorage ? 'backups.form.stopStorage' : 'backups.form.stopHelp')} checked={stop} onChange={(event) => setStop(event.target.checked)} />}
        <TextField label={t('backups.form.name')} name="name" value={name ?? suggested} onChange={(event) => setName(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
        <details open={Boolean(errors.fields.mode || errors.fields.exclude || errors.fields.bandwidth || errors.fields.zone) || undefined}>
          <summary className="cursor-pointer rounded text-[13px] font-medium text-ink">{t('backups.form.advanced')}</summary>
          <div className="mt-4 flex flex-col gap-4">
            <SelectField
              label={t('backups.form.mode')}
              value={mode}
              onChange={setMode}
              options={(['versions', 'mirror'] as const).map((value) => ({ value, label: t(`backups.form.modes.${value}`) }))}
              help={t(`backups.form.modeHelp.${mode}`)}
              error={errors.fields.mode}
            />
            <TextAreaField label={t('backups.form.exclude')} name="exclude" rows={3} value={exclude} onChange={(event) => setExclude(event.target.value)} error={errors.fields.exclude} help={t('backups.form.excludeHelp')} placeholder={'*.log\ncache/'} optional />
            <TextField label={t('backups.form.bandwidth')} name="bandwidth" type="number" min={0} inputMode="numeric" value={bandwidth} onChange={(event) => setBandwidth(event.target.value)} error={errors.fields.bandwidth} help={t('backups.form.bandwidthHelp')} optional />
            {every !== '' && <TextField label={t('backups.form.zone')} name="zone" value={zone} onChange={(event) => setZone(event.target.value)} error={errors.fields.zone} placeholder="America/Mexico_City" autoComplete="off" autoCapitalize="none" spellCheck={false} />}
            <CheckField label={t('backups.form.compress')} help={t('backups.form.compressHelp')} checked={compress} onChange={(event) => setCompress(event.target.checked)} />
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
