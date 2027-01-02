import type { Query } from '../api/query.ts'
import type { Domain } from '../api/schema.ts'
import { MoreIcon, PlusIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { ActionMenu } from '../components/ui/Menu.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useDomainActions } from './actions.tsx'
import type { App } from './DomainForm.tsx'
import { addressOfDomain } from './names.ts'
import { DomainBadges, DomainFacts, DomainHelp, useDomains, type DomainsOfServer } from './state.tsx'

/** The domains of an application, from the ones of its server. */
export function domainsOf(app: App, domains: readonly Domain[] = []): readonly Domain[] {
  return domains.filter((domain) => ('stack' in app ? domain.kind === 'service' && domain.stack === app.stack : domain.kind === 'container' && domain.container === app.container))
}

interface AppDomainsProps {
  app: App
  query: Query<DomainsOfServer>
  /** Whether the application is not ready yet, so nobody expects that it answers. */
  deploying?: boolean
  /** Whether it has something that a new domain can go to. */
  adds?: boolean
}

/** The domains of an application, in its page. Whoever cannot add one only sees the ones that exist. */
export function AppDomains({ app, query: { data, reload }, deploying = false, adds: has = true }: AppDomainsProps) {
  const { t } = useI18n()
  const actions = useDomainActions(data, reload, app)
  const own = domainsOf(app, data?.domains)
  const adds = actions.adds && has
  if (!data || (own.length === 0 && !adds)) {
    return null
  }
  const title = t('domains.title')
  return (
    <>
      <Card role="group" aria-label={title}>
        <CardHeader
          title={title}
          aside={
            adds && (
              <Button size="sm" variant="ghost" onClick={actions.add}>
                <PlusIcon className="size-4" />
                {t('domains.add')}
              </Button>
            )
          }
        />
        <CardBody>
          {own.length === 0 ? (
            <p className="text-sm text-muted">{t('domains.none')}</p>
          ) : (
            <ul className="divide-y divide-line">
              {own.map((domain) => {
                const address = data.proxy.on ? addressOfDomain(domain, data.proxy) : undefined
                const menu = actions.of(domain)
                return (
                  <li key={domain.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
                    <div className="flex min-w-0 flex-1 basis-56 flex-col gap-0.5 text-sm text-muted">
                      <p className="font-medium break-all text-ink">
                        {address ? (
                          <a href={address} target="_blank" rel="noreferrer" className="rounded hover:text-accent">
                            {domain.host}
                          </a>
                        ) : (
                          domain.host
                        )}
                      </p>
                      <DomainFacts domain={domain} />
                      <DomainHelp domain={domain} deploying={deploying} />
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <DomainBadges domain={domain} deploying={deploying} />
                    </div>
                    {menu.length > 0 && (
                      <ActionMenu label={t('common.actionsFor', { name: domain.host })} actions={menu}>
                        <MoreIcon />
                      </ActionMenu>
                    )}
                  </li>
                )
              })}
            </ul>
          )}
        </CardBody>
      </Card>
      {actions.dialogs}
    </>
  )
}

/** The domains of a container. */
export function ContainerDomains({ name }: { name: string }) {
  return <AppDomains app={{ container: name }} query={useDomains()} />
}
