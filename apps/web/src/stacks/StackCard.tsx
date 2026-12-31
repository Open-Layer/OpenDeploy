import type { Project, StackSummary } from '../api/schema.ts'
import { FileIcon, MoreIcon, TrashIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { CodeIcon } from '../git/controls.tsx'
import { inRepository } from '../git/providers.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime } from '../lib/format.ts'
import { ProjectBadge } from '../projects/state.tsx'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { UpdateBadge } from '../updates/state.tsx'
import { controlIcons, StackBadges, stackPath } from './controls.tsx'
import { stackControls, type StackControl } from './status.ts'

interface StackCardProps {
  stack: StackSummary
  busy: boolean
  onControl: (control: StackControl) => void
  onDelete: () => void
  project?: Project | undefined
  /** Whether one of its images has a newer one. */
  outdated?: boolean
  /** More actions, before the one that deletes it. */
  more?: readonly Action[]
}

/** A stack in a list, with what somebody can do with it. */
export function StackCard({ stack, busy, onControl, onDelete, project, outdated = false, more = [] }: StackCardProps) {
  const { t, locale } = useI18n()
  const { can, to, go } = useServer()
  const { name } = stack
  const deploying = stack.state === 'deploying'
  const controls = can('containers.run') && !stack.self ? stackControls(stack) : []
  const editable = can('resources.write') && !stack.self
  const actions: Action[] = [...more]
  if (editable) {
    actions.unshift({
      label: t(stack.managed ? 'common.edit' : 'stacks.import'),
      icon: <FileIcon className="size-4" />,
      onSelect: () => go(stackPath(name, stack.managed ? 'file' : 'import')),
    })
  }
  if (editable && stack.managed) {
    actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete })
  }
  return (
    <Card role="group" aria-label={name} className={cx('opens flex h-full flex-col transition hover:border-line-strong', busy && 'opacity-60')}>
      <div className="flex items-start gap-2 pt-4 pr-3 pl-5">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-sm font-semibold text-ink">
            <Link data-opens to={to(stackPath(name))} className="rounded hover:text-accent">
              {name}
            </Link>
          </h2>
          <p className="mt-0.5 truncate text-xs text-muted">{t('stacks.containers', { count: stack.containers })}</p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-1 flex-col gap-3 px-5 pt-3 pb-4">
        <div className="flex flex-wrap items-center gap-1.5">
          <StackBadges stack={stack} />
          {project && <ProjectBadge project={project} />}
          {outdated && <UpdateBadge />}
        </div>
        {stack.managed && (
          <div className="mt-auto flex flex-col gap-1 text-xs text-muted">
            {stack.repository && (
              <p className="flex min-w-0 items-center gap-1.5">
                <CodeIcon repository={stack.repository} className="size-3.5 shrink-0" />
                <span className="truncate">{inRepository(stack.repository) ? stack.repository.path : t('git.upload.title')}</span>{' '}
                {inRepository(stack.repository) && <span className="ml-2.5 max-w-1/2 shrink-0 truncate">{stack.repository.branch}</span>}
              </p>
            )}
            <p>{stack.deployedAt ? t('stacks.deployedAt', { when: formatDateTime(locale, stack.deployedAt) }) : t('stacks.neverDeployed')}</p>
          </div>
        )}
      </div>
      {controls.length > 0 && (
        <div className="flex flex-wrap items-center gap-1 border-t border-line px-3 py-2">
          {controls.map((control) => (
            <Button key={control} variant="ghost" size="sm" disabled={busy || deploying} onClick={() => onControl(control)}>
              {controlIcons[control]}
              {t(`stacks.controls.${control}`)}
            </Button>
          ))}
        </div>
      )}
    </Card>
  )
}
