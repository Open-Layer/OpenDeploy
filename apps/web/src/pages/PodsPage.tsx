import { useCallback, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { Pod } from '../api/schema.ts'
import { MoreIcon, PlayIcon, PodsIcon, RestartIcon, StopIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { containerPath } from '../containers/ContainerCard.tsx'
import { portText, StateBadges, type ContainerState } from '../containers/controls.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { podControls, podRuns, type PodControl } from '../pods/state.ts'
import { Link, useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

const tones: Record<Pod['state'], Tone> = {
  created: 'neutral',
  running: 'ok',
  degraded: 'warn',
  paused: 'warn',
  stopped: 'neutral',
  exited: 'neutral',
  error: 'danger',
}

const operations = { start: 'podsStart', stop: 'podsStop', restart: 'podsRestart' } as const

const icons: Record<PodControl, ReactNode> = {
  start: <PlayIcon className="size-4" />,
  stop: <StopIcon className="size-4" />,
  restart: <RestartIcon className="size-4" />,
}

interface PodCardProps {
  pod: Pod
  busy: boolean
  onControl: (control: PodControl) => void
  onDelete: () => void
}

function PodCard({ pod, busy, onControl, onDelete }: PodCardProps) {
  const { t, locale } = useI18n()
  const { can, to } = useServer()
  const controls = can('containers.run') && !pod.self ? podControls(pod.state) : []
  const actions: Action[] =
    can('resources.write') && !pod.self ? [{ label: t('pods.delete.action'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete }] : []
  return (
    <Card role="group" aria-label={pod.name} className={cx('flex h-full flex-col transition-opacity', busy && 'opacity-60')}>
      <div className="flex items-start gap-2 pt-4 pr-3 pl-5">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-sm font-semibold text-ink" title={pod.name}>
            {pod.name}
          </h2>
          <p className="mt-0.5 truncate text-xs text-muted">{t('containers.createdAt', { when: formatDateTime(locale, pod.createdAt) })}</p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name: pod.name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-1 flex-col gap-3 px-5 pt-3 pb-4">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge tone={tones[pod.state]} dot={podRuns(pod.state)}>
            {t(`pods.states.${pod.state}`)}
          </Badge>
          {pod.self && <Badge>{t('containers.self')}</Badge>}
        </div>
        {pod.ports.length > 0 && (
          <ul className="flex flex-wrap gap-1.5">
            {pod.ports.map((port) => (
              <li key={portText(port)} className="rounded-md border border-line px-1.5 py-0.5 font-mono text-xs text-muted">
                {portText(port)}
              </li>
            ))}
          </ul>
        )}
        {pod.containers.length === 0 ? (
          <p className="text-sm text-muted">{t('pods.noContainers')}</p>
        ) : (
          <ul className="flex flex-col gap-1.5" aria-label={t('containers.title')}>
            {pod.containers.map((container) => (
              <li key={container.id} className="flex min-w-0 items-center justify-between gap-2 text-sm">
                <Link to={to(containerPath(container.name))} title={container.name} className="min-w-0 truncate rounded font-medium text-ink hover:text-accent">
                  {container.name}
                </Link>
                <span className="flex shrink-0">
                  <StateBadges state={container.state as ContainerState} health="" />
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
      {controls.length > 0 && (
        <div className="flex items-center gap-1 border-t border-line px-3 py-2">
          {controls.map((control) => (
            <Button key={control} variant="ghost" size="sm" disabled={busy} onClick={() => onControl(control)}>
              {icons[control]}
              {t(`containers.controls.${control}`)}
            </Button>
          ))}
        </div>
      )}
    </Card>
  )
}

const filters = ['all', 'running', 'stopped'] as const
type Filter = (typeof filters)[number]

/** The pods of Podman: containers that share their network, and start and stop together. */
export function PodsPage() {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  usePageTitle(t('pods.title'))
  const list = useQuery(
    useCallback(() => call('podsList'), [call]),
    { refreshMs: 30_000 },
  )
  useRefreshOn('container pod', list.reload)
  const [search, setSearch] = useSearch()
  const [filter, setFilter] = useAddressed<Filter>('state', 'all', filters)
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())
  const [deleting, setDeleting] = useState<Pod>()

  const run = async (pod: Pod, control: PodControl) => {
    setBusy((current) => new Set(current).add(pod.id))
    try {
      await call(operations[control], { path: { name: pod.id } })
      toast.seen(t(`containers.done.${control}`, { name: pod.name }))
    } catch (error) {
      toast.failure(error)
    }
    setBusy((current) => new Set([...current].filter((other) => other !== pod.id)))
    list.reload()
  }

  const all = list.data ?? []
  const found = all.filter((pod) => matches(search, pod.name, ...pod.containers.map((container) => container.name)))
  const shown = found.filter((pod) => filter === 'all' || podRuns(pod.state) === (filter === 'running'))
  const active = deleting !== undefined && podRuns(deleting.state)
  return (
    <>
      <PageHeader title={t('pods.title')} subtitle={t('pods.subtitle')} />
      {list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<PodsIcon />} title={t('pods.empty.title')} body={t('pods.empty.body')} />
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('pods.search')} />
            <Choices<Filter>
              label={t('pods.filter')}
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'all', label: t('common.all'), count: found.length },
                { value: 'running', label: t('pods.states.running'), count: found.filter((pod) => podRuns(pod.state)).length },
                { value: 'stopped', label: t('pods.states.stopped'), count: found.filter((pod) => !podRuns(pod.state)).length },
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
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((pod) => (
                <li key={pod.id} className="min-w-0">
                  <PodCard pod={pod} busy={busy.has(pod.id)} onControl={(control) => void run(pod, control)} onDelete={() => setDeleting(pod)} />
                </li>
              ))}
            </ul>
          )}
        </>
      )}

      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={deleting ? t('containers.delete.title', { name: deleting.name }) : ''}>
        {deleting && (
          <Confirm
            body={
              <>
                <p>{deleting.containers.length > 0 ? t('pods.delete.body', { names: deleting.containers.map(({ name }) => name).join(', ') }) : t('pods.delete.alone')}</p>
                {active && <p className="mt-2 font-medium text-warn">{t('pods.delete.running')}</p>}
              </>
            }
            submit={t('pods.delete.submit')}
            submitting={t('common.deleting')}
            onClose={() => setDeleting(undefined)}
            onConfirm={async () => {
              await call('podsDelete', { path: { name: deleting.id }, query: { force: active } })
              toast.success(t('pods.delete.done', { name: deleting.name }))
              list.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
