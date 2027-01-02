import assert from 'node:assert/strict'
import { test } from 'node:test'
import { composeFor, firstPort, foldersOf, freePort, readPort, repositoryName, wayKey, waysOf, type Way } from './application.ts'

const keys = (ways: readonly Way[]) => ways.map(wayKey)

test('waysOf puts what the code has before what builds it without a Dockerfile', () => {
  assert.deepEqual(keys(waysOf({ compose: 'compose.yaml', dockerfile: true, builders: [] })), ['file:compose.yaml', 'builder:', 'builder:railpack', 'builder:heroku'])
  assert.deepEqual(keys(waysOf({ compose: '', dockerfile: true, builders: [] })), ['builder:', 'builder:railpack', 'builder:heroku'])
  assert.deepEqual(waysOf({ compose: '', dockerfile: false, builders: [] })[0], { file: '', builder: 'railpack' })
  assert.deepEqual(waysOf({ compose: 'compose.yaml', dockerfile: false, builders: [] })[0], { file: 'compose.yaml', builder: 'railpack' })
})

test('waysOf prefers who knows the code', () => {
  assert.deepEqual(keys(waysOf({ compose: '', dockerfile: false, builders: ['heroku'] })), ['builder:heroku', 'builder:railpack'])
  assert.deepEqual(keys(waysOf({ compose: '', dockerfile: false, builders: ['railpack', 'heroku'] })), ['builder:railpack', 'builder:heroku'])
})

test('the way of a stack that exists stays among the choices', () => {
  const nothing = { compose: '', dockerfile: false, builders: ['railpack', 'heroku'] }
  // Its file can have Dockerfiles in other folders, so changing the branch does not choose for it.
  assert.deepEqual(keys(waysOf(nothing, { file: '', builder: '' })), ['builder:', 'builder:railpack', 'builder:heroku'])
  assert.deepEqual(keys(waysOf({ ...nothing, dockerfile: true }, { file: '', builder: 'heroku' })), ['builder:', 'builder:heroku', 'builder:railpack'])
  // The path of another file, with its builder, and the image of another builder.
  const other = { file: 'deploy/compose.yaml', builder: 'heroku' }
  assert.deepEqual(waysOf({ ...nothing, compose: 'compose.yaml' }, other).slice(0, 2), [other, { file: 'compose.yaml', builder: 'heroku' }])
  assert.deepEqual(keys(waysOf(nothing, { file: '', builder: 'example/builder:1' })), ['builder:', 'builder:example/builder:1', 'builder:railpack', 'builder:heroku'])
})

test('the ports of an application', () => {
  assert.equal(firstPort({ ports: [3000, 9229] }), 3000)
  assert.equal(firstPort({ ports: [] }), 8080)
  assert.equal(freePort(3000, new Set()), 3000)
  assert.equal(freePort(3000, new Set([3000, 3001])), 3002)
  assert.equal(freePort(80, new Set([8080])), 8081)
  assert.equal(readPort(' 80 '), 80)
  for (const text of ['', '0', '65536', '8o', '-1', '1.5']) {
    assert.equal(readPort(text), undefined, text)
  }
})

test('composeFor writes a service with its port', () => {
  assert.equal(
    composeFor({ port: 3000, hostPort: 8080, hostIp: '0.0.0.0' }),
    `services:
  app:
    build: .
    init: true
    restart: unless-stopped
    env_file: .env
    environment:
      PORT: "3000"
    ports:
      - "8080:3000"
`,
  )
  assert.match(composeFor({ port: 3000, hostPort: 8080, hostIp: '127.0.0.1' }), /- "127\.0\.0\.1:8080:3000"/)
  assert.match(composeFor({ port: 3000, hostPort: 8080, hostIp: 'fd00::1' }), /- "\[fd00::1\]:8080:3000"/)
  assert.match(composeFor({ port: 3000, hostPort: 8080, hostIp: '[fd00::1]' }), /- "\[fd00::1\]:8080:3000"/)
  // With a domain, the server opens no port.
  assert.match(composeFor({ port: 3000 }), /PORT: "3000"\n    expose:\n      - "3000"\n$/)
})

test('composeFor opens nothing without a port', () => {
  const file = composeFor({ port: undefined, hostPort: 8080, hostIp: '0.0.0.0' })
  assert.doesNotMatch(file, /ports|PORT/)
  assert.match(file, /build: \.\n/)
})

test('the names of a repository and of its folders', () => {
  assert.equal(repositoryName('group/team/shop'), 'shop')
  assert.deepEqual(foldersOf('', ['api', 'web']), ['', 'api', 'web'])
  assert.deepEqual(foldersOf('apps/web', ['src']), ['', 'apps', 'apps/web', 'apps/web/src'])
  assert.deepEqual(foldersOf('', []), [''])
})
