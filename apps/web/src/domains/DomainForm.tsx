import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerSummary } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, SelectField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { LinesSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { DomainFields, useDomainMessages } from './DomainFields.tsx'
import { prepare } from './give.ts'
import { fieldsFor, keyOf, noDomain, portOf, targetOf, targetsOf, type DomainDraft, type PlainDomain, type Target } from './names.ts'

/** The application of a page. */
export type App = { stack: string } | { container: string }

interface DomainFormProps {
  /** The domain to change. Without it, the form adds one. */
  domain?: PlainDomain
  /** The application that gets it. Without it, the form asks. */
  app?: App
  onClose: () => void
  onDone: () => void
}

/** Gives a domain to an application, or changes one. */
export function DomainForm(props: DomainFormProps) {
  const { call } = useServer()
  const { data, error, reload } = useQuery(useCallback(() => call('containersList'), [call]))
  if (!data) {
    return <ModalBody>{error ? <LoadError error={error} onRetry={reload} plain /> : <LinesSkeleton />}</ModalBody>
  }
  return <Fields {...props} containers={data} />
}

function nameOf(target: Target): string {
  return target.kind === 'container' ? target.container : target.stack === target.service ? target.stack : `${target.stack} / ${target.service}`
}

function Fields({ domain, app, containers, onClose, onDone }: DomainFormProps & { containers: readonly ContainerSummary[] }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const toast = useToast()
  const messagesOf = useDomainMessages()

  const current = domain && targetOf(domain)
  const targets = targetsOf(containers).filter(
    (target) => !app || ('stack' in app ? target.kind === 'service' && target.stack === app.stack : target.kind === 'container' && target.container === app.container),
  )
  // An application that is not there now stays as the choice of its domain.
  if (current && !targets.some((target) => keyOf(target) === keyOf(current))) {
    targets.unshift(current)
  }
  const [draft, setDraft] = useState<DomainDraft>(domain ? { host: domain.host, port: String(domain.port), secure: domain.tls === 'automatic' } : noDomain)
  const [chosen, setChosen] = useState(current ? keyOf(current) : targets.length === 1 && targets[0] ? keyOf(targets[0]) : '')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const target = targets.find((item) => keyOf(item) === chosen)
  const port = draft.port ?? (target ? portOf(containers, target) : '')

  const save = async (event: FormEvent) => {
    event.preventDefault()
    if (!target) {
      setErrors({ form: undefined, fields: { target: t('domains.form.choose') } })
      return
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      const wrong = messagesOf(await prepare(call, draft, port, domain?.id))
      if (Object.keys(wrong).length > 0) {
        setErrors({ form: undefined, fields: wrong })
        setBusy(false)
        return
      }
      const body = fieldsFor(target, draft, port)
      await (domain ? call('domainsUpdate', { path: { id: domain.id }, body }) : call('domainsCreate', { body }))
      toast.seen(t(domain ? 'domains.updated' : 'domains.added', { name: body.host }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['host', 'port', 'tls'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {(!app || targets.length > 1) && (
          <SelectField
            label={t('domains.form.target')}
            value={chosen}
            onChange={(value) => {
              setChosen(value)
              setDraft((before) => ({ ...before, port: undefined }))
            }}
            options={[...(chosen === '' ? [{ value: '', label: t('domains.form.choose') }] : []), ...targets.map((item) => ({ value: keyOf(item), label: nameOf(item) }))]}
            error={errors.fields.target}
          />
        )}
        <DomainFields draft={draft} onChange={(part) => setDraft((before) => ({ ...before, ...part }))} messages={errors.fields} port={port} alone />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'common.saving' : domain ? 'common.save' : 'domains.form.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
