// How a plan says when it runs: a line of cron with five fields, always in UTC.
// The server reads it in the same way, in internal/backups/cron.go.

/** The lines that the form offers. */
export const presets = { hour: '0 * * * *', day: '0 0 * * *', week: '0 0 * * 0', month: '0 0 1 * *' } as const

interface Field {
  low: number
  high: number
  names?: readonly string[]
}

const weekdays = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'] as const

const fields: readonly Field[] = [
  { low: 0, high: 59 },
  { low: 0, high: 23 },
  { low: 1, high: 31 },
  { low: 1, high: 12, names: ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec'] },
  // Sunday is zero, and also seven.
  { low: 0, high: 7, names: weekdays },
]

/** The values of each field of a line. */
export interface Cron {
  minutes: ReadonlySet<number>
  hours: ReadonlySet<number>
  days: ReadonlySet<number>
  months: ReadonlySet<number>
  weekdays: ReadonlySet<number>
  /** The line limits the two kinds of days, and runs on the days that are in any of them. */
  both: boolean
}

/** Reads one part of a field, as *, *\/15, 3, 1-5 or 0-30/10. */
function valuesOf(text: string, { low, high, names }: Field): number[] | undefined {
  const [, whole = '', step = '1'] = /^([^/]+)(?:\/(\d+))?$/.exec(text) ?? []
  const number = (part: string) => {
    const named = names?.indexOf(part) ?? -1
    const value = named >= 0 ? named + low : /^\d+$/.test(part) ? Number(part) : NaN
    return value >= low && value <= high ? value : NaN
  }
  let from = low
  let to = high
  if (whole !== '*') {
    const ends = whole.split('-')
    from = number(ends[0] ?? '')
    to = ends.length === 2 ? number(ends[1] ?? '') : ends.length > 2 ? NaN : text.includes('/') ? high : from
  }
  const every = Number(step)
  if (!(from <= to) || every < 1 || every > high) {
    return undefined
  }
  return Array.from({ length: Math.floor((to - from) / every) + 1 }, (_, index) => from + index * every)
}

/** Reads a line of cron, or nothing when it is not one. */
export function parseCron(line: string): Cron | undefined {
  const parts = line.trim().toLowerCase().split(/\s+/)
  if (parts.length !== fields.length) {
    return undefined
  }
  const sets: Set<number>[] = []
  for (const [index, field] of fields.entries()) {
    const values = new Set<number>()
    for (const item of (parts[index] ?? '').split(',')) {
      const found = valuesOf(item, field)
      if (!found) {
        return undefined
      }
      found.forEach((value) => values.add(value))
    }
    sets.push(values)
  }
  const [minutes, hours, days, months, week] = sets as [Set<number>, Set<number>, Set<number>, Set<number>, Set<number>]
  if (week.delete(7)) {
    week.add(0)
  }
  const cron = { minutes, hours, days, months, weekdays: week, both: !parts[2]?.startsWith('*') && !parts[4]?.startsWith('*') }
  return nextOf(cron, new Date()) ? cron : undefined
}

/** The first time of a line after a moment, or nothing when no day is like that. */
export function nextOf(cron: Cron, after: Date): Date | undefined {
  const at = new Date(after)
  at.setUTCSeconds(0, 0)
  at.setUTCMinutes(at.getUTCMinutes() + 1)
  // The 29 of February can need eight years.
  const last = at.getUTCFullYear() + 9
  while (at.getUTCFullYear() < last) {
    const day = cron.days.has(at.getUTCDate())
    const weekday = cron.weekdays.has(at.getUTCDay())
    if (!cron.months.has(at.getUTCMonth() + 1) || !(cron.both ? day || weekday : day && weekday)) {
      at.setUTCHours(24, 0)
    } else if (!cron.hours.has(at.getUTCHours())) {
      at.setUTCHours(at.getUTCHours() + 1, 0)
    } else if (!cron.minutes.has(at.getUTCMinutes())) {
      at.setUTCMinutes(at.getUTCMinutes() + 1)
    } else {
      return at
    }
  }
  return undefined
}

/** The name of a day of the week, where zero is Sunday. */
export function weekdayName(locale: string, weekday: number): string {
  // The 4th of January of 2026 was a Sunday.
  return new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2026, 0, 4 + weekday)))
}

type Text =
  | { key: 'manual' }
  | { key: 'line'; params: { line: string } }
  | { key: 'hour'; params: { minute: string } }
  | { key: 'day'; params: { time: string } }
  | { key: 'week'; params: { day: string; time: string } }
  | { key: 'month'; params: { day: string; time: string } }

/** What says a line in words: a text of the group backups.schedule, with its values. A line that is not simple says itself. */
export function scheduleText(locale: string, line: string): Text {
  if (line.trim() === '') {
    return { key: 'manual' }
  }
  const [minute = '', hour = '', day = '', month = '', weekday = ''] = line.trim().toLowerCase().split(/\s+/)
  const one = (text: string) => /^\d+$/.test(text)
  const two = (text: string) => text.padStart(2, '0')
  const time = `${two(hour)}:${two(minute)}`
  const free = [day, month, weekday].map((text) => text === '*').join()
  if (parseCron(line) && one(minute)) {
    if (hour === '*' && free === 'true,true,true') {
      return { key: 'hour', params: { minute: two(minute) } }
    }
    if (one(hour) && free === 'true,true,true') {
      return { key: 'day', params: { time } }
    }
    const named = (weekdays as readonly string[]).indexOf(weekday)
    if (one(hour) && free === 'true,true,false' && (one(weekday) || named >= 0)) {
      return { key: 'week', params: { day: weekdayName(locale, named >= 0 ? named : Number(weekday) % 7), time } }
    }
    if (one(hour) && one(day) && free === 'false,true,true') {
      return { key: 'month', params: { day: String(Number(day)), time } }
    }
  }
  return { key: 'line', params: { line: line.trim() } }
}

/** Writes a moment in UTC, as the lines of cron do. */
export function formatUtc(locale: string, at: Date): string {
  return `${new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }).format(at)} UTC`
}
