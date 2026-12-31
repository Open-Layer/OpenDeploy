import { useCallback, useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainersUsage, ContainerSummary } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import { AlertIcon, ArrowLeftIcon, ChevronDownIcon, CloseIcon, ContainersIcon, GitIcon, MoreIcon, NetworksIcon, PencilIcon, PlusIcon, ProjectsIcon, StacksIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button, buttonStyle } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { ContainerCard, isRunning } from '../containers/ContainerCard.tsx'
import { ContainerForm } from '../containers/ContainerForm.tsx'
import { DeleteContainer, useControls } from '../containers/controls.tsx'
import { cpuTop, type Loads } from '../containers/usage.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { newFromGitPath } from '../git/controls.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { AddToProject } from '../projects/AddToProject.tsx'
import { DeleteProject, HealthBadges } from '../projects/controls.tsx'
import { ProjectForm } from '../projects/ProjectForm.tsx'
import { itemsOf, type Item } from '../projects/projects.ts'
import { newInProject, projectsPath, useProjects } from '../projects/state.tsx'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { DeleteStack, newStackPath, useStackControls } from '../stacks/controls.tsx'
import { StackCard } from '../stacks/StackCard.tsx'
import { useUpdating } from '../updates/state.tsx'

type Dialog = { kind: 'add' } | { kind: 'edit' } | { kind: 'delete' } | { kind: 'delete-stack'; name: string } | { kind: 'delete-container'; container: ContainerSummary }

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="mb-8">
      <h2 className="mb-3 text-sm font-medium text-muted">{title}</h2>
      <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">{children}</ul>
    </section>
  )
}

/** A project, with its stacks and its containers. */
export function ProjectPage({ id }: { id: number }) {
  const { t } = useI18n()
  const { can, call, id: server, to, go } = useServer()
  const toast = useToast()
  const projects = useProjects()
  const project = projects.list.find((item) => item.id === id)
  usePageTitle(project?.name ?? t('projects.title'))
  const things = useQuery(
    useCallback(async () => {
      const [stacks, containers] = await Promise.all([call('stacksList'), call('containersList')])
      return { stacks, containers }
    }, [call]),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', things.reload)
  const stackRuns = useStackControls(things.reload)
  const containerRuns = useControls(things.reload)
  const updating = useUpdating(things.reload)
  const [dialog, setDialog] = useState<Dialog>()
  const [creating, setCreating] = useState(false)
  const [usage, setUsage] = useState<ContainersUsage>()
  const close = () => setDialog(undefined)

  const stacks = (things.data?.stacks ?? []).filter((stack) => project?.stacks.includes(stack.name))
  const containers = (things.data?.containers ?? []).filter((container) => container.stack === '' && project?.containers.includes(container.name))
  const stream = useStream('containersUsage', { server, onEvent: setUsage, enabled: containers.some(isRunning) })
  const current = stream.error ? undefined : usage
  const loads = useMemo<Loads | undefined>(() => current && new Map(current.containers.map((load) => [load.id, load])), [current])

  const back = (
    <Link to={to(projectsPath)} className="mb-3 inline-flex items-center gap-1.5 rounded text-sm text-muted hover:text-ink">
      <ArrowLeftIcon className="size-4" />
      {t('projects.title')}
    </Link>
  )
  if (!project) {
    return (
      <>
        {back}
        <PageHeader title={t('projects.one')} />
        {projects.loading ? (
          <CardSkeleton />
        ) : projects.error ? (
          <LoadError error={projects.error} onRetry={projects.reload} />
        ) : (
          <Notice icon={<ProjectsIcon />} title={t('projects.goneTitle')} body={t('projects.goneText')} />
        )}
      </>
    )
  }

  const write = can('resources.write')
  const remove = async (item: Item) => {
    try {
      await call('projectsRemove', { path: { project: project.id, kind: item.kind, name: item.name } })
      toast.success(t('projects.move.out', { name: item.name, project: project.name }))
    } catch (error) {
      toast.failure(error)
    }
    projects.reload()
  }
  const more = (item: Item): Action[] => (write ? [{ label: t('projects.remove'), icon: <CloseIcon className="size-4" />, onSelect: () => void remove(item) }] : [])
  // A stack that the panel deletes leaves its project. One of Docker Compose can go without telling anybody.
  const gone: Item[] = things.data
    ? [
        ...project.stacks.filter((name) => !stacks.some((stack) => stack.name === name)).map((name): Item => ({ kind: 'stack', name })),
        ...project.containers.filter((name) => !containers.some((container) => container.name === name)).map((name): Item => ({ kind: 'container', name })),
      ]
    : []
  const free = things.data ? itemsOf(things.data.stacks, things.data.containers).filter((item) => !project[item.kind === 'stack' ? 'stacks' : 'containers'].includes(item.name)) : []
  const nothing = project.stacks.length + project.containers.length === 0
  const add = (
    <ActionMenu
      label={t('projects.add.title', { name: project.name })}
      className={buttonStyle('primary')}
      actions={[
        { label: t('containers.create'), icon: <ContainersIcon className="size-4" />, onSelect: () => setCreating(true) },
        ...(can('secrets.read')
          ? [
              { label: t('stacks.create'), icon: <StacksIcon className="size-4" />, onSelect: () => go(newInProject(newStackPath, String(project.id))) },
              { label: t('git.deploy.title'), icon: <GitIcon className="size-4" />, onSelect: () => go(newInProject(newFromGitPath, String(project.id))) },
            ]
          : []),
        { label: t('projects.add.existing'), icon: <PlusIcon className="size-4" />, onSelect: () => setDialog({ kind: 'add' }) },
      ]}
    >
      <PlusIcon className="size-[18px]" />
      {t('projects.add.action')}
      <ChevronDownIcon className="size-4" />
    </ActionMenu>
  )
  const reload = () => {
    projects.reload()
    things.reload()
  }

  return (
    <>
      {back}
      <div className="mb-6 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <h1 className="min-w-0 text-xl font-semibold tracking-tight wrap-anywhere text-ink">{project.name}</h1>
            {things.data && !nothing && <HealthBadges project={project} containers={things.data.containers} />}
          </div>
          {project.network !== '' && (
            <p className="mt-1.5 flex items-center gap-1.5 text-sm text-muted">
              <NetworksIcon className="size-4 shrink-0" />
              <span>
                {t('projects.network')} <span className="font-mono text-xs break-all text-ink">{project.network}</span>
              </span>
            </p>
          )}
          {project.description !== '' && <p className="mt-1 max-w-3xl text-sm wrap-anywhere whitespace-pre-line text-muted">{project.description}</p>}
        </div>
        {write && (
          <div className="flex items-center gap-2">
            {!nothing && add}
            <ActionMenu
              label={t('common.actionsFor', { name: project.name })}
              actions={[
                { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit' }) },
                { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete' }) },
              ]}
            >
              <MoreIcon />
            </ActionMenu>
          </div>
        )}
      </div>

      {things.error && !things.data ? (
        <DockerUnavailable code={things.error.code} />
      ) : !things.data ? (
        <CardSkeleton />
      ) : nothing ? (
        <Notice icon={<ProjectsIcon />} title={t('projects.add.empty')} body={t('projects.add.emptyBody')}>
          {write && <div className="mt-1">{add}</div>}
        </Notice>
      ) : (
        <>
          {stacks.length > 0 && (
            <Group title={t('nav.stacks')}>
              {stacks.map((stack) => (
                <li key={stack.name}>
                  <StackCard
                    stack={stack}
                    busy={stackRuns.busy.has(stack.name)}
                    onControl={(control) => void stackRuns.run(stack.name, control)}
                    onDelete={() => setDialog({ kind: 'delete-stack', name: stack.name })}
                    outdated={updating.isOldStack(stack.name)}
                    more={[...updating.ofStack(stack.name), ...more({ kind: 'stack', name: stack.name })]}
                  />
                </li>
              ))}
            </Group>
          )}
          {containers.length > 0 && (
            <Group title={t('nav.containers')}>
              {containers.map((container) => (
                <li key={container.id}>
                  <ContainerCard
                    container={container}
                    load={loads?.get(container.id)}
                    scale={{ cpu: loads ? cpuTop(loads) : 100, memory: current?.memoryTotal ?? 0 }}
                    busy={containerRuns.busy.has(container.id)}
                    onControl={(control) => void containerRuns.run(container, control)}
                    onDelete={() => setDialog({ kind: 'delete-container', container })}
                    outdated={updating.isOld(container.id)}
                    more={[...updating.ofContainer(container.id), ...more({ kind: 'container', name: container.name })]}
                  />
                </li>
              ))}
            </Group>
          )}
          {gone.length > 0 && (
            <Group title={t('projects.gone')}>
              {gone.map((item) => (
                <li key={`${item.kind}/${item.name}`}>
                  <Card role="group" aria-label={item.name} className="flex h-full flex-col gap-3 p-5">
                    <div className="flex items-start gap-3">
                      <AlertIcon className="mt-0.5 size-[18px] shrink-0 text-faint" />
                      <div className="min-w-0">
                        <h3 className="truncate text-sm font-semibold text-ink">{item.name}</h3>
                        <p className="mt-1 text-sm text-muted">{t('projects.goneBody')}</p>
                      </div>
                    </div>
                    {write && (
                      <Button size="sm" className="mt-auto self-start" onClick={() => void remove(item)}>
                        {t('projects.remove')}
                      </Button>
                    )}
                  </Card>
                </li>
              ))}
            </Group>
          )}
        </>
      )}

      {updating.dialog}
      <Modal open={creating} onClose={() => setCreating(false)} title={t('containers.createTitle')} size="xl">
        <ContainerForm
          projects={projects}
          project={String(project.id)}
          onClose={() => setCreating(false)}
          onDone={(name) => {
            setCreating(false)
            toast.success(t('containers.created', { name }))
            reload()
          }}
        />
      </Modal>
      <Modal
        open={dialog !== undefined}
        onClose={close}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'add'
              ? t('projects.add.title', { name: project.name })
              : dialog.kind === 'edit'
                ? t('projects.editTitle', { name: project.name })
                : dialog.kind === 'delete'
                  ? t('projects.delete.title', { name: project.name })
                  : dialog.kind === 'delete-stack'
                    ? t('stacks.delete.title', { name: dialog.name })
                    : t('containers.delete.title', { name: dialog.container.name })
        }
      >
        {dialog?.kind === 'add' && (
          <AddToProject
            project={project}
            projects={projects}
            items={free}
            onClose={close}
            onDone={() => {
              projects.reload()
              close()
            }}
          />
        )}
        {dialog?.kind === 'edit' && (
          <ProjectForm
            project={project}
            onClose={close}
            onDone={(changed) => {
              toast.success(t('projects.changed', { name: changed.name }))
              projects.reload()
              close()
            }}
          />
        )}
        {dialog?.kind === 'delete' && <DeleteProject project={project} onClose={close} onDone={() => go(projectsPath)} />}
        {dialog?.kind === 'delete-stack' && <DeleteStack name={dialog.name} onClose={close} onDone={reload} />}
        {dialog?.kind === 'delete-container' && <DeleteContainer container={dialog.container} onClose={close} onDone={reload} />}
      </Modal>
    </>
  )
}
