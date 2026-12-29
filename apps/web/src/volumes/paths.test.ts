import assert from 'node:assert/strict'
import { test } from 'node:test'
import { folderOf, pathIn, stepsOf } from './paths.ts'

test('the paths of a volume start at its main folder', () => {
  assert.equal(pathIn('/', 'a'), '/a')
  assert.equal(pathIn('/a', 'b c'), '/a/b c')
  assert.equal(folderOf('/a/b c'), '/a')
  assert.equal(folderOf('/a'), '/')
  assert.deepEqual(stepsOf('/'), [])
  assert.deepEqual(stepsOf('/a/b c'), [
    { name: 'a', path: '/a' },
    { name: 'b c', path: '/a/b c' },
  ])
})
