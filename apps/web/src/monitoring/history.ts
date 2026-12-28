// The numbers behind the charts of a history: where each line goes, where an
// axis ends, and which moments have a name under it.

/** A moment of a chart. */
export interface Moment {
  at: number
  /** The average. Null is a moment that nobody measured. */
  value: number | null
  /** The highest value, when it is known. */
  high: number | null
}

/** How long a history is. */
export const lasts = ['hour', 'day', 'month'] as const
export type Last = (typeof lasts)[number]

/** The first of 1, 2, 5, 10, 20, 50... that reaches a value. */
export function roundUp(value: number): number {
  if (value <= 0) {
    return 1
  }
  const unit = 10 ** Math.floor(Math.log10(value))
  return unit * ([1, 2, 5, 10].find((times) => unit * times >= value) ?? 10)
}

/** The first power of two that reaches a number of bytes: the sizes that people know. */
export function roundUpBytes(value: number): number {
  return 2 ** Math.ceil(Math.log2(Math.max(value, 1)))
}

/** The highest value of a chart. */
export function highestOf(moments: readonly Moment[]): { value: number; at: number } | undefined {
  let highest: { value: number; at: number } | undefined
  for (const { at, value, high } of moments) {
    const top = high ?? value
    if (top !== null && (!highest || top > highest.value)) {
      highest = { value: top, at }
    }
  }
  return highest
}

/** The average of a chart. */
export function averageOf(moments: readonly Moment[]): number | undefined {
  const values = moments.flatMap(({ value }) => (value === null ? [] : [value]))
  return values.length === 0 ? undefined : values.reduce((sum, value) => sum + value, 0) / values.length
}

export type Measured = Moment & { value: number }

/** The parts of a line. It breaks where nobody measured. */
export function runsOf(moments: readonly Moment[], step: number): Measured[][] {
  const runs: Measured[][] = []
  let before: Measured | undefined
  for (const moment of moments) {
    if (moment.value === null) {
      before = undefined
      continue
    }
    const measured = moment as Measured
    if (before && measured.at - before.at <= step * 1.5) {
      runs.at(-1)?.push(measured)
    } else {
      runs.push([measured])
    }
    before = measured
  }
  return runs
}

/** The measured moment that is closest to another one. */
export function closestTo(moments: readonly Moment[], at: number): Measured | undefined {
  let closest: Measured | undefined
  for (const moment of moments) {
    if (moment.value !== null && (!closest || Math.abs(moment.at - at) < Math.abs(closest.at - at))) {
      closest = moment as Measured
    }
  }
  return closest
}

/** The minutes, or the days, between two names under a chart. A narrow one has fewer. */
const spaces: Record<Last, { wide: number; narrow: number }> = {
  hour: { wide: 15, narrow: 30 },
  day: { wide: 240, narrow: 480 },
  month: { wide: 5, narrow: 10 },
}

/** The moments with a name under a chart: round ones, in the time of the browser. */
export function ticksOf(from: number, to: number, last: Last, narrow: boolean): number[] {
  const space = spaces[last][narrow ? 'narrow' : 'wide']
  const ticks: number[] = []
  const next = new Date(from)
  next.setHours(last === 'hour' ? next.getHours() : 0, 0, 0, 0)
  // A day of a change of hour does not have 24, so each one is a date of its own.
  for (let index = 0; index < 1000 && next.getTime() <= to; index++) {
    if (next.getTime() >= from) {
      ticks.push(next.getTime())
    }
    if (last === 'month') {
      next.setDate(next.getDate() + space)
    } else {
      next.setMinutes(next.getMinutes() + space)
    }
  }
  return ticks
}
