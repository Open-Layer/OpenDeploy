import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { HealthCheck, HealthHistory } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { Code, Fact, FactLine, Facts } from '../components/ui/Facts.tsx'
import { Choices } from '../components/ui/Filters.tsx'
import { ModalBody } from '../components/ui/Modal.tsx'
import { CardSkeleton } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatClock, formatDate, formatTook, formatWorked } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { visitProblem } from './alertText.ts'
import { stateOf, stateTones, whilesOf } from './checks.ts'
import { averageOf, roundUp, type Last, type Moment } from './history.ts'
import { HistoryChart, Reading } from './HistoryChart.tsx'
import { useWidth } from './useWidth.ts'

const barHeight = 36

/** The visits of a while are a bar. What failed is at the top of it, in another color. */
function Visits({ history }: { history: HealthHistory }) {
  const { t, locale } = useI18n()
  const [box, width] = useWidth<HTMLDivElement>()
  const whiles = whilesOf(history)
  const each = width / Math.max(whiles.length, 1)
  const bar = Math.max(each - (each > 6 ? 2 : 1), 1)
  const [total, good] = whiles.reduce(([all, well], one) => [all + one.total, well + one.good], [0, 0])
  return (
    <div>
      <div ref={box}>
        <svg role="img" aria-label={t('checks.detail.visits', { good, total })} width={width} height={barHeight} className="block max-w-full">
          {whiles.map((one, index) => {
            const x = index * each
            const failed = one.total === 0 ? 0 : Math.max(((one.total - one.good) / one.total) * barHeight, one.good < one.total ? 6 : 0)
            return (
              <g key={one.at}>
                {one.total === 0 ? (
                  <rect x={x} y={barHeight - 4} width={bar} height={4} rx={1} className="fill-line-strong" />
                ) : (
                  <>
                    {failed < barHeight && <rect x={x} y={failed} width={bar} height={barHeight - failed} rx={1} className="fill-ok" />}
                    {failed > 0 && <rect x={x} y={0} width={bar} height={Math.max(failed - (failed < barHeight ? 1 : 0), 1)} rx={1} className="fill-danger" />}
                  </>
                )}
                {/* The whole height answers to the pointer, and not only the bar. */}
                <rect x={x} y={0} width={each} height={barHeight} fill="transparent">
                  <title>{`${formatClock(locale, one.at)}: ${one.total === 0 ? t('checks.detail.noVisits') : t('checks.detail.visits', { good: one.good, total: one.total })}`}</title>
                </rect>
              </g>
            )
          })}
        </svg>
      </div>
      <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
        {(
          [
            ['bg-ok', 'checks.states.up'],
            ['bg-danger', 'checks.states.down'],
            ['bg-line-strong', 'checks.detail.noVisits'],
          ] as const
        ).map(([color, text]) => (
          <li key={text} className="flex items-center gap-1.5">
            <span className={`size-2 rounded-[2px] ${color}`} />
            {t(text)}
          </li>
        ))}
      </ul>
    </div>
  )
}

/** How long the good visits took. */
function Answers({ history, last }: { history: HealthHistory; last: Last }) {
  const { t, locale } = useI18n()
  const moments: Moment[] = history.points.map((point) => ({ at: Date.parse(point.at), value: point.good > 0 ? point.took : null, high: null }))
  const average = averageOf(moments)
  if (average === undefined) {
    return null
  }
  const write = (value: number) => formatTook(locale, value)
  return (
    <div>
      <p className="text-sm font-medium text-ink">{t('checks.detail.answers')}</p>
      <p className="mt-0.5 mb-3 text-sm text-muted">{t('checks.detail.average', { time: write(average) })}</p>
      <HistoryChart
        label={t('checks.detail.answers')}
        last={last}
        from={Date.parse(history.from)}
        to={Date.parse(history.to)}
        step={history.step * 1000}
        moments={moments}
        top={roundUp(Math.max(...moments.map(({ value }) => value ?? 0), 10))}
        axis={write}
        className="text-accent"
        describe={({ value }) => <Reading label={t('history.average')}>{write(value)}</Reading>}
      />
    </div>
  )
}

/** How a health check went in the last day or month. */
export function CheckDetail({ check }: { check: HealthCheck }) {
  const { t, locale, problem } = useI18n()
  const { call } = useServer()
  const [last, setLast] = useState<'day' | 'month'>('day')
  const { data, error } = useQuery(
    useCallback(async () => ({ last, history: await call('checksHistory', { path: { id: check.id }, query: { last } }) }), [call, check.id, last]),
    { refreshMs: 60_000 },
  )
  const state = stateOf(check)
  const share = check[last]
  return (
    <ModalBody>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Badge tone={stateTones[state]} dot>
          {t(`checks.states.${state}`)}
        </Badge>
        <Choices label={t('history.label')} options={(['day', 'month'] as const).map((value) => ({ value, label: t(`history.lasts.${value}`) }))} value={last} onChange={setLast} />
      </div>
      {!data ? (
        error ? (
          <p className="text-sm text-danger">{problem(error.code)}</p>
        ) : (
          <CardSkeleton />
        )
      ) : (
        <>
          <Visits history={data.history} />
          <Answers history={data.history} last={data.last} />
        </>
      )}
      <Facts>
        <Fact label={t('checks.detail.target')}>
          <Code>{check.target}</Code>
        </Fact>
        {share !== null && <Fact label={t(`checks.detail.${last}`)}>{formatWorked(locale, share)}</Fact>}
        {check.checkedAt && (
          <Fact label={t('checks.detail.last')}>
            <FactLine>
              {formatClock(locale, check.checkedAt)}
              {check.problem === '' ? formatTook(locale, check.took) : visitProblem(t, check.problem, check.answered)}
            </FactLine>
          </Fact>
        )}
        {check.changedAt && <Fact label={t('checks.detail.since')}>{formatClock(locale, check.changedAt)}</Fact>}
        {check.certificateAt && <Fact label={t('checks.detail.certificate')}>{formatDate(locale, check.certificateAt)}</Fact>}
      </Facts>
    </ModalBody>
  )
}
