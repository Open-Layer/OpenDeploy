import assert from 'node:assert/strict'
import { test } from 'node:test'
import { composeFor, firstPort, foldersOf, freePort, methodsOf, readPort, repositoryName } from './application.ts'

test('methodsOf prefers the Compose file of the repository', () => {
  assert.deepEqual(methodsOf({ compose: 'compose.yaml', dockerfile: true }), ['compose', 'dockerfile'])
  assert.deepEqual(methodsOf({ compose: 'compose.yaml', dockerfile: false }), ['compose', 'buildpacks'])
  assert.deepEqual(methodsOf({ compose: '', dockerfile: true }), ['dockerfile'])
  assert.deepEqual(methodsOf({ compose: '', dockerfile: false }), ['buildpacks'])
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
