import type { ReactNode } from 'react'
import type { ContainerLoad, ContainerSummary, Project } from '../api/schema.ts'
import { AlertIcon, LogsIcon, MoreIcon, PauseIcon, PlayIcon, RestartIcon, StopIcon, TerminalIcon, TrashIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Meter } from '../components/ui/Chart.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatBytes, formatDateTime, formatDuration, formatPercent } from '../lib/format.ts'
import { ProjectBadge } from '../projects/state.tsx'
import { buildPath } from '../router/match.ts'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { UpdateBadge } from '../updates/state.tsx'
import { controlsFor, portText, StateBadges, type Control } from './controls.tsx'
import { exitCodeOf, uptimeOf } from './status.ts'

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
export interface Scale {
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
  /** The project that has it, by itself or with its stack. */
  project?: Project | undefined
  /** Whether its image has a newer one. */
  outdated?: boolean
  /** More actions, before the one that deletes it. */
  more?: readonly Action[]
}

/** A container in a list, with how much it uses and what somebody can do with it. */
export function ContainerCard({ container, load, scale, busy, onControl, onDelete, project, outdated = false, more = [] }: ContainerCardProps) {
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
  actions.push(...more)
  if (can('resources.write') && !container.self) {
    actions.push({ label: t('containers.delete.action'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete })
  }

  return (
    <Card role="group" aria-label={name} className={cx('opens flex h-full flex-col transition hover:border-line-strong', busy && 'opacity-60')}>
      <div className="flex items-start gap-2 pt-4 pr-3 pl-5">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-sm font-semibold text-ink">
            <Link data-opens to={to(containerPath(name))} className="rounded hover:text-accent">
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
          {container.self && <Badge>{t('containers.self')}</Badge>}
          {container.pod !== '' && (
            <Link to={to('/pods')} className="flex rounded-full hover:opacity-80">
              <Badge>{t('pods.of', { name: container.pod })}</Badge>
            </Link>
          )}
          {container.stack !== '' && (
            <Link to={to(stackPath(container.stack))} className="flex rounded-full hover:opacity-80">
              <Badge>{container.stack}</Badge>
            </Link>
          )}
          {project && <ProjectBadge project={project} />}
          {outdated && <UpdateBadge />}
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

/** Says whether a container has its processes, also when they are paused. */
export function isRunning(container: ContainerSummary): boolean {
  return container.state === 'running' || container.state === 'paused' || container.state === 'restarting'
}
