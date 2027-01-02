import { useState, type ReactNode } from 'react'
import type { Domain, Proxy } from '../api/schema.ts'
import { AlertIcon, GlobeIcon, MoreIcon, PlusIcon, StopIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { containerPath } from '../containers/ContainerCard.tsx'
import { useDomainActions } from '../domains/actions.tsx'
import { addressOfDomain } from '../domains/names.ts'
import { DomainBadges, DomainFacts, DomainHelp, useDomains } from '../domains/state.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { isExplained } from '../lib/dockerWords.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { cx } from '../lib/cx.ts'
import { stackPath } from '../stacks/controls.tsx'

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

/** Where a domain goes, with a link to its application. */
function DomainTarget({ domain }: { domain: Domain }) {
  const { t } = useI18n()
  const { to } = useServer()
  if (domain.kind === 'panel') {
    return <>{t('domains.panel')}</>
  }
  if (domain.kind === 'redirect') {
    return <>{t('domains.redirectTo', { name: domain.redirect })}</>
  }
  return (
    <Link to={to(domain.kind === 'service' ? stackPath(domain.stack) : containerPath(domain.container))} className="rounded hover:text-accent">
      {domain.kind === 'container' ? domain.container : domain.stack === domain.service ? domain.stack : `${domain.stack} / ${domain.service}`}
    </Link>
  )
}

function DomainCard({ domain, proxy, actions }: { domain: Domain; proxy: Proxy; actions: readonly Action[] }) {
  const { t } = useI18n()
  const address = proxy.on ? addressOfDomain(domain, proxy) : undefined
  const { state } = domain.certificate
  const wrong = domain.problem !== '' || state === 'pending' || state === 'failed' || state === 'expired' || state === 'unreadable'
  return (
    <Card role="group" aria-label={domain.host} className={cx('flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5', address !== undefined && 'opens transition-colors hover:border-line-strong')}>
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-sm font-semibold break-all text-ink">
            {address ? (
              <a data-opens href={address} target="_blank" rel="noreferrer" className="rounded hover:text-accent">
                {domain.host}
              </a>
            ) : (
              domain.host
            )}
          </h2>
          <p className="mt-0.5 truncate text-xs text-muted">
            <DomainTarget domain={domain} />
          </p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name: domain.host })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      {wrong && (
        <div className="flex flex-wrap items-center gap-1.5 pr-2">
          <DomainBadges domain={domain} />
        </div>
      )}
      <div className="mt-auto flex flex-col gap-1.5 pr-2 text-sm text-muted">
        <DomainHelp domain={domain} />
        <DomainFacts domain={domain} />
      </div>
    </Card>
  )
}

/** Says why no domain works, when it is the fault of the proxy. */
function ProxyTrouble({ proxy, children }: { proxy: Proxy; children?: ReactNode }) {
  const { t, problem } = useI18n()
  const detail = proxy.problem && isExplained(proxy.problem.code) ? proxy.problem.detail : ''
  return (
    <div role="status" className="mb-5 flex flex-wrap items-center gap-x-4 gap-y-3 rounded-xl bg-warn-soft px-4 py-3 text-sm text-warn">
      <AlertIcon className="mt-0.5 size-4 shrink-0 self-start" />
      <div className="min-w-0 flex-1 basis-56">
        <p>{proxy.problem ? problem(proxy.problem.code) : t(proxy.on ? 'domains.proxy.stopped' : 'domains.proxy.off')}</p>
        {detail !== '' && <p className="mt-1 font-mono text-xs break-words">{detail}</p>}
      </div>
      {children}
    </div>
  )
}

/** The names of the applications of a server. */
export function DomainsPage() {
  const { t } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  usePageTitle(t('domains.title'))
  const { data, error, reload } = useDomains()
  const actions = useDomainActions(data, reload)
  const [search, setSearch] = useSearch()
  const [leaving, setLeaving] = useState(false)
  const [turning, setTurning] = useState(false)

  if (!data) {
    return (
      <>
        <PageHeader title={t('domains.title')} />
        {error ? (
          <DockerUnavailable code={error.code} />
        ) : (
          <div className={grid}>
            <CardSkeleton />
            <CardSkeleton />
            <CardSkeleton />
          </div>
        )}
      </>
    )
  }

  const { proxy, domains } = data
  const shown = domains.filter((domain) => matches(search, domain.host, domain.stack, domain.service, domain.container, domain.redirect))
  const add = actions.adds && (
    <Button variant="primary" onClick={actions.add}>
      <PlusIcon className="size-[18px]" />
      {t('domains.add')}
    </Button>
  )
  const turnOn = async () => {
    setTurning(true)
    try {
      await call('proxySet', { body: {} })
      reload()
    } catch (error) {
      toast.failure(error)
    }
    setTurning(false)
  }

  return (
    <>
      <PageHeader
        title={t('domains.title')}
        actions={
          <>
            {domains.length > 0 && add}
            {proxy.on && can('host.access') && (
              <ActionMenu
                label={t('domains.proxy.actions')}
                actions={[{ label: t('domains.proxy.delete.action'), icon: <StopIcon className="size-4" />, danger: true, onSelect: () => setLeaving(true) }]}
              >
                <MoreIcon />
              </ActionMenu>
            )}
          </>
        }
      />
      {proxy.on
        ? (proxy.problem || proxy.state !== 'running') && <ProxyTrouble proxy={proxy} />
        : domains.length > 0 && (
            <ProxyTrouble proxy={proxy}>
              {can('host.access') && (
                <Button size="sm" disabled={turning} onClick={() => void turnOn()}>
                  {t(turning ? 'domains.proxy.turningOn' : 'domains.proxy.turnOn')}
                </Button>
              )}
            </ProxyTrouble>
          )}
      {domains.length === 0 ? (
        <Notice icon={<GlobeIcon />} title={t('domains.empty.title')} body={t(actions.adds || !can('domains.manage') ? 'domains.empty.body' : 'domains.form.ask')}>
          {add && <div className="mt-1">{add}</div>}
        </Notice>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('domains.search')} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches onClear={() => setSearch('')} />
          ) : (
            <ul className={grid}>
              {shown.map((domain) => (
                <li key={domain.id}>
                  <DomainCard domain={domain} proxy={proxy} actions={actions.of(domain)} />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {actions.dialogs}
      <Modal open={leaving} onClose={() => setLeaving(false)} title={t('domains.proxy.delete.title')}>
        {leaving && (
          <Confirm
            body={t('domains.proxy.delete.body')}
            submit={t('domains.proxy.delete.submit')}
            submitting={t('domains.proxy.delete.submitting')}
            onClose={() => setLeaving(false)}
            onConfirm={async () => {
              await call('proxyDelete')
              reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
