import assert from 'node:assert/strict'
import { test } from 'node:test'
import { exitCodeOf, uptimeOf } from './status.ts'

test('uptimeOf reads how long a container has been running', () => {
  for (const [status, seconds] of [
    ['Up Less than a second', 0],
    ['Up 1 second', 1],
    ['Up 42 seconds (health: starting)', 42],
    ['Up About a minute', 60],
    ['Up 5 minutes (Paused)', 300],
    ['Up About an hour (healthy)', 3600],
    ['Up 3 hours', 10_800],
    ['Up 2 weeks (unhealthy)', 1_209_600],
  ] as const) {
    assert.equal(uptimeOf(status), seconds, status)
  }
  for (const status of ['Exited (0) 3 days ago', 'Created', 'Up a while', '']) {
    assert.equal(uptimeOf(status), undefined, status)
  }
})

test('exitCodeOf reads the code of a container that ended', () => {
  assert.equal(exitCodeOf('Exited (137) 2 days ago'), 137)
  assert.equal(exitCodeOf('Restarting (1) 5 seconds ago'), 1)
  assert.equal(exitCodeOf('Up 3 hours'), undefined)
})
