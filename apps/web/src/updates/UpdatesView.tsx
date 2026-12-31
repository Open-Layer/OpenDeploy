import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { ImageUpdate } from '../api/schema.ts'
import { DownloadIcon, ImagesIcon, RestartIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu } from '../components/ui/Menu.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { containerPath } from '../containers/ContainerCard.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime } from '../lib/format.ts'
import { Link, useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { useUpdating } from './state.tsx'
import { oldOf, targetsOf, type Target } from './updates.ts'

interface RowProps {
  image: ImageUpdate
  targets: readonly Target[]
  onUpdate: (target: Target) => void
  /** Downloads an image that no container uses. */
  onPull?: (() => void) | undefined
}

function Row({ image, targets, onUpdate, onPull }: RowProps) {
  const { t, locale } = useI18n()
  const { to } = useServer()
  const [first] = targets
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-3 border-t border-line px-5 py-3.5">
      <div className="min-w-0 flex-1 basis-60">
        <p className="flex flex-wrap items-center gap-2">
          <span className="min-w-0 font-mono text-xs font-medium wrap-anywhere text-ink">{image.image}</span>
          {image.state !== 'current' && <Badge tone={image.state === 'outdated' ? 'info' : 'neutral'}>{t(`updates.states.${image.state}`)}</Badge>}
        </p>
        <p className="mt-1 text-xs wrap-anywhere text-muted">
          {image.containers.length === 0
            ? t('common.unused')
            : image.containers.map((container, index) => (
                <span key={container.id}>
                  {index > 0 && ', '}
                  <Link to={to(containerPath(container.name))} className={cx('rounded hover:text-accent', container.outdated && 'font-medium text-ink')}>
                    {container.name}
                  </Link>
                </span>
              ))}
        </p>
        {(image.problem !== '' || image.checkedAt !== null) && (
          <p className="mt-1 text-xs text-faint">
            {image.problem !== '' ? (
              t(`updates.problems.${image.problem}`)
            ) : (
              <FactLine>
                {image.state === 'current' && t('updates.states.current')}
                {t('updates.checkedAt', { when: formatDateTime(locale, image.checkedAt ?? '') })}
              </FactLine>
            )}
          </p>
        )}
      </div>
      {targets.length > 1 ? (
        <ActionMenu
          label={t('common.actionsFor', { name: image.image })}
          actions={targets.map((target) => ({ label: t('updates.updateOne', { name: target.name }), icon: <DownloadIcon className="size-4" />, onSelect: () => onUpdate(target) }))}
        >
          <DownloadIcon className="size-[18px]" />
        </ActionMenu>
      ) : first ? (
        <Button size="sm" aria-label={t('updates.updateOne', { name: first.name })} onClick={() => onUpdate(first)}>
          <DownloadIcon className="size-4" />
          {t('updates.submit')}
        </Button>
      ) : (
        onPull && (
          <Button size="sm" onClick={onPull}>
            <DownloadIcon className="size-4" />
            {t('updates.download')}
          </Button>
        )
      )}
    </li>
  )
}

/** The images of the server, with the ones that have a newer one in their registry. */
export function UpdatesView({ onPull }: { onPull: (image: string) => void }) {
  const { t } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  const query = useQuery(
    useCallback(async () => {
      const [images, stacks] = await Promise.all([call('updatesList'), call('stacksList')])
      return { images, stacks }
    }, [call]),
    { refreshMs: 60_000 },
  )
  useRefreshOn('container image', query.reload)
  const updating = useUpdating(query.reload)
  const [filter, setFilter] = useAddressed<'all' | 'old'>('show', 'all', ['all', 'old'])
  const [search, setSearch] = useSearch()
  const [checking, setChecking] = useState(false)

  if (query.error && !query.data) {
    return <DockerUnavailable code={query.error.code} />
  }
  if (!query.data) {
    return <CardSkeleton />
  }
  const { images, stacks } = query.data
  const write = can('resources.write')
  const old = oldOf(images, new Set(stacks.filter((stack) => stack.managed).map((stack) => stack.name)))
  const count = images.filter((image) => image.state === 'outdated').length
  const found = images.filter((image) => matches(search, image.image, ...image.containers.map((container) => container.name)))
  const shown = found.filter((image) => filter === 'all' || image.state === 'outdated')
  const waiting = images.every((image) => image.state === 'waiting')
  const check = async () => {
    setChecking(true)
    try {
      await call('updatesCheck')
    } catch (error) {
      toast.failure(error)
    }
    query.reload()
    setChecking(false)
  }

  return (
    <>
      <div className={cx('mb-4 flex flex-wrap items-center gap-3 text-sm', count > 0 && 'rounded-xl bg-info-soft px-4 py-3 text-info')}>
        <div role="status" className="min-w-0 flex-1 basis-60">
          <p className="font-medium">{waiting ? t('updates.waiting') : count > 0 ? t('updates.count', { count }) : t('updates.none')}</p>
          <p className={cx('text-sm', count === 0 && 'text-muted')}>{t('updates.daily')}</p>
        </div>
        {write && images.length > 0 && (
          <Button size="sm" disabled={checking} onClick={() => void check()}>
            <RestartIcon className={cx('size-4', checking && 'animate-spin')} />
            {t(checking ? 'updates.checking' : 'updates.check')}
          </Button>
        )}
      </div>
      {images.length === 0 ? (
        <Notice icon={<ImagesIcon />} title={t('updates.empty')} body={t('updates.emptyBody')} />
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('updates.search')} />
            <Choices
              label={t('updates.filter')}
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'all', label: t('common.all'), count: found.length },
                { value: 'old', label: t('updates.states.outdated'), count: found.filter((image) => image.state === 'outdated').length },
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
            <Card className="overflow-hidden">
              <ul aria-label={t('updates.title')} className="-mt-px">
                {shown.map((image) => (
                  <Row
                    key={image.image}
                    image={image}
                    targets={write ? targetsOf(image.containers, old).filter((target) => target.kind === 'containers' || can('secrets.read')) : []}
                    onUpdate={updating.open}
                    onPull={write && image.state === 'outdated' && !image.downloaded && image.containers.length === 0 ? () => onPull(image.image) : undefined}
                  />
                ))}
              </ul>
            </Card>
          )}
        </>
      )}
      {updating.dialog}
    </>
  )
}
