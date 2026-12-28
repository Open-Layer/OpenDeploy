import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildPath, isWithin, matchPath } from './match.ts'

test('matchPath compares the fixed parts and reads the parameters', () => {
  assert.deepEqual(matchPath('/', '/'), {})
  assert.deepEqual(matchPath('/containers', '/containers'), {})
  assert.deepEqual(matchPath('/containers', '/containers/'), {})
  assert.deepEqual(matchPath('/containers/:id', '/containers/abc123'), { id: 'abc123' })
  assert.deepEqual(matchPath('/containers/:id/:tab', '/containers/abc/logs'), { id: 'abc', tab: 'logs' })
  assert.equal(matchPath('/containers', '/images'), null)
  assert.equal(matchPath('/containers/:id', '/containers'), null)
  assert.equal(matchPath('/containers/:id', '/containers/a/b'), null)
  assert.equal(matchPath('/', '/containers'), null)
})

test('matchPath decodes the parameters and refuses the ones that are not valid', () => {
  assert.deepEqual(matchPath('/images/:name', '/images/library%2Fnginx%3Alatest'), { name: 'library/nginx:latest' })
  assert.equal(matchPath('/images/:name', '/images/%E0%A4%A'), null)
})

test('buildPath is the opposite of matchPath', () => {
  const path = buildPath('/images/:name', { name: 'library/nginx:latest' })
  assert.equal(path, '/images/library%2Fnginx%3Alatest')
  assert.deepEqual(matchPath('/images/:name', path), { name: 'library/nginx:latest' })
  assert.equal(buildPath('/'), '/')
  assert.throws(() => buildPath('/containers/:id'))
})

test('isWithin says whether a path belongs to a section', () => {
  assert.equal(isWithin('/', '/'), true)
  assert.equal(isWithin('/', '/containers'), false)
  assert.equal(isWithin('/containers', '/containers'), true)
  assert.equal(isWithin('/containers', '/containers/abc/logs'), true)
  assert.equal(isWithin('/containers', '/containers-old'), false)
  assert.equal(isWithin('/containers', '/images'), false)
})
