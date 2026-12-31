import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addressOf, hostOf, isLocalAddress, placeOf, sectionOf, tagsOf } from './address.ts'

test('placeOf takes the server out of an address', () => {
  assert.deepEqual(placeOf('/servers/2/containers/web/logs'), { server: 2, path: '/containers/web/logs' })
  assert.deepEqual(placeOf('/servers/2'), { server: 2, path: '/' })
  assert.deepEqual(placeOf('/servers/2/'), { server: 2, path: '/' })
  assert.deepEqual(placeOf('/servers'), { server: undefined, path: '/servers' })
  assert.deepEqual(placeOf('/servers/shop'), { server: undefined, path: '/servers/shop' })
  assert.deepEqual(placeOf('/containers'), { server: undefined, path: '/containers' })
})

test('addressOf only says the server when there are several', () => {
  assert.equal(addressOf(2, '/containers/web', true), '/servers/2/containers/web')
  assert.equal(addressOf(2, '/', true), '/servers/2')
  assert.equal(addressOf(1, '/containers/web', false), '/containers/web')
  assert.equal(addressOf(1, '/', false), '/')
  for (const path of ['/', '/stacks/shop/file', '/system']) {
    assert.deepEqual(placeOf(addressOf(7, path, true)), { server: 7, path })
  }
})

test('sectionOf tells the pages of a server from the ones of the panel', () => {
  assert.equal(sectionOf('/'), '/')
  assert.equal(sectionOf('/containers/web/logs'), '/containers')
  assert.equal(sectionOf('/backups'), '/backups')
  assert.equal(sectionOf('/checks'), '/checks')
  for (const path of ['/users', '/alerts', '/notifications', '/settings', '/registries', '/agents', '/api-docs', '/servers', '/nothing']) {
    assert.equal(sectionOf(path), undefined, path)
  }
})

test('isLocalAddress knows the registries that each server has apart', () => {
  for (const address of ['localhost', 'localhost:5000', 'http://LOCALHOST:5000/', 'team.localhost', '127.0.0.1:5000', '[::1]:5000', '0.0.0.0:5000', '[::]:5000', '[::ffff:127.0.0.1]:5000', 'ip6-localhost:5000', 'localhost.localdomain', 'localhost6.localdomain6:5000', '127.1:5000', '0:5000', '2130706433', '0177.0.0.1', '0x7f.1:5000']) {
    assert.ok(isLocalAddress(address), address)
  }
  for (const address of ['ghcr.io', 'localhost.example.com', 'registry:5000', '10.0.0.5:5000', '8.8.8.8', '10.0.0.10', 'r2.example.com', '[2001:db8::5]:5000', '']) {
    assert.ok(!isLocalAddress(address), address)
  }
})

test('tagsOf reads what a person writes', () => {
  assert.deepEqual(tagsOf(' web, production ,,shop'), ['web', 'production', 'shop'])
  assert.deepEqual(tagsOf(' '), [])
})

test('hostOf writes what a link needs', () => {
  assert.equal(hostOf('shop.example.com'), 'shop.example.com')
  assert.equal(hostOf('10.0.0.5'), '10.0.0.5')
  assert.equal(hostOf('2001:db8::5'), '[2001:db8::5]')
})
