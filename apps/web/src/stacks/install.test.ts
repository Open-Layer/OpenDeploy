import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerSummary } from '../api/schema.ts'
import { portsInUse, stackNameFrom, textIn } from './install.ts'

test('the name of a stack comes from the one of its code', () => {
  assert.equal(stackNameFrom('wordpress', new Set()), 'wordpress')
  assert.equal(stackNameFrom('wordpress', new Set(['wordpress', 'wordpress-2'])), 'wordpress-3')
  assert.equal(stackNameFrom(' Página de Ñandú (v2)! ', new Set()), 'pagina-de-nandu-v2')
  assert.equal(stackNameFrom('日本', new Set()), 'app')
  const long = stackNameFrom('a'.repeat(200), new Set(['a'.repeat(58)]))
  assert.match(long, /^[a-z0-9][a-z0-9_-]{0,62}$/)
})

test('in a project, it is what goes after its prefix', () => {
  assert.equal(stackNameFrom('blog', new Set(['blog']), 'php'), 'blog')
  assert.equal(stackNameFrom('blog', new Set(['php-blog']), 'php'), 'blog-2')
  assert.equal(stackNameFrom('php-api', new Set(), 'php'), 'api')
  assert.equal(stackNameFrom('PHP', new Set(), 'php'), 'app')
  assert.equal(stackNameFrom('phpmyadmin', new Set(), 'php'), 'phpmyadmin')
  assert.ok(`php-${stackNameFrom('a'.repeat(200), new Set(), 'php')}`.length <= 63)
})

test('the ports in use come from the containers', () => {
  const container = (name: string, hostPort: number) => ({ name, ports: [{ containerPort: 80, hostIp: '', hostPort, protocol: 'tcp' }] }) as unknown as ContainerSummary
  assert.deepEqual([...portsInUse([container('web', 8080), container('inside', 0)])], [[8080, 'web']])
})

test('a text is in the language of the person', () => {
  assert.equal(textIn('es', { en: 'Port', es: 'Puerto' }), 'Puerto')
  assert.equal(textIn('es', { en: 'Port', es: '' }), 'Port')
})
