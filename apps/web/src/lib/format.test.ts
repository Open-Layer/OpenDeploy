import assert from 'node:assert/strict'
import { test } from 'node:test'
import { formatBytes, formatClock, formatCount, formatDecimal, formatDuration, formatMoment, formatPercent, formatTook, formatWorked } from './format.ts'

// The browser writes some spaces as spaces that do not break.
const plain = (text: string) => text.replace(/[\u00a0\u202f]/g, ' ')

test('formatBytes chooses the unit that reads best', () => {
  assert.equal(formatBytes('en', 0), '0 B')
  assert.equal(formatBytes('en', 1023), '1,023 B')
  assert.equal(formatBytes('en', 1024), '1.00 KiB')
  assert.equal(formatBytes('en', 1536), '1.50 KiB')
  assert.equal(formatBytes('en', 92_310_027), '88.0 MiB')
  assert.equal(formatBytes('en', 8 * 1024 ** 3), '8.00 GiB')
  assert.equal(formatBytes('en', 160 * 1024 ** 3), '160 GiB')
  assert.equal(formatBytes('en', 5 * 1024 ** 5), '5.00 PiB')
  assert.equal(formatBytes('en', 5000 * 1024 ** 5), '5,000 PiB')
  assert.equal(formatBytes('en', -1), '0 B')
})

test('the numbers follow the language', () => {
  assert.equal(formatBytes('es', 1536), '1,50 KiB')
  assert.equal(plain(formatPercent('es', 42.4)), '42 %')
  assert.equal(formatPercent('en', 42.4), '42%')
  assert.equal(formatPercent('en', 99.6), '100%')
  assert.equal(formatPercent('en', 0.42), '0.4%')
  assert.equal(formatPercent('en', 9.96), '10%')
  assert.equal(formatPercent('en', 3), '3%')
  assert.equal(formatPercent('en', 0), '0%')
  assert.equal(formatCount('en', 12345), '12,345')
  assert.equal(formatDecimal('en', 0.5), '0.50')
  assert.equal(formatDecimal('es', 1.257), '1,26')
})

test('formatDuration writes the two largest units', () => {
  assert.equal(formatDuration('en', 0), '0s')
  assert.equal(formatDuration('en', 42), '42s')
  assert.equal(formatDuration('en', 60), '1m')
  assert.equal(formatDuration('en', 5 * 3600 + 12 * 60 + 9), '5h 12m')
  assert.equal(formatDuration('en', 3 * 86_400 + 4 * 3600 + 59), '3d 4h')
  assert.equal(formatDuration('en', 3 * 86_400 + 59), '3d')
  assert.equal(formatDuration('en', 3600), '1h')
  assert.equal(plain(formatDuration('es', 5 * 3600 + 12 * 60)), '5h 12min')
  assert.equal(formatDuration('en', -5), '0s')
})

test('formatMoment adds the date when it was not today', () => {
  const now = new Date(2026, 11, 26, 21, 0, 0)
  const today = new Date(2026, 11, 26, 20, 15, 7).toISOString()
  const before = new Date(2026, 11, 24, 8, 5, 9).toISOString()
  assert.equal(formatMoment('en-GB', today, now), '20:15:07')
  assert.equal(formatMoment('en-GB', before, now), '24 Dec, 08:05:09')
  assert.equal(formatMoment('en-GB', 'not a date', now), 'not a date')
})

test('formatWorked never says that something always worked when it did not', () => {
  assert.equal(formatWorked('en', 100), '100%')
  assert.equal(formatWorked('en', 99.998), '99.99%')
  assert.equal(formatWorked('en', 99.5), '99.5%')
  assert.equal(formatWorked('en', 0), '0%')
})

test('formatTook writes seconds only when there is one', () => {
  assert.equal(formatTook('en', 230), '230 ms')
  assert.equal(formatTook('en', 1440), '1.4 sec')
})

test('formatClock says the day only when it is another one', () => {
  const now = new Date(2026, 11, 28, 20, 0)
  assert.equal(formatClock('es', new Date(2026, 11, 28, 9, 5).getTime(), now), '9:05')
  assert.equal(formatClock('es', new Date(2026, 11, 26, 9, 5).getTime(), now), '26 dic, 9:05')
  assert.equal(formatClock('es', 'nothing', now), 'nothing')
})
