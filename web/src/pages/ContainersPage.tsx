import { useCallback, useState, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ContainerSummary } from '../api/schema.ts'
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
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, DockerUnavailable, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { ContainerForm } from '../containers/ContainerForm.tsx'
import { controlsFor, DeleteContainer, portText, StateBadges, useControls, type Control } from '../containers/controls.tsx'
import { exitCodeOf, uptimeOf } from '../containers/status.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime, formatDuration } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { buildPath } from '../router/match.ts'
import { Link, navigate } from '../router/router.tsx'
import { useSession } from '../session/SessionProvider.tsx'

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

interface ContainerCardProps {
  container: ContainerSummary
  busy: boolean
  onControl: (control: Control) => void
  onDelete: () => void
}

function ContainerCard({ container, busy, onControl, onDelete }: ContainerCardProps) {
  const { t, locale } = useI18n()
  const { can } = useSession()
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
            <Link to={containerPath(name)} className="rounded hover:text-accent">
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
          {container.project !== '' && <Badge>{container.project}</Badge>}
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
        <p className="mt-auto text-xs text-muted">
          {uptime === undefined
            ? t('containers.createdAt', { when: formatDateTime(locale, container.created) })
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
          <IconButton label={t('containers.openLogs', { name })} onClick={() => navigate(containerPath(name, 'logs'))}>
            <LogsIcon className="size-[18px]" />
          </IconButton>
          {can('containers.exec') && running && !container.self && (
            <IconButton label={t('containers.openTerminal', { name })} onClick={() => navigate(containerPath(name, 'terminal'))}>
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
  const { can } = useSession()
  const toast = useToast()
  usePageTitle(t('containers.title'))
  const list = useQuery(
    useCallback(() => call('containersList'), []),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', list.reload)
  const { busy, run } = useControls(list.reload)
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<ContainerSummary>()

  const all = list.data ?? []
  const found = all.filter((item) => matches(search, item.name, item.image, item.project, item.service))
  const shown = found.filter((item) => filter === 'all' || isRunning(item) === (filter === 'running'))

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
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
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
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches
              onClear={() => {
                setSearch('')
                setFilter('all')
              }}
            />
          ) : (
            <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((container) => (
                <li key={container.id}>
                  <ContainerCard
                    container={container}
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
