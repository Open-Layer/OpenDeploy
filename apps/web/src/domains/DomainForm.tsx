import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { Certificate, ContainerSummary, Domain, DomainFields, Proxy } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { covers, hostFrom, isPublic, isWild, keyOf, portsOf, targetOf, targetsOf, type Target } from './names.ts'

const fields = ['host', 'stack', 'service', 'container', 'redirect', 'port', 'tls', 'certificateId'] as const

interface FormProps {
  /** The domain to change. Without it, the form adds one. */
  domain?: Domain
  /** The stack or the container that the new domain is for. Without it, the form asks. */
  only?: { stack: string } | { container: string }
  proxy: Proxy
  onClose: () => void
  onDone: () => void
}

/** Gives a domain to an application, or changes one. */
export function DomainForm(props: FormProps) {
  const { call } = useServer()
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [containers, certificates] = await Promise.all([call('containersList'), call('certificatesList')])
      return { containers, certificates }
    }, [call]),
  )
  if (!data) {
    return <ModalBody>{error ? <LoadError error={error} onRetry={reload} /> : <CardSkeleton />}</ModalBody>
  }
  return <Fields {...props} containers={data.containers} certificates={data.certificates} />
}

/** The name of an application in the list of choices. */
function labelOf(target: Target, all: readonly Target[]): string {
  if (target.kind === 'container') {
    return target.container
  }
  if (target.kind !== 'service') {
    return ''
  }
  const alone = all.filter((other) => other.kind === 'service' && other.stack === target.stack).length < 2
  return alone && target.stack === target.service ? target.stack : `${target.stack} · ${target.service}`
}

function Fields({ domain, only, proxy, containers, certificates, onClose, onDone }: FormProps & { containers: readonly ContainerSummary[]; certificates: readonly Certificate[] }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call, can } = useServer()
  const toast = useToast()

  const found = targetsOf(containers)
  const targets = [...found.services, ...found.containers].filter(
    (target) => !only || ('stack' in only ? target.kind === 'service' && target.stack === only.stack : target.kind === 'container' && target.container === only.container),
  )
  const current = domain && targetOf(domain)
  // An application that is not there now stays as the choice of its domain.
  if (current && (current.kind === 'service' || current.kind === 'container') && !targets.some((target) => keyOf(target) === keyOf(current))) {
    targets.unshift(current)
  }
  if (!only && ((proxy.panel && can('host.access')) || current?.kind === 'panel')) {
    targets.push({ kind: 'panel' })
  }
  if (!only || current?.kind === 'redirect') {
    targets.push({ kind: 'redirect' })
  }

  const [host, setHost] = useState(domain?.host ?? '')
  const [chosen, setChosen] = useState(current ? keyOf(current) : only && targets[0] ? keyOf(targets[0]) : '')
  const [redirect, setRedirect] = useState(domain?.redirect ?? '')
  // The port and the certificate follow the application and the name until somebody chooses them.
  const [port, setPort] = useState(domain && domain.port > 0 ? String(domain.port) : undefined)
  const [certificate, setCertificate] = useState(domain && (domain.tls === 'own' ? `own/${domain.certificateId}` : domain.tls))
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const target = targets.find((item) => keyOf(item) === chosen)
  const suggested = target ? portsOf(containers, target)[0] : undefined
  const portText = port ?? (suggested === undefined ? '' : String(suggested))

  const name = hostFrom(host)
  const fitting = certificates.filter((item) => item.names.some((signed) => covers(signed, name)) || `own/${item.id}` === certificate)
  const automatic = !isWild(name) && (name === '' || isPublic(name) || proxy.authority !== '')
  const choices = [
    ...(automatic || certificate === 'automatic' ? [{ value: 'automatic', label: t('domains.form.automatic') }] : []),
    ...fitting.map((item) => ({ value: `own/${item.id}`, label: t('domains.form.own', { names: item.names.slice(0, 2).join(', ') }) })),
    { value: 'internal', label: t('domains.form.internal') },
    ...(target?.kind === 'panel' ? [] : [{ value: 'none', label: t('domains.form.none') }]),
  ]
  const signed = choices.some(({ value }) => value === certificate) ? (certificate ?? '') : (choices[0]?.value ?? '')
  const help = signed.startsWith('own/')
    ? t('domains.form.ownHelp')
    : signed === 'automatic'
      ? t(proxy.authority === '' ? 'domains.form.automaticHelp' : 'domains.form.authorityHelp')
      : signed === 'none'
        ? t('domains.form.noneHelp')
        : isWild(name)
          ? t('domains.form.wildHelp')
          : t('domains.form.internalHelp')

  const save = async (event: FormEvent) => {
    event.preventDefault()
    const missing: Record<string, string> = {}
    if (name === '') {
      missing.host = i18n.fieldProblem('host', 'invalid_format')
    }
    if (!target) {
      missing.target = t('domains.form.choose')
    }
    if (!target || Object.keys(missing).length > 0) {
      setErrors({ form: undefined, fields: missing })
      return
    }
    const body: DomainFields = {
      host: name,
      kind: target.kind,
      ...(target.kind === 'service' && { stack: target.stack, service: target.service, port: Number(portText) }),
      ...(target.kind === 'container' && { container: target.container, port: Number(portText) }),
      ...(target.kind === 'redirect' && { redirect: hostFrom(redirect) }),
      tls: signed.startsWith('own/') ? 'own' : (signed as DomainFields['tls']),
      ...(signed.startsWith('own/') && { certificateId: Number(signed.slice(4)) }),
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      const saved = await (domain ? call('domainsUpdate', { path: { id: domain.id }, body }) : call('domainsCreate', { body }))
      toast.success(t(domain ? 'domains.updated' : 'domains.added', { name: saved.host }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('domains.form.host')}
          name="host"
          value={host}
          onChange={(event) => setHost(event.target.value)}
          error={errors.fields.host}
          help={t('domains.form.hostHelp')}
          placeholder="shop.example.com"
          inputMode="url"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        <SelectField
          label={t('domains.form.target')}
          value={chosen}
          onChange={(value) => {
            setChosen(value)
            setPort(undefined)
          }}
          options={[
            ...(chosen === '' ? [{ value: '', label: t('domains.form.choose') }] : []),
            ...targets.map((item) => ({
              value: keyOf(item),
              label: item.kind === 'panel' ? t('domains.panel') : item.kind === 'redirect' ? t('domains.form.redirect') : labelOf(item, targets),
            })),
          ]}
          error={errors.fields.target ?? errors.fields.stack ?? errors.fields.service ?? errors.fields.container}
        />
        {target?.kind === 'redirect' && (
          <TextField
            label={t('domains.form.redirectTo')}
            name="redirect"
            value={redirect}
            onChange={(event) => setRedirect(event.target.value)}
            error={errors.fields.redirect}
            help={t('domains.form.redirectHelp')}
            placeholder="example.com"
            inputMode="url"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
        )}
        {(target?.kind === 'service' || target?.kind === 'container') && (
          <TextField
            label={t('domains.form.port')}
            name="port"
            type="number"
            min={1}
            max={65535}
            inputMode="numeric"
            value={portText}
            onChange={(event) => setPort(event.target.value)}
            error={errors.fields.port}
            help={t('domains.form.portHelp')}
          />
        )}
        <SelectField label={t('domains.form.certificate')} value={signed} onChange={setCertificate} options={choices} error={errors.fields.tls ?? errors.fields.certificateId} help={help} />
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
