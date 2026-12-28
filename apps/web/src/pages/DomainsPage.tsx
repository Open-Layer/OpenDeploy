import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { Certificate, Domain, Proxy } from '../api/schema.ts'
import { AlertIcon, GlobeIcon, KeyIcon, LinkIcon, MoreIcon, PencilIcon, PlusIcon, RefreshIcon, SettingsIcon, StopIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { CertificateForm } from '../domains/CertificateForm.tsx'
import { DomainForm } from '../domains/DomainForm.tsx'
import { addressOfDomain } from '../domains/names.ts'
import { ProxyForm } from '../domains/ProxyForm.tsx'
import { certificatesPath, DomainBadges, DomainHelp, DomainName, domainsPath, DomainTarget, refreshOf } from '../domains/state.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { isExplained } from '../lib/dockerWords.ts'
import { formatDate } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

type Dialog =
  | { kind: 'proxy' | 'proxy-off' | 'domain' | 'certificate' }
  | { kind: 'edit-domain' | 'delete-domain'; domain: Domain }
  | { kind: 'replace-certificate' | 'delete-certificate'; certificate: Certificate }

/** How many days before the end of a certificate the panel warns about it. */
const soon = 30

/** The state of the proxy, in one line. */
function ProxyState({ proxy, actions }: { proxy: Proxy; actions: readonly Action[] }) {
  const { t, problem } = useI18n()
  const running = proxy.state === 'running' && !proxy.problem
  return (
    <Card role="group" aria-label="Caddy" className="mb-6 flex items-center gap-3 py-3 pr-3 pl-5">
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1.5">
        <Badge tone={running ? 'ok' : 'danger'} dot>
          {t(running ? 'domains.proxy.running' : 'domains.proxy.notRunning')}
        </Badge>
        <span className="text-[13px] text-muted">{t('domains.proxy.detail', { version: proxy.version, http: proxy.httpPort, https: proxy.httpsPort })}</span>
        {proxy.problem && (
          <div role="alert" className="min-w-0 basis-full text-[13px] text-danger">
            <p>{problem(proxy.problem.code)}</p>
            {isExplained(proxy.problem.code) && proxy.problem.detail !== '' && <p className="mt-1 font-mono text-xs break-words">{proxy.problem.detail}</p>}
          </div>
        )}
      </div>
      {actions.length > 0 && (
        <ActionMenu label={t('common.actionsFor', { name: 'Caddy' })} actions={actions}>
          <MoreIcon />
        </ActionMenu>
      )}
    </Card>
  )
}

function DomainCard({ domain, proxy, actions }: { domain: Domain; proxy: Proxy; actions: readonly Action[] }) {
  const { t } = useI18n()
  return (
    <Card role="group" aria-label={domain.host} className="flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-[15px] font-semibold tracking-tight text-ink">
            <DomainName domain={domain} proxy={proxy} />
          </h2>
          <p className="mt-0.5 text-[13px] break-words text-muted">
            <DomainTarget domain={domain} />
          </p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name: domain.host })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 pr-2">
        <DomainBadges domain={domain} />
      </div>
      <div className="flex flex-col gap-1.5 pr-2 text-[13px] text-muted">
        <DomainHelp domain={domain} />
      </div>
    </Card>
  )
}

function CertificateCard({ certificate, actions }: { certificate: Certificate; actions: readonly Action[] }) {
  const { t, locale } = useI18n()
  const { names, domains, issuer, endsAt } = certificate
  const name = names[0] ?? ''
  const state = certificate.state === 'valid' && Date.parse(endsAt) - Date.now() < soon * 86_400_000 ? 'soon' : certificate.state
  const tones: Record<typeof state, Tone> = { valid: 'ok', soon: 'warn', expired: 'danger', unreadable: 'danger' }
  const listed = (all: readonly string[]) => `${all.slice(0, 3).join(', ')}${all.length > 3 ? ` ${t('domains.certificates.more', { count: all.length - 3 })}` : ''}`
  return (
    <Card role="group" aria-label={name} className="flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-[15px] font-semibold tracking-tight break-all text-ink">{name}</h2>
          {names.length > 1 && <p className="mt-0.5 text-xs break-words text-muted">{listed(names.slice(1))}</p>}
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 pr-2">
        <Badge tone={tones[state]} dot>
          {t(`domains.certificates.states.${state}`)}
        </Badge>
      </div>
      <div className="flex flex-col gap-1.5 pr-2 text-[13px] break-words text-muted">
        <p>{t('domains.certificates.issuer', { name: issuer })}</p>
        <p>{t(state === 'expired' ? 'domains.certificates.ended' : 'domains.certificates.until', { when: formatDate(locale, endsAt) })}</p>
        <p>{domains.length === 0 ? t('domains.certificates.unused') : t('domains.certificates.usedBy', { names: listed(domains) })}</p>
      </div>
    </Card>
  )
}

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

/** The domains of the applications of a server, and the proxy that receives them. */
export function DomainsPage({ tab = 'domains' }: { tab?: 'domains' | 'certificates' }) {
  const { t } = useI18n()
  const { can, call, to, go } = useServer()
  const toast = useToast()
  usePageTitle(t('domains.title'))
  const [refreshMs, setRefreshMs] = useState(refreshOf(undefined))
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [proxy, domains, certificates] = await Promise.all([call('proxyGet'), call('domainsList'), call('certificatesList')])
      setRefreshMs(refreshOf(domains))
      return { proxy, domains, certificates }
    }, [call]),
    { refreshMs },
  )
  useRefreshOn('container', reload)
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)

  if (!data) {
    return (
      <>
        <PageHeader title={t('domains.title')} subtitle={t('domains.subtitle')} />
        {error ? (
          <DockerUnavailable code={error.code} />
        ) : (
          <div className={grid}>
            <CardSkeleton />
          </div>
        )}
      </>
    )
  }

  const { proxy, domains, certificates } = data
  const manages = can('domains.manage')
  const access = can('host.access')
  const proxyActions: Action[] = access
    ? [
        { label: t('domains.proxy.settings'), icon: <SettingsIcon className="size-4" />, onSelect: () => setDialog({ kind: 'proxy' }) },
        { label: t('domains.proxy.delete.action'), icon: <StopIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'proxy-off' }) },
      ]
    : []
  const actionsOf = (domain: Domain): Action[] => {
    const address = proxy.on ? addressOfDomain(domain, proxy) : undefined
    const changes = manages && (!domain.protected || access)
    return [
      ...(address ? [{ label: t('domains.open', { name: domain.host }), icon: <LinkIcon className="size-4" />, onSelect: () => void window.open(address, '_blank', 'noreferrer') }] : []),
      ...(changes && proxy.on ? [{ label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit-domain', domain }) }] : []),
      ...(changes ? [{ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete-domain', domain }) }] : []),
    ]
  }
  const certificateActions = (certificate: Certificate): Action[] =>
    manages
      ? [
          { label: t('domains.certificates.replace'), icon: <RefreshIcon className="size-4" />, onSelect: () => setDialog({ kind: 'replace-certificate', certificate }) },
          { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete-certificate', certificate }) },
        ]
      : []
  const add =
    tab === 'certificates' ? (
      manages && (
        <Button variant="primary" onClick={() => setDialog({ kind: 'certificate' })}>
          <PlusIcon className="size-[18px]" />
          {t('domains.certificates.add')}
        </Button>
      )
    ) : (
      manages &&
      proxy.on && (
        <Button variant="primary" onClick={() => setDialog({ kind: 'domain' })}>
          <PlusIcon className="size-[18px]" />
          {t('domains.add')}
        </Button>
      )
    )
  // The first time there is only one thing to do.
  const fresh = !proxy.on && domains.length === 0 && certificates.length === 0
  const off = (
    <Notice icon={<GlobeIcon />} title={t('domains.proxy.off.title')} body={t(access ? 'domains.proxy.off.body' : 'domains.proxy.off.ask')}>
      {access && (
        <Button variant="primary" className="mt-1" onClick={() => setDialog({ kind: 'proxy' })}>
          {t('domains.proxy.turnOn')}
        </Button>
      )}
    </Notice>
  )
  const titles: Record<Dialog['kind'], (dialog: Dialog) => string> = {
    proxy: () => t(proxy.on ? 'domains.proxy.settings' : 'domains.proxy.off.title'),
    'proxy-off': () => t('domains.proxy.delete.title'),
    domain: () => t('domains.add'),
    'edit-domain': (shown) => ('domain' in shown ? t('domains.editTitle', { name: shown.domain.host }) : ''),
    'delete-domain': (shown) => ('domain' in shown ? t('domains.delete.title', { name: shown.domain.host }) : ''),
    certificate: () => t('domains.certificates.add'),
    'replace-certificate': () => t('domains.certificates.replaceTitle'),
    'delete-certificate': () => t('domains.certificates.delete.title'),
  }

  return (
    <>
      <PageHeader title={t('domains.title')} subtitle={t('domains.subtitle')} actions={!fresh && add} />
      {error && (
        <p role="status" className="mb-6 flex items-center gap-2 rounded-xl bg-warn-soft px-4 py-3 text-[13px] text-warn">
          <AlertIcon className="size-4 shrink-0" />
          {t('servers.stale')}
        </p>
      )}
      {!proxy.on ? <div className="mb-6">{off}</div> : <ProxyState proxy={proxy} actions={proxyActions} />}
      {!fresh && (
        <Tabs
          label={t('domains.tabs.label')}
          tabs={[
            { to: to(domainsPath), label: t('domains.tabs.domains'), current: tab === 'domains' },
            { to: to(certificatesPath), label: t('domains.tabs.certificates'), current: tab === 'certificates' },
          ]}
        />
      )}
      {fresh ? null : tab === 'certificates' ? (
        certificates.length === 0 ? (
          <Notice icon={<KeyIcon />} title={t('domains.certificates.empty.title')} body={t('domains.certificates.empty.body')} />
        ) : (
          <ul className={grid}>
            {certificates.map((certificate) => (
              <li key={certificate.id}>
                <CertificateCard certificate={certificate} actions={certificateActions(certificate)} />
              </li>
            ))}
          </ul>
        )
      ) : domains.length === 0 ? (
        <Notice icon={<GlobeIcon />} title={t('domains.empty.title')} body={t('domains.empty.body')} />
      ) : (
        <ul className={grid}>
          {domains.map((domain) => (
            <li key={domain.id}>
              <DomainCard domain={domain} proxy={proxy} actions={actionsOf(domain)} />
            </li>
          ))}
        </ul>
      )}

      <Modal open={dialog !== undefined} onClose={close} title={dialog ? titles[dialog.kind](dialog) : ''} size={dialog?.kind === 'certificate' || dialog?.kind === 'replace-certificate' ? 'lg' : 'md'}>
        {dialog?.kind === 'proxy' && <ProxyForm proxy={proxy} onClose={close} onDone={reload} />}
        {dialog?.kind === 'proxy-off' && (
          <Confirm
            body={t('domains.proxy.delete.body')}
            submit={t('domains.proxy.delete.submit')}
            submitting={t('domains.proxy.delete.submitting')}
            onClose={close}
            onConfirm={async () => {
              await call('proxyDelete')
              toast.success(t('domains.proxy.delete.done'))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'domain' && <DomainForm proxy={proxy} onClose={close} onDone={() => (go(domainsPath), reload())} />}
        {dialog?.kind === 'edit-domain' && <DomainForm domain={dialog.domain} proxy={proxy} onClose={close} onDone={reload} />}
        {dialog?.kind === 'delete-domain' && (
          <Confirm
            body={t('domains.delete.body')}
            submit={t('domains.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('domainsDelete', { path: { id: dialog.domain.id } })
              toast.success(t('domains.delete.done', { name: dialog.domain.host }))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'certificate' && <CertificateForm onClose={close} onDone={reload} />}
        {dialog?.kind === 'replace-certificate' && <CertificateForm certificate={dialog.certificate} onClose={close} onDone={reload} />}
        {dialog?.kind === 'delete-certificate' && (
          <Confirm
            body={t('domains.certificates.delete.body')}
            submit={t('domains.certificates.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('certificatesDelete', { path: { id: dialog.certificate.id } })
              toast.success(t('domains.certificates.delete.done'))
              reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
