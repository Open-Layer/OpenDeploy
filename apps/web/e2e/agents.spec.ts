import { docker, forgetCopier, forgetImage, image, removeContainers, testName } from './docker.ts'
import { dockerHost, expect, newAgent, origin, test } from './support.ts'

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

test('an agent restarts a server only with a token that says so', async ({ page }) => {
  const create = async (name: string, restart: boolean) => {
    await page.goto('/agents')
    await page.getByRole('button', { name: 'Create a token for an agent' }).click()
    const dialog = page.getByRole('dialog', { name: 'Create a token for an agent' })
    const box = dialog.getByLabel('It can restart the server')
    await dialog.getByLabel('Name', { exact: true }).fill(name)
    await expect(box).not.toBeChecked()
    // It is only for a token that operates.
    await dialog.getByLabel('What it can do').selectOption('viewer')
    await expect(box).toBeHidden()
    await dialog.getByLabel('What it can do').selectOption('operator')
    await box.setChecked(restart)
    await dialog.getByRole('button', { name: 'Create the token' }).click()
    await expect(dialog).toBeHidden()
    const token = (await page.getByText(/^odp_/).textContent()) ?? ''
    const answer = await page.request.post(`${origin}/mcp`, { headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' }, data: { jsonrpc: '2.0', id: 1, method: 'tools/list', params: {} } })
    const { result } = (await answer.json()) as { result: { tools: { name: string }[] } }
    return result.tools.map((tool) => tool.name)
  }
  const plain = await create('Plain agent', false)
  expect(plain).toEqual(expect.arrayContaining(['create_container', 'update_container', 'add_domain', 'delete_volume', 'create_network', 'pull_image']))
  expect(plain).not.toContain('restart_server')
  expect(await create('Agent that restarts', true)).toContain('restart_server')

  await page.goto('/settings')
  await expect(page.getByRole('listitem').filter({ hasText: 'Agent that restarts' }).getByText('Restarts', { exact: true })).toBeVisible()
  await expect(page.getByRole('listitem').filter({ hasText: 'Plain agent' }).getByText('Restarts', { exact: true })).toHaveCount(0)
})

// What the tools do in a real Docker. The ones of the domains are in
// domains.spec.ts, which has a proxy.
test.describe('with a Docker', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  const run = testName()
  const started = Math.floor(Date.now() / 1000)
  const name = `${run}-web`
  const data = `${run}-data`
  const network = `${run}-net`

  test.afterAll(async () => {
    if (dockerHost) {
      await removeContainers(run)
      await docker('DELETE', `/volumes/${data}`)
      await docker('DELETE', `/networks/${network}`)
      await docker('DELETE', `/images/${run}:old`)
      await forgetCopier(started)
    }
  })

  test('an agent closes a port of a container without losing anything', async ({ page }) => {
    test.setTimeout(240_000)
    await page.goto('/')
    const agent = await newAgent(page, { name: run, scope: 'operator' })

    await forgetImage()
    await agent.refused('create_container', { name, image }, 'image.missing')
    expect(await agent.done('pull_image', { image })).toBe('Done.')
    await agent.done('create_volume', { name: data })
    await agent.done('create_container', {
      name,
      image,
      command: ['sh', '-c', 'echo started >> /data/history; exec sleep 600'],
      init: true,
      env: [{ name: 'GREETING', value: 'hello' }],
      ports: [{ hostIp: '127.0.0.1', containerPort: 80 }],
      mounts: [{ type: 'volume', source: data, target: '/data' }],
      restartPolicy: 'unless-stopped',
    })

    interface Inspected {
      Id: string
      Config: { Env: string[] }
      HostConfig: { PortBindings: object | null; RestartPolicy: { Name: string } }
      Mounts: { Name: string; Destination: string }[]
      NetworkSettings: { Networks: object }
      State: { Running: boolean }
    }
    const inspect = async () => (await docker<Inspected>('GET', `/containers/${name}/json`)).body
    const before = await inspect()
    expect(Object.keys(before.HostConfig.PortBindings ?? {})).toEqual(['80/tcp'])

    // An agent changes what get_container says, and sends it back.
    const { config } = JSON.parse(await agent.done('get_container', { id: name })) as { config: Record<string, unknown> }
    const { ports, ...rest } = config
    expect(ports).toHaveLength(1)
    await agent.done('update_container', { id: name, ...rest })
    const after = await inspect()
    expect(after.Id).not.toBe(before.Id)
    expect(after.State.Running).toBe(true)
    expect(Object.keys(after.HostConfig.PortBindings ?? {})).toEqual([])
    expect(after.HostConfig.RestartPolicy.Name).toBe('unless-stopped')
    expect(after.Config.Env).toContain('GREETING=hello')
    expect(after.Mounts).toMatchObject([{ Name: data, Destination: '/data' }])

    // The two containers wrote in the same volume.
    expect(await agent.done('list_volume_files', { name: data })).toContain('"name":"history"')
    expect(JSON.parse(await agent.done('read_volume_file', { name: data, path: '/history' }))).toMatchObject({ text: 'started\nstarted\n' })

    await agent.done('create_network', { name: network })
    await agent.done('connect_network', { id: network, container: name })
    expect(Object.keys((await inspect()).NetworkSettings.Networks)).toContain(network)
    expect(await agent.done('get_network', { id: network })).toContain(name)
    await agent.done('disconnect_network', { id: network, container: name })
    expect(Object.keys((await inspect()).NetworkSettings.Networks)).not.toContain(network)
    await agent.done('delete_network', { id: network })
    expect((await docker('GET', `/networks/${network}`)).status).toBe(404)

    // Docker does not delete the data of a container that exists.
    expect((await agent.use('delete_volume', { name: data })).failed).toBe(true)
    await agent.done('control_container', { id: name, action: 'stop' })
    await agent.done('delete_container', { id: name })
    expect((await docker('GET', `/volumes/${data}`)).status).toBe(200)
    await agent.done('delete_volume', { name: data })
    expect((await docker('GET', `/volumes/${data}`)).status).toBe(404)

    await docker('POST', `/images/${image}/tag?repo=${run}&tag=old`)
    await agent.done('delete_image', { id: `${run}:old` })
    expect((await docker('GET', `/images/${run}:old/json`)).status).toBe(404)
    expect((await docker('GET', `/images/${image}/json`)).status).toBe(200)
  })

  test('an agent does not give a container access to the server, also with the token of an administrator', async ({ page }) => {
    await page.goto('/')
    const agent = await newAgent(page, { name: `${run}-all`, scope: 'all' })
    await agent.done('pull_image', { image })
    const strong = { name: `${run}-strong`, image }
    await agent.refused('create_container', { ...strong, mounts: [{ type: 'bind', source: '/etc', target: '/host' }] }, 'container.host_access')
    await agent.refused('create_container', { ...strong, networks: ['host'] }, 'container.host_access')
    await agent.refused('create_container', { ...strong, privileged: true }, 'does not have this argument')
    expect((await docker('GET', `/containers/${strong.name}/json`)).status).toBe(404)
  })
})
