import assert from 'node:assert/strict'
import { test } from 'node:test'
import { freeName, nameIn, volumeIn } from './names.ts'

test('a name starts with the one of its project', () => {
  assert.equal(nameIn('php', 'mariadb'), 'php-mariadb')
  assert.equal(nameIn('', 'MariaDB'), 'MariaDB')
})

test('a name that somebody has gets a number', () => {
  const taken = new Set(['mariadb', 'mariadb-2', 'php-mariadb'])
  const isTaken = (name: string) => taken.has(name)
  assert.equal(freeName('redis', isTaken), 'redis')
  assert.equal(freeName('mariadb', isTaken), 'mariadb-3')
  assert.equal(freeName('mariadb-2', isTaken), 'mariadb-3')
  assert.equal(freeName('mariadb', (name) => isTaken(nameIn('php', name))), 'mariadb-2')
})

test('a new volume is of the project, and one that exists stays as it is', () => {
  const existing = new Set(['data'])
  assert.equal(volumeIn('php', 'files', existing), 'php-files')
  assert.equal(volumeIn('php', 'data', existing), 'data')
  assert.equal(volumeIn('php', 'php-files', existing), 'php-files')
  assert.equal(volumeIn('php', '', existing), '')
  assert.equal(volumeIn('', 'files', existing), 'files')
  assert.equal(volumeIn('php', 'files', undefined), 'files')
})
