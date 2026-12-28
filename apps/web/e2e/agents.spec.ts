import { expect, origin, test } from './support.ts'

test('an agent connects with what the page says', async ({ page }) => {
  await page.goto('/agents')
  const setup = page.getByLabel('What to copy')
  await expect(setup).toHaveText(`claude mcp add --transport http opendeploy ${origin}/mcp --header "Authorization: Bearer YOUR_TOKEN"`)

  await page.getByRole('button', { name: 'Create a token for an agent' }).click()
  const dialog = page.getByRole('dialog', { name: 'Create a token for an agent' })
  await dialog.getByLabel('Name', { exact: true }).fill('Coding agent')
  await dialog.getByLabel('What it can do').selectOption('sandboxes')
  await dialog.getByRole('button', { name: 'Create the token' }).click()
  await expect(dialog).toBeHidden()
  const token = (await page.getByText(/^odp_/).textContent()) ?? ''
  await expect(setup).toContainText(`Bearer ${token}`)
  await page.getByLabel('Program', { exact: true }).selectOption('cursor')
  const file = JSON.parse((await setup.textContent()) ?? '') as { mcpServers: { opendeploy: { url: string; headers: Record<string, string> } } }

  // What the program does with that file.
  const { url, headers } = file.mcpServers.opendeploy
  const say = async (method: string, params: object = {}) => {
    const answer = await page.request.post(url, { headers: { ...headers, 'Content-Type': 'application/json' }, data: { jsonrpc: '2.0', id: 1, method, params } })
    expect(answer.status(), method).toBe(200)
    return ((await answer.json()) as { result: Record<string, unknown> }).result
  }
  expect(await say('initialize', { protocolVersion: '2025-11-25', capabilities: {}, clientInfo: { name: 'test', version: '1' } })).toMatchObject({ serverInfo: { name: 'opendeploy' } })
  const { tools } = (await say('tools/list')) as { tools: { name: string }[] }
  expect(tools.map(({ name }) => name)).toContain('open_sandbox')
  expect(tools.map(({ name }) => name)).not.toContain('create_stack')
  expect(await say('tools/call', { name: 'list_servers', arguments: {} })).toMatchObject({ isError: false })
  expect(await say('tools/call', { name: 'list_stacks', arguments: {} })).toMatchObject({ isError: true, content: [{ text: expect.stringContaining('auth.forbidden') }] })

  // Another visit does not show the token again.
  await page.reload()
  await expect(setup).toContainText('YOUR_TOKEN')
  await expect(page.getByText(token)).toHaveCount(0)
})
