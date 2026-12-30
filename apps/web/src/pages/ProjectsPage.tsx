import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerSummary, Project } from '../api/schema.ts'
import { MoreIcon, PencilIcon, PlusIcon, ProjectsIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { DeleteProject, HealthBadges } from '../projects/controls.tsx'
import { ProjectForm } from '../projects/ProjectForm.tsx'
import { projectPath, useProjects } from '../projects/state.tsx'
import { Link, useSearch } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

function ProjectCard({ project, containers, actions }: { project: Project; containers: readonly ContainerSummary[] | undefined; actions: readonly Action[] }) {
  const { t } = useI18n()
  const { to } = useServer()
  const names = [...project.stacks, ...project.containers]
  const has = [
    ...(project.stacks.length > 0 ? [t('projects.stacks', { count: project.stacks.length })] : []),
    ...(project.containers.length > 0 ? [t('projects.containers', { count: project.containers.length })] : []),
  ]
  return (
    <Card role="group" aria-label={project.name} className="opens flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5 transition-colors hover:border-line-strong">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-sm font-semibold text-ink">
            <Link data-opens to={to(projectPath(project.id))} className="rounded hover:text-accent">
              {project.name}
            </Link>
          </h2>
          <p className="mt-0.5 truncate text-xs text-muted">{has.length > 0 ? has.join(', ') : t('projects.nothing')}</p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name: project.name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      {project.description !== '' && <p className="line-clamp-2 pr-2 text-sm wrap-anywhere text-muted">{project.description}</p>}
      {containers && names.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <HealthBadges project={project} containers={containers} />
        </div>
      )}
      {names.length > 0 && (
        <ul className="mt-auto flex flex-wrap gap-1.5 pr-2">
          {names.slice(0, 4).map((name, index) => (
            <li key={index} className="max-w-full truncate rounded-md border border-line px-1.5 py-0.5 text-xs text-muted">
              {name}
            </li>
          ))}
          {names.length > 4 && <li className="py-0.5 text-xs text-faint">+{names.length - 4}</li>}
        </ul>
      )}
    </Card>
  )
}

type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; project: Project }

/** The projects of the server. */
export function ProjectsPage() {
  const { t } = useI18n()
  const { can, call, go } = useServer()
  const toast = useToast()
  usePageTitle(t('projects.title'))
  const projects = useProjects()
  // Without the engine the projects are there, and nobody knows how they are.
  const containers = useQuery(
    useCallback(() => call('containersList'), [call]),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', containers.reload)
  const [search, setSearch] = useSearch()
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const write = can('resources.write')
  const shown = projects.list.filter((project) => matches(search, project.name, project.description, ...project.stacks, ...project.containers))
  const create = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'create' })}>
      <PlusIcon className="size-[18px]" />
      {t('projects.create')}
    </Button>
  )

  return (
    <>
      <PageHeader title={t('projects.title')} subtitle={t('projects.subtitle')} actions={write && projects.list.length > 0 && create} />
      {projects.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : projects.error && projects.list.length === 0 ? (
        <LoadError error={projects.error} onRetry={projects.reload} />
      ) : projects.list.length === 0 ? (
        <Notice icon={<ProjectsIcon />} title={t('projects.empty')} body={t('projects.emptyBody')}>
          {write && <div className="mt-1">{create}</div>}
        </Notice>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('projects.search')} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches onClear={() => setSearch('')} />
          ) : (
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((project) => (
                <li key={project.id}>
                  <ProjectCard
                    project={project}
                    containers={containers.data}
                    actions={
                      write
                        ? [
                            { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', project }) },
                            { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', project }) },
                          ]
                        : []
                    }
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      <Modal
        open={dialog !== undefined}
        onClose={close}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'create'
              ? t('projects.create')
              : t(dialog.kind === 'edit' ? 'projects.editTitle' : 'projects.delete.title', { name: dialog.project.name })
        }
      >
        {dialog?.kind === 'create' && (
          <ProjectForm
            onClose={close}
            onDone={(project) => {
              toast.success(t('projects.created', { name: project.name }))
              go(projectPath(project.id))
            }}
          />
        )}
        {dialog?.kind === 'edit' && (
          <ProjectForm
            project={dialog.project}
            onClose={close}
            onDone={(project) => {
              toast.success(t('projects.changed', { name: project.name }))
              projects.reload()
              close()
            }}
          />
        )}
        {dialog?.kind === 'delete' && <DeleteProject project={dialog.project} onClose={close} onDone={projects.reload} />}
      </Modal>
    </>
  )
}
