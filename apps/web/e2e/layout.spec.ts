import { expect, test } from './support.ts'

// The layout, on a computer and on a phone. This file runs once for each.

const pages = [
  ...['/', '/projects', '/projects/99', '/catalog', '/catalog/_new', '/stacks', '/stacks/_new', '/domains', '/containers', '/images', '/images/updates', '/volumes', '/networks', '/networks/ports', '/backups', '/sandboxes', '/checks', '/system'],
  ...['/alerts', '/registries', '/git', '/servers', '/notifications', '/notifications/alerts', '/users', '/audit', '/settings', '/agents', '/api-docs', '/no-such-page'],
]

test('the sections are in a side menu, or in a drawer on a narrow screen', async ({ page, isMobile }) => {
  await page.goto('/')
  const menu = page.getByRole('navigation', { name: 'Sections' })

  if (!isMobile) {
    await expect(menu).toBeVisible()
    await expect(page.getByRole('button', { name: 'Open the menu' })).toBeHidden()
    await menu.getByRole('link', { name: 'Users' }).click()
    await expect(page.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible()
    await expect(menu.getByRole('link', { name: 'Users' })).toHaveAttribute('aria-current', 'page')
    return
  }

  await expect(menu).toBeHidden()
  await page.getByRole('button', { name: 'Open the menu' }).click()
  const drawer = page.getByRole('dialog', { name: 'Sections' })
  await expect(drawer.getByRole('link', { name: 'Users' })).toBeVisible()

  // Choosing a section closes the drawer.
  await drawer.getByRole('link', { name: 'Users' }).click()
  await expect(page.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible()
  await expect(drawer).toBeHidden()

  // So does Escape.
  await page.getByRole('button', { name: 'Open the menu' }).click()
  await expect(drawer).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()
})

test('a person closes the groups of the menu, and the browser remembers it', async ({ page, isMobile }) => {
  const menu = isMobile ? page.getByRole('dialog', { name: 'Sections' }) : page.getByRole('navigation', { name: 'Sections' })
  const open = async () => {
    if (isMobile) {
      await page.getByRole('button', { name: 'Open the menu' }).click()
    }
  }
  await page.goto('/images')
  await open()
  await expect(menu.getByRole('button', { expanded: true })).toHaveText(['Applications', 'Docker', 'Connections', 'Administration'])
  await expect(menu.getByRole('link', { name: 'Containers' })).toBeVisible()
  await menu.getByRole('button', { name: 'Docker' }).click()
  await menu.getByRole('button', { name: 'Connections' }).click()
  for (const again of [false, true]) {
    if (again) {
      await page.reload()
      await open()
    }
    await expect(menu.getByRole('button', { expanded: false })).toHaveText(['Docker', 'Connections'])
    await expect(menu.getByRole('link', { name: 'Containers' })).toHaveCount(0)
    await expect(menu.getByRole('link', { name: 'Git' })).toHaveCount(0)
    // It still says where the person is.
    await expect(menu.getByRole('link', { name: 'Images' })).toHaveAttribute('aria-current', 'page')
  }
  await menu.getByRole('button', { name: 'Docker' }).click()
  await expect(menu.getByRole('link', { name: 'Containers' })).toBeVisible()
})

test('no page is wider than the screen', async ({ page }) => {
  for (const path of pages) {
    await page.goto(path)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    // The page with its data, and not while it asks for it.
    await expect(page.locator('main div.animate-pulse')).toHaveCount(0)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})

test('every page fits in a very narrow screen', async ({ page }) => {
  // It is also what a person sees with the page four times bigger.
  await page.setViewportSize({ width: 320, height: 640 })
  for (const path of pages) {
    await page.goto(path)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await expect(page.locator('main div.animate-pulse')).toHaveCount(0)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect.soft(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})

test('a long name does not make the page wider', async ({ page }) => {
  // The names of an image by its digest and of a container of a project are
  // this long. The answers are of the test, so it does not need Docker.
  const name = `registry.example.com/team/${'a-long-name-'.repeat(12)}`
  const created = '2026-12-27T10:00:00Z'
  await page.route('**/api/v1/servers/1/containers', (route) =>
    route.fulfill({
      json: [
        {
          id: 'a1', name: name.replaceAll('/', '-'), image: name, imageId: 'sha256:1', state: 'running', status: 'Up 2 hours', health: '',
          created, stack: '', service: '', self: false, ports: [], networks: [],
        },
      ],
    }),
  )
  await page.route('**/api/v1/servers/1/images', (route) => route.fulfill({ json: [{ id: 'sha256:1', tags: [name, `${name}:2`], digests: [], created, size: 1000, usedBy: [] }] }))
  for (const path of ['/containers', '/images']) {
    await page.goto(path)
    await expect(page.getByRole('main').getByRole('group', { name: /a-long-name/ })).toBeVisible()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})

test('a stack with long names and long lines stays inside the screen', async ({ page }) => {
  const name = `a-${'long-'.repeat(12)}x`
  const at = '2026-12-27T10:00:00Z'
  const summary = { name, managed: true, self: false, state: 'failed', containers: 1, running: 1, unhealthy: 1, updatedAt: at, deployedAt: at, about: null }
  const service = `the-service-${'of-the-team-'.repeat(5)}`
  const member = {
    id: 'a1', name: `${name}-${service}-1`, image: `registry.example.com/team/${'a-long-name-'.repeat(12)}`, imageId: 'sha256:1', state: 'running', status: 'Up 2 hours',
    health: 'unhealthy', createdAt: at, stack: name, service, self: false, ports: [], networks: [],
  }
  const problem = { code: 'stack.start_failed', detail: `exit code 1\n${'without-spaces-'.repeat(20)}`, field: `services.${service}`, restored: true }
  const deployment = { state: 'failed', startedAt: at, finishedAt: at, services: [{ service, step: 'failed', current: 0, total: 0 }], problem }
  const text = { file: `services:\n  web:\n    image: ${'a-long-name-'.repeat(20)}\n`, variables: `TOKEN=${'x'.repeat(300)}\n`, at }
  await page.route('**/api/v1/servers/1/stacks', (route) => route.fulfill({ json: [summary] }))
  await page.route(`**/api/v1/servers/1/stacks/${name}`, (route) =>
    route.fulfill({ json: { ...summary, members: [member], networks: [`${name}_default`], volumes: [`${name}_${'data-'.repeat(12)}`], deployment } }),
  )
  await page.route(`**/api/v1/servers/1/stacks/${name}/source`, (route) => route.fulfill({ json: { last: { ...text, at: '2026-12-27T11:00:00Z', variables: '' }, deployed: text, previous: null } }))
  for (const [path, shown] of [
    ['/stacks', page.getByRole('main').getByRole('group', { name })],
    [`/stacks/${name}`, page.getByRole('group', { name: 'Last deployment' })],
    [`/stacks/${name}/file`, page.getByRole('group', { name: 'Versions' })],
  ] as const) {
    await page.goto(path)
    await expect(shown).toBeVisible()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
  // The buttons stay at hand, whatever the length of the file.
  await expect(page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true })).toBeInViewport()
})

test('an application with long texts stays inside the screen', async ({ page }) => {
  const long = `A-${'long-word-'.repeat(6)}x`
  const text = { en: long.repeat(4), es: long.repeat(4) }
  const summary = { id: '7', name: long, description: text, category: 'tools', website: 'https://example.com', custom: true, updatedAt: '2026-12-27T10:00:00Z' }
  const question = { label: { en: long, es: long }, help: text, default: 'x'.repeat(200), required: true, generate: 0, choices: [], opens: '' }
  const questions = [
    { ...question, name: 'TEXT', type: 'text' },
    { ...question, name: 'SECRET', type: 'password' },
    { ...question, name: 'YES', type: 'boolean', default: 'true' },
    { ...question, name: 'ONE', type: 'choice', choices: ['x'.repeat(200)] },
    { ...question, name: 'WHO', type: 'address', default: '0.0.0.0' },
  ]
  const file = `services:\n  web:\n    image: ${'a-long-name-'.repeat(20)}\n`
  await page.route('**/api/v1/templates', (route) => route.fulfill({ json: [summary] }))
  await page.route('**/api/v1/templates/7', (route) => route.fulfill({ json: { ...summary, file, questions, after: text } }))
  await page.route('**/api/v1/servers/1/stacks', (route) => route.fulfill({ json: [] }))
  await page.route('**/api/v1/servers/1/containers', (route) => route.fulfill({ json: [] }))
  const main = page.getByRole('main')
  for (const [path, shown] of [
    ['/catalog', main.getByRole('group', { name: long })],
    ['/catalog/7', main.getByRole('button', { name: 'Install', exact: true })],
    ['/catalog/7/edit', main.getByRole('button', { name: 'Save' })],
  ] as const) {
    await page.goto(path)
    await expect(shown).toBeVisible()
    if (path === '/catalog/7') {
      await page.getByText('See the file').click()
    }
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})

test('several servers with long names stay inside the screen', async ({ page, isMobile }) => {
  const name = `shop-${'of-the-team-'.repeat(4)}x`
  const since = '2026-12-28T10:00:00Z'
  const permissions = ['resources.read', 'resources.write', 'containers.run', 'secrets.read', 'system.prune']
  const far = {
    id: 2, name, address: `${'a-long-name.'.repeat(8)}example.com`, local: false, tags: ['x'.repeat(32), 'production', 'web'], state: 'disconnected', problem: 'refused', since,
    engineState: 'unknown', system: 'Alpine Linux v3.23', permissions, connection: { username: 'root', port: 22, fingerprint: `SHA256:${'x'.repeat(43)}` },
  }
  const here = { ...far, id: 1, name: '', address: '', local: true, tags: [], state: 'connected', problem: '', engineState: 'ready', connection: null }
  const none = { at: since, cpu: null, memory: null, load: null, uptimeSeconds: 0, storage: null }
  await page.route('**/api/v1/servers', (route) => route.fulfill({ json: [here, far] }))
  await page.route('**/api/v1/servers/overview', (route) =>
    route.fulfill({
      json: [
        { server: here, host: { ...none, storage: { total: 1e12, used: 9e11, free: 1e11 } }, counts: { containers: 1200, running: 1100, problems: 100 } },
        { server: far, host: none, counts: null },
      ],
    }),
  )
  await page.route('**/api/v1/servers/2/**', (route) => route.fulfill({ status: 503, json: { code: 'server.not_connected', title: 'Service Unavailable', status: 503, detail: '' } }))
  const main = page.getByRole('main')
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  for (const [path, shown] of [
    ['/servers', main.getByRole('group', { name })],
    ['/servers/2', main.getByRole('heading', { name, level: 1 })],
    ['/servers/2/containers', main.getByRole('heading', { name: 'The server does not accept the key of the panel' })],
    ['/servers/2/stacks/_new', main.getByRole('alert')],
  ] as const) {
    await page.goto(path)
    await expect(shown).toBeVisible()
    expect(await wide(), `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
  if (isMobile) {
    // The menu is closed, so the page says which server it is about.
    await expect(main.getByText(name, { exact: true })).toBeVisible()
  }

  await page.goto('/servers')
  for (const [button, item, dialog] of [
    ['Add a server', '', 'Add a server'],
    ['SSH key', '', 'SSH key'],
    [`Actions for ${name}`, 'Edit', `Edit ${name}`],
    [`Actions for ${name}`, 'Delete', `Delete ${name}?`],
  ] as const) {
    await main.getByRole('button', { name: button }).click()
    if (item) {
      await page.getByRole('menuitem', { name: item }).click()
    }
    const box = await page.getByRole('dialog', { name: dialog }).boundingBox()
    expect(box!.x, dialog).toBeGreaterThanOrEqual(0)
    expect(box!.x + box!.width, dialog).toBeLessThanOrEqual(page.viewportSize()!.width)
    expect(await wide(), `${dialog} scrolls sideways`).toBeLessThanOrEqual(0)
    await page.keyboard.press('Escape')
  }
})

test('the ports of several servers say which containers ask for the same one', async ({ page, isMobile }) => {
  const permissions = ['resources.read']
  const here = {
    id: 1, name: '', address: '', local: true, tags: [], state: 'connected', problem: '', since: '2026-12-28T10:00:00Z', engineState: 'ready', system: '', permissions, connection: null,
  }
  const long = `shop-${'of-the-team-'.repeat(4)}web-1`
  const port = { port: 8080, protocol: 'tcp', address: '', containerPort: 80, containerId: 'a', container: long, stack: 'shop', service: 'web', self: false, state: 'in_use', clashesWith: ['old'] }
  const old = { ...port, address: '127.0.0.1', containerId: 'b', container: 'old', stack: '', service: '', state: 'reserved', clashesWith: [long] }
  await page.route('**/api/v1/servers', (route) => route.fulfill({ json: [here, { ...here, id: 2, name: 'berlin', local: false }, { ...here, id: 3, name: 'paris', local: false }] }))
  await page.route('**/api/v1/servers/1/ports', (route) => route.fulfill({ json: [port, old] }))
  await page.route('**/api/v1/servers/2/ports', (route) => route.fulfill({ json: [{ ...port, port: 53, protocol: 'udp', container: 'dns', stack: '', clashesWith: [] }] }))
  await page.route('**/api/v1/servers/3/ports', (route) => route.fulfill({ status: 503, json: { code: 'server.not_connected', title: 'Service Unavailable', status: 503, detail: '' } }))
  const main = page.getByRole('main')

  await page.goto('/servers/2/networks/ports')
  await expect(main.getByText('There are no port conflicts')).toBeVisible()
  await expect(main.getByRole('group', { name: 'berlin' }).getByRole('row', { name: /dns.*53/ })).toContainText('In use')

  await main.getByRole('button', { name: 'All of them' }).click()
  await expect(main.getByText('1 port with a conflict')).toBeVisible()
  await expect(main.getByRole('group', { name: 'paris' })).toContainText('The panel is not connected to this server.')
  const reserved = main.getByRole('row', { name: /old.*8080/ }).filter({ hasText: 'Reserved' })
  await expect(reserved).toContainText(`Conflict with ${long}`)
  await expect(reserved.getByText('127.0.0.1').filter({ visible: true })).toBeVisible()
  if (!isMobile) {
    await expect(main.getByRole('columnheader', { name: 'Address' })).toHaveCount(2)
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

  await main.getByRole('searchbox', { name: 'Search by port, container or stack' }).fill('dns')
  await expect(main.getByRole('row', { name: /8080/ })).toHaveCount(0)
  await expect(main.getByRole('group', { name: 'paris' })).toBeHidden()
  await main.getByRole('link', { name: 'dns' }).click()
  await expect(page).toHaveURL(/\/servers\/2\/containers\/dns$/)
})

test('a project with long names stays inside the screen', async ({ page }) => {
  const name = `shop-${'of-the-team-'.repeat(8)}x`
  const at = '2026-12-28T10:00:00Z'
  const project = { id: 7, name: name.slice(0, 64), description: name.repeat(4), network: name.toLowerCase(), stacks: [name], containers: [`gone-${name}`], createdAt: at, updatedAt: at }
  const summary = { name, managed: true, self: false, state: 'deployed', containers: 1, running: 1, unhealthy: 0, updatedAt: at, deployedAt: at, about: null }
  await page.route('**/api/v1/servers/1/projects', (route) => route.fulfill({ json: [project] }))
  await page.route('**/api/v1/servers/1/stacks', (route) => route.fulfill({ json: [summary] }))
  await page.route('**/api/v1/servers/1/containers', (route) => route.fulfill({ json: [] }))
  const main = page.getByRole('main')
  for (const [path, shown] of [
    ['/projects', main.getByRole('group', { name: project.name })],
    ['/projects/7', main.getByRole('group', { name, exact: true })],
    ['/stacks', main.getByRole('group', { name, exact: true })],
  ] as const) {
    await page.goto(path)
    await expect(shown).toBeVisible()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})

test('a sandbox with a long name stays inside the screen', async ({ page }) => {
  const name = 'try-the-parser-of-the-team-again-and-again'.slice(0, 40)
  const sandbox = {
    name, container: `opendeploy-sandbox-${name}`, image: `registry.example.com/${'the-team/'.repeat(8)}tools:1`, mine: false, cpus: 1.5, memory: 536870912, internet: true, runtime: 'io.containerd.runsc.v1',
    port: 3000, hostPort: 32768, public: true, createdAt: '2026-12-28T10:00:00Z', endsAt: new Date(Date.now() + 65_000).toISOString(),
  }
  const options = { templates: [{ id: 'python', name: 'Python 3.14', image: 'python:3.14-slim' }], cpus: 4, memory: 8589934592, runtimes: ['runsc'], limit: 20 }
  await page.route('**/api/v1/servers/1/sandboxes', (route) => route.fulfill({ json: [sandbox] }))
  await page.route('**/api/v1/servers/1/sandbox-options', (route) => route.fulfill({ json: options }))
  await page.route(`**/api/v1/servers/1/sandboxes/${name}/run`, (route) =>
    route.fulfill({ json: { exitCode: 1, stdout: 'a-long-line-'.repeat(60), stderr: 'wrong', cut: true, timedOut: false, seconds: 1.234 } }),
  )
  const main = page.getByRole('main')
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  await page.goto('/sandboxes')
  const card = main.getByRole('group', { name, exact: true })
  await expect(card).toContainText(/1m( \d+s)? left/)
  await expect(card).toContainText('Port 3000 in 32768 of the server')
  expect(await wide()).toBeLessThanOrEqual(0)

  await card.getByRole('button', { name, exact: true }).click()
  const dialog = page.getByRole('dialog', { name: `Run in ${name}` })
  await dialog.getByLabel('Command').fill('ls')
  await dialog.getByRole('button', { name: 'Run', exact: true }).click()
  await expect(dialog.getByText('the middle of the output is missing')).toBeVisible()
  const box = await dialog.boundingBox()
  expect(box!.x + box!.width).toBeLessThanOrEqual(page.viewportSize()!.width)
  expect(await dialog.evaluate((element) => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(0)
})

test('a dialog fits the screen', async ({ page }) => {
  await page.goto('/users')
  await page.getByRole('button', { name: 'New user' }).click()
  const dialog = page.getByRole('dialog', { name: 'New user' })
  await expect(dialog).toBeVisible()
  const box = await dialog.boundingBox()
  const viewport = page.viewportSize()
  expect(box).not.toBeNull()
  expect(viewport).not.toBeNull()
  expect(box!.x).toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width).toBeLessThanOrEqual(viewport!.width)
  await expect(dialog.getByRole('button', { name: 'Create the user' })).toBeInViewport()
})

test('the keyboard reaches the content and the menus', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone has no keyboard to move the focus')
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
  await page.keyboard.press('Tab')
  await expect(page.getByRole('link', { name: 'Skip to the content' })).toBeFocused()

  // A menu opens on the choice of the user. The arrows move inside it, from
  // the last one back to the first one, and Escape closes it.
  await page.getByRole('button', { name: 'Theme' }).focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('menuitemradio', { name: 'Same as the system' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('menuitemradio', { name: 'Light' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('menuitemradio', { name: 'Dark' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('menu', { name: 'Theme' })).toBeHidden()
})
