import assert from 'node:assert/strict'
import { test } from 'node:test'
import { averageOf, closestTo, highestOf, roundUp, roundUpBytes, runsOf, ticksOf, type Moment } from './history.ts'

const moment = (at: number, value: number | null, high: number | null = value): Moment => ({ at, value, high })

test('an axis ends in a round number', () => {
  for (const [value, expected] of [[0, 1], [0.3, 0.5], [1, 1], [3, 5], [7, 10], [42, 50], [180, 200], [1000, 1000]] as const) {
    assert.equal(roundUp(value), expected, String(value))
  }
  assert.equal(roundUpBytes(0), 1)
  assert.equal(roundUpBytes(700 * 1024 * 1024), 1024 ** 3)
  assert.equal(roundUpBytes(1024 ** 3), 1024 ** 3)
})

test('a line breaks where nobody measured', () => {
  const runs = runsOf([moment(0, 1), moment(60, 2), moment(120, null), moment(180, 3), moment(400, 4)], 60)
  assert.deepEqual(runs.map((run) => run.map(({ at }) => at)), [[0, 60], [180], [400]])
  assert.deepEqual(runsOf([], 60), [])
})

test('the summary has the average and the highest', () => {
  const moments = [moment(0, 10, 40), moment(60, null), moment(120, 20, 25)]
  assert.equal(averageOf(moments), 15)
  assert.deepEqual(highestOf(moments), { value: 40, at: 0 })
  assert.equal(averageOf([moment(0, null)]), undefined)
  assert.equal(highestOf([moment(0, null)]), undefined)
})

test('the pointer finds the closest moment that somebody measured', () => {
  const moments = [moment(0, 1), moment(60, null), moment(120, 2)]
  assert.equal(closestTo(moments, 50)?.at, 0)
  assert.equal(closestTo(moments, 70)?.at, 120)
  assert.equal(closestTo([], 70), undefined)
})

test('the names under a chart are round moments', () => {
  const at = (...parts: [number, number, number, number?, number?]) => new Date(...parts).getTime()
  assert.deepEqual(ticksOf(at(2027, 0, 5, 10, 7), at(2027, 0, 5, 11, 7), 'hour', false), [at(2027, 0, 5, 10, 15), at(2027, 0, 5, 10, 30), at(2027, 0, 5, 10, 45), at(2027, 0, 5, 11, 0)])
  assert.deepEqual(ticksOf(at(2027, 0, 5, 10, 7), at(2027, 0, 6, 10, 7), 'day', true), [at(2027, 0, 5, 16), at(2027, 0, 6, 0), at(2027, 0, 6, 8)])
  const month = ticksOf(at(2027, 0, 5, 10), at(2027, 1, 4, 10), 'month', false)
  assert.equal(month.length, 6)
  assert.ok(month.every((tick) => new Date(tick).getHours() === 0))
})
