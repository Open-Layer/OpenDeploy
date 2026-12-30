import { useCallback, useMemo, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainersUsage, ContainerSummary } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import { ContainersIcon, PlusIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { ContainerCard, isRunning, type Scale } from '../containers/ContainerCard.tsx'
import { ContainerForm } from '../containers/ContainerForm.tsx'
import { DeleteContainer, useControls } from '../containers/controls.tsx'
import { cpuTop, type Loads, type Order } from '../containers/usage.ts'
import { useOrder } from '../containers/useOrder.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { MoveToProject } from '../projects/MoveToProject.tsx'
import { moveAction, ProjectFilter, useProjects } from '../projects/state.tsx'
import { useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { useUpdating } from '../updates/state.tsx'

const filters = ['all', 'running', 'stopped'] as const
type Filter = (typeof filters)[number]
const orders: readonly Order[] = ['name', 'cpu', 'memory']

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
  const [search, setSearch] = useSearch()
  const [filter, setFilter] = useAddressed<Filter>('state', 'all', filters)
  const [order, setOrder] = useAddressed<Order>('order', 'name', orders)
  const [usage, setUsage] = useState<ContainersUsage>()
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<ContainerSummary>()
  const [moving, setMoving] = useState<string>()
  const projects = useProjects()
  const updating = useUpdating(list.reload)
  const [project, setProject] = useAddressed<string>('project', '')

  const all = list.data ?? []
  const found = all.filter((item) => matches(search, item.name, item.image, item.stack, item.service) && projects.isIn(project, projects.ofContainer(item)))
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
            <ProjectFilter projects={projects} value={project} onChange={setProject} />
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
              <span aria-hidden="true" className="text-sm text-muted">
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
                setProject('')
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
                    project={projects.ofContainer(container)}
                    outdated={updating.isOld(container.id)}
                    more={[...updating.ofContainer(container.id), ...(can('resources.write') && container.stack === '' ? [moveAction(t, () => setMoving(container.name))] : [])]}
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}

      {updating.dialog}
      <Modal open={creating} onClose={() => setCreating(false)} title={t('containers.createTitle')} size="xl">
        <ContainerForm
          projects={projects}
          project={project}
          onClose={() => setCreating(false)}
          onDone={(name) => {
            setCreating(false)
            projects.reload()
            toast.success(t('containers.created', { name }))
            list.reload()
          }}
        />
      </Modal>
      <Modal open={moving !== undefined} onClose={() => setMoving(undefined)} title={t('projects.move.title', { name: moving ?? '' })}>
        {moving !== undefined && <MoveToProject kind="container" name={moving} networks={list.data?.find((item) => item.name === moving)?.networks} projects={projects} onClose={() => setMoving(undefined)} />}
      </Modal>
      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={t('containers.delete.title', { name: deleting?.name ?? '' })}>
        {deleting && <DeleteContainer container={deleting} onClose={() => setDeleting(undefined)} onDone={list.reload} />}
      </Modal>
    </>
  )
}
