import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerSummary, PublishedPort } from '../api/schema.ts'
import { addressOfDomain, covers, hostFrom, isPublic, keyOf, portsOf, targetsOf } from './names.ts'

function container(name: string, more: Partial<ContainerSummary> = {}): ContainerSummary {
  return { createdAt: '', health: '', id: name, image: 'nginx', imageId: '', name, networks: [], ports: [], pod: '', project: '', self: false, service: '', state: 'running', status: '', ...more }
}

const port = (containerPort: number, hostPort = 0, protocol = 'tcp'): PublishedPort => ({ containerPort, hostPort, hostIp: '', protocol })

test('a domain can be written in the ways that people write it', () => {
  assert.equal(hostFrom('  Shop.Example.com. '), 'shop.example.com')
  assert.equal(hostFrom('https://shop.example.com/cart?x=1#top'), 'shop.example.com')
  assert.equal(hostFrom('niño.example.com'), 'xn--nio-8ma.example.com')
  assert.equal(hostFrom('*.niño.example.com'), '*.xn--nio-8ma.example.com')
  assert.equal(hostFrom('*.example.com'), '*.example.com')
  assert.equal(hostFrom(''), '')
})

test('what is not a domain goes to the server as it is', () => {
  assert.equal(hostFrom('shop example'), 'shop example')
  assert.equal(hostFrom('ñ ñ'), 'ñ ñ')
})

test('a private name has no automatic certificate', () => {
  assert.ok(isPublic('shop.example.com'))
  for (const name of ['shop', 'shop.local', 'shop.internal', 'nas.home.arpa', 'shop.test']) {
    assert.ok(!isPublic(name), name)
  }
})

test('a certificate with * is good for one more level', () => {
  assert.ok(covers('shop.example.com', 'shop.example.com'))
  assert.ok(covers('*.example.com', 'shop.example.com'))
  assert.ok(covers('*.example.com', '*.example.com'))
  assert.ok(!covers('*.example.com', 'example.com'))
  assert.ok(!covers('*.example.com', 'a.shop.example.com'))
  assert.ok(!covers('*.example.com', '*.shop.example.com'))
  assert.ok(!covers('*.example.com', 'com'))
})

test('the applications of a server are its services and the containers without a stack', () => {
  const found = targetsOf([
    container('shop-web-2', { project: 'shop', service: 'web' }),
    container('shop-web-1', { project: 'shop', service: 'web' }),
    container('shop-db-1', { project: 'shop', service: 'db' }),
    container('site10'),
    container('site2'),
    container('opendeploy-proxy'),
    container('panel', { self: true }),
  ])
  assert.deepEqual(found.services.map(keyOf), ['service/shop/db', 'service/shop/web'])
  assert.deepEqual(found.containers.map(keyOf), ['container/site2', 'container/site10'])
})

test('the port that is on the server goes first, and then the usual ones', () => {
  const all = [
    container('a', { ports: [port(9000), port(443), port(80), port(53, 53, 'udp')] }),
    container('b', { ports: [port(80), port(8443, 18443)] }),
    container('shop-web-1', { project: 'shop', service: 'web', ports: [port(3000)] }),
    container('shop-web-2', { project: 'shop', service: 'web', ports: [port(3000)] }),
  ]
  assert.deepEqual(portsOf(all, { kind: 'container', container: 'a' }), [80, 443, 9000])
  assert.deepEqual(portsOf(all, { kind: 'container', container: 'b' }), [8443, 80])
  assert.deepEqual(portsOf(all, { kind: 'service', stack: 'shop', service: 'web' }), [3000])
  assert.deepEqual(portsOf(all, { kind: 'panel' }), [])
})

test('the address of a domain has a port only when it is not the usual one', () => {
  const usual = { httpPort: 80, httpsPort: 443 }
  const other = { httpPort: 8080, httpsPort: 8443 }
  assert.equal(addressOfDomain({ host: 'a.example.com', tls: 'automatic' }, usual), 'https://a.example.com')
  assert.equal(addressOfDomain({ host: 'a.example.com', tls: 'none' }, usual), 'http://a.example.com')
  assert.equal(addressOfDomain({ host: 'a.example.com', tls: 'own' }, other), 'https://a.example.com:8443')
  assert.equal(addressOfDomain({ host: 'a.example.com', tls: 'none' }, other), 'http://a.example.com:8080')
  assert.equal(addressOfDomain({ host: '*.example.com', tls: 'own' }, usual), undefined)
})
