import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addressesOf, whereOf } from './channels.ts'

test('a person writes several addresses in any way', () => {
  assert.deepEqual(addressesOf(' ana@example.com, luis@example.com;\nana@example.com '), ['ana@example.com', 'luis@example.com'])
  assert.deepEqual(addressesOf('  '), [])
})

test('a way to notify says where it sends, and not the password of an address', () => {
  const people = [{ id: 1, email: 'root@example.com' }, { id: 2, email: 'ana@example.com' }]
  assert.equal(whereOf('email', { to: ['ana@example.com', 'luis@example.com'] }, people), 'ana@example.com, luis@example.com')
  // Somebody who is in the two lists receives one message, and a user that was deleted is not there.
  assert.equal(whereOf('email', { to: ['ana@example.com'], users: [2, 1, 9] }, people), 'root@example.com, ana@example.com')
  assert.equal(whereOf('telegram', { chat: '-100', chatTitle: 'Team' }, people), 'Team')
  assert.equal(whereOf('telegram', { chat: '-100' }, people), '-100')
  assert.equal(whereOf('webhook', { url: 'https://hooks.example.com/T00/secret' }, people), 'https://hooks.example.com')
})
