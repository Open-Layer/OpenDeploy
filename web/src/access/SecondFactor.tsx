import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { SecondFactorPairing, Session } from '../api/schema.ts'
import { DownloadIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Section } from '../components/ui/Card.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { FormError, PasswordField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { download } from '../lib/download.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { CodeField } from './CodeField.tsx'
import { QrCode } from './QrCode.tsx'

/** With this many codes left, the panel says that it is time for new ones. */
const fewCodes = 3

interface FormProps {
  body?: string
  submit: string
  danger?: boolean
  /** The fields that an error can be about. */
  fields: readonly string[]
  onClose: () => void
  onSubmit: () => Promise<void>
  children: (errors: Record<string, string>) => ReactNode
}

/** A step of these dialogs: it asks for something, and shows what the panel says about it. */
function StepForm({ body, submit, danger = false, fields, onClose, onSubmit, children }: FormProps) {
  const i18n = useI18n()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const send = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      await onSubmit()
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={send} noValidate>
      <ModalBody>
        {body && <p className="text-sm text-muted">{body}</p>}
        <FormError message={errors.form} />
        {children(errors.fields)}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{i18n.t('common.cancel')}</Button>
        <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={busy}>
          {submit}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** The codes for whoever loses the phone. They are only here once. */
function Codes({ codes, session, onClose }: { codes: readonly string[]; session: Session; onClose: () => void }) {
  const { t } = useI18n()
  const text = codes.join('\n')
  // The form of before had the focus. A button would take a second Enter as an answer.
  const start = useRef<HTMLParagraphElement>(null)
  useEffect(() => start.current?.focus(), [])
  return (
    <>
      <ModalBody>
        <p ref={start} tabIndex={-1} className="text-sm text-muted focus:outline-none">
          {t('secondFactor.codesBody')}
        </p>
        <div className="flex items-start gap-2 rounded-lg border border-line bg-raised p-3">
          <ul aria-label={t('secondFactor.codes')} className="grid flex-1 grid-cols-1 gap-x-4 gap-y-1.5 font-mono text-[13px] text-ink sm:grid-cols-2">
            {codes.map((code) => (
              <li key={code}>{code}</li>
            ))}
          </ul>
          <CopyButton text={text} label={t('secondFactor.copyCodes')} />
        </div>
      </ModalBody>
      <ModalFooter>
        <Button onClick={() => download(`opendeploy-${session.user.username}.txt`, `${window.location.host} — ${session.user.username}\n\n${text}\n`, 'text/plain')}>
          <DownloadIcon className="size-[18px]" />
          {t('secondFactor.download')}
        </Button>
        <Button variant="primary" onClick={onClose}>
          {t('secondFactor.saved')}
        </Button>
      </ModalFooter>
    </>
  )
}

interface DialogProps {
  session: Session
  onClose: () => void
  /** Called when the panel changed it, to load how it is again. */
  onDone: () => void
}

/** Turns it on: the password, then the QR code and the first code, and then the ones to recover the access. */
function StartDialog({ session, onClose, onDone }: DialogProps) {
  const { t } = useI18n()
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [pairing, setPairing] = useState<SecondFactorPairing>()
  const [codes, setCodes] = useState<readonly string[]>()

  if (codes) {
    return <Codes codes={codes} session={session} onClose={onClose} />
  }
  if (!pairing) {
    return (
      <StepForm
        key="password"
        body={t('secondFactor.startBody')}
        submit={t('secondFactor.next')}
        fields={['password']}
        onClose={onClose}
        onSubmit={async () => setPairing(await call('secondFactorStart', { body: { password } }))}
      >
        {(errors) => <PasswordNow value={password} onChange={setPassword} error={errors.password} session={session} />}
      </StepForm>
    )
  }
  return (
    <StepForm
      key="code"
      submit={t('secondFactor.start')}
      fields={['code']}
      onClose={onClose}
      onSubmit={async () => {
        const answer = await call('secondFactorConfirm', { body: { code } })
        setCodes(answer.codes)
        onDone()
      }}
    >
      {(errors) => (
        <>
          <p className="text-sm text-muted">{t('secondFactor.scan')}</p>
          <div className="flex justify-center">
            <QrCode text={pairing.address} label={t('secondFactor.qr')} />
          </div>
          <div className="flex flex-col gap-1 text-[13px]">
            <p className="text-muted">
              {t('secondFactor.byHand')}{' '}
              <a href={pairing.address} className="font-medium text-accent hover:underline">
                {t('secondFactor.openApp')}
              </a>
            </p>
            <p className="flex items-center gap-1 font-mono break-all text-ink">
              {/* Groups of four are easier to write. */}
              <span>{pairing.secret.match(/.{1,4}/g)?.join(' ')}</span>
              <CopyButton text={pairing.secret} label={t('secondFactor.copySecret')} />
            </p>
          </div>
          <CodeField label={t('secondFactor.firstCode')} value={code} onChange={setCode} error={errors.code} digits autoFocus />
        </>
      )}
    </StepForm>
  )
}

interface PasswordNowProps {
  value: string
  onChange: (value: string) => void
  error: string | undefined
  session: Session
}

function PasswordNow({ value, onChange, error, session }: PasswordNowProps) {
  const { t } = useI18n()
  return (
    <>
      {/* It tells the password manager of the browser whose password this is. */}
      <input type="text" name="username" value={session.user.username} autoComplete="username" readOnly hidden />
      <PasswordField
        label={t('settings.currentPassword')}
        name="password"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        error={error}
        autoComplete="current-password"
        data-autofocus
      />
    </>
  )
}

/** Asks for the password and a code, to turn it off or to have other codes. */
function ProofDialog({ kind, session, onClose, onDone }: DialogProps & { kind: 'stop' | 'renew' }) {
  const { t } = useI18n()
  const toast = useToast()
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [codes, setCodes] = useState<readonly string[]>()

  if (codes) {
    return <Codes codes={codes} session={session} onClose={onClose} />
  }
  return (
    <StepForm
      body={t(kind === 'stop' ? 'secondFactor.stopBody' : 'secondFactor.renewBody')}
      submit={t(kind === 'stop' ? 'secondFactor.stop' : 'secondFactor.renew')}
      danger={kind === 'stop'}
      fields={['password', 'code']}
      onClose={onClose}
      onSubmit={async () => {
        if (kind === 'renew') {
          const answer = await call('secondFactorRenewCodes', { body: { password, code } })
          setCodes(answer.codes)
          onDone()
          return
        }
        await call('secondFactorStop', { body: { password, code } })
        toast.success(t('secondFactor.stopped'))
        onDone()
        onClose()
      }}
    >
      {(errors) => (
        <>
          <PasswordNow value={password} onChange={setPassword} error={errors.password} session={session} />
          <CodeField label={t('secondFactor.code')} help={t('secondFactor.codeHelp')} value={code} onChange={setCode} error={errors.code} />
        </>
      )}
    </StepForm>
  )
}

/** The second factor of the user, in the settings. */
export function SecondFactorSection({ session }: { session: Session }) {
  const { t, problem } = useI18n()
  const state = useQuery(useCallback(() => call('secondFactorGet'), []))
  const [dialog, setDialog] = useState<'start' | 'stop' | 'renew'>()
  const close = () => setDialog(undefined)
  const { data, error } = state
  const titles = { start: t('secondFactor.startTitle'), stop: t('secondFactor.stopTitle'), renew: t('secondFactor.renewTitle') }

  return (
    <Section title={t('secondFactor.title')} help={t('secondFactor.help')}>
      {error && !data && <FormError message={problem(error.code)} />}
      {data && !data.enabled && (
        <div>
          <Button variant="primary" onClick={() => setDialog('start')}>
            {t('secondFactor.start')}
          </Button>
        </div>
      )}
      {data?.enabled && (
        <>
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <Badge tone="ok" dot>
              {t('secondFactor.on')}
            </Badge>
            <span className={data.codes < fewCodes ? 'text-warn' : 'text-muted'}>{t('secondFactor.codesLeft', { count: data.codes })}</span>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setDialog('renew')}>{t('secondFactor.renew')}</Button>
            <Button onClick={() => setDialog('stop')}>{t('secondFactor.stop')}</Button>
          </div>
        </>
      )}
      <Modal open={dialog !== undefined} onClose={close} title={dialog ? titles[dialog] : ''} ofPanel>
        {dialog === 'start' && <StartDialog session={session} onClose={close} onDone={state.reload} />}
        {(dialog === 'stop' || dialog === 'renew') && <ProofDialog kind={dialog} session={session} onClose={close} onDone={state.reload} />}
      </Modal>
    </Section>
  )
}
