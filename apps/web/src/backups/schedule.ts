import type { Backup } from '../api/schema.ts'

// How a plan says when it runs.

/** A moment of a plan: each field only matters for the periods that use it. */
export type Schedule = Pick<Backup, 'every' | 'minute' | 'hour' | 'weekday' | 'day' | 'zone'>

export type Period = NonNullable<Backup['every']>

const two = (value: number) => String(value).padStart(2, '0')

/** Writes the hour of a schedule, as "03:05". */
export function timeOf({ hour = 0, minute = 0 }: Schedule): string {
  return `${two(hour)}:${two(minute)}`
}

/** Reads an hour as "03:05". */
export function hourFrom(text: string): { hour: number; minute: number } | undefined {
  const found = /^(\d{1,2}):(\d{2})$/.exec(text.trim())
  const hour = Number(found?.[1])
  const minute = Number(found?.[2])
  return found && hour < 24 && minute < 60 ? { hour, minute } : undefined
}

/** The name of a day of the week, where zero is Sunday. */
export function weekdayName(locale: string, weekday: number): string {
  // The 4th of January of 2026 was a Sunday.
  return new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2026, 0, 4 + weekday)))
}

/** The time zone of the browser. */
export function ownZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
}

type Text = { key: 'manual' } | { key: 'hour'; params: { minute: string } } | { key: 'day'; params: { time: string } } | { key: 'week'; params: { day: string; time: string } } | { key: 'month'; params: { day: number; time: string } }

/** What says a schedule in words: a text of the group backups.schedule, with its values. */
export function scheduleText(locale: string, schedule: Schedule): Text {
  const time = timeOf(schedule)
  switch (schedule.every) {
    case 'hour':
      return { key: 'hour', params: { minute: two(schedule.minute ?? 0) } }
    case 'day':
      return { key: 'day', params: { time } }
    case 'week':
      return { key: 'week', params: { day: weekdayName(locale, schedule.weekday ?? 0), time } }
    case 'month':
      return { key: 'month', params: { day: schedule.day || 1, time } }
    default:
      return { key: 'manual' }
  }
}
