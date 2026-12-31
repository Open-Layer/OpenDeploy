import { useCallback, useId, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { UsageHistory as History, UsageHistoryPoint } from '../api/schema.ts'
import { DiskIcon, GaugeIcon, MemoryIcon } from '../components/icons.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { Choices } from '../components/ui/Filters.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatClock, formatPercent } from '../lib/format.ts'
import { useAddressed } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { averageOf, highestOf, lasts, roundUp, roundUpBytes, type Last, type Moment } from './history.ts'
import { HistoryChart, Reading } from './HistoryChart.tsx'

interface MeasureProps {
  title: string
  icon: ReactNode
  /** The name of the chart, for a screen reader. */
  label: string
  history: History & { last: Last }
  read: (point: UsageHistoryPoint) => { value: number | null; high: number | null }
  /** Where the axis ends, from the highest value. */
  top: (highest: number) => number
  axis: (value: number) => string
  write: (value: number) => string
  className: string
}

/** One measure of a history. Each one has its own axis. */
function Measure({ title, icon, label, history, read, top, axis, write, className }: MeasureProps) {
  const { t, locale } = useI18n()
  const moments: Moment[] = history.points.map((point) => ({ at: Date.parse(point.at), ...read(point) }))
  const highest = highestOf(moments)
  const average = averageOf(moments)
  return (
    <Card role="group" aria-label={title}>
      <CardHeader level={3} title={title} icon={icon} />
      <CardBody>
        <p className="mb-3 min-h-5 text-sm text-muted">
          {highest && average !== undefined ? (
            <FactLine>
              {t('history.averageOf', { value: write(average) })}
              {t('history.highestOf', { value: write(highest.value), when: formatClock(locale, highest.at) })}
            </FactLine>
          ) : (
            t('history.missing')
          )}
        </p>
        <HistoryChart
          label={label}
          last={history.last}
          from={Date.parse(history.from)}
          to={Date.parse(history.to)}
          step={history.step * 1000}
          moments={moments}
          top={top(highest?.value ?? 0)}
          axis={axis}
          className={className}
          describe={({ value, high }) => (
            <>
              <Reading label={t('history.average')}>{write(value)}</Reading>
              {high !== null && high !== value && <Reading label={t('history.highest')}>{write(high)}</Reading>}
            </>
          )}
        />
      </CardBody>
    </Card>
  )
}

/** How much a server used, or one of its containers. */
export function UsageHistory({ container }: { container?: string }) {
  const { t, locale } = useI18n()
  const { call } = useServer()
  const heading = useId()
  const [last, setLast] = useAddressed<Last>('last', 'day', lasts)
  // What the page has can be of another choice while the new one loads, so it says which one it is of.
  const history = useQuery(
    useCallback(async () => ({ last, ...(await call('serversUsage', { query: { last, ...(container !== undefined && { container }) } })) }), [call, last, container]),
    { refreshMs: 60_000 },
  )
  const { data } = history
  const percent = (value: number) => formatPercent(locale, value)
  const bytes = (value: number) => formatBytes(locale, value)
  /** A part of a whole that has a size, as "42% (3.4 GiB)". */
  const partOf = (total: number) => (value: number) => `${percent(value)} (${bytes((value * total) / 100)})`
  const share = (value: number | null, total: number) => (value === null || total === 0 ? null : (value / total) * 100)

  return (
    <section aria-labelledby={heading}>
      <div className="mb-3 flex min-h-6 flex-wrap items-center justify-between gap-3">
        <h2 id={heading} className="text-sm font-semibold text-ink">
          {t('history.title')}
        </h2>
        <Choices label={t('history.label')} options={lasts.map((value) => ({ value, label: t(`history.lasts.${value}`) }))} value={last} onChange={setLast} />
      </div>
      {!data ? (
        history.error ? (
          <LoadError error={history.error} onRetry={history.reload} />
        ) : (
          <CardSkeleton />
        )
      ) : data.points.length === 0 ? (
        <Card className="px-5 py-8 text-center text-sm text-muted">{t(container === undefined ? 'history.empty' : 'history.emptyContainer')}</Card>
      ) : (
        <>
          <div className={container === undefined ? 'grid grid-cols-1 gap-4 xl:grid-cols-3' : 'grid grid-cols-1 gap-4 xl:grid-cols-2'}>
            <Measure
              title={t('history.cpu')}
              icon={<GaugeIcon className="size-[18px]" />}
              label={t('history.cpuChart')}
              history={data}
              read={({ cpu, cpuMax }) => ({ value: cpu, high: cpuMax })}
              top={(highest) => (container === undefined ? 100 : Math.max(roundUp(highest), 1))}
              axis={percent}
              write={percent}
              className="text-accent"
            />
            {container === undefined ? (
              <>
                <Measure
                  title={t('history.memory')}
                  icon={<MemoryIcon className="size-[18px]" />}
                  label={t('history.memoryChart')}
                  history={data}
                  read={({ memory, memoryMax }) => ({ value: share(memory, data.memoryTotal), high: share(memoryMax, data.memoryTotal) })}
                  top={() => 100}
                  axis={percent}
                  write={partOf(data.memoryTotal)}
                  className="text-info"
                />
                <Measure
                  title={t('history.disk')}
                  icon={<DiskIcon className="size-[18px]" />}
                  label={t('history.diskChart')}
                  history={data}
                  read={({ disk }) => ({ value: share(disk, data.diskTotal), high: null })}
                  top={() => 100}
                  axis={percent}
                  write={partOf(data.diskTotal)}
                  className="text-accent"
                />
              </>
            ) : (
              <Measure
                title={t('history.memory')}
                icon={<MemoryIcon className="size-[18px]" />}
                label={t('history.memoryChart')}
                history={data}
                read={({ memory, memoryMax }) => ({ value: memory, high: memoryMax })}
                top={(highest) => roundUpBytes(Math.max(highest, 1024 * 1024))}
                axis={bytes}
                write={bytes}
                className="text-info"
              />
            )}
          </div>
        </>
      )}
    </section>
  )
}
