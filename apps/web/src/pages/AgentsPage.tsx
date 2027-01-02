import { useState } from 'react'
import { agentScopes, TokenForm } from '../access/Tokens.tsx'
import { clientIds, noToken, setupOf, type ClientId } from '../agents/clients.ts'
import type { CreatedToken } from '../api/schema.ts'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Section } from '../components/ui/Card.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { SelectField } from '../components/ui/Field.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'
import { useSession } from '../session/SessionProvider.tsx'

const abilities = ['deploy', 'manage', 'look', 'try', 'restart', 'never'] as const

/** How the agents of artificial intelligence connect with the panel. */
export function AgentsPage() {
  const { t } = useI18n()
  const { can } = useSession()
  usePageTitle(t('agents.title'))
  const [creating, setCreating] = useState(false)
  // Only this page has the token, until somebody leaves it.
  const [created, setCreated] = useState<CreatedToken>()
  const [client, setClient] = useState<ClientId>('claude')
  const setup = setupOf(client, window.location.origin, created?.text ?? noToken)
  const scopes = agentScopes.filter((scope) => scope === 'viewer' || can(scope === 'operator' ? 'resources.write' : 'sandboxes.use'))

  return (
    <>
      <PageHeader title={t('agents.title')} subtitle={t('agents.subtitle')} />
      <div className="flex flex-col gap-4">
        <Section title={t('agents.token.title')} help={t('agents.token.help')}>
          {created && (
            <div className="flex flex-col gap-2 rounded-lg border border-line bg-raised p-3">
              <p className="flex flex-wrap items-center gap-2 text-sm">
                <span className="min-w-0 font-medium break-words text-ink">{created.token.name}</span>
                <Badge>{t(`tokens.scopes.${created.token.scope}`)}</Badge>
                {created.token.restart && <Badge>{t('tokens.restarts')}</Badge>}
              </p>
              <div className="flex items-start gap-2">
                <p className="min-w-0 flex-1 self-center font-mono text-xs break-all text-ink">{created.text}</p>
                <CopyButton text={created.text} label={t('tokens.copy')} />
              </div>
              <p className="text-sm text-muted">{t('tokens.createdBody')}</p>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <Button variant={created ? undefined : 'primary'} onClick={() => setCreating(true)}>
              {t(created ? 'agents.token.another' : 'agents.token.create')}
            </Button>
            <Link to="/settings" className="text-sm font-medium text-accent hover:underline">
              {t('agents.token.list')}
            </Link>
          </div>
        </Section>

        <Section title={t('agents.connect.title')} help={t('agents.connect.help')}>
          <SelectField
            label={t('agents.connect.client')}
            name="client"
            value={client}
            onChange={setClient}
            options={clientIds.map((value) => ({ value, label: t(`agents.connect.clients.${value}`) }))}
          />
          <div className="flex flex-col gap-1.5">
            <p className="text-sm text-muted">
              {client === 'another' ? t('agents.connect.address') : setup.file === '' ? t('agents.connect.command') : t('agents.connect.file', { file: setup.file })}
            </p>
            <div className="flex items-start gap-2 rounded-lg bg-raised p-3">
              <pre className="min-w-0 flex-1 overflow-x-auto font-mono text-xs leading-5 text-ink" aria-label={t('agents.connect.text')}>
                {setup.text}
              </pre>
              <CopyButton text={setup.text} label={t('agents.connect.copy')} />
            </div>
            {!created && setup.hasToken && <p className="text-sm text-muted">{t('agents.connect.noToken', { word: noToken })}</p>}
            {!setup.hasToken && <p className="text-sm text-muted">{t('agents.connect.asks')}</p>}
          </div>
          {window.location.protocol === 'https:' && <p className="text-sm text-muted">{t('agents.connect.certificate')}</p>}
        </Section>

        <Section title={t('agents.abilities.title')}>
          <ul className="flex list-disc flex-col gap-2 pl-5 text-sm text-muted marker:text-faint">
            {abilities.map((one) => (
              <li key={one}>{t(`agents.abilities.${one}`)}</li>
            ))}
          </ul>
        </Section>
      </div>
      <Modal open={creating} onClose={() => setCreating(false)} title={t('agents.token.create')}>
        <TokenForm
          scopes={scopes}
          usual={scopes[0] ?? 'viewer'}
          onClose={() => setCreating(false)}
          onCreated={(token) => {
            setCreated(token)
            setCreating(false)
          }}
        />
      </Modal>
    </>
  )
}
