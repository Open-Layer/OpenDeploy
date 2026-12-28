import { useId, useState, type PointerEvent, type ReactNode } from 'react'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatClock, formatDay } from '../lib/format.ts'
import { closestTo, runsOf, ticksOf, type Last, type Measured, type Moment } from './history.ts'
import { useWidth } from './useWidth.ts'

const plotHeight = 132
/** The room over the line, and the one for the names under it. */
const above = 8
const below = 22

/** How far from a moment, in pixels, the pointer still reads it. */
const reach = 24

interface HistoryChartProps {
  /** What the chart shows, for a screen reader. */
  label: string
  /** How long it is, which decides the names under it. */
  last: Last
  from: number
  to: number
  /** The time of each moment, in milliseconds. */
  step: number
  moments: readonly Moment[]
  /** The value where the axis ends. */
  top: number
  /** Writes a value of the axis. */
  axis: (value: number) => string
  /** Writes what a moment has. */
  describe: (moment: Measured) => ReactNode
  /** The class with the color of the line. */
  className: string
}

/**
 * A line of how something was. The line is the average of each moment, and its
 * shade reaches the highest. What the pointer is on says its values.
 */
export function HistoryChart({ label, last, from, to, step, moments, top, axis, describe, className }: HistoryChartProps) {
  const { locale } = useI18n()
  const [box, width] = useWidth<HTMLDivElement>()
  const [at, setAt] = useState<number>()
  const clip = useId()

  const marks = [top, top / 2, 0].map((value) => ({ value, text: axis(value) }))
  // The names of the axis need room for the longest one.
  const left = Math.max(...marks.map(({ text }) => text.length)) * 7.2 + 10
  const plot = Math.max(width - left, 1)
  const x = (moment: number) => left + ((moment - from) / (to - from)) * plot
  const y = (value: number) => above + (1 - Math.min(Math.max(value, 0), top) / top) * plotHeight
  const number = (value: number) => Number(value.toFixed(1))
  const pathOf = (points: readonly [number, number][]) => points.map(([px, py], index) => `${index === 0 ? 'M' : 'L'}${number(px)} ${number(py)}`).join('')

  const runs = width === 0 ? [] : runsOf(moments, step)
  // One moment alone is a point, which a line cannot show: draw it as a short one.
  const line = runs.map((run) => pathOf(run.length === 1 && run[0] ? [[x(run[0].at) - 1, y(run[0].value)], [x(run[0].at) + 1, y(run[0].value)]] : run.map((moment) => [x(moment.at), y(moment.value)]))).join('')
  const shade = runs
    .map((run) => `${pathOf([...run.map((moment): [number, number] => [x(moment.at), y(moment.high ?? moment.value)]), ...run.toReversed().map((moment): [number, number] => [x(moment.at), y(moment.value)])])}Z`)
    .join('')

  const closest = at === undefined ? undefined : closestTo(moments, at)
  const pointed = closest && at !== undefined && Math.abs(x(closest.at) - x(at)) <= reach ? closest : undefined
  const point = (event: PointerEvent<HTMLDivElement>) => {
    const px = event.clientX - event.currentTarget.getBoundingClientRect().left
    setAt(from + ((px - left) / plot) * (to - from))
  }

  return (
    <div ref={box} className="relative touch-pan-y select-none" onPointerMove={point} onPointerDown={point} onPointerLeave={() => setAt(undefined)}>
      <svg role="img" aria-label={label} width={width} height={above + plotHeight + below} className="block max-w-full">
        <clipPath id={clip}>
          <rect x={left} y={0} width={plot} height={above + plotHeight + 1} />
        </clipPath>
        {marks.map(({ value, text }) => (
          <g key={value}>
            <path d={`M${left} ${number(y(value))}H${width}`} className="stroke-line" strokeWidth={1} fill="none" />
            <text x={left - 8} y={y(value)} textAnchor="end" dominantBaseline="middle" className="fill-muted text-[11px] tabular-nums">
              {text}
            </text>
          </g>
        ))}
        {ticksOf(from, to, last, plot < 330).map((tick) => {
          const px = x(tick)
          // A name next to the end of the chart stays inside it.
          const anchor = px > width - 26 ? 'end' : px < left + 26 ? 'start' : 'middle'
          return (
            <text key={tick} x={anchor === 'end' ? width : anchor === 'start' ? left : px} y={above + plotHeight + 16} textAnchor={anchor} className="fill-muted text-[11px] tabular-nums">
              {last === 'month' ? formatDay(locale, tick) : formatClock(locale, tick, new Date(tick))}
            </text>
          )
        })}
        <g clipPath={`url(#${clip})`} className={className}>
          <path d={shade} fill="currentColor" fillOpacity={0.18} stroke="none" />
          <path d={line} fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" />
        </g>
        {pointed && (
          <g className={className}>
            <path d={`M${number(x(pointed.at))} ${above}V${above + plotHeight}`} className="stroke-line-strong" strokeWidth={1} fill="none" />
            <circle cx={x(pointed.at)} cy={y(pointed.value)} r={4} fill="currentColor" className="stroke-surface" strokeWidth={2} />
          </g>
        )}
      </svg>
      {pointed && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-lg border border-line bg-surface px-2.5 py-1.5 text-xs whitespace-nowrap text-ink shadow-float"
          // It goes to the side of the line that has more room.
          style={x(pointed.at) > left + plot / 2 ? { right: width - x(pointed.at) + 10 } : { left: x(pointed.at) + 10 }}
        >
          <p className="mb-0.5 text-muted">{formatClock(locale, pointed.at)}</p>
          {describe(pointed)}
        </div>
      )}
    </div>
  )
}

/** A name and its value, in what a chart says of a moment. */
export function Reading({ label, children }: { label: string; children: ReactNode }) {
  return (
    <p className="flex justify-between gap-4 tabular-nums">
      <span className="text-muted">{label}</span>
      <span className="font-medium">{children}</span>
    </p>
  )
}
