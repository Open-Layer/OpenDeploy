import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import { GitIcon, PlusIcon, StacksIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { newFromGitPath } from '../git/controls.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { MoveToProject } from '../projects/MoveToProject.tsx'
import { moveAction, newInProject, ProjectFilter, useProjects } from '../projects/state.tsx'
import { useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { DeleteStack, newStackPath, useStackControls } from '../stacks/controls.tsx'
import { StackCard } from '../stacks/StackCard.tsx'
import { useUpdating } from '../updates/state.tsx'

/** The stacks of the panel, and the projects that Docker Compose created outside of it. */
export function StacksPage() {
  const { t } = useI18n()
  const { can, call, go } = useServer()
  usePageTitle(t('stacks.title'))
  const list = useQuery(
    useCallback(() => call('stacksList'), [call]),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', list.reload)
  const { busy, run } = useStackControls(list.reload)
  const [search, setSearch] = useSearch()
  const [deleting, setDeleting] = useState<string>()
  const [moving, setMoving] = useState<string>()
  const projects = useProjects()
  const updating = useUpdating(list.reload)
  const [project, setProject] = useAddressed<string>('project', '')
  const all = list.data ?? []
  const shown = all.filter((stack) => matches(search, stack.name) && projects.isIn(project, projects.ofStack(stack.name)))
  const create = (
    <>
      <Button onClick={() => go(newInProject(newFromGitPath, project))}>
        <GitIcon className="size-[18px]" />
        {t('stacks.fromCode')}
      </Button>
      <Button variant="primary" onClick={() => go(newInProject(newStackPath, project))}>
        <PlusIcon className="size-[18px]" />
        {t('stacks.create')}
      </Button>
    </>
  )

  return (
    <>
      <PageHeader title={t('stacks.title')} subtitle={t('stacks.subtitle')} actions={can('resources.write') && all.length > 0 && create} />
      {list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<StacksIcon />} title={t('stacks.empty.title')} body={t('stacks.empty.body')}>
          {can('resources.write') && (
            <div className="mt-1 flex flex-wrap justify-center gap-2">
              {create}
            </div>
          )}
        </Notice>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('stacks.search')} />
            <ProjectFilter projects={projects} value={project} onChange={setProject} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches
              onClear={() => {
                setSearch('')
                setProject('')
              }}
            />
          ) : (
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((stack) => (
                <li key={stack.name}>
                  <StackCard
                    stack={stack}
                    busy={busy.has(stack.name)}
                    onControl={(control) => void run(stack.name, control)}
                    onDelete={() => setDeleting(stack.name)}
                    project={projects.ofStack(stack.name)}
                    outdated={updating.isOldStack(stack.name)}
                    more={[...updating.ofStack(stack.name), ...(can('resources.write') ? [moveAction(t, () => setMoving(stack.name))] : [])]}
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {updating.dialog}
      <Modal open={moving !== undefined} onClose={() => setMoving(undefined)} title={t('projects.move.title', { name: moving ?? '' })}>
        {moving !== undefined && <MoveToProject kind="stack" name={moving} projects={projects} onClose={() => setMoving(undefined)} />}
      </Modal>
      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={t('stacks.delete.title', { name: deleting ?? '' })}>
        {deleting !== undefined && <DeleteStack name={deleting} onClose={() => setDeleting(undefined)} onDone={list.reload} />}
      </Modal>
    </>
  )
}
