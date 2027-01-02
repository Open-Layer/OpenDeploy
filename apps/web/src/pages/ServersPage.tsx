import { useCallback, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ServerOverview } from '../api/schema.ts'
import { KeyIcon, MoreIcon, PencilIcon, PlusIcon, RefreshIcon, RestartIcon, ShieldIcon, TerminalIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Meter, toneOf } from '../components/ui/Chart.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { EngineWords, useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatDateTime, formatPercent } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link, navigate, useSearch } from '../router/router.tsx'
import { addressOf } from '../servers/address.ts'
import { DeleteServer, KeyDialog, RestartServer, restartTitle, TrustDialog } from '../servers/dialogs.tsx'
import { ServerForm } from '../servers/ServerForm.tsx'
import { useServers } from '../servers/ServersProvider.tsx'
import { canRestart, engineName, engineOf, hasTerminal } from '../servers/engine.ts'
import { StateBadge } from '../servers/State.tsx'
import { troubleOf } from '../servers/Trouble.tsx'
import { useSession } from '../session/SessionProvider.tsx'

function percentOf({ used, total }: { used: number; total: number }): number {
  return total > 0 ? (used / total) * 100 : 0
}

/** One figure of a server, with its bar. */
function Usage({ label, percent, detail }: { label: string; percent: number | undefined; detail: string }) {
  const { locale } = useI18n()
  const text = percent === undefined ? '—' : formatPercent(locale, percent)
  return (
    <div>
      <div className="flex items-baseline justify-between gap-2 text-xs">
        <span className="text-muted">{label}</span>
        <span className="font-medium text-ink tabular-nums">{text}</span>
      </div>
      <Meter className="mt-1.5" percent={percent ?? 0} tone={percent === undefined ? 'accent' : toneOf(percent)} label={label} valueText={text} />
      <p className="mt-1 min-h-4 text-xs text-faint tabular-nums">{detail}</p>
    </div>
  )
}

type Dialog = { kind: 'add' | 'key' } | { kind: 'edit' | 'trust' | 'restart' | 'delete'; id: number }

interface ServerCardProps {
  overview: ServerOverview
  onAction: (dialog: Dialog) => void
  onTag: (tag: string) => void
  /** Called after the state of a server can be another one. */
  onChange: () => void
}

function ServerCard({ overview: { server, host, counts }, onAction, onTag, onChange }: ServerCardProps) {
  const { t, locale } = useI18n()
  const { can } = useSession()
  const { several, nameOf } = useServers()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const { id, local, tags } = server
  const name = nameOf(server)
  const trouble = troubleOf(server)

  const connect = async () => {
    setBusy(true)
    try {
      await call('serversConnect', { path: { server: id } })
    } catch (error) {
      toast.failure(error)
    }
    onChange()
    setBusy(false)
  }
  const actions: Action[] = []
  if (server.state === 'connected' && hasTerminal(server) && server.permissions.includes('host.access')) {
    actions.push({ label: t('containers.terminal.connect'), icon: <TerminalIcon className="size-4" />, onSelect: () => navigate(addressOf(id, '/terminal', several)) })
  }
  if (can('servers.manage')) {
    actions.push({ label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => onAction({ kind: 'edit', id }) })
    if (can('servers.restart') && canRestart(server)) {
      actions.push({ label: t('servers.restart.action'), icon: <RestartIcon className="size-4" />, onSelect: () => onAction({ kind: 'restart', id }) })
    }
    if (!local) {
      if (server.problem === 'changed') {
        actions.push({ label: t('servers.trust.open'), icon: <ShieldIcon className="size-4" />, onSelect: () => onAction({ kind: 'trust', id }) })
      }
      actions.push(
        { label: t(server.state === 'connected' ? 'servers.look' : 'servers.tryAgain'), icon: <RefreshIcon className="size-4" />, onSelect: () => void connect() },
        { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => onAction({ kind: 'delete', id }) },
      )
    }
  }

  return (
    <Card role="group" aria-label={name} className="opens flex h-full flex-col gap-4 pt-4 pr-3 pb-4 pl-5 transition-colors hover:border-line-strong">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-sm font-semibold text-ink">
            <Link data-opens to={addressOf(id, '/', several)} title={name} className="block max-w-full truncate rounded hover:text-accent">
              {name}
            </Link>
          </h2>
          <p className="mt-0.5 text-xs text-muted">
            <FactLine>
              {!local && server.address}
              {server.system || (local && t('servers.localHelp'))}
            </FactLine>
          </p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 pr-2">
        {busy ? (
          <Badge tone="info" dot="pulse">
            {t('servers.states.connecting')}
          </Badge>
        ) : (
          <StateBadge server={server} />
        )}
        {tags.map((tag) => (
          <button key={tag} type="button" onClick={() => onTag(tag)} className="cursor-pointer rounded-full hover:opacity-80">
            <Badge>{tag}</Badge>
          </button>
        ))}
      </div>
      {trouble && (
        <div className="pr-2 text-sm">
          <p className="font-medium text-ink">{t(`${trouble}.title`)}</p>
          <p className="mt-0.5 text-muted">{t(`${trouble}.body`)}</p>
          {server.problem !== '' && <p className="mt-1 text-xs text-faint">{t('servers.lostSince', { when: formatDateTime(locale, server.since) })}</p>}
        </div>
      )}
      {server.state === 'connected' && (
        <div className="mt-auto grid grid-cols-3 gap-4 pr-2">
          <Usage label={t('dashboard.cpu.title')} percent={host.cpu?.percent} detail={host.cpu ? t('dashboard.cpu.cores', { count: host.cpu.cores }) : ''} />
          <Usage label={t('dashboard.memory.title')} percent={host.memory ? percentOf(host.memory) : undefined} detail={host.memory ? formatBytes(locale, host.memory.total) : ''} />
          <Usage label={t('servers.disk')} percent={host.storage ? percentOf(host.storage) : undefined} detail={host.storage ? formatBytes(locale, host.storage.total) : ''} />
        </div>
      )}
      {counts && (
        <div className="mr-2 flex flex-wrap items-center gap-1.5 border-t border-line pt-3 text-sm text-muted">
          <Link to={addressOf(id, '/containers', several)} className="mr-auto rounded hover:text-ink">
            {t('servers.counts', { count: counts.containers, running: counts.running })}
          </Link>
          {counts.problems > 0 && <Badge tone="danger">{t('servers.withProblems', { count: counts.problems })}</Badge>}
        </div>
      )}
    </Card>
  )
}

/** All the servers of the user: how each one is, and how busy. */
export function ServersPage() {
  const { t } = useI18n()
  const { can } = useSession()
  const { reload: reloadServers, nameOf } = useServers()
  usePageTitle(t('servers.title'))
  const list = useQuery(
    useCallback(() => call('serversOverview'), []),
    { refreshMs: 10_000 },
  )
  const [search, setSearch] = useSearch()
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  // The menu has the servers too.
  const reload = () => {
    list.reload()
    reloadServers()
  }

  const all = list.data ?? []
  const shown = all.filter(({ server }) => matches(search, nameOf(server), server.address, server.system, ...server.tags))
  const about = dialog && 'id' in dialog ? all.find(({ server }) => server.id === dialog.id)?.server : undefined
  const title = !dialog
    ? ''
    : dialog.kind === 'add'
      ? t('servers.add')
      : dialog.kind === 'key'
        ? t('servers.key.title')
        : dialog.kind === 'restart' && about
          ? restartTitle(t, about)
          : t(({ edit: 'servers.editTitle', trust: 'servers.trust.title', restart: 'servers.restart.title', delete: 'servers.delete.title' } as const)[dialog.kind], { name: about ? nameOf(about) : '' })

  return (
    <>
      <PageHeader
        title={t('servers.title')}
        actions={
          can('servers.manage') && (
            <>
              <Button onClick={() => setDialog({ kind: 'key' })}>
                <KeyIcon className="size-4" />
                {t('servers.key.title')}
              </Button>
              <Button variant="primary" onClick={() => setDialog({ kind: 'add' })}>
                <PlusIcon className="size-[18px]" />
                {t('servers.add')}
              </Button>
            </>
          )
        }
      />
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : (
        <>
          {all.length > 1 && (
            <Toolbar>
              <SearchField value={search} onChange={setSearch} label={t('servers.search')} />
            </Toolbar>
          )}
          {shown.length === 0 && all.length > 0 && <NoMatches onClear={() => setSearch('')} />}
          <ul className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {shown.map((overview) => (
              <li key={overview.server.id} className="min-w-0">
                <EngineWords engine={engineName(engineOf(overview.server))}>
                  <ServerCard overview={overview} onAction={setDialog} onTag={setSearch} onChange={reload} />
                </EngineWords>
              </li>
            ))}
          </ul>
        </>
      )}

      <Modal open={dialog !== undefined} onClose={close} title={title} size={dialog?.kind === 'add' || dialog?.kind === 'edit' ? 'lg' : 'md'}>
        {dialog?.kind === 'add' && <ServerForm onClose={close} onDone={reload} />}
        {dialog?.kind === 'key' && <KeyDialog onClose={close} onDone={reload} />}
        {dialog?.kind === 'edit' && about && <ServerForm server={about} onClose={close} onDone={reload} />}
        {dialog?.kind === 'trust' && about && <TrustDialog server={about} onClose={close} onDone={reload} />}
        {dialog?.kind === 'restart' && about && <RestartServer server={about} onClose={close} onDone={reload} />}
        {dialog?.kind === 'delete' && about && <DeleteServer server={about} onClose={close} onDone={reload} />}
      </Modal>
    </>
  )
}
