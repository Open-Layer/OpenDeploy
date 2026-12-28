import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackSummary } from '../api/schema.ts'
import { FileIcon, GitIcon, MoreIcon, PlusIcon, StacksIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { newFromGitPath } from '../git/controls.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { controlIcons, DeleteStack, newStackPath, StackBadges, stackPath, useStackControls } from '../stacks/controls.tsx'
import { stackControls, type StackControl } from '../stacks/status.ts'

interface StackCardProps {
  stack: StackSummary
  busy: boolean
  onControl: (control: StackControl) => void
  onDelete: () => void
}

function StackCard({ stack, busy, onControl, onDelete }: StackCardProps) {
  const { t, locale } = useI18n()
  const { can, to, go } = useServer()
  const { name } = stack
  const deploying = stack.state === 'deploying'
  const controls = can('containers.run') && !stack.self ? stackControls(stack) : []
  const actions: Action[] = []
  if (can('resources.write') && !stack.self) {
    actions.push({
      label: t(stack.managed ? 'common.edit' : 'stacks.import'),
      icon: <FileIcon className="size-4" />,
      onSelect: () => go(stackPath(name, stack.managed ? 'file' : 'import')),
    })
    if (stack.managed) {
      actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete })
    }
  }
  return (
    <Card role="group" aria-label={name} className={cx('flex h-full flex-col transition-opacity', busy && 'opacity-60')}>
      <div className="flex items-start gap-2 pt-4 pr-3 pl-5">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="truncate text-[15px] font-semibold tracking-tight text-ink">
            <Link to={to(stackPath(name))} className="rounded hover:text-accent">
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
        </div>
        {stack.managed && (
          <div className="mt-auto flex flex-col gap-1 text-xs text-muted">
            {stack.repository && (
              <p className="flex min-w-0 items-center gap-1.5">
                <GitIcon className="size-3.5 shrink-0" />
                <span className="truncate">{`${stack.repository.path} · ${stack.repository.branch}`}</span>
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
  const [search, setSearch] = useState('')
  const [deleting, setDeleting] = useState<string>()
  const all = list.data ?? []
  const shown = all.filter((stack) => matches(search, stack.name))
  const create = (
    <>
      <Button onClick={() => go(newFromGitPath)}>
        <GitIcon className="size-[18px]" />
        {t('stacks.fromGit')}
      </Button>
      <Button variant="primary" onClick={() => go(newStackPath)}>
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
              <Button onClick={() => go('/catalog')}>{t('stacks.openCatalog')}</Button>
              {create}
            </div>
          )}
        </Notice>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('stacks.search')} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches onClear={() => setSearch('')} />
          ) : (
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((stack) => (
                <li key={stack.name}>
                  <StackCard stack={stack} busy={busy.has(stack.name)} onControl={(control) => void run(stack.name, control)} onDelete={() => setDeleting(stack.name)} />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={t('stacks.delete.title', { name: deleting ?? '' })}>
        {deleting !== undefined && <DeleteStack name={deleting} onClose={() => setDeleting(undefined)} onDone={list.reload} />}
      </Modal>
    </>
  )
}
