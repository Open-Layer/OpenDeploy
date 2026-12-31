import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { test } from 'node:test'
import { operations } from '../api/schema.ts'
import { fieldsOf, groupsOf, typeOf, type Contract } from './contract.ts'

const contract = JSON.parse(readFileSync(path.resolve(import.meta.dirname, '../../../../docs/openapi.json'), 'utf8')) as Contract
const groups = groupsOf(contract)
const byId = new Map(groups.flatMap((group) => group.operations).map((operation) => [operation.id, operation]))

test('the page has every operation of the API, once, except the ones that nobody should start to use', () => {
  const old = Object.values(contract.paths).flatMap((methods) => Object.values(methods)).filter(({ deprecated }) => deprecated)
  assert.deepEqual([...new Set(old.flatMap(({ tags }) => tags))].sort(), ['Domains', 'Templates'])
  assert.deepEqual([...byId.keys(), ...old.map(({ operationId }) => operationId)].sort(), Object.keys(operations).sort())
  assert.equal(groups.flatMap((group) => group.operations).length, byId.size)
  assert.equal(groups[0]?.name, 'Meta')
})

test('an operation says what it needs and what it answers', () => {
  const logs = byId.get('containersLogs')
  assert.equal(logs?.method, 'GET')
  assert.equal(logs?.permission, 'resources.read')
  assert.deepEqual(logs?.parameters.map((field) => field.name), ['server', 'id', 'tail', 'since'])
  assert.deepEqual(logs?.parameters[2]?.limits, ['minimum 0', 'maximum 10000'])
  assert.equal(logs?.parameters[3]?.type, 'date-time')
  assert.equal(logs?.answer.kind, 'stream')
  assert.equal(byId.get('containersTerminal')?.answer.kind, 'socket')
  assert.equal(byId.get('volumesDownload')?.answer.kind, 'file')
  assert.equal(byId.get('containersDelete')?.answer.kind, 'empty')
  assert.equal(byId.get('containersList')?.answer.type, 'object[]')
})

test('the fields inside of others have their whole name', () => {
  const create = byId.get('containersCreate')
  const names = create?.body.map((field) => field.name) ?? []
  assert.ok(names.includes('name'))
  assert.ok(names.includes('env[].name'), names.join(', '))
  const policy = create?.body.find((field) => field.name === 'restartPolicy')
  assert.ok(policy?.values.includes('unless-stopped'), JSON.stringify(policy))
})

test('the types are short', () => {
  const nullable = { anyOf: [{ type: 'object', properties: { a: { type: 'string' } } }, { type: 'null' }] }
  assert.equal(typeOf(contract, { type: ['string', 'null'] }), 'string | null')
  assert.equal(typeOf(contract, nullable), 'object | null')
  assert.equal(typeOf(contract, { type: 'array', items: { type: 'array', items: { type: 'integer' } } }), 'integer[][]')
  assert.equal(typeOf(contract, { type: 'object', additionalProperties: { type: 'string' } }), 'map<string>')
  assert.equal(typeOf(contract, {}), 'any')
  assert.deepEqual(fieldsOf(contract, nullable).map((field) => field.name), ['a'])
})

test('a type that has itself inside does not go on forever', () => {
  const loop: Contract = { ...contract, components: { schemas: { Node: { type: 'object', properties: { next: { $ref: '#/components/schemas/Node' } } } } } }
  assert.ok(fieldsOf(loop, { $ref: '#/components/schemas/Node' }).length < 20)
})
