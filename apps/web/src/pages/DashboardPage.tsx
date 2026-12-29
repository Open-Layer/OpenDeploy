import { useCallback, useState, type ComponentType, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { HostSample, ResourceCounts } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import {
  ActivityIcon,
  ArrowRightIcon,
  ContainersIcon,
  DiskIcon,
  GaugeIcon,
  ImagesIcon,
  MemoryIcon,
  NetworksIcon,
  RestartIcon,
  ServerIcon,
  SystemIcon,
  TerminalIcon,
  VolumesIcon,
} from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Meter, Sparkline, toneOf } from '../components/ui/Chart.tsx'
import { LiveBadge } from '../components/ui/LiveBadge.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton } from '../components/ui/Notice.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatBytes, formatCount, formatDateTime, formatDecimal, formatDuration, formatPercent } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { UsageHistory } from '../monitoring/UsageHistory.tsx'
import { Link, navigate } from '../router/router.tsx'
import { RestartServer, restartTitle } from '../servers/dialogs.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { canRestart, hasTerminal } from '../servers/engine.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { StateBadge } from '../servers/State.tsx'
import { troubleOf } from '../servers/Trouble.tsx'

/** How many samples the charts show: five minutes, one every two seconds. */
const slots = 150

// The cards of the server share a grid of six columns on a wide screen:
// three in the first row, and two in the second one.
const third = 'xl:col-span-2'
const half = 'xl:col-span-3'

function percentOf(part: number, whole: number): number {
  return whole > 0 ? (part / whole) * 100 : 0
}

/** The main figure of a card. */
function Figure({ children }: { children: ReactNode }) {
  return <p className="text-2xl font-semibold tracking-tight text-ink tabular-nums">{children}</p>
}

function Detail({ children }: { children: ReactNode }) {
  return <p className="mt-1 min-h-5 text-[13px] text-muted">{children}</p>
}

/** What a card shows when the server does not report a value. */
function Missing({ measuring }: { measuring: boolean }) {
  const { t } = useI18n()
  return (
    <>
      <Figure>—</Figure>
      <Detail>{t(measuring ? 'dashboard.measuring' : 'dashboard.unavailable')}</Detail>
    </>
  )
}

interface HostCardProps {
  /** The last sample, when there is one. */
  sample: HostSample | undefined
  samples: readonly HostSample[]
}

function CpuCard({ sample, samples }: HostCardProps) {
  const { t, locale } = useI18n()
  const cpu = sample?.cpu
  return (
    <Card role="group" aria-label={t('dashboard.cpu.title')} className={cx(third, 'flex flex-col')}>
      <CardHeader level={3} title={t('dashboard.cpu.title')} icon={<GaugeIcon className="size-[18px]" />} />
      <CardBody className="flex flex-1 flex-col">
        {cpu ? (
          <>
            <Figure>{formatPercent(locale, cpu.percent)}</Figure>
            <Detail>{t('dashboard.cpu.cores', { count: cpu.cores })}</Detail>
          </>
        ) : (
          // The use of the processor is what changed between two samples, so
          // the first one has none.
          <Missing measuring={sample === undefined || samples.length < 2} />
        )}
        <div className="mt-auto pt-4">
          <Sparkline
            className="h-12 w-full text-accent"
            values={samples.map((item) => item.cpu?.percent ?? null)}
            slots={slots}
            label={t('dashboard.cpu.chart')}
          />
        </div>
      </CardBody>
    </Card>
  )
}

function MemoryCard({ sample, samples }: HostCardProps) {
  const { t, locale } = useI18n()
  const memory = sample?.memory
  const percent = memory ? percentOf(memory.used, memory.total) : 0
  return (
    <Card role="group" aria-label={t('dashboard.memory.title')} className={cx(third, 'flex flex-col')}>
      <CardHeader level={3} title={t('dashboard.memory.title')} icon={<MemoryIcon className="size-[18px]" />} />
      <CardBody className="flex flex-1 flex-col">
        {memory ? (
          <>
            <Figure>{formatBytes(locale, memory.used)}</Figure>
            <Detail>
              {t('dashboard.memory.of', { percent: formatPercent(locale, percent), total: formatBytes(locale, memory.total) })}
              {memory.swapUsed > 0 && (
                <>
                  {' · '}
                  {t('dashboard.memory.swap', {
                    used: formatBytes(locale, memory.swapUsed),
                    total: formatBytes(locale, memory.swapTotal),
                  })}
                </>
              )}
            </Detail>
          </>
        ) : (
          <Missing measuring={sample === undefined} />
        )}
        <div className="mt-auto pt-4">
          <Sparkline
            className="h-12 w-full text-info"
            values={samples.map((item) => (item.memory ? percentOf(item.memory.used, item.memory.total) : null))}
            slots={slots}
            label={t('dashboard.memory.chart')}
          />
        </div>
      </CardBody>
    </Card>
  )
}

function StorageCard({ sample }: HostCardProps) {
  const { t, locale } = useI18n()
  const { server } = useServer()
  const storage = sample?.storage
  const percent = storage ? percentOf(storage.used, storage.total) : 0
  return (
    <Card role="group" aria-label={t('dashboard.storage.title')} className={third}>
      <CardHeader level={3} title={t('dashboard.storage.title')} icon={<DiskIcon className="size-[18px]" />} />
      <CardBody>
        {storage ? (
          <>
            <Figure>{formatBytes(locale, storage.used)}</Figure>
            <Detail>
              {t('dashboard.storage.of', { percent: formatPercent(locale, percent), total: formatBytes(locale, storage.total) })}
              {' · '}
              {t('dashboard.storage.free', { free: formatBytes(locale, storage.available) })}
            </Detail>
            <Meter
              className="mt-4"
              percent={percent}
              tone={toneOf(percent)}
              label={t('dashboard.storage.meter')}
              valueText={`${formatBytes(locale, storage.used)} / ${formatBytes(locale, storage.total)}`}
            />
            <p className="mt-3 text-[13px] text-faint">{t(server.local ? 'dashboard.storage.help' : 'dashboard.storage.helpOther')}</p>
          </>
        ) : (
          <Missing measuring={sample === undefined} />
        )}
      </CardBody>
    </Card>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4">
      <dt className="text-[13px] text-muted">{label}</dt>
      <dd className="text-sm font-medium text-ink tabular-nums">{children}</dd>
    </div>
  )
}

/** How long the server has been running, and how busy it is. */
function ActivityCard({ sample }: { sample: HostSample | undefined }) {
  const { t, locale } = useI18n()
  const load = sample?.load
  return (
    <Card role="group" aria-label={t('dashboard.host.title')} className={half}>
      <CardHeader level={3} title={t('dashboard.host.title')} icon={<ActivityIcon className="size-[18px]" />} />
      <CardBody>
        <dl className="flex flex-col gap-2.5">
          <Fact label={t('dashboard.host.uptime')}>
            {sample && sample.uptimeSeconds > 0 ? formatDuration(locale, sample.uptimeSeconds) : '—'}
          </Fact>
          <Fact label={t('dashboard.host.load')}>
            {load ? [load.one, load.five, load.fifteen].map((value) => formatDecimal(locale, value)).join(' · ') : '—'}
          </Fact>
        </dl>
        <p className="mt-3 text-[13px] text-faint">{t('dashboard.host.loadHelp')}</p>
      </CardBody>
    </Card>
  )
}

/** Says whether the panel itself works. */
function PanelCard() {
  const { t, problem } = useI18n()
  const { call } = useServer()
  const health = useQuery(
    useCallback(() => call('metaHealth'), [call]),
    { refreshMs: 10_000 },
  )

  const state = health.loading ? 'checking' : health.error ? 'unhealthy' : 'healthy'
  const tones = { checking: 'neutral', healthy: 'ok', unhealthy: 'danger' } as const
  const detail = {
    checking: '',
    healthy: t('dashboard.panel.healthyDetail'),
    unhealthy: health.error ? problem(health.error.code) : t('dashboard.panel.unhealthyDetail'),
  }[state]

  return (
    <Card role="group" aria-label={t('dashboard.panel.title')} className={cx(half, 'sm:col-span-2')}>
      <CardHeader level={3} title={t('dashboard.panel.title')} icon={<SystemIcon className="size-[18px]" />} />
      <CardBody>
        <div role="status" className="flex flex-col items-start gap-2">
          <Badge tone={tones[state]} dot={state === 'checking' ? 'pulse' : true}>
            {t(`dashboard.panel.${state}`)}
          </Badge>
          <p className="min-h-5 text-sm text-muted">{detail}</p>
        </div>
      </CardBody>
    </Card>
  )
}

/** How the panel is connected to another server. */
function ConnectionCard() {
  const { t, locale } = useI18n()
  const { server } = useServer()
  const trouble = troubleOf(server)
  return (
    <Card role="group" aria-label={t('servers.connection')} className={cx(half, 'sm:col-span-2')}>
      <CardHeader level={3} title={t('servers.connection')} icon={<ServerIcon className="size-[18px]" />} />
      <CardBody>
        <div role="status" className="flex flex-col items-start gap-2">
          <StateBadge server={server} />
          <div className="min-h-5 text-sm text-muted">
            {trouble && server.problem !== '' && <p className="font-medium text-ink">{t(`${trouble}.title`)}</p>}
            {server.state !== 'connecting' && (
              <p>{t(server.state === 'connected' ? 'servers.connectedSince' : 'servers.lostSince', { when: formatDateTime(locale, server.since) })}</p>
            )}
            <p>{[server.address, server.system].filter(Boolean).join(' · ')}</p>
          </div>
        </div>
      </CardBody>
    </Card>
  )
}

interface ResourceCardProps {
  to: string
  title: string
  icon: ComponentType<{ className?: string }>
  count: number
  children?: ReactNode
}

/** How many resources of a kind Docker has. It leads to their section. */
function ResourceCard({ to, title, icon: Icon, count, children }: ResourceCardProps) {
  const { locale } = useI18n()
  return (
    <Link to={to} className="group rounded-xl">
      <Card className="h-full transition-colors group-hover:border-line-strong">
        <CardHeader
          level={3}
          title={title}
          icon={<Icon className="size-[18px]" />}
          aside={<ArrowRightIcon className="size-4 text-faint transition-transform group-hover:translate-x-0.5 group-hover:text-muted" />}
        />
        <CardBody>
          <Figure>{formatCount(locale, count)}</Figure>
          {children && <div className="mt-2.5 flex flex-wrap gap-1.5">{children}</div>}
        </CardBody>
      </Card>
    </Link>
  )
}

function DockerCards({ counts }: { counts: ResourceCounts }) {
  const { t } = useI18n()
  const { to } = useServer()
  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
      <ResourceCard to={to('/containers')} title={t('dashboard.resources.containers')} icon={ContainersIcon} count={counts.containers}>
        {counts.containersRunning > 0 && (
          <Badge tone="ok" dot>
            {t('dashboard.resources.running', { count: counts.containersRunning })}
          </Badge>
        )}
        {counts.containersPaused > 0 && <Badge tone="warn">{t('dashboard.resources.paused', { count: counts.containersPaused })}</Badge>}
        {counts.containersStopped > 0 && <Badge>{t('dashboard.resources.stopped', { count: counts.containersStopped })}</Badge>}
      </ResourceCard>
      <ResourceCard to={to('/images')} title={t('dashboard.resources.images')} icon={ImagesIcon} count={counts.images} />
      <ResourceCard to={to('/volumes')} title={t('dashboard.resources.volumes')} icon={VolumesIcon} count={counts.volumes} />
      <ResourceCard to={to('/networks')} title={t('dashboard.resources.networks')} icon={NetworksIcon} count={counts.networks} />
    </div>
  )
}

/** The heading of a part of the page. Its id names the part for a screen reader. */
function SectionTitle({ id, children, aside }: { id: string; children: ReactNode; aside?: ReactNode }) {
  return (
    <div className="mb-3 flex min-h-6 items-center gap-3">
      <h2 id={id} className="text-sm font-semibold text-ink">
        {children}
      </h2>
      {aside}
    </div>
  )
}

/** What an administrator does with the server itself. */
function ServerActions({ onRestart }: { onRestart: () => void }) {
  const { t } = useI18n()
  const { can, server, to } = useServer()
  const [restarting, setRestarting] = useState(false)
  const close = () => setRestarting(false)
  return (
    <>
      {can('host.access') && server.state === 'connected' && hasTerminal(server) && (
        <Button onClick={() => navigate(to('/terminal'))}>
          <TerminalIcon className="size-4" />
          {t('containers.terminal.connect')}
        </Button>
      )}
      {can('servers.manage') && canRestart(server) && (
        <Button onClick={() => setRestarting(true)}>
          <RestartIcon className="size-4" />
          {t('servers.restart.action')}
        </Button>
      )}
      <Modal open={restarting} onClose={close} title={restartTitle(t, server)}>
        <RestartServer server={server} onClose={close} onDone={onRestart} />
      </Modal>
    </>
  )
}

export function DashboardPage() {
  const { t } = useI18n()
  const { call, can, id, server, name, several } = useServer()
  usePageTitle(t('dashboard.title'))

  const [samples, setSamples] = useState<HostSample[]>([])
  const stream = useStream('systemMetrics', {
    server: id,
    onEvent: (sample) =>
      setSamples((current) => {
        // A stream that connects again sends samples that the page has.
        const last = current.at(-1)
        if (last && Date.parse(sample.at) <= Date.parse(last.at)) {
          return current
        }
        return [...current.slice(-(slots - 1)), sample]
      }),
  })
  // The counts of Docker, and the state of the server while the stream has
  // not sent it.
  const overview = useQuery(
    useCallback(() => call('systemOverview'), [call]),
    { refreshMs: 10_000 },
  )
  useRefreshOn('container image volume network', overview.reload)
  const sample = samples.at(-1) ?? overview.data?.host

  return (
    <>
      <PageHeader title={several ? name : t('dashboard.title')} subtitle={t('dashboard.subtitle')} actions={<ServerActions onRestart={overview.reload} />} />

      <section aria-labelledby="dashboard-server" className="mb-8">
        <SectionTitle id="dashboard-server" aside={<LiveBadge stream={stream} />}>
          {t('dashboard.server')}
        </SectionTitle>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-6">
          <CpuCard sample={sample} samples={samples} />
          <MemoryCard sample={sample} samples={samples} />
          <StorageCard sample={sample} samples={samples} />
          <ActivityCard sample={sample} />
          {server.local ? <PanelCard /> : <ConnectionCard />}
        </div>
      </section>

      <section aria-labelledby="dashboard-docker">
        <SectionTitle id="dashboard-docker">{t('dashboard.docker')}</SectionTitle>
        {overview.data?.resources ? (
          <DockerCards counts={overview.data.resources} />
        ) : overview.loading ? (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <CardSkeleton />
            <CardSkeleton />
            <CardSkeleton />
            <CardSkeleton />
          </div>
        ) : (
          <DockerUnavailable code={overview.data ? 'engine.unavailable' : (overview.error?.code ?? 'unknown')} />
        )}
      </section>

      {can('resources.read') && (
        <div className="mt-8">
          <UsageHistory />
        </div>
      )}
    </>
  )
}
