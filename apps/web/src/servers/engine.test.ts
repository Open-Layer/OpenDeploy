import assert from 'node:assert/strict'
import { test } from 'node:test'
import { canRestart, engineName, mainNetwork, startCommand } from './engine.ts'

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

test('only an engine with root restarts its server', () => {
  const server = { state: 'connected', engineState: 'ready', rootless: false } as const
  assert.equal(canRestart(server), true)
  assert.equal(canRestart({ ...server, rootless: true }), false)
  assert.equal(canRestart({ ...server, state: 'disconnected' }), false)
  assert.equal(canRestart({ ...server, engineState: 'stopped' }), false)
})
