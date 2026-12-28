import assert from 'node:assert/strict'
import { test } from 'node:test'
import { podControls, podRuns } from './state.ts'

test('a pod where only some containers run can start the others', () => {
  assert.deepEqual(podControls('degraded'), ['start', 'stop', 'restart'])
  assert.deepEqual(podControls('running'), ['stop', 'restart'])
  assert.deepEqual(podControls('exited'), ['start'])
  assert.deepEqual(podControls('error'), ['start'])
})

test('deleting a pod says when something of it runs', () => {
  assert.deepEqual((['created', 'running', 'degraded', 'paused', 'stopped', 'exited', 'error'] as const).filter(podRuns), ['running', 'degraded', 'paused'])
})
