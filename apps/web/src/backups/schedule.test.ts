import assert from 'node:assert/strict'
import { test } from 'node:test'
import { formatUtc, nextOf, parseCron, presets, scheduleText, weekdayName } from './schedule.ts'

// The same lines are in internal/backups/cron_test.go.
test('a line of cron says when it runs', () => {
  const now = new Date('2026-12-28T06:15:30Z')
  for (const [line, want] of Object.entries({
    '* * * * *': '2026-12-28T06:16:00.000Z',
    '15 * * * *': '2026-12-28T07:15:00.000Z',
    '*/20 * * * *': '2026-12-28T06:20:00.000Z',
    '0 3 * * *': '2026-12-29T03:00:00.000Z',
    '30 1,13 * * *': '2026-12-28T13:30:00.000Z',
    '0 8-18/5 * * *': '2026-12-28T08:00:00.000Z',
    '0 4 * * 0': '2027-01-03T04:00:00.000Z',
    '0 4 * * 7': '2027-01-03T04:00:00.000Z',
    '0 4 * * MON-WED': '2026-12-29T04:00:00.000Z',
    '0 0 31 * *': '2026-12-31T00:00:00.000Z',
    '0 0 29 feb *': '2028-02-29T00:00:00.000Z',
    '  5   4 *  *   *  ': '2026-12-29T04:05:00.000Z',
    '0 0 13 * 5': '2027-01-01T00:00:00.000Z',
    '10/15 * * * *': '2026-12-28T06:25:00.000Z',
    '0 6 28 12 *': '2027-12-28T06:00:00.000Z',
  })) {
    const cron = parseCron(line)
    assert.ok(cron, line)
    assert.equal(nextOf(cron, now)?.toISOString(), want, line)
  }
  for (const line of Object.values(presets)) {
    assert.ok(parseCron(line), line)
  }
  for (const line of ['', '* * * *', '* * * * * *', '60 * * * *', '* 24 * * *', '* * 0 * *', '* * * 13 *', '* * * * 8', '*/0 * * * *', '*/60 * * * *', '5-1 * * * *', 'a * * * *', '1, * * * *', '-1 * * * *', '1-2-3 * * * *', '*/ * * * *', '@daily', '0 0 30 2 *']) {
    assert.equal(parseCron(line), undefined, line)
  }
})

test('weekdayName starts the week on Sunday', () => {
  assert.equal(weekdayName('en', 0), 'Sunday')
  assert.equal(weekdayName('es', 1), 'lunes')
  assert.equal(weekdayName('en', 6), 'Saturday')
})

test('scheduleText says a simple line in words', () => {
  assert.deepEqual(scheduleText('en', ' '), { key: 'manual' })
  assert.deepEqual(scheduleText('en', '5 * * * *'), { key: 'hour', params: { minute: '05' } })
  assert.deepEqual(scheduleText('en', '0 3 * * *'), { key: 'day', params: { time: '03:00' } })
  assert.deepEqual(scheduleText('es', '30 22 * * 7'), { key: 'week', params: { day: 'domingo', time: '22:30' } })
  assert.deepEqual(scheduleText('en', '30 22 * * Mon'), { key: 'week', params: { day: 'Monday', time: '22:30' } })
  assert.deepEqual(scheduleText('en', '0 0 31 * *'), { key: 'month', params: { day: '31', time: '00:00' } })
  for (const line of ['*/5 * * * *', '0 3 * * 1-5', '0 3 1 1 *', '0 3 1 * 1', 'hello', '99 3 * * *']) {
    assert.deepEqual(scheduleText('en', line), { key: 'line', params: { line } }, line)
  }
})

test('formatUtc does not use the zone of the browser', () => {
  assert.match(formatUtc('en', new Date('2026-12-28T23:30:00Z')), /Dec 28, 2026.*11:30.*UTC/)
})
