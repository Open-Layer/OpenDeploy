// How the panel writes dates, sizes and other numbers, in the language of
// the user.

const dateTimes = new Map<string, Intl.DateTimeFormat>()
const numbers = new Map<string, Intl.NumberFormat>()

function dateTimeFormat(locale: string, name: string, options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const key = `${locale}/${name}`
  let format = dateTimes.get(key)
  if (!format) {
    format = new Intl.DateTimeFormat(locale, options)
    dateTimes.set(key, format)
  }
  return format
}

function numberFormat(locale: string, name: string, options: Intl.NumberFormatOptions): Intl.NumberFormat {
  const key = `${locale}/${name}`
  let format = numbers.get(key)
  if (!format) {
    format = new Intl.NumberFormat(locale, options)
    numbers.set(key, format)
  }
  return format
}

/** Two figures for the hour in a language that counts 24 of them, as "09:05", and as they come in the other ones, as "9:05 AM". */
function hourOf(locale: string): '2-digit' | 'numeric' {
  return dateTimeFormat(locale, 'hour', { hour: 'numeric' }).resolvedOptions().hourCycle === 'h23' ? '2-digit' : 'numeric'
}

/** Writes a moment of the API as a date and a time, as "26 Dec 2026, 20:15". With a zone, it is the time there. */
export function formatDateTime(locale: string, value: string | Date, timeZone?: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return String(value)
  }
  return dateTimeFormat(locale, `dateTime/${timeZone}`, { day: 'numeric', month: 'short', year: 'numeric', hour: hourOf(locale), minute: '2-digit', timeZone }).format(date)
}

/** Writes a moment of the API as a date, as "26 Dec 2026", for what does not need its time. */
export function formatDate(locale: string, value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : dateTimeFormat(locale, 'date', { dateStyle: 'medium' }).format(date)
}

/**
 * Writes the moment of something that just happened: its time with seconds,
 * as "20:15:07", and its date too when it was not today.
 */
export function formatMoment(locale: string, value: string, now: Date = new Date()): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return value
  }
  const time = dateTimeFormat(locale, 'time', { hour: hourOf(locale), minute: '2-digit', second: '2-digit' }).format(date)
  if (date.toDateString() === now.toDateString()) {
    return time
  }
  return `${dateTimeFormat(locale, 'day', { day: 'numeric', month: 'short' }).format(date)}, ${time}`
}

/** Writes the time of a moment without seconds, as "20:15", and its date too when it was not today. */
export function formatClock(locale: string, value: string | number, now: Date = new Date()): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return String(value)
  }
  const time = dateTimeFormat(locale, 'clock', { hour: hourOf(locale), minute: '2-digit' }).format(date)
  return date.toDateString() === now.toDateString() ? time : `${formatDay(locale, value)}, ${time}`
}

/** Writes the day of a moment without its year, as "26 Dec". */
export function formatDay(locale: string, value: string | number): string {
  return dateTimeFormat(locale, 'day', { day: 'numeric', month: 'short' }).format(new Date(value))
}

/** English joins a number and its unit, as "5m". The unit of the other languages goes after a space, as "5 min". */
function unitOf(locale: string): 'narrow' | 'short' {
  return locale.startsWith('en') ? 'narrow' : 'short'
}

/** Writes how long something took to answer, as "230ms" or "1.4s". */
export function formatTook(locale: string, milliseconds: number): string {
  const [unit, value] = milliseconds < 1000 ? (['millisecond', milliseconds] as const) : (['second', milliseconds / 1000] as const)
  return numberFormat(locale, `took/${unit}`, { style: 'unit', unit, unitDisplay: unitOf(locale), maximumFractionDigits: unit === 'second' ? 1 : 0 }).format(value)
}

/** Writes a whole number, as "1,234". */
export function formatCount(locale: string, value: number): string {
  return numberFormat(locale, 'count', { maximumFractionDigits: 0 }).format(value)
}

/** Writes a number with at most two decimals, as "0.52". */
export function formatDecimal(locale: string, value: number): string {
  return numberFormat(locale, 'decimal', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value)
}

/** Writes a part of a hundred, as "42%". A small one keeps a decimal, as "0.4%". */
export function formatPercent(locale: string, value: number): string {
  const decimals = value > 0 && value < 9.95 ? 1 : 0
  return numberFormat(locale, `percent${decimals}`, { style: 'percent', maximumFractionDigits: decimals }).format(value / 100)
}

/** Writes how much of the time something worked, as "99.98%". It only says 100% when it never failed. */
export function formatWorked(locale: string, percent: number): string {
  return numberFormat(locale, 'worked', { style: 'percent', maximumFractionDigits: 2 }).format(Math.floor(percent * 100) / 10_000)
}

const byteUnits = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] as const

/**
 * Writes a size in bytes with the unit that reads best, as "7.76 GiB". The
 * units are the binary ones: 1 KiB is 1024 bytes, as in the tools of Linux
 * and of Docker that report memory.
 */
export function formatBytes(locale: string, bytes: number): string {
  let value = Math.max(0, bytes)
  let unit = 0
  while (value >= 1024 && unit < byteUnits.length - 1) {
    value /= 1024
    unit++
  }
  // Three figures, as 7.76, 77.6 and 776. A size that is exact has no
  // decimals: a server has 8 GiB of memory.
  const decimals = unit === 0 || value >= 100 || Number.isInteger(value) ? 0 : value >= 10 ? 1 : 2
  const format = numberFormat(locale, `bytes${decimals}`, { minimumFractionDigits: decimals, maximumFractionDigits: decimals })
  return `${format.format(value)} ${byteUnits[unit]}`
}

const durationUnits = [
  ['day', 86_400],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
] as const

/** Writes a duration in seconds with its two largest units, as "3d 4h". */
export function formatDuration(locale: string, seconds: number): string {
  let rest = Math.max(0, Math.floor(seconds))
  const parts: string[] = []
  for (const [unit, size] of durationUnits) {
    const count = Math.floor(rest / size)
    rest -= count * size
    if (count === 0 && (parts.length === 0 ? unit !== 'second' : true)) {
      if (parts.length > 0) {
        break
      }
      continue
    }
    parts.push(numberFormat(locale, unit, { style: 'unit', unit, unitDisplay: unitOf(locale) }).format(count))
    if (parts.length === 2) {
      break
    }
  }
  return parts.join(' ')
}
