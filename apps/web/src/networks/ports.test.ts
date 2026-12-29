import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Port } from '../api/schema.ts'
import { clashesIn } from './ports.ts'

const port = (change: Partial<Port>): Port => ({
  port: 8080,
  protocol: 'tcp',
  address: '',
  containerPort: 80,
  containerId: 'a',
  container: 'web',
  stack: '',
  service: '',
  self: false,
  state: 'in_use',
  clashesWith: [],
  ...change,
})

test('clashesIn counts each port once', () => {
  assert.equal(clashesIn([port({}), port({ port: 80 })]), 0)
  assert.equal(clashesIn([port({ clashesWith: ['old'] }), port({ container: 'old', state: 'reserved', clashesWith: ['web'] }), port({ protocol: 'udp', clashesWith: ['dns'] })]), 2)
})
