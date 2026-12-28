/** The moment when a day of a date field starts, in the time of the browser, or undefined without a day. */
export function startOf(day: string, later = 0): string | undefined {
  const [, year, month, date] = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day) ?? []
  if (!year) {
    return undefined
  }
  // The days of a change of hour do not have 24, so this is not a sum of hours.
  const moment = new Date(Number(year), Number(month) - 1, Number(date) + later)
  return Number.isNaN(moment.getTime()) ? undefined : moment.toISOString()
}
