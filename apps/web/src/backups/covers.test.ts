import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { BackupRun } from '../api/schema.ts'
import { planCovers, runCovers } from './covers.ts'

const own = { volumes: ['data'], stack: 'shop' }
const alone = { volumes: [], stack: '' }

test('planCovers finds the plans of a container', () => {
  assert.equal(planCovers({ kind: 'volumes', volumes: ['other', 'data'] }, own), true)
  assert.equal(planCovers({ kind: 'volumes', volumes: ['other'] }, own), false)
  assert.equal(planCovers({ kind: 'stack', stack: 'shop' }, own), true)
  assert.equal(planCovers({ kind: 'stack', stack: 'blog' }, own), false)
  assert.equal(planCovers({ kind: 'server' }, own), true)
  assert.equal(planCovers({ kind: 'panel' }, own), false)
  // The stack of a container without one is empty, as the one of other plans.
  assert.equal(planCovers({ kind: 'stack', stack: '' }, alone), false)
  assert.equal(planCovers({ kind: 'server' }, alone), false)
})

test('runCovers finds the copies and the restorations of a container', () => {
  const run = (more: Partial<BackupRun>) => ({ action: 'copy' as const, kind: 'volumes' as const, stack: '', stacks: [], fromGit: [], volumes: [], targets: [], ...more })
  const volume = (name: string) => ({ name }) as BackupRun['volumes'][number]
  assert.equal(runCovers(run({ volumes: [volume('data')] }), own), true)
  assert.equal(runCovers(run({ volumes: [volume('other')] }), own), false)
  assert.equal(runCovers(run({ stacks: ['shop'] }), own), true)
  assert.equal(runCovers(run({ fromGit: ['shop'] }), own), true)
  assert.equal(runCovers(run({ action: 'restore', targets: [{ volume: 'old', as: 'data' }] }), own), true)
  assert.equal(runCovers(run({ action: 'restore', targets: [{ volume: 'data', as: 'other' }] }), own), false)
  assert.equal(runCovers(run({ action: 'restore', stack: 'shop' }), own), true)
  assert.equal(runCovers(run({}), alone), false)
})
