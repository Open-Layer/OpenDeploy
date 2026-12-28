import assert from 'node:assert/strict'
import { test } from 'node:test'
import { emptyDraft, newSandbox, otherImage, secondsLeft } from './sandboxes.ts'

test('a sandbox of a template only says what it needs', () => {
  assert.deepEqual(newSandbox(emptyDraft('python')), { template: 'python', cpus: 1, memory: 536870912, minutes: 30, internet: false })
})

test('a sandbox with everything', () => {
  const draft = {
    ...emptyDraft('python'),
    ...{ name: ' app ', template: otherImage, image: ' node:24 ', cpus: '1,5', memory: '1024', minutes: '5', internet: true, runtime: 'runsc', env: 'A=1\n# no\nB="2 3"', port: '3000', public: true },
  }
  assert.deepEqual(newSandbox(draft), {
    ...{ name: 'app', image: 'node:24', cpus: 1.5, memory: 1073741824, minutes: 5, internet: true, runtime: 'runsc', port: 3000, public: true },
    env: [
      { name: 'A', value: '1' },
      { name: 'B', value: '2 3' },
    ],
  })
})

test('without a network there is no port, and what is not a number is wrong', () => {
  const sent = newSandbox({ ...emptyDraft('node'), port: '80', public: true, cpus: 'many', minutes: '' })
  assert.equal(sent.port, undefined)
  assert.equal(sent.cpus, -1)
  assert.equal(sent.minutes, -1)
})

test('the time that a sandbox has left never is less than nothing', () => {
  const now = Date.parse('2026-12-28T10:00:00Z')
  assert.equal(secondsLeft('2026-12-28T10:01:30Z', now), 90)
  assert.equal(secondsLeft('2026-12-28T09:00:00Z', now), 0)
})
