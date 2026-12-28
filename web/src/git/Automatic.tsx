import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackDetail, StackRepository, StackWebhook } from '../api/schema.ts'
import { AlertIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, LinkButton } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { CheckField, FormError, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { isLocalAddress } from '../servers/address.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { serverName, webhookPage } from './providers.ts'

/** The address of the panel for the server of the repository, before it creates the webhook. */
function TurnOn({ name, repository, panel, onClose, onDone }: { name: string; repository: StackRepository; panel: string; onClose: () => void; onDone: (webhook: StackWebhook) => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { can, call } = useServer()
  // The notices go where this says, so an administrator chooses it for everybody.
  const chooses = can('settings.manage')
  const [address, setAddress] = useState(panel || location.origin)
  const [anyCertificate, setAnyCertificate] = useState(false)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const provider = serverName(repository)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      onDone(await call('stacksSetWebhook', { path: { name }, body: { enabled: true, address: chooses ? address.trim() : '', anyCertificate } }))
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['address'], i18n))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={(event) => void submit(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <p className="text-sm text-muted">{t('git.automatic.body', { branch: repository.branch, provider })}</p>
        {chooses ? (
          <TextField
            label={t('git.automatic.address')}
            name="address"
            value={address}
            onChange={(event) => setAddress(event.target.value)}
            error={errors.fields.address && i18n.fieldProblem('panelAddress', 'invalid_format')}
            help={isLocalAddress(address) ? <span className="text-warn">{t('git.automatic.local', { provider })}</span> : t('git.automatic.addressHelp', { provider })}
            inputMode="url"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            data-autofocus
          />
        ) : (
          <p className="text-sm text-ink">{panel ? t('git.automatic.chosen', { address: panel }) : t('git.automatic.notChosen')}</p>
        )}
        <CheckField
          label={t('git.automatic.anyCertificate')}
          help={t('git.automatic.anyCertificateHelp')}
          checked={anyCertificate}
          onChange={(event) => setAnyCertificate(event.target.checked)}
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy || (!chooses && panel === '')}>
          {t(busy ? 'git.automatic.turningOn' : 'git.automatic.turnOn')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function Value({ label, text, secret = false }: { label: string; text: string; secret?: boolean }) {
  const { t } = useI18n()
  return (
    <div>
      <p className="text-[13px] text-muted">{label}</p>
      <div className="mt-0.5 flex items-center gap-1">
        <code className="min-w-0 flex-1 truncate font-mono text-xs text-ink">{secret ? '••••••••••••••••' : text}</code>
        <CopyButton text={text} label={t('git.automatic.copy', { name: label })} />
      </div>
    </div>
  )
}

/** Whether a push deploys the stack, and what the server of the repository needs to say it. */
export function Automatic({ stack, repository, reload }: { stack: StackDetail; repository: StackRepository; reload: () => void }) {
  const { t, problem } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const { name } = stack
  const webhook = useQuery(useCallback(() => call('stacksWebhook', { path: { name } }), [call, name]))
  /** The answer to turning it on, which says why the panel could not create it. */
  const [answer, setAnswer] = useState<StackWebhook>()
  const [opening, setOpening] = useState(false)
  const [busy, setBusy] = useState(false)
  const current = answer ?? webhook.data
  const provider = serverName(repository)

  const turnOff = async () => {
    setBusy(true)
    try {
      setAnswer(await call('stacksSetWebhook', { path: { name }, body: { enabled: false } }))
      reload()
    } catch (error) {
      toast.failure(error)
    }
    setBusy(false)
  }

  return (
    <Card role="group" aria-label={t('git.automatic.title')}>
      <CardHeader title={t('git.automatic.title')} aside={current && <Badge tone={current.enabled ? 'ok' : 'neutral'}>{t(current.enabled ? 'git.automatic.on' : 'git.automatic.off')}</Badge>} />
      <CardBody className="flex flex-col gap-4">
        {webhook.error && !current ? (
          <p className="text-sm text-danger">{problem(webhook.error.code)}</p>
        ) : !current ? (
          <p className="animate-pulse text-sm text-muted">{t('common.loading')}</p>
        ) : !current.enabled ? (
          <>
            <p className="text-[13px] text-muted">{t('git.automatic.body', { branch: repository.branch, provider })}</p>
            <div>
              <Button onClick={() => setOpening(true)}>{t('git.automatic.turnOn')}</Button>
            </div>
          </>
        ) : (
          <>
            {current.created ? (
              <p className="text-[13px] text-muted">{t('git.automatic.created', { branch: repository.branch, provider })}</p>
            ) : (
              <>
                <div className="flex items-start gap-2.5 rounded-lg bg-warn-soft px-4 py-3 text-[13px] text-warn">
                  <AlertIcon className="mt-0.5 size-4 shrink-0" />
                  <div className="min-w-0">
                    {current.problem !== '' && <p className="mb-1 font-medium">{problem(current.problem)}</p>}
                    <p>{t('git.automatic.byHand', { provider })}</p>
                  </div>
                </div>
                <Value label={t('git.automatic.url')} text={current.address} />
                <Value label={t('git.automatic.secret')} text={current.secret} secret />
                <p className="text-[13px] text-muted">{t('git.automatic.type')}</p>
              </>
            )}
            <div className="flex flex-wrap gap-2">
              {!current.created && <LinkButton href={webhookPage(repository)}>{t('git.automatic.open', { provider })}</LinkButton>}
              <Button onClick={() => setOpening(true)} disabled={busy}>
                {t('git.automatic.again')}
              </Button>
              <Button onClick={() => void turnOff()} disabled={busy}>
                {t('git.automatic.turnOff')}
              </Button>
            </div>
          </>
        )}
      </CardBody>
      <Modal open={opening} onClose={() => setOpening(false)} title={t('git.automatic.title')}>
        <TurnOn
          name={name}
          repository={repository}
          panel={current?.panel ?? ''}
          onClose={() => setOpening(false)}
          onDone={(next) => {
            setAnswer(next)
            reload()
          }}
        />
      </Modal>
    </Card>
  )
}
