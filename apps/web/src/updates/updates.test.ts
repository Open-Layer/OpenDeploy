import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ImageUpdate, ImageUser } from '../api/schema.ts'
import { knownOf, oldOf, targetsOf, toDownload } from './updates.ts'

const user = (name: string, more: Partial<ImageUser> = {}): ImageUser => ({ id: name, name, stack: '', service: '', self: false, outdated: true, ...more })
const image = (name: string, containers: ImageUser[], more: Partial<ImageUpdate> = {}): ImageUpdate => ({
  image: name, imageId: 'a', state: 'outdated', problem: '', checkedAt: null, downloaded: false, containers, ...more,
})

const nginx = image('nginx:1', [user('web'), user('new', { outdated: false }), user('shop-web-1', { stack: 'shop' }), user('shop-web-2', { stack: 'shop' }), user('panel', { self: true })])
const redis = image('redis:8', [user('other-cache-1', { stack: 'other' })], { downloaded: true })
const old = oldOf([nginx, redis], new Set(['shop']))

test('oldOf says which containers and stacks are old', () => {
  assert.deepEqual(['web', 'new', 'shop-web-1', 'panel', 'nothing'].map(old.container), [true, false, true, true, false])
  assert.deepEqual(['shop', 'other', 'nothing'].map(old.stack), [true, true, false])
})

test('a container is updated with the stack of the panel that has it', () => {
  assert.deepEqual(old.targetOf('shop-web-1'), { kind: 'stack', name: 'shop' })
  assert.deepEqual(old.targetOf('web'), { kind: 'containers', name: 'web', containers: [{ id: 'web', name: 'web', image: 'nginx:1', downloaded: false }] })
  // The panel did not deploy this one, and it changes container by container.
  const cache = { id: 'other-cache-1', name: 'other-cache-1', image: 'redis:8', downloaded: true }
  assert.deepEqual(old.targetOf('other-cache-1'), { kind: 'containers', name: 'other-cache-1', containers: [cache] })
  assert.deepEqual(old.targetOfStack('other'), { kind: 'containers', name: 'other', containers: [cache] })
  assert.deepEqual(old.targetOfStack('shop'), { kind: 'stack', name: 'shop' })
})

test('the container of the panel, and what is new, have nothing to update', () => {
  assert.equal(old.targetOf('panel'), undefined)
  assert.equal(old.targetOf('new'), undefined)
  assert.equal(old.targetOfStack('nothing'), undefined)
})

test('targetsOf has each stack once', () => {
  assert.deepEqual(targetsOf(nginx.containers, old).map((target) => `${target.kind} ${target.name}`), ['containers web', 'stack shop'])
})

test('toDownload has each image once, and not the ones that are there', () => {
  const one = (name: string, from: string, downloaded = false) => ({ id: name, name, image: from, downloaded })
  assert.deepEqual(toDownload([one('a', 'nginx:1'), one('b', 'nginx:1'), one('c', 'redis:8', true)]), ['nginx:1'])
})

test('knownOf says the same of all the images of a container or a stack', () => {
  const at = (day: number) => `2026-12-0${day}T10:00:00Z`
  const images = [
    image('nginx:1', [user('web'), user('new', { outdated: false }), user('shop-web-1', { stack: 'shop', outdated: false })], { checkedAt: at(3) }),
    image('redis:8', [user('shop-cache-1', { stack: 'shop', outdated: false })], { state: 'current', checkedAt: at(2) }),
    image('own:1', [user('blog-app-1', { stack: 'blog', outdated: false })], { state: 'unknown', problem: 'denied', checkedAt: at(1) }),
    image('mysql:9', [user('blog-data-1', { stack: 'blog', outdated: false })], { state: 'waiting' }),
  ]
  assert.deepEqual(knownOf(images, { container: 'web' }), { state: 'outdated', checkedAt: at(3), problems: [], single: true })
  // The image is old for another container, and not for these.
  assert.deepEqual(knownOf(images, { container: 'new' }), { state: 'current', checkedAt: at(3), problems: [], single: true })
  assert.deepEqual(knownOf(images, { stack: 'shop' }), { state: 'current', checkedAt: at(2), problems: [], single: false })
  assert.deepEqual(knownOf(images, { stack: 'blog' }), { state: 'unknown', checkedAt: at(1), problems: [{ image: 'own:1', problem: 'denied' }], single: false })
  assert.deepEqual(knownOf(images, { container: 'blog-data-1' }), { state: 'waiting', checkedAt: undefined, problems: [], single: true })
  // What somebody built in the server has nothing to check.
  assert.equal(knownOf(images, { container: 'built' }), undefined)
})
