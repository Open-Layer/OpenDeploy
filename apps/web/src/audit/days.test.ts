import assert from 'node:assert/strict'
import { test } from 'node:test'
import { startOf } from './days.ts'

test('a day starts at midnight, where the person is', () => {
  assert.equal(startOf('2026-12-28'), new Date(2026, 11, 28).toISOString())
  assert.equal(startOf('2026-12-31', 1), new Date(2027, 0, 1).toISOString())
})

test('an empty field is no day', () => {
  assert.equal(startOf(''), undefined)
  assert.equal(startOf('28/12/2026'), undefined)
})
