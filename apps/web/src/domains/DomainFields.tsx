import { useCallback } from 'react'
import { useQuery } from '../api/query.ts'
import { CheckField, SelectField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import type { DomainDraft, DomainProblems } from './names.ts'

/** What a server accepts when it asks for a certificate. */
const agreement = 'https://letsencrypt.org/repository/'

/** What the form says about each field that is wrong. */
export type DomainMessages = Partial<Record<keyof DomainProblems, string>>

/** Says in words what is wrong with a domain. */
export function useDomainMessages(): (problems: DomainProblems) => DomainMessages {
  const { t, fieldProblem } = useI18n()
  return ({ host, port, tls, service }) => ({
    ...(host && { host: fieldProblem('host', host) }),
    ...(port && { port: fieldProblem('port', port) }),
    ...(tls && { tls: fieldProblem('tls', tls) }),
    ...(service && { service: t('domains.form.chooseService') }),
  })
}

interface DomainFieldsProps {
  draft: DomainDraft
  onChange: (part: Partial<DomainDraft>) => void
  messages: DomainMessages
  /** The port of the application. Without it, the form has another field for it. */
  port?: string
  /** The services of a stack, when it has several, and the one that gets the domain. */
  services?: readonly string[]
  service?: string
  /** Whether the domain is what the form is about, and not one more thing of an application. */
  alone?: boolean
}

/** The domain of an application: its name, the port where it goes, and whether it has HTTPS. They are the cells of a grid. */
export function DomainFields({ draft, onChange, messages, port, services = [], service = '', alone = false }: DomainFieldsProps) {
  const { t } = useI18n()
  const { call, can } = useServer()
  const proxy = useQuery(useCallback(() => call('proxyGet'), [call]))
  if (!can('domains.manage')) {
    return null
  }
  const off = proxy.data?.on === false
  const waits = off && !can('host.access')
  const written = draft.host.trim() !== ''
  return (
    <>
      <TextField
        label={t('domains.form.host')}
        name="domain"
        value={draft.host}
        onChange={(event) => onChange({ host: event.target.value })}
        error={messages.host}
        help={waits ? t('domains.form.ask') : alone || written ? t('domains.form.hostHelp') : undefined}
        disabled={waits}
        optional={!alone}
        placeholder="shop.example.com"
        inputMode="url"
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        {...(alone && { 'data-autofocus': true })}
      />
      {(alone || written) && (
        <>
          {services.length > 1 && (
            <SelectField
              label={t('domains.form.service')}
              value={service}
              onChange={(next) => onChange({ service: next, port: undefined })}
              options={[...(service === '' ? [{ value: '', label: t('domains.form.chooseService') }] : []), ...services.map((name) => ({ value: name, label: name }))]}
              error={messages.service}
            />
          )}
          {port !== undefined && (
            <TextField
              label={t('domains.form.port')}
              name="domainPort"
              value={port}
              onChange={(event) => onChange({ port: event.target.value })}
              error={messages.port}
              help={t('domains.form.portHelp')}
              inputMode="numeric"
              maxLength={5}
              autoComplete="off"
            />
          )}
          <div className="flex flex-col gap-3 sm:col-span-2">
            <CheckField
              label={t('domains.form.secure')}
              checked={draft.secure}
              onChange={(event) => onChange({ secure: event.target.checked })}
              error={messages.tls}
              help={
                draft.secure ? (
                  <>
                    {t('domains.form.secureHelp')}{' '}
                    <a href={agreement} target="_blank" rel="noreferrer" className="rounded font-medium text-ink underline underline-offset-2">
                      {t('domains.form.agreement')}
                    </a>
                  </>
                ) : (
                  t('domains.form.plainHelp')
                )
              }
            />
            {off && <p className="text-sm text-muted">{t('domains.form.first')}</p>}
          </div>
        </>
      )}
    </>
  )
}
