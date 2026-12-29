import assert from 'node:assert/strict'
import { test } from 'node:test'
import { hourFrom, scheduleText, timeOf, weekdayName } from './schedule.ts'

test('hourFrom reads what timeOf writes', () => {
  assert.equal(timeOf({ hour: 3, minute: 5 }), '03:05')
  assert.deepEqual(hourFrom('03:05'), { hour: 3, minute: 5 })
  assert.deepEqual(hourFrom(' 23:59 '), { hour: 23, minute: 59 })
  for (const wrong of ['', '24:00', '3', '03:60', 'noon', '3:5']) {
    assert.equal(hourFrom(wrong), undefined, wrong)
  }
})

test('weekdayName starts the week on Sunday', () => {
  assert.equal(weekdayName('en', 0), 'Sunday')
  assert.equal(weekdayName('es', 1), 'lunes')
  assert.equal(weekdayName('en', 6), 'Saturday')
})

test('scheduleText has the values that each period needs', () => {
  assert.deepEqual(scheduleText('en', {}), { key: 'manual' })
  assert.deepEqual(scheduleText('en', { every: 'hour', minute: 5 }), { key: 'hour', params: { minute: '05' } })
  assert.deepEqual(scheduleText('en', { every: 'day', hour: 3 }), { key: 'day', params: { time: '03:00' } })
  assert.deepEqual(scheduleText('es', { every: 'week', weekday: 0, hour: 22, minute: 30 }), { key: 'week', params: { day: 'domingo', time: '22:30' } })
  assert.deepEqual(scheduleText('en', { every: 'month', day: 31 }), { key: 'month', params: { day: 31, time: '00:00' } })
})
