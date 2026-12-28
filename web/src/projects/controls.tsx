import type { ContainerSummary, Project } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { healthOf } from './projects.ts'

/** How the containers of a project are. */
export function HealthBadges({ project, containers }: { project: Project; containers: readonly ContainerSummary[] }) {
  const { t } = useI18n()
  const { total, running, failing } = healthOf(project, containers)
  return (
    <>
      <Badge tone={running === 0 ? 'neutral' : running === total ? 'ok' : 'warn'} dot>
        {t('projects.running', { running, total })}
      </Badge>
      {failing > 0 && (
        <Badge tone="danger" dot>
          {t('projects.failing', { count: failing })}
        </Badge>
      )}
    </>
  )
}

/** Asks before deleting a project. */
export function DeleteProject({ project, onClose, onDone }: { project: Project; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  return (
    <Confirm
      body={t('projects.delete.body')}
      submit={t('projects.delete.submit')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async () => {
        await call('projectsDelete', { path: { project: project.id } })
        toast.success(t('projects.delete.done', { name: project.name }))
        onDone()
      }}
    />
  )
}
