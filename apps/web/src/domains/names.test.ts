import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerSummary, PublishedPort } from '../api/schema.ts'
import { addressOfDomain, fieldsFor, hostFrom, isPublic, keyOf, likelyPort, noDomain, portOf, problemsOf, serviceFor, targetsOf } from './names.ts'

function container(name: string, more: Partial<ContainerSummary> = {}): ContainerSummary {
  return { createdAt: '', health: '', id: name, image: 'nginx', imageId: '', name, networks: [], ports: [], pod: '', stack: '', self: false, service: '', state: 'running', status: '', ...more }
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

test('a private name has no certificate of Let’s Encrypt', () => {
  assert.ok(isPublic('shop.example.com'))
  for (const name of ['shop', 'shop.local', 'shop.internal', 'nas.home.arpa', 'shop.test']) {
    assert.ok(!isPublic(name), name)
  }
})

test('a form knows what is wrong before the application exists', () => {
  const none = { authority: '', domains: [] }
  const wrong = (host: string, secure = false, server = none) => problemsOf({ host, secure }, '80', server)
  for (const host of ['shop.example.com', 'shop', 'a-b.example.com', '*.example.com', 'https://Shop.example.com/', 'niño.example.com', 'xn--nio-8ma.example.com', `${'a'.repeat(63)}.example.com`]) {
    assert.deepEqual(wrong(host), {}, host)
  }
  for (const host of ['', 'shop example', 'shop_1.example.com', '-a.example.com', 'a-.example.com', 'a..example.com', '*', '*.com', 'a.*.example.com', 'example.12', `${'a'.repeat(64)}.example.com`, `${'a.'.repeat(130)}com`, 'shop.example.com:80']) {
    assert.ok(wrong(host).host, host)
  }
  assert.deepEqual(wrong('203.0.113.4'), { host: 'address' })
  assert.deepEqual(wrong('*.example.com', true), { tls: 'wildcard' })
  assert.deepEqual(wrong('shop.internal', true), { tls: 'not_public' })
  assert.deepEqual(problemsOf({ host: 'shop.internal', secure: true }, '80', { authority: 'https://acme.internal/directory', domains: [] }), {})
  assert.deepEqual(problemsOf({ host: 'Shop.example.com', secure: false }, '80', { authority: '', domains: [{ host: 'shop.example.com' }] }), { host: 'taken' })
  assert.deepEqual(problemsOf({ host: 'shop.example.com', secure: false }, '', none), { port: 'invalid_port' })
})

test('the applications of a server are its services and the containers without a stack', () => {
  const found = targetsOf([
    container('shop-web-2', { stack: 'shop', service: 'web' }),
    container('shop-web-1', { stack: 'shop', service: 'web' }),
    container('shop-db-1', { stack: 'shop', service: 'db' }),
    container('site10'),
    container('site2'),
    container('opendeploy-proxy'),
    container('panel', { self: true }),
  ])
  assert.deepEqual(found.map(keyOf), ['service/shop/db', 'service/shop/web', 'container/site2', 'container/site10'])
})

test('the port that is on the server goes first, and then the usual ones', () => {
  const all = [
    container('a', { ports: [port(9000), port(443), port(80), port(53, 53, 'udp')] }),
    container('b', { ports: [port(80), port(8443, 18443)] }),
    container('c'),
    container('shop-web-1', { stack: 'shop', service: 'web', ports: [port(3000)] }),
  ]
  assert.equal(portOf(all, { kind: 'container', container: 'a' }), '80')
  assert.equal(portOf(all, { kind: 'container', container: 'b' }), '8443')
  assert.equal(portOf(all, { kind: 'container', container: 'c' }), '80')
  assert.equal(portOf(all, { kind: 'service', stack: 'shop', service: 'web' }), '3000')
  assert.equal(likelyPort([9229, 3000]), '3000')
  assert.equal(likelyPort([]), '80')
})

test('the service of a domain is the only one that can be, until somebody chooses', () => {
  const web = { name: 'web', ports: [80] }
  const admin = { name: 'admin', ports: [8080] }
  const db = { name: 'db', ports: [] }
  assert.equal(serviceFor([db], undefined), db)
  assert.equal(serviceFor([db, web], undefined), web)
  assert.equal(serviceFor([db, web], 'db'), db)
  assert.equal(serviceFor([admin, web], undefined), undefined)
  assert.equal(serviceFor([admin, web], 'web'), web)
  assert.equal(serviceFor([db, { name: 'cache', ports: [] }], undefined), undefined)
  // The person changed the file after choosing.
  assert.equal(serviceFor([db, web], 'other'), web)
  assert.equal(serviceFor([], undefined), undefined)
})

test('a domain has only HTTP until somebody asks for more', () => {
  const draft = { ...noDomain, host: 'https://Shop.example.com/' }
  assert.deepEqual(fieldsFor({ kind: 'container', container: 'shop' }, draft, '80'), { kind: 'container', container: 'shop', host: 'shop.example.com', port: 80, tls: 'none' })
  assert.equal(fieldsFor({ kind: 'service', stack: 'shop', service: 'web' }, { ...draft, secure: true }, '80').tls, 'automatic')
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
