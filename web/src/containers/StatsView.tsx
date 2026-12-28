import { useState, type ReactNode } from 'react'
import type { ContainerUsage } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import { ActivityIcon, DiskIcon, GaugeIcon, MemoryIcon, NetworksIcon } from '../components/icons.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Sparkline } from '../components/ui/Chart.tsx'
import { LiveBadge } from '../components/ui/LiveBadge.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatCount, formatPercent } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** How many samples the charts show: two minutes, one each second. */
const slots = 120

type Counter = 'networkReceived' | 'networkSent' | 'blockRead' | 'blockWritten'

/** How much a counter grew each second, between each sample and the one before. */
function ratesOf(samples: readonly ContainerUsage[], field: Counter): (number | null)[] {
  return samples.map((sample, index) => {
    const before = samples[index - 1]
    if (!before) {
      return null
    }
    const seconds = (Date.parse(sample.time) - Date.parse(before.time)) / 1000
    const grown = sample[field] - before[field]
    return seconds > 0 && grown >= 0 ? grown / seconds : null
  })
}

/** The top of a chart: a little over its highest value, so the line is never flat against it. */
function topOf(values: readonly (number | null)[], least: number): number {
  return Math.max(least, ...values.map((value) => (value ?? 0) * 1.15))
}

function StatCard({ title, icon, children }: { title: string; icon: ReactNode; children: ReactNode }) {
  return (
    <Card role="group" aria-label={title} className="flex flex-col">
      <CardHeader title={title} icon={icon} />
      <CardBody className="flex flex-1 flex-col">{children}</CardBody>
    </Card>
  )
}

function Rate({ label, values, total }: { label: string; values: (number | null)[]; total: number }) {
  const { t, locale } = useI18n()
  const now = values.at(-1)
  return (
    <div>
      <div className="flex items-baseline justify-between gap-3">
        <p className="text-[13px] text-muted">{label}</p>
        <p className="text-sm font-medium text-ink tabular-nums">
          {now === null || now === undefined ? '—' : t('containers.stats.perSecond', { size: formatBytes(locale, now) })}
        </p>
      </div>
      <Sparkline className="mt-1.5 h-9 w-full text-accent" values={values} slots={slots} max={topOf(values, 1024)} label={label} />
      <p className="mt-1 text-xs text-faint tabular-nums">{t('containers.stats.total', { size: formatBytes(locale, total) })}</p>
    </div>
  )
}

interface StatsViewProps {
  id: string
  /** Changes each time that the container starts. */
  run: string
}

/** The use of resources of a container while it runs. */
export function StatsView({ id, run }: StatsViewProps) {
  const { t, locale } = useI18n()
  const { id: server } = useServer()
  const [samples, setSamples] = useState<ContainerUsage[]>([])
  const stream = useStream('containersStats', {
    server,
    restart: run,
    input: () => ({ path: { id } }),
    onEvent: (sample) => setSamples((current) => [...current.slice(-(slots - 1)), sample]),
  })
  const last = samples.at(-1)
  const cpu = samples.map((sample) => sample.cpuPercent)
  const memory = samples.map((sample) => sample.memoryBytes)
  const share = last && last.memoryLimit > 0 ? (last.memoryBytes / last.memoryLimit) * 100 : 0

  return (
    <div>
      <div className="mb-3 flex min-h-6 items-center">
        <LiveBadge stream={stream} />
      </div>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <StatCard title={t('containers.stats.cpu')} icon={<GaugeIcon className="size-[18px]" />}>
          <p className="text-2xl font-semibold tracking-tight text-ink tabular-nums">{last ? formatPercent(locale, last.cpuPercent) : '—'}</p>
          <p className="mt-1 min-h-5 text-[13px] text-muted">
            {last ? t('containers.stats.cpuHelp', { count: last.cpus }) : t('dashboard.measuring')}
          </p>
          <Sparkline className="mt-auto h-14 w-full pt-3 text-accent" values={cpu} slots={slots} max={topOf(cpu, 10)} label={t('containers.stats.cpuChart')} />
        </StatCard>
        <StatCard title={t('containers.stats.memory')} icon={<MemoryIcon className="size-[18px]" />}>
          <p className="text-2xl font-semibold tracking-tight text-ink tabular-nums">{last ? formatBytes(locale, last.memoryBytes) : '—'}</p>
          <p className="mt-1 min-h-5 text-[13px] text-muted">
            {last
              ? t('containers.stats.memoryOf', { percent: formatPercent(locale, share), limit: formatBytes(locale, last.memoryLimit) })
              : t('dashboard.measuring')}
          </p>
          <Sparkline
            className="mt-auto h-14 w-full pt-3 text-info"
            values={memory}
            slots={slots}
            max={topOf(memory, 1024 * 1024)}
            label={t('containers.stats.memoryChart')}
          />
        </StatCard>
        <StatCard title={t('containers.stats.network')} icon={<NetworksIcon className="size-[18px]" />}>
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            <Rate label={t('containers.stats.received')} values={ratesOf(samples, 'networkReceived')} total={last?.networkReceived ?? 0} />
            <Rate label={t('containers.stats.sent')} values={ratesOf(samples, 'networkSent')} total={last?.networkSent ?? 0} />
          </div>
        </StatCard>
        <StatCard title={t('containers.stats.disk')} icon={<DiskIcon className="size-[18px]" />}>
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            <Rate label={t('containers.stats.read')} values={ratesOf(samples, 'blockRead')} total={last?.blockRead ?? 0} />
            <Rate label={t('containers.stats.written')} values={ratesOf(samples, 'blockWritten')} total={last?.blockWritten ?? 0} />
          </div>
        </StatCard>
      </div>
      <p className="mt-4 flex items-center gap-2 text-[13px] text-muted">
        <ActivityIcon className="size-4 text-faint" />
        {t('containers.stats.processes', { count: last ? formatCount(locale, last.processes) : '—' })}
      </p>
    </div>
  )
}
