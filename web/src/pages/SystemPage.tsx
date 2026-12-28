import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { DiskUsage, EngineEvent, EngineInfo, PruneReport, PruneRequest } from '../api/schema.ts'
import { ActivityIcon, AlertIcon, BroomIcon, CheckIcon, DiskIcon, RefreshIcon, ServerIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Code, Fact, Facts } from '../components/ui/Facts.tsx'
import { CheckField, FormError, SelectField } from '../components/ui/Field.tsx'
import { LiveBadge } from '../components/ui/LiveBadge.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton } from '../components/ui/Notice.tsx'
import { isCommand, useEngineEvents } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatBytes, formatCount, formatMoment } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

/**
 * Writes a security option of Docker, which comes as
 * "name=seccomp,profile=builtin", as "seccomp (builtin)".
 */
function securityOption(option: string): string {
  const parts = new Map(
    option.split(',').map((part) => {
      const [key = '', ...value] = part.split('=')
      return [key, value.join('=')] as const
    }),
  )
  const name = parts.get('name')
  if (!name) {
    return option
  }
  const profile = parts.get('profile')
  return profile ? `${name} (${profile})` : name
}

/** What Docker Engine is, and the server that it runs on. */
function EngineCard({ info }: { info: EngineInfo }) {
  const { t, locale } = useI18n()
  const list = (values: readonly string[]) => (values.length > 0 ? values.join(', ') : '—')
  const text = (value: string) => (value === '' ? '—' : value)
  const title = t('system.engine.title', { engine: info.engine === 'podman' ? 'Podman' : 'Docker Engine' })
  return (
    <Card role="group" aria-label={title}>
      <CardHeader title={title} icon={<ServerIcon className="size-[18px]" />} />
      <CardBody>
        {info.warnings.length > 0 && (
          <div className="mb-4 flex items-start gap-2.5 rounded-lg bg-warn-soft px-3 py-2.5 text-[13px] text-warn">
            <AlertIcon className="mt-px size-4 shrink-0" />
            <div className="min-w-0">
              <p className="font-medium">{t('system.engine.warnings')}</p>
              <ul className="mt-1 flex flex-col gap-1">
                {info.warnings.map((warning) => (
                  <li key={warning} className="break-words">
                    {warning}
                  </li>
                ))}
              </ul>
            </div>
          </div>
        )}
        <Facts>
          <Fact label={t('system.engine.version')}>{text(info.version)}</Fact>
          <Fact label={t('system.engine.api')}>{t('system.engine.apiValue', { version: info.apiVersion, min: info.minApiVersion })}</Fact>
          <Fact label={t('system.engine.components')}>
            {list(info.components.filter((item) => item.name !== 'Engine').map((item) => `${item.name} ${item.version}`))}
          </Fact>
          {info.rootless && <Fact label={t('system.engine.rootless')}>{t('system.engine.rootlessValue')}</Fact>}
          <Fact label={t('system.engine.host')}>{text(info.name)}</Fact>
          <Fact label={t('system.engine.os')}>{text(info.operatingSystem)}</Fact>
          <Fact label={t('system.engine.kernel')}>{text(info.kernelVersion)}</Fact>
          <Fact label={t('system.engine.architecture')}>{text(info.architecture)}</Fact>
          <Fact label={t('system.engine.cpus')}>{formatCount(locale, info.cpus)}</Fact>
          <Fact label={t('system.engine.memory')}>{formatBytes(locale, info.memoryBytes)}</Fact>
          <Fact label={t('system.engine.storageDriver')}>{text(info.storageDriver)}</Fact>
          <Fact label={t('system.engine.loggingDriver')}>{text(info.loggingDriver)}</Fact>
          <Fact label={t('system.engine.cgroup')}>
            {info.cgroupVersion === '' ? '—' : t('system.engine.cgroupValue', { version: info.cgroupVersion, driver: info.cgroupDriver })}
          </Fact>
          <Fact label={t('system.engine.runtimes')}>
            {list(info.runtimes.map((name) => (name === info.defaultRuntime ? t('system.engine.defaultRuntime', { name }) : name)))}
          </Fact>
          <Fact label={t('system.engine.firewall')}>{text(info.firewallBackend)}</Fact>
          <Fact label={t('system.engine.rootDir')}>
            <Code>{text(info.rootDir)}</Code>
          </Fact>
          <Fact label={t('system.engine.security')}>{list(info.securityOptions.map(securityOption))}</Fact>
          <Fact label={t('system.engine.liveRestore')}>{t(info.liveRestore ? 'system.engine.on' : 'system.engine.off')}</Fact>
          <Fact label={t('system.engine.experimental')}>{t(info.experimental ? 'system.engine.on' : 'system.engine.off')}</Fact>
        </Facts>
      </CardBody>
    </Card>
  )
}

const usageKinds = ['images', 'containers', 'volumes', 'buildCache'] as const
// Podman keeps no cache apart from its images.
const podmanKinds = ['images', 'containers', 'volumes'] as const

interface UsageRowProps {
  label: string
  /** How many there are and how many are in use. The total has none. */
  counts?: { count: number; active: number }
  size: number
  reclaimable: number
  strong?: boolean
}

function UsageRow({ label, counts, size, reclaimable, strong = false }: UsageRowProps) {
  const { t, locale } = useI18n()
  return (
    <div className="flex items-start justify-between gap-4 py-2.5">
      <div className="min-w-0">
        <p className={cx('text-sm text-ink', strong && 'font-semibold')}>{label}</p>
        {counts && (
          <p className="text-[13px] text-muted">
            {t('system.usage.inUse', { count: formatCount(locale, counts.count), active: formatCount(locale, counts.active) })}
          </p>
        )}
      </div>
      <div className="shrink-0 text-right">
        <p className={cx('text-sm text-ink tabular-nums', strong ? 'font-semibold' : 'font-medium')}>{formatBytes(locale, size)}</p>
        {reclaimable > 0 && (
          <p className="text-[13px] text-muted tabular-nums">{t('system.usage.reclaimable', { size: formatBytes(locale, reclaimable) })}</p>
        )}
      </div>
    </div>
  )
}

interface UsageCardProps {
  usage: DiskUsage | undefined
  error: ApiError | undefined
  onRefresh: () => void
}

/** The space that the resources of Docker use. */
function UsageCard({ usage, error, onRefresh }: UsageCardProps) {
  const { t, problem } = useI18n()
  const kinds = useServer().server.engine === 'podman' ? podmanKinds : usageKinds
  const sum = (field: 'size' | 'reclaimable') => (usage ? kinds.reduce((total, kind) => total + usage[kind][field], 0) : 0)
  return (
    <Card role="group" aria-label={t('system.usage.title')}>
      <CardHeader
        title={t('system.usage.title')}
        icon={<DiskIcon className="size-[18px]" />}
        aside={
          <IconButton label={t('system.usage.refresh')} onClick={onRefresh} className="-mr-2">
            <RefreshIcon className="size-4" />
          </IconButton>
        }
      />
      <CardBody className="px-5 pt-1 pb-3">
        {usage ? (
          <div className="divide-y divide-line">
            {kinds.map((kind) => (
              <UsageRow
                key={kind}
                label={t(`system.usage.${kind}`)}
                counts={usage[kind]}
                size={usage[kind].size}
                reclaimable={usage[kind].reclaimable}
              />
            ))}
            <UsageRow label={t('system.usage.total')} size={sum('size')} reclaimable={sum('reclaimable')} strong />
          </div>
        ) : error ? (
          <p role="alert" className="py-4 text-sm text-danger">
            {problem(error.code)}
          </p>
        ) : (
          <p className="py-4 text-sm text-muted">{t('common.loading')}</p>
        )}
      </CardBody>
    </Card>
  )
}

/** How many events the page shows. */
const shownEvents = 200

/** What an event happened to: its name, or the start of its identifier. */
function subjectOf(event: EngineEvent): string {
  // The identifier of an image is its name, and the one of the rest is a
  // long number.
  return event.name || (/^[0-9a-f]{64}$/.test(event.id) ? event.id.slice(0, 12) : event.id)
}

/** What happens in Docker, as it happens. */
function EventsCard() {
  const { t, locale, name } = useI18n()
  const { rows, stream } = useEngineEvents()
  const [commands, setCommands] = useState(false)
  const commandsId = useId()

  const shown = (commands ? rows : rows.filter((row) => !isCommand(row))).slice(0, shownEvents)

  return (
    <Card role="group" aria-label={t('system.events.title')}>
      <CardHeader
        title={t('system.events.title')}
        icon={<ActivityIcon className="size-[18px]" />}
        aside={
          <div className="flex items-center gap-3 sm:gap-4">
            <LiveBadge stream={stream} />
            <label htmlFor={commandsId} className="flex cursor-pointer items-center gap-2 text-[13px] text-muted" title={t('system.events.commandsHelp')}>
              <input
                id={commandsId}
                type="checkbox"
                checked={commands}
                onChange={(event) => setCommands(event.target.checked)}
                className="size-4 cursor-pointer accent-accent"
              />
              {t('system.events.commands')}
            </label>
          </div>
        }
      />
      {shown.length === 0 ? (
        <CardBody>
          <p className="py-6 text-center text-sm text-muted">
            {stream.error?.code === 'docker.unavailable' ? t('system.events.waiting') : t('system.events.empty')}
          </p>
        </CardBody>
      ) : (
        <ul className="mt-3 max-h-[28rem] divide-y divide-line overflow-y-auto border-t border-line">
          {shown.map((row) => (
            <li key={row.key} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-5 py-2.5">
              <time dateTime={row.time} className="min-w-[4.25rem] shrink-0 text-[13px] text-muted tabular-nums">
                {formatMoment(locale, row.time)}
              </time>
              <span className="shrink-0 sm:w-28">
                <Badge>{name('system.events.types', row.type)}</Badge>
              </span>
              <p className="min-w-0 basis-full truncate text-sm sm:flex-1 sm:basis-0">
                {/* Some events are about nothing with a name, as a cleanup. */}
                {subjectOf(row) !== '' && (
                  <>
                    <span className="font-mono text-[13px] text-ink">{subjectOf(row)}</span>
                    <span className="text-faint"> · </span>
                  </>
                )}
                <span className="text-muted">{name('system.events.actions', row.action)}</span>
                {row.exitCode !== '' && <span className="text-faint"> · {t('system.events.exitCode', { code: row.exitCode })}</span>}
              </p>
              {row.image !== '' && <span className="max-w-full truncate font-mono text-[13px] text-faint">{row.image}</span>}
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

type ImagePrune = '' | 'dangling' | 'unused'

interface PruneDialogProps {
  usage: DiskUsage | undefined
  onClose: () => void
  /** Called after a cleanup, to measure the disk again. */
  onDone: () => void
}

function PruneDialog({ usage, onClose, onDone }: PruneDialogProps) {
  const { t, locale, problem } = useI18n()
  const { call, server } = useServer()
  const [containers, setContainers] = useState(false)
  const [networks, setNetworks] = useState(false)
  const [images, setImages] = useState<ImagePrune>('')
  const [buildCache, setBuildCache] = useState(false)
  const [volumes, setVolumes] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [report, setReport] = useState<PruneReport>()

  const chosen = containers || networks || volumes || buildCache || images !== ''
  const frees = (bytes: number | undefined) => (bytes ? t('system.prune.frees', { size: formatBytes(locale, bytes) }) : undefined)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError(undefined)
    const request: PruneRequest = { containers, networks, volumes, buildCache }
    if (images !== '') {
      request.images = images
    }
    try {
      setReport(await call('systemPrune', { body: request }))
      onDone()
    } catch (reason) {
      setError(problem(reason instanceof ApiError ? reason.code : 'unknown'))
      setBusy(false)
    }
  }

  if (report) {
    const kinds = ['containers', 'networks', 'volumes', 'images', 'buildCache'] as const
    const deleted = kinds.filter((kind) => report[kind] > 0)
    return (
      <>
        <ModalBody>
          <div role="status" className="flex items-start gap-3">
            <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-full bg-ok-soft text-ok">
              <CheckIcon className="size-[18px]" />
            </span>
            <div className="min-w-0">
              <p className="text-sm font-medium text-ink">{t('system.prune.doneTitle')}</p>
              {deleted.length === 0 ? (
                <p className="mt-1 text-sm text-muted">{t('system.prune.nothing')}</p>
              ) : (
                <>
                  <ul className="mt-1.5 flex flex-col gap-1 text-sm text-muted">
                    {deleted.map((kind) => (
                      <li key={kind}>{t(`system.prune.deleted.${kind}`, { count: report[kind] })}</li>
                    ))}
                  </ul>
                  <p className="mt-2 text-sm text-ink">{t('system.prune.freed', { size: formatBytes(locale, report.spaceReclaimed) })}</p>
                </>
              )}
            </div>
          </div>
        </ModalBody>
        <ModalFooter>
          <Button variant="primary" onClick={onClose}>
            {t('common.close')}
          </Button>
        </ModalFooter>
      </>
    )
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <p className="text-sm text-muted">{t('system.prune.body')}</p>
        <FormError message={error} />
        <CheckField
          label={t('system.prune.containers')}
          help={frees(usage?.containers.reclaimable)}
          checked={containers}
          onChange={(event) => setContainers(event.target.checked)}
        />
        <CheckField label={t('system.prune.networks')} checked={networks} onChange={(event) => setNetworks(event.target.checked)} />
        {server.engine !== 'podman' && (
          <CheckField
            label={t('system.prune.buildCache')}
            help={frees(usage?.buildCache.reclaimable)}
            checked={buildCache}
            onChange={(event) => setBuildCache(event.target.checked)}
          />
        )}
        <CheckField
          label={t('system.prune.volumes')}
          help={
            <>
              <span className="text-danger">{t('system.prune.volumesWarning')}</span> {frees(usage?.volumes.reclaimable)}
            </>
          }
          checked={volumes}
          onChange={(event) => setVolumes(event.target.checked)}
        />
        <SelectField<ImagePrune>
          label={t('system.prune.images')}
          value={images}
          onChange={setImages}
          help={images === 'unused' ? frees(usage?.images.reclaimable) : undefined}
          options={[
            { value: '', label: t('system.prune.imagesNone') },
            { value: 'dangling', label: t('system.prune.imagesDangling') },
            { value: 'unused', label: t('system.prune.imagesUnused') },
          ]}
        />
        <p className="text-[13px] text-muted">{t('system.prune.warning')}</p>
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose} disabled={busy}>
          {t('common.cancel')}
        </Button>
        <Button type="submit" variant="danger" disabled={!chosen || busy}>
          {busy ? t('system.prune.submitting') : t('system.prune.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function SystemPage() {
  const { t } = useI18n()
  const { can, call } = useServer()
  usePageTitle(t('system.title'))
  const [pruning, setPruning] = useState(false)

  // The information asks again from time to time, so the page comes back by
  // itself when Docker does.
  const info = useQuery(
    useCallback(() => call('systemInfo'), [call]),
    { refreshMs: 15_000 },
  )
  const usage = useQuery(useCallback(() => call('systemDiskUsage'), [call]))

  // Docker came back: measure the disk again, because that did not retry.
  const available = info.error === undefined && info.data !== undefined
  const reloadUsage = usage.reload
  const wasAvailable = useRef(available)
  useEffect(() => {
    if (available && !wasAvailable.current) {
      reloadUsage()
    }
    wasAvailable.current = available
  }, [available, reloadUsage])

  return (
    <>
      <PageHeader
        title={t('system.title')}
        subtitle={t('system.subtitle')}
        actions={
          can('system.prune') &&
          available && (
            <Button onClick={() => setPruning(true)}>
              <BroomIcon className="size-4" />
              {t('system.prune.open')}
            </Button>
          )
        }
      />
      {info.error ? (
        <DockerUnavailable code={info.error.code} />
      ) : !info.data ? (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
            <EngineCard info={info.data} />
            <UsageCard usage={usage.data} error={usage.error} onRefresh={usage.reload} />
          </div>
          <EventsCard />
        </div>
      )}
      <Modal open={pruning} onClose={() => setPruning(false)} title={t('system.prune.title')}>
        <PruneDialog usage={usage.data} onClose={() => setPruning(false)} onDone={usage.reload} />
      </Modal>
    </>
  )
}
