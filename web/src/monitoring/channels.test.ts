import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addressesOf, whereOf } from './channels.ts'

test('a person writes several addresses in any way', () => {
  assert.deepEqual(addressesOf(' ana@example.com, luis@example.com;\nana@example.com '), ['ana@example.com', 'luis@example.com'])
  assert.deepEqual(addressesOf('  '), [])
})

test('a way to notify says where it sends, and not the password of an address', () => {
  assert.equal(whereOf('email', { to: ['ana@example.com', 'luis@example.com'] }), 'ana@example.com, luis@example.com')
  assert.equal(whereOf('telegram', { chat: '-100', chatTitle: 'Team' }), 'Team')
  assert.equal(whereOf('telegram', { chat: '-100' }), '-100')
  assert.equal(whereOf('webhook', { url: 'https://hooks.example.com/T00/secret' }), 'https://hooks.example.com')
})
