import { useCallback, useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerLoad, ContainersUsage, ContainerSummary } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import {
  ContainersIcon,
  LogsIcon,
  MoreIcon,
  PauseIcon,
  PlayIcon,
  PlusIcon,
  RestartIcon,
  StopIcon,
  TerminalIcon,
  TrashIcon,
  AlertIcon,
} from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Meter } from '../components/ui/Chart.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { ContainerForm } from '../containers/ContainerForm.tsx'
import { controlsFor, DeleteContainer, portText, StateBadges, useControls, type Control } from '../containers/controls.tsx'
import { exitCodeOf, uptimeOf } from '../containers/status.ts'
import { cpuTop, type Loads, type Order } from '../containers/usage.ts'
import { useOrder } from '../containers/useOrder.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatBytes, formatDateTime, formatDuration, formatPercent } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { buildPath } from '../router/match.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'

/** The address of a container, or of one of its parts. */
export function containerPath(name: string, tab?: string): string {
  return tab ? buildPath('/containers/:name/:tab', { name, tab }) : buildPath('/containers/:name', { name })
}

const controlIcons: Record<Control, ReactNode> = {
  start: <PlayIcon className="size-4" />,
  stop: <StopIcon className="size-4" />,
  restart: <RestartIcon className="size-4" />,
  pause: <PauseIcon className="size-4" />,
  unpause: <PlayIcon className="size-4" />,
  kill: <AlertIcon className="size-4" />,
}

function Use({ label, value, percent }: { label: string; value: string | undefined; percent: number }) {
  return (
    <div className="min-w-0">
      <p className="mb-1.5 flex items-baseline justify-between gap-2 text-xs">
        <span className="truncate text-muted">{label}</span>
        <span className="font-medium whitespace-nowrap text-ink tabular-nums">{value ?? '—'}</span>
      </p>
      <Meter percent={percent} label={label} valueText={value ?? '—'} />
    </div>
  )
}

/** What the bars of every container are compared with. */
interface Scale {
  cpu: number
  memory: number
}

interface ContainerCardProps {
  container: ContainerSummary
  /** How much it uses, when it is known. */
  load: ContainerLoad | undefined
  scale: Scale
  busy: boolean
  onControl: (control: Control) => void
  onDelete: () => void
}

function ContainerCard({ container, load, scale, busy, onControl, onDelete }: ContainerCardProps) {
  const { t, locale } = useI18n()
  const { can, to, go } = useServer()
  const { name, state } = container
  const uptime = uptimeOf(container.status)
  const controls = can('containers.run') && !container.self ? controlsFor(state) : []
  const quick: Control[] = controls.filter((control) => control !== 'kill' && control !== 'pause')
  const running = state === 'running'

  const actions: Action[] = controls
    .filter((control) => !quick.includes(control))
    .map((control) => ({ label: t(`containers.controls.${control}`), icon: controlIcons[control], danger: control === 'kill', onSelect: () => onControl(control) }))
  if (can('resources.write') && !container.self) {
    actions.push({ label: t('containers.delete.action'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete })
  }

  return (
    <Card role="group" aria-label={name} className={cx('flex h-full flex-col transition-opacity', busy && 'opacity-60')}>
      <div className="flex items-start gap-2 pt-4 pr-3 pl-5">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-[15px] font-semibold tracking-tight text-ink">
            <Link to={to(containerPath(name))} className="rounded hover:text-accent">
              {name}
            </Link>
          </h2>
          <p className="mt-0.5 truncate font-mono text-xs text-muted" title={container.image}>
            {container.image}
          </p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('containers.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-1 flex-col gap-3 px-5 pt-3 pb-4">
        <div className="flex flex-wrap items-center gap-1.5">
          <StateBadges state={state} health={container.health} exitCode={exitCodeOf(container.status)} />
          {container.self && <Badge tone="info">{t('containers.self')}</Badge>}
          {container.pod !== '' && (
            <Link to={to('/pods')} className="flex rounded-full hover:opacity-80">
              <Badge>{t('pods.of', { name: container.pod })}</Badge>
            </Link>
          )}
          {container.project !== '' && (
            <Link to={to(stackPath(container.project))} className="flex rounded-full hover:opacity-80">
              <Badge>{container.project}</Badge>
            </Link>
          )}
        </div>
        {container.ports.length > 0 && (
          <ul className="flex flex-wrap gap-1.5">
            {container.ports.slice(0, 4).map((port) => (
              <li key={portText(port)} className="rounded-md border border-line px-1.5 py-0.5 font-mono text-xs text-muted">
                {portText(port)}
              </li>
            ))}
            {container.ports.length > 4 && <li className="py-0.5 text-xs text-faint">+{container.ports.length - 4}</li>}
          </ul>
        )}
        {isRunning(container) && (
          <div className="mt-auto grid grid-cols-2 gap-4 pt-1">
            <Use
              label={t('containers.stats.cpu')}
              value={load && formatPercent(locale, load.cpuPercent)}
              percent={load ? (load.cpuPercent / scale.cpu) * 100 : 0}
            />
            <Use
              label={t('containers.stats.memory')}
              value={load && formatBytes(locale, load.memoryBytes)}
              percent={load && scale.memory > 0 ? (load.memoryBytes / scale.memory) * 100 : 0}
            />
          </div>
        )}
        <p className={cx('text-xs text-muted', !isRunning(container) && 'mt-auto')}>
          {uptime === undefined
            ? t('containers.createdAt', { when: formatDateTime(locale, container.createdAt) })
            : t('containers.uptime', { time: formatDuration(locale, uptime) })}
        </p>
      </div>
      <div className="flex items-center gap-1 border-t border-line px-3 py-2">
        {quick.map((control) => (
          <Button key={control} variant="ghost" size="sm" disabled={busy} onClick={() => onControl(control)}>
            {controlIcons[control]}
            {t(`containers.controls.${control}`)}
          </Button>
        ))}
        <div className="ml-auto flex">
          <IconButton label={t('containers.openLogs', { name })} onClick={() => go(containerPath(name, 'logs'))}>
            <LogsIcon className="size-[18px]" />
          </IconButton>
          {can('containers.exec') && running && !container.self && (
            <IconButton label={t('containers.openTerminal', { name })} onClick={() => go(containerPath(name, 'terminal'))}>
              <TerminalIcon className="size-[18px]" />
            </IconButton>
          )}
        </div>
      </div>
    </Card>
  )
}

type Filter = 'all' | 'running' | 'stopped'

function isRunning(container: ContainerSummary): boolean {
  return container.state === 'running' || container.state === 'paused' || container.state === 'restarting'
}

/** The containers of the server. */
export function ContainersPage() {
  const { t } = useI18n()
  const { can, call, id } = useServer()
  const toast = useToast()
  usePageTitle(t('containers.title'))
  const list = useQuery(
    useCallback(() => call('containersList'), [call]),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', list.reload)
  const { busy, run } = useControls(list.reload)
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [order, setOrder] = useState<Order>('name')
  const [usage, setUsage] = useState<ContainersUsage>()
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<ContainerSummary>()

  const all = list.data ?? []
  const found = all.filter((item) => matches(search, item.name, item.image, item.project, item.service))
  const chosen = found.filter((item) => filter === 'all' || isRunning(item) === (filter === 'running'))

  const stream = useStream('containersUsage', { server: id, onEvent: setUsage, enabled: all.some(isRunning) })
  // Old measurements are worse than none when the new ones do not come.
  const current = stream.error ? undefined : usage
  const loads = useMemo<Loads | undefined>(() => current && new Map(current.containers.map((load) => [load.id, load])), [current])
  const scale: Scale = { cpu: loads ? cpuTop(loads) : 100, memory: current?.memoryTotal ?? 0 }
  const { list: listRef, ordered: shown } = useOrder(chosen, loads, order)

  return (
    <>
      <PageHeader
        title={t('containers.title')}
        subtitle={t('containers.subtitle')}
        actions={
          can('resources.write') &&
          list.data && (
            <Button variant="primary" onClick={() => setCreating(true)}>
              <PlusIcon className="size-[18px]" />
              {t('containers.create')}
            </Button>
          )
        }
      />

      {list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<ContainersIcon />} title={t('containers.empty.title')} body={t('containers.empty.body')}>
          {can('resources.write') && (
            <Button variant="primary" onClick={() => setCreating(true)} className="mt-1">
              {t('containers.create')}
            </Button>
          )}
        </Notice>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('containers.search')} />
            <Choices<Filter>
              label={t('containers.filter.label')}
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'all', label: t('containers.filter.all'), count: found.length },
                { value: 'running', label: t('containers.filter.running'), count: found.filter(isRunning).length },
                { value: 'stopped', label: t('containers.filter.stopped'), count: found.filter((item) => !isRunning(item)).length },
              ]}
            />
            <div className="flex items-center gap-2">
              <span aria-hidden="true" className="text-[13px] text-muted">
                {t('containers.order.label')}
              </span>
              <Choices<Order>
                label={t('containers.order.label')}
                value={order}
                onChange={setOrder}
                options={[
                  { value: 'name', label: t('containers.order.name') },
                  { value: 'cpu', label: t('containers.stats.cpu') },
                  { value: 'memory', label: t('containers.stats.memory') },
                ]}
              />
            </div>
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches
              onClear={() => {
                setSearch('')
                setFilter('all')
              }}
            />
          ) : (
            <ul ref={listRef} className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((container) => (
                <li key={container.id}>
                  <ContainerCard
                    container={container}
                    load={loads?.get(container.id)}
                    scale={scale}
                    busy={busy.has(container.id)}
                    onControl={(control) => void run(container, control)}
                    onDelete={() => setDeleting(container)}
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}

      <Modal open={creating} onClose={() => setCreating(false)} title={t('containers.createTitle')} size="xl">
        <ContainerForm
          onClose={() => setCreating(false)}
          onDone={(name) => {
            setCreating(false)
            toast.success(t('containers.created', { name }))
            list.reload()
          }}
        />
      </Modal>
      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={t('containers.delete.title', { name: deleting?.name ?? '' })}>
        {deleting && <DeleteContainer container={deleting} onClose={() => setDeleting(undefined)} onDone={list.reload} />}
      </Modal>
    </>
  )
}
