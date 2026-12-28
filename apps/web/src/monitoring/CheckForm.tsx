import { useState, type FormEvent } from 'react'
import type { HealthCheck, HealthCheckFields, HealthVisit } from '../api/schema.ts'
import { AlertIcon, CheckIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { formatDate, formatTook } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { visitProblem } from './alertText.ts'
import { fieldsOf, targetName } from './checks.ts'

const fields = ['name', 'target', 'every', 'timeout', 'tries', 'status', 'text'] as const

/** The minutes between two visits that the form offers. */
const intervals = [1, 2, 5, 10, 15, 30, 60, 360, 1440]

interface FormProps {
  /** The health check to change. Without it, the form adds one. */
  check?: HealthCheck
  onClose: () => void
  onDone: () => void
}

/** How a visit went. */
function Visit({ visit }: { visit: HealthVisit }) {
  const { t, locale } = useI18n()
  const good = visit.problem === ''
  return (
    <div className={cx('flex gap-2 rounded-lg px-3.5 py-3 text-[13px]', good ? 'bg-ok-soft text-ok' : 'bg-danger-soft text-danger')}>
      {good ? <CheckIcon className="mt-px size-4 shrink-0" /> : <AlertIcon className="mt-px size-4 shrink-0" />}
      <div className="min-w-0">
        <p className="font-medium">{good ? t('checks.form.works', { time: formatTook(locale, visit.took) }) : visitProblem(t, visit.problem, visit.status)}</p>
        {good && visit.certificateAt && <p>{t('checks.certificate', { when: formatDate(locale, visit.certificateAt) })}</p>}
      </div>
    </div>
  )
}

/** Adds something that the panel visits again and again, or changes it. */
export function CheckForm({ check, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { call } = useServer()
  const [kind, setKind] = useState(check?.kind ?? 'http')
  const [target, setTarget] = useState(check?.target ?? '')
  // The name follows the address until somebody writes one.
  const [name, setName] = useState<string | undefined>(check?.name)
  const [every, setEvery] = useState(String(check?.every ?? 5))
  const [timeout, setTimeLimit] = useState(String(check?.timeout ?? 10))
  const [tries, setTries] = useState(String(check?.tries ?? 3))
  const [status, setStatus] = useState(check?.status ? String(check.status) : '')
  const [text, setText] = useState(check?.text ?? '')
  const [anyCertificate, setAnyCertificate] = useState(check?.anyCertificate ?? false)
  const [visit, setVisit] = useState<HealthVisit>()
  const [busy, setBusy] = useState<'test' | 'save'>()
  const [errors, setErrors] = useState(noErrors)
  const suggested = targetName(target)

  const body: HealthCheckFields = {
    ...(check ? fieldsOf(check) : { enabled: true }),
    kind,
    target: target.trim(),
    name: (name ?? suggested).trim(),
    every: Number(every),
    timeout: Number(timeout) || 0,
    tries: Number(tries) || 0,
    status: kind === 'http' ? Number(status) || 0 : 0,
    text: kind === 'http' ? text : '',
    anyCertificate: kind === 'http' && anyCertificate,
  }

  const run = async (what: 'test' | 'save', action: () => Promise<void>) => {
    setBusy(what)
    setErrors(noErrors)
    setVisit(undefined)
    try {
      await action()
    } catch (error) {
      // These fields have texts of their own.
      setErrors(formErrors(error, fields, { problem: i18n.problem, fieldProblem: (field, code) => i18n.fieldProblem(`check${field.charAt(0).toUpperCase()}${field.slice(1)}`, code) }))
      setBusy(undefined)
    }
  }
  const save = (event: FormEvent) => {
    event.preventDefault()
    void run('save', async () => {
      const saved = check ? await call('checksUpdate', { path: { id: check.id }, body }) : await call('checksCreate', { body })
      toast.success(t(check ? 'checks.updated' : 'checks.added', { name: saved.name }))
      onDone()
      onClose()
    })
  }
  const test = () =>
    run('test', async () => {
      // A name is not needed to try it.
      setVisit(await call('checksTest', { body: { ...body, name: body.name || body.target.slice(0, 64), ...(check && { id: check.id }) } }))
      setBusy(undefined)
    })
  const plain = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  const options = [...new Set([...intervals, Number(every)])].sort((a, b) => a - b)
  const minutesText = (minutes: number) =>
    minutes % 60 !== 0 ? t('checks.form.minutes', { count: minutes }) : t('checks.form.hours', { count: minutes / 60 })

  return (
    <form onSubmit={save} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <SelectField
          label={t('checks.form.kind')}
          value={kind}
          onChange={(value) => {
            setKind(value)
            setVisit(undefined)
            setErrors(noErrors)
          }}
          options={(['http', 'tcp'] as const).map((value) => ({ value, label: t(`checks.form.kinds.${value}`) }))}
        />
        <TextField
          label={t(kind === 'http' ? 'checks.form.address' : 'checks.form.port')}
          name="target"
          value={target}
          onChange={(event) => {
            setTarget(event.target.value)
            setVisit(undefined)
          }}
          error={errors.fields.target}
          help={t('checks.form.from')}
          placeholder={kind === 'http' ? 'https://shop.example.com' : 'db.example.com:5432'}
          inputMode="url"
          data-autofocus
          {...plain}
        />
        <TextField label={t('checks.form.name')} name="name" value={name ?? suggested} onChange={(event) => setName(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
        <div className="grid items-start gap-4 sm:grid-cols-2 sm:gap-3">
          <SelectField label={t('checks.form.every')} value={every} onChange={setEvery} options={options.map((value) => ({ value: String(value), label: minutesText(value) }))} error={errors.fields.every} />
          <TextField label={t('checks.form.tries')} name="tries" type="number" min={1} max={10} inputMode="numeric" value={tries} onChange={(event) => setTries(event.target.value)} error={errors.fields.tries} help={t('checks.form.triesHelp')} />
        </div>
        <details open={Boolean(errors.fields.timeout || errors.fields.status || errors.fields.text) || undefined}>
          <summary className="cursor-pointer rounded text-[13px] font-medium text-ink">{t('checks.form.advanced')}</summary>
          <div className="mt-4 flex flex-col gap-4">
            <TextField label={t('checks.form.timeout')} name="timeout" type="number" min={1} max={20} inputMode="numeric" value={timeout} onChange={(event) => setTimeLimit(event.target.value)} error={errors.fields.timeout} />
            {kind === 'http' && (
              <>
                <TextField label={t('checks.form.status')} name="status" value={status} onChange={(event) => setStatus(event.target.value)} error={errors.fields.status} help={t('checks.form.statusHelp')} placeholder="200" inputMode="numeric" {...plain} optional />
                <TextField label={t('checks.form.text')} name="text" value={text} onChange={(event) => setText(event.target.value)} error={errors.fields.text} help={t('checks.form.textHelp')} maxLength={256} {...plain} optional />
                <CheckField label={t('checks.form.anyCertificate')} help={t('checks.form.anyCertificateHelp')} checked={anyCertificate} onChange={(event) => setAnyCertificate(event.target.checked)} />
              </>
            )}
          </div>
        </details>
        <div role="status">{visit && <Visit visit={visit} />}</div>
      </ModalBody>
      <ModalFooter>
        <Button onClick={() => void test()} disabled={busy !== undefined || target.trim() === ''} className="sm:mr-auto">
          {t(busy === 'test' ? 'checks.form.testing' : 'checks.form.test')}
        </Button>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy !== undefined}>
          {t(busy === 'save' ? 'common.saving' : check ? 'common.save' : 'checks.add')}
        </Button>
      </ModalFooter>
    </form>
  )
}
