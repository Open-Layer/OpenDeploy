import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { Domain } from '../api/schema.ts'
import { PencilIcon, PlusIcon } from '../components/icons.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { DomainForm } from './DomainForm.tsx'
import { DomainBadges, DomainHelp, DomainName, domainsPath, refreshOf } from './state.tsx'

type App = { stack: string } | { container: string }

/** The domains of an application, in its page. Whoever cannot add one only sees the ones that exist. */
export function AppDomains({ app }: { app: App }) {
  const { t } = useI18n()
  const { call, can, to } = useServer()
  const [fast, setFast] = useState(refreshOf(undefined))
  const { data, reload } = useQuery(
    useCallback(async () => {
      const [proxy, domains] = await Promise.all([call('proxyGet'), call('domainsList')])
      setFast(refreshOf(domains))
      return { proxy, domains }
    }, [call]),
    { refreshMs: fast },
  )
  useRefreshOn('container', reload)
  const [dialog, setDialog] = useState<'add' | Domain>()
  const close = () => setDialog(undefined)

  if (!data) {
    return null
  }
  const own = data.domains.filter((domain) => ('stack' in app ? domain.kind === 'service' && domain.stack === app.stack : domain.kind === 'container' && domain.container === app.container))
  const manages = can('domains.manage')
  // Without the proxy, only whoever can turn it on has something to do here.
  if (own.length === 0 && (!manages || (!data.proxy.on && !can('host.access')))) {
    return null
  }
  const title = t('domains.title')
  return (
    <>
      <Card role="group" aria-label={title}>
        <CardHeader
          title={title}
          aside={
            manages &&
            data.proxy.on && (
              <Button size="sm" variant="ghost" onClick={() => setDialog('add')}>
                <PlusIcon className="size-4" />
                {t('domains.add')}
              </Button>
            )
          }
        />
        <CardBody>
          {own.length === 0 ? (
            <p className="text-sm text-muted">{t(data.proxy.on ? 'domains.card.none' : 'domains.card.off')}</p>
          ) : (
            <ul className="divide-y divide-line">
              {own.map((domain) => (
                <li key={domain.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
                  <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1 text-[13px] text-muted">
                    <p className="text-sm font-medium text-ink">
                      <DomainName domain={domain} proxy={data.proxy} />
                    </p>
                    <DomainHelp domain={domain} />
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <DomainBadges domain={domain} />
                  </div>
                  {manages && data.proxy.on && (!domain.protected || can('host.access')) && (
                    <IconButton label={t('domains.editTitle', { name: domain.host })} onClick={() => setDialog(domain)}>
                      <PencilIcon className="size-[18px]" />
                    </IconButton>
                  )}
                </li>
              ))}
            </ul>
          )}
          {!data.proxy.on && (
            <p className="mt-2 text-sm">
              <Link to={to(domainsPath)} className="rounded font-medium text-accent hover:underline">
                {t('domains.card.turnOn')}
              </Link>
            </p>
          )}
        </CardBody>
      </Card>
      <Modal open={dialog !== undefined} onClose={close} title={dialog === undefined ? '' : dialog === 'add' ? t('domains.add') : t('domains.editTitle', { name: dialog.host })}>
        {dialog !== undefined && <DomainForm {...(dialog === 'add' ? { only: app } : { domain: dialog })} proxy={data.proxy} onClose={close} onDone={reload} />}
      </Modal>
    </>
  )
}
