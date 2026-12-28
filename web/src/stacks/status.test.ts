import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { StackDeployment } from '../api/schema.ts'
import { newest, stackControls } from './status.ts'

function deployment(startedAt: string, state: StackDeployment['state']): StackDeployment {
  return { startedAt, state, finishedAt: state === 'deploying' ? null : '2026-12-27T11:00:00Z', services: [], problem: null, release: 0 }
}

test('stackControls offers what can change something', () => {
  assert.deepEqual(stackControls({ containers: 0, running: 0 }), [])
  assert.deepEqual(stackControls({ containers: 2, running: 0 }), ['start'])
  assert.deepEqual(stackControls({ containers: 2, running: 1 }), ['start', 'stop', 'restart'])
  assert.deepEqual(stackControls({ containers: 2, running: 2 }), ['stop', 'restart'])
})

test('newest prefers the last deployment, and its end', () => {
  const first = deployment('2026-12-27T10:00:00Z', 'deployed')
  const running = deployment('2026-12-27T10:30:00.5Z', 'deploying')
  const ended = deployment('2026-12-27T10:30:00.5Z', 'failed')
  assert.equal(newest(first, running), running)
  assert.equal(newest(running, first), running)
  assert.equal(newest(running, ended), ended)
  assert.equal(newest(ended, running), ended)
  assert.equal(newest(null, undefined), undefined)
  assert.equal(newest(null, running), running)
  assert.equal(newest(first, undefined), first)
})
