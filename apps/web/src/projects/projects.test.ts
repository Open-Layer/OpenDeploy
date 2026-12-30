import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerSummary, Project, StackSummary } from '../api/schema.ts'
import { canJoin, finderOf, healthOf, isIn, itemsOf } from './projects.ts'

const project = (more: Partial<Project>): Project => ({ id: 1, name: 'Shop', prefix: 'shop', description: '', network: 'shop', stacks: [], containers: [], createdAt: '', updatedAt: '', ...more })
const container = (name: string, more: Partial<ContainerSummary> = {}): ContainerSummary => ({
  createdAt: '', health: '', id: name, image: 'nginx', imageId: '', name, networks: [], ports: [], pod: '', stack: '', self: false, service: '', state: 'running', status: '', ...more,
})

const shop = project({ stacks: ['web'], containers: ['cache'] })
const blog = project({ id: 2, name: 'Blog', containers: ['web'] })

test('finderOf tells a stack and a container with the same name apart', () => {
  const { ofStack, ofContainer } = finderOf([shop, blog])
  assert.equal(ofStack('web'), shop)
  assert.equal(ofStack('cache'), undefined)
  assert.equal(ofContainer(container('web')), blog)
  assert.equal(ofContainer(container('web', { stack: 'web' })), shop)
  assert.equal(ofContainer(container('web', { stack: 'other' })), undefined)
})

test('isIn chooses everything, what is in no project, or one of them', () => {
  assert.deepEqual([isIn('', undefined), isIn('', shop)], [true, true])
  assert.deepEqual([isIn('none', undefined), isIn('none', shop)], [true, false])
  assert.deepEqual([isIn('1', undefined), isIn('1', shop), isIn('1', blog)], [false, true, false])
})

test('healthOf counts the containers of the stacks too', () => {
  const all = [
    container('web-1', { stack: 'web' }),
    container('web-2', { stack: 'web', health: 'unhealthy' }),
    container('web-3', { stack: 'web', state: 'restarting' }),
    container('cache', { state: 'exited', health: 'unhealthy' }),
    container('web'),
  ]
  assert.deepEqual(healthOf(shop, all), { total: 4, running: 2, failing: 2 })
  assert.deepEqual(healthOf(project({}), all), { total: 0, running: 0, failing: 0 })
})

test('itemsOf leaves out the containers of the stacks', () => {
  const stack = { name: 'web' } as StackSummary
  assert.deepEqual(itemsOf([stack], [container('web-1', { stack: 'web' }), container('cache')]), [
    { kind: 'stack', name: 'web' },
    { kind: 'container', name: 'cache', networks: [] },
  ])
})

test('canJoin leaves out the containers without a network of their own', () => {
  assert.equal(canJoin(['bridge'], 'shop'), true)
  assert.equal(canJoin(['bridge', 'shop'], 'shop'), false)
  assert.equal(canJoin(['host'], 'shop'), false)
  assert.equal(canJoin([], 'shop'), false)
  assert.equal(canJoin(undefined, 'shop'), false)
  assert.equal(canJoin(['bridge'], ''), false)
})
