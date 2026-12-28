import assert from 'node:assert/strict'
import { test } from 'node:test'
import { accessOf, bodyOf, sameAccess, withRole } from './roles.ts'

test('an access goes to the API as it came', () => {
  const user = { admin: false, roles: [{ server: 1, role: 'viewer' as const }, { server: 3, role: 'operator' as const }] }
  assert.deepEqual(bodyOf(accessOf(user)), user)
})

test('an administrator sends no roles', () => {
  assert.deepEqual(bodyOf({ admin: true, roles: { 2: 'viewer' } }), { admin: true, roles: [] })
})

test('withRole changes one server only', () => {
  const access = accessOf({ admin: false, roles: [{ server: 1, role: 'viewer' }] })
  assert.deepEqual(withRole(access, 2, 'operator').roles, { 1: 'viewer', 2: 'operator' })
  assert.deepEqual(withRole(access, 1, 'operator').roles, { 1: 'operator' })
  assert.deepEqual(withRole(access, 1, '').roles, {})
  assert.deepEqual(access.roles, { 1: 'viewer' })
})

test('sameAccess compares what the user can do', () => {
  assert.ok(sameAccess({ admin: true, roles: { 1: 'viewer' } }, { admin: true, roles: {} }))
  assert.ok(sameAccess({ admin: false, roles: { 1: 'viewer', 2: 'operator' } }, { admin: false, roles: { 2: 'operator', 1: 'viewer' } }))
  assert.ok(!sameAccess({ admin: false, roles: { 1: 'viewer' } }, { admin: false, roles: { 1: 'operator' } }))
  assert.ok(!sameAccess({ admin: false, roles: {} }, { admin: true, roles: {} }))
})
