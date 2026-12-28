import assert from 'node:assert/strict'
import { test } from 'node:test'
import { stateOf, targetName, whilesOf } from './checks.ts'

test('a health check that is off is paused, whatever its last visit was', () => {
  assert.equal(stateOf({ enabled: false, state: 'down' }), 'paused')
  assert.equal(stateOf({ enabled: true, state: '' }), 'waiting')
  assert.equal(stateOf({ enabled: true, state: 'up' }), 'up')
})

test('the name of an address is the one of its server', () => {
  assert.equal(targetName(' https://shop.example.com/health?key=1 '), 'shop.example.com')
  assert.equal(targetName('https://shop.example.com:443'), 'shop.example.com')
  assert.equal(targetName('db.example.com:5432'), 'db.example.com:5432')
  assert.equal(targetName(''), '')
})

test('a history has also the whiles without visits', () => {
  const at = (minute: number) => new Date(Date.UTC(2027, 0, 5, 10, minute)).toISOString()
  const whiles = whilesOf({ from: at(0), to: at(50), step: 900, points: [{ at: at(15), total: 3, good: 2, took: 10 }] })
  assert.deepEqual(whiles.map(({ total, good }) => [total, good]), [[0, 0], [3, 2], [0, 0], [0, 0]])
})
