import { useCallback, useMemo } from 'react'
import { useQuery } from '../api/query.ts'
import type { Project } from '../api/schema.ts'
import { ProjectsIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Select } from '../components/ui/Field.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { buildPath } from '../router/match.ts'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { finderOf, isIn } from './projects.ts'

export const projectsPath = '/projects'

export function projectPath(id: number): string {
  return buildPath('/projects/:id', { id: String(id) })
}

/** The address of a form that starts with a project. A list can show one, all of them, or what is in none. */
export function newInProject(path: string, project: string): string {
  return /^\d+$/.test(project) ? `${path}?project=${project}` : path
}

/** The projects of the server, and the one of each thing. */
export function useProjects() {
  const { call } = useServer()
  const { data, error, loading, reload } = useQuery(
    useCallback(() => call('projectsList'), [call]),
    { refreshMs: 30_000 },
  )
  return useMemo(() => ({ list: data ?? [], error, loading, reload, isIn, ...finderOf(data ?? []) }), [data, error, loading, reload])
}

export type ProjectsState = ReturnType<typeof useProjects>

/** The project of a stack or of a container, with a link to it. */
export function ProjectBadge({ project }: { project: Project }) {
  const { to } = useServer()
  return (
    <Link to={to(projectPath(project.id))} className="flex min-w-0 rounded-full hover:opacity-80">
      <Badge>
        <ProjectsIcon className="size-3 shrink-0" />
        {project.name}
      </Badge>
    </Link>
  )
}

/** Chooses what a list shows by its project. It is not there without projects. */
export function ProjectFilter({ projects, value, onChange }: { projects: ProjectsState; value: string; onChange: (value: string) => void }) {
  const { t } = useI18n()
  if (projects.list.length === 0) {
    return null
  }
  return (
    <Select
      aria-label={t('projects.filter.label')}
      value={value}
      onChange={(event) => onChange(event.target.value)}
      className="h-9 max-w-56 truncate rounded-lg border border-line-strong bg-surface pl-3 text-sm text-ink focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-accent"
    >
      <option value="">{t('projects.filter.all')}</option>
      {projects.list.map((project) => (
        <option key={project.id} value={project.id}>
          {project.name}
        </option>
      ))}
      <option value="none">{t('projects.none')}</option>
    </Select>
  )
}

/** The action that opens the dialog to choose a project. */
export function moveAction(t: (key: MessageKey) => string, onSelect: () => void): Action {
  return { label: t('projects.move.action'), icon: <ProjectsIcon className="size-4" />, onSelect }
}
