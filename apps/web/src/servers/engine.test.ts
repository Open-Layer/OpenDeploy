import assert from 'node:assert/strict'
import { test } from 'node:test'
import { canRestart, engineName, engineOf, installCommand, mainNetwork, startCommand } from './engine.ts'

test('a server that nobody asked yet has the words of Docker', () => {
  assert.equal(engineName(''), 'Docker')
  assert.equal(mainNetwork(''), 'bridge')
  assert.equal(engineName('podman'), 'Podman')
  assert.equal(mainNetwork('podman'), 'podman')
})

test('each engine starts with its own command', () => {
  assert.match(startCommand('docker', 'ana'), /^sudo systemctl enable --now docker$/)
  assert.match(startCommand('podman', 'root'), /^systemctl enable --now podman\.socket$/)
  // Without this, the containers of the user stop when nobody is logged in.
  assert.match(startCommand('podman', 'ana'), /enable-linger ana\nsystemctl --user enable --now podman\.socket$/)
})

test('a server that gets an engine has its words', () => {
  const connection = { port: 22, username: 'root', access: 'key', fingerprint: '', installable: [] } as const
  const installation = { engine: 'podman', running: true, startedAt: '', problem: '', detail: '' } as const
  assert.equal(engineOf({ engine: '', connection: { ...connection, installable: [], installation } }), 'podman')
  assert.equal(engineOf({ engine: 'docker', connection: { ...connection, installable: [], installation: null } }), 'docker')
  assert.equal(engineOf({ engine: '', connection: null }), '')
  assert.match(installCommand('podman', 'es'), /OpenDeploy\/es\/install\.sh \| sudo sh -s -- --only-engine podman$/)
  assert.match(installCommand('docker', 'en'), /OpenDeploy\/install\.sh \| sudo sh -s -- --only-engine docker$/)
})

test('only an engine with root restarts its server', () => {
  const server = { state: 'connected', engineState: 'ready', rootless: false } as const
  assert.equal(canRestart(server), true)
  assert.equal(canRestart({ ...server, rootless: true }), false)
  assert.equal(canRestart({ ...server, state: 'disconnected' }), false)
  assert.equal(canRestart({ ...server, engineState: 'stopped' }), false)
})
