import { cx } from '../../lib/cx.ts'

// The charts of the panel, drawn for it with SVG. They are small: a line of
// the last minutes, and a bar for a part of a whole.

interface SparklineProps {
  /** The values, from the oldest. Null is a moment without a value. */
  values: readonly (number | null)[]
  /** How many values fill the chart. With fewer, the line starts later. */
  slots: number
  /** The value at the top of the chart. */
  max?: number
  /** What the chart shows, for a screen reader. */
  label: string
  className?: string
}

const top = 4
const height = 40

/** A line of the last values of something, as the use of the processor. */
export function Sparkline({ values, slots, max = 100, label, className }: SparklineProps) {
  const shown = values.slice(-slots)
  const first = slots - shown.length
  const y = (value: number) => height - (Math.min(Math.max(value, 0), max) / max) * (height - top)

  // A moment without a value breaks the line.
  const runs: { x: number; y: number }[][] = []
  let run: { x: number; y: number }[] = []
  shown.forEach((value, index) => {
    if (value === null) {
      if (run.length > 0) {
        runs.push(run)
        run = []
      }
      return
    }
    run.push({ x: first + index, y: y(value) })
  })
  if (run.length > 0) {
    runs.push(run)
  }

  const number = (value: number) => Number(value.toFixed(2))
  // One value alone is a point, which a line cannot show: draw it as a short
  // line.
  const shapes = runs.map((points) => {
    const only = points[0]
    return points.length === 1 && only ? [{ x: Math.max(only.x - 0.5, 0), y: only.y }, only] : points
  })
  const pathOf = (points: { x: number; y: number }[]) =>
    points.map((point, index) => `${index === 0 ? 'M' : 'L'}${number(point.x)} ${number(point.y)}`).join('')
  const line = shapes.map(pathOf).join('')
  const area = shapes
    .map((points) => {
      const from = points[0]
      const to = points.at(-1)
      return from && to ? `${pathOf(points)}L${number(to.x)} ${height}L${number(from.x)} ${height}Z` : ''
    })
    .join('')

  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${Math.max(slots - 1, 1)} ${height}`}
      preserveAspectRatio="none"
      className={cx('block overflow-visible', className)}
    >
      <path d={`M0 ${height}H${Math.max(slots - 1, 1)}`} className="stroke-line" strokeWidth={1} vectorEffect="non-scaling-stroke" fill="none" />
      {area !== '' && <path d={area} fill="currentColor" fillOpacity={0.1} stroke="none" />}
      {line !== '' && (
        <path d={line} fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      )}
    </svg>
  )
}

/** The color of a part of a whole: calm, then a warning, then a danger. */
export function toneOf(percent: number): 'ok' | 'warn' | 'danger' {
  if (percent >= 90) {
    return 'danger'
  }
  return percent >= 75 ? 'warn' : 'ok'
}

const fills = { accent: 'fill-accent', ok: 'fill-ok', warn: 'fill-warn', danger: 'fill-danger' } as const

interface MeterProps {
  /** From 0 to 100. */
  percent: number
  /** What the bar measures, for a screen reader. */
  label: string
  /** What the value means in words, as "3 GiB of 8 GiB". */
  valueText?: string
  tone?: keyof typeof fills
  className?: string
}

/** A bar that shows a part of a whole, as the memory in use. */
export function Meter({ percent, label, valueText, tone = 'accent', className }: MeterProps) {
  const value = Math.min(Math.max(percent, 0), 100)
  return (
    <svg
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(value)}
      aria-valuetext={valueText}
      viewBox="0 0 100 4"
      preserveAspectRatio="none"
      className={cx('block h-1.5 w-full overflow-hidden rounded-full', className)}
    >
      <rect width="100" height="4" className="fill-raised" />
      <rect width={Number(value.toFixed(2))} height="4" className={fills[tone]} />
    </svg>
  )
}
