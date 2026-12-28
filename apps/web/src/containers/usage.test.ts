import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerLoad } from '../api/schema.ts'
import { arrange, byUse, cpuTop, type Loads } from './usage.ts'

const mib = 1024 * 1024

function loads(...list: [id: string, cpuPercent: number, memory: number][]): Loads {
  return new Map(list.map(([id, cpuPercent, memory]): [string, ContainerLoad] => [id, { id, cpuPercent, memoryBytes: memory * mib }]))
}

const containers = ['api', 'cache', 'db', 'old', 'web'].map((id) => ({ id }))

test('the containers that use more go first, and the stopped ones last', () => {
  const now = loads(['api', 3, 50], ['cache', 0, 200], ['db', 40, 900], ['web', 120, 80])
  assert.deepEqual(byUse(containers, now, 'cpu'), ['web', 'db', 'api', 'cache', 'old'])
  assert.deepEqual(byUse(containers, now, 'memory'), ['db', 'cache', 'web', 'api', 'old'])
})

test('a difference that the list does not show does not change the order', () => {
  const now = loads(['api', 0.01, 50], ['cache', 0.04, 50.02], ['db', 0, 50.01], ['web', 0.02, 50])
  assert.deepEqual(byUse(containers, now, 'cpu'), ['api', 'cache', 'db', 'web', 'old'])
  assert.deepEqual(byUse(containers, now, 'memory'), ['api', 'cache', 'db', 'web', 'old'])
})

test('the order of the small ones is the one of what the list shows', () => {
  const now = loads(['api', 0, 0.44], ['cache', 0, 0.57], ['db', 0, 0.61], ['web', 0, 8.9])
  assert.deepEqual(byUse(containers, now, 'memory'), ['web', 'db', 'cache', 'api', 'old'])
})

test('a container that is not in the order goes last', () => {
  const order = ['web', 'gone', 'api']
  assert.deepEqual(
    arrange(containers, order).map(({ id }) => id),
    ['web', 'api', 'cache', 'db', 'old'],
  )
  assert.deepEqual(arrange(containers, []), containers)
})

test('a processor fills the bar, unless a container uses more', () => {
  assert.equal(cpuTop(loads()), 100)
  assert.equal(cpuTop(loads(['api', 3, 50])), 100)
  assert.equal(cpuTop(loads(['api', 3, 50], ['web', 250, 80])), 250)
})
