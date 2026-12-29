import assert from 'node:assert/strict'
import { test } from 'node:test'
import { clientIds, noToken, setupOf } from './clients.ts'

const origin = 'https://panel.example.com'

test('every program gets the address of the panel, and the token when it does not ask for it', () => {
  for (const client of clientIds) {
    const setup = setupOf(client, origin, 'odp_secret')
    assert.ok(setup.text.includes('https://panel.example.com/mcp'), client)
    assert.equal(setup.text.includes('odp_secret'), setup.hasToken, client)
  }
  assert.ok(setupOf('claude', origin, noToken).text.endsWith('--header "Authorization: Bearer YOUR_TOKEN"'))
})

test('the files of the programs that use JSON are JSON', () => {
  const code = JSON.parse(setupOf('vscode', origin, 'odp_secret').text) as { inputs: { id: string }[]; servers: { opendeploy: { headers: Record<string, string> } } }
  assert.equal(code.servers.opendeploy.headers.Authorization, `Bearer \${input:${code.inputs[0]?.id}}`)
  const cursor = JSON.parse(setupOf('cursor', origin, 'odp_secret').text) as { mcpServers: { opendeploy: { url: string } } }
  assert.equal(cursor.mcpServers.opendeploy.url, 'https://panel.example.com/mcp')
})
