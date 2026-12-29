import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { PullProgress } from '../api/schema.ts'
import { progressOf } from './pull.ts'

function layers(...list: PullProgress[]): Map<string, PullProgress> {
  return new Map(list.map((layer) => [layer.layer, layer]))
}

test('progressOf adds up the layers', () => {
  assert.deepEqual(progressOf(layers()), { layers: 0, done: 0, percent: 0 })
  const state = progressOf(
    layers(
      { layer: 'a', step: 'done', current: 0, total: 0 },
      { layer: 'b', step: 'downloading', current: 50, total: 100 },
      { layer: 'c', step: 'waiting', current: 0, total: 0 },
      { layer: 'd', step: 'extracting', current: 200, total: 100 },
    ),
  )
  assert.equal(state.layers, 4)
  assert.equal(state.done, 1)
  assert.ok(Math.abs(state.percent - (1 + 0.35 + 0 + 1) * 25) < 0.001, String(state.percent))
})

test('the progress never goes back when another layer appears', () => {
  const first = progressOf(layers({ layer: 'a', step: 'done', current: 0, total: 0 }))
  assert.equal(first.percent, 100)
  const second = progressOf(layers({ layer: 'a', step: 'done', current: 0, total: 0 }, { layer: 'b', step: 'waiting', current: 0, total: 0 }), 60)
  assert.equal(second.percent, 60)
})
