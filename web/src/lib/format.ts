// How the panel writes dates, in the language of the user.

const formats = new Map<string, Intl.DateTimeFormat>()

/** Writes a moment of the API as a date and a time, as "26 Dec 2026, 20:15". */
export function formatDateTime(locale: string, value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return value
  }
  let format = formats.get(locale)
  if (!format) {
    format = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })
    formats.set(locale, format)
  }
  return format.format(date)
}
