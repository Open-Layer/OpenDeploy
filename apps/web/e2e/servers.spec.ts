import type { Page } from '@playwright/test'
import { docker, image, removeContainers, testName } from './docker.ts'
import { connections, containersOf, installDocker, renewServer, serverAddress, serverPort, startServer } from './server.ts'
import { anonymous, api, asAdmin, dockerHost, expect, logIn, newPassword, showVariables, test } from './support.ts'

const sections = (page: Page) => page.getByRole('navigation', { name: 'Sections' })
const cardOf = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

async function openForm(page: Page) {
  await page.goto('/servers')
  await page.getByRole('button', { name: 'Add a server' }).click()
  return page.getByRole('dialog', { name: 'Add a server' })
}

// A page that closes can leave a question without its answer.
test.afterEach(({ page }) => page.unrouteAll({ behavior: 'ignoreErrors' }))

test('with one server, the panel does not ask for one', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  await expect(sections(page).getByRole('button', { name: /^Server:/ })).toHaveCount(0)
  await sections(page).getByRole('link', { name: 'Containers' }).click()
  await expect(page).toHaveURL(/:\d+\/containers$/)

  await sections(page).getByRole('link', { name: 'Servers' }).click()
  await expect(cardOf(page, 'This server')).toContainText('The server of the panel.')
  await cardOf(page, 'This server').getByRole('button', { name: 'Actions for This server' }).click()
  // Nobody can delete it.
  await expect(page.getByRole('menuitem', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
})

test('the form of a server says what is wrong with each field', async ({ page }) => {
  const form = await openForm(page)
  await expect(form.getByRole('group', { name: 'SSH key' })).toContainText(/ssh-ed25519 \S+ opendeploy/)
  await expect(form.getByLabel('SSH user')).toHaveValue('root')
  await expect(form.getByLabel('Port')).toHaveValue('22')

  await form.getByRole('button', { name: 'Add the server' }).click()
  await expect(form.getByText('Write a name.')).toBeVisible()
  await expect(form.getByText('Write a name or an IP address.')).toBeVisible()

  await form.getByLabel('Name').fill('Shop')
  await form.getByLabel('Address').fill('https://shop.example.com')
  await form.getByLabel('Port').fill('70000')
  await form.getByLabel('SSH user').fill('not a user')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByText('Write a port from 1 to 65535.')).toBeVisible()
  await form.getByLabel('Port').fill('22')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByText('Write a name or an IP address, without a protocol or a port.')).toBeVisible()
  await expect(form.getByText('It is not the name of a user.')).toBeVisible()

  // Nobody listens there, and the form keeps what the person wrote.
  await form.getByLabel('Address').fill('127.0.0.1')
  await form.getByLabel('Port').fill('1')
  await form.getByLabel('SSH user').fill('root')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByRole('alert')).toHaveText('Nobody answers at that address. Check the address, the port and the firewall of the server.')
  await form.getByRole('button', { name: 'Add the server' }).click()
  await expect(form.getByRole('alert')).toBeVisible()
  await expect(form.getByLabel('Name')).toHaveValue('Shop')
  await page.keyboard.press('Escape')
  await expect(form).toBeHidden()
  expect((await (await api(page).get('/api/v1/servers')).json()) as unknown[]).toHaveLength(1)
})

test('a server can have a password in the place of the key', async ({ page }) => {
  const sent: { what: string; body: Record<string, unknown> }[] = []
  const answer = { docker: 'ready', engine: 'docker', engineState: 'ready', engineVersion: '29.1.0', engines: ['docker'], fingerprint: 'SHA256:abc', rootless: false, system: 'Debian' }
  await page.route('**/api/v1/servers/check', (route) => {
    sent.push({ what: 'check', body: route.request().postDataJSON() as Record<string, unknown> })
    return sent.length === 1 ? route.fulfill({ status: 502, json: { code: 'server.refused_password', title: 'Bad Gateway', status: 502, detail: '' } }) : route.fulfill({ json: answer })
  })
  let form = await openForm(page)
  await form.getByLabel('Name').fill('Shop')
  await form.getByLabel('Address').fill('192.0.2.1')
  await form.getByLabel('How to enter').selectOption('With a password')
  await expect(form.getByRole('group', { name: 'SSH key' })).toBeHidden()
  // The panel says it: nobody is there to try it.
  await form.getByRole('button', { name: 'Add the server' }).click()
  await expect(form.getByText('Write the password of that user.')).toBeVisible()
  const password = form.getByLabel('Password', { exact: true })
  await password.fill('wrong')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByRole('alert')).toContainText('The server does not accept the password of that user.')
  await password.fill('right')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByRole('status')).toContainText('The panel can enter this server')
  expect(sent[1]?.body).toEqual({ address: '192.0.2.1', port: 22, username: 'root', access: 'password', password: 'right' })
  await page.keyboard.press('Escape')

  // One that is there keeps its password, unless it is another place.
  await page.route('**/api/v1/servers/overview', async (route) => {
    const response = await route.fetch()
    const [own] = (await response.json()) as { server: object }[]
    const shop = { ...own!.server, id: 77, name: 'Shop', address: '192.0.2.1', local: false, connection: { access: 'password', fingerprint: 'SHA256:abc', port: 22, username: 'root' } }
    await route.fulfill({ response, json: [own, { counts: null, host: { ...own, cpu: null, memory: null, storage: null }, server: shop }] })
  })
  await page.route('**/api/v1/servers/77', (route) => {
    sent.push({ what: 'save', body: route.request().postDataJSON() as Record<string, unknown> })
    return route.fulfill({ status: 422, json: { code: 'request.invalid', title: '', status: 422, detail: '', errors: [{ field: 'password', code: 'required' }] } })
  })
  await page.goto('/servers')
  await cardOf(page, 'Shop').getByRole('button', { name: 'Actions for Shop' }).click()
  await page.getByRole('menuitem', { name: 'Edit' }).click()
  form = page.getByRole('dialog', { name: 'Edit Shop' })
  await expect(form.getByLabel(/^Password/)).toHaveValue('')
  await expect(form).toContainText('Leave it empty to keep the one that it has.')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByRole('status')).toContainText('The panel can enter this server')
  expect(sent.at(-1)).toEqual({ what: 'check', body: { address: '192.0.2.1', port: 22, username: 'root', access: 'password', server: 77, fingerprint: 'SHA256:abc' } })
  await form.getByLabel('Address').fill('192.0.2.2')
  await expect(form).not.toContainText('Leave it empty')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Write the password of that user.')).toBeVisible()
  expect(sent.at(-1)?.what).toBe('save')

  // Deleting it leaves no line of a key.
  await page.keyboard.press('Escape')
  await cardOf(page, 'Shop').getByRole('button', { name: 'Actions for Shop' }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await expect(page.getByRole('dialog', { name: 'Delete Shop?' })).not.toContainText('authorized_keys')
})

test('an administrator opens a terminal of the server itself', async ({ page }) => {
  // It never gets to the panel: the server of a run with Docker is a real one.
  const sizes: string[] = []
  let problem = false
  await page.routeWebSocket(/\/api\/v1\/servers\/1\/terminal\?/, (socket) => {
    sizes.push(new URL(socket.url()).search)
    if (problem) {
      socket.send(JSON.stringify({ type: 'problem', problem: { code: 'server.no_terminal', title: '', status: 409, detail: '' } }))
      return
    }
    socket.send(JSON.stringify({ type: 'ready' }))
    socket.send(Buffer.from('root@server:~# '))
    socket.onMessage((message) => {
      socket.send(typeof message === 'string' ? '' : message)
      if (message.toString().endsWith('\r')) {
        socket.send(JSON.stringify({ type: 'exit', exitCode: 0 }))
      }
    })
  })
  await page.goto('/')
  await expect(sections(page).getByRole('link', { name: 'Containers' })).toBeVisible()
  await expect(sections(page).getByRole('link', { name: 'Terminal' })).toHaveCount(0)
  expect(sizes).toEqual([])
  await page.getByRole('button', { name: 'Open the terminal' }).click()
  await expect(page.getByRole('heading', { name: 'Terminal', level: 1 })).toBeVisible()
  await expect(page.getByRole('main')).toContainText('You enter as root. The audit log says who opened it.')
  const status = page.getByRole('main').getByRole('status')
  await expect(status).toHaveText('Open')
  expect(sizes[0]).toMatch(/^\?cols=\d+&rows=\d+$/)
  await expect(page.locator('.xterm-rows')).toContainText('root@server:~#')
  await page.keyboard.type('uptime')
  await expect(page.locator('.xterm-rows')).toContainText('uptime')
  await page.keyboard.press('Enter')
  await expect(status).toHaveText('The command ended with the code 0')
  problem = true
  await page.getByRole('button', { name: 'Open it again' }).click()
  await expect(page.getByRole('alert')).toHaveText('The panel cannot open the terminal of its own server. It needs an engine that runs as root.')
  expect(sizes).toHaveLength(2)
  await page.getByRole('main').getByRole('link', { name: 'Dashboard' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
})

test('an administrator can create another key', async ({ page }) => {
  await page.goto('/servers')
  await page.getByRole('button', { name: 'SSH key' }).click()
  const dialog = page.getByRole('dialog', { name: 'SSH key' })
  const line = dialog.getByText(/^ssh-ed25519 /)
  const before = (await line.textContent()) ?? ''
  await dialog.getByRole('button', { name: 'Create another key' }).click()
  await expect(dialog).toContainText('The panel stops entering every other server until each one has the new line.')
  await dialog.getByRole('button', { name: 'Create another key' }).click()
  await expect(page.getByText('The panel has a new key. Add it to each server.')).toBeVisible()
  await expect((await openForm(page)).getByText(/^ssh-ed25519 /)).not.toHaveText(before)
})

test('an administrator can go on while something changes on a server', async ({ page }) => {
  const sent: string[] = []
  const busy = { status: 409, json: { code: 'server.busy', title: 'Conflict', status: 409, detail: '' } }
  await page.route('**/api/v1/servers/key?*', (route) => {
    sent.push(new URL(route.request().url()).search)
    return sent.length === 1 ? route.fulfill(busy) : route.fulfill({ json: { publicKey: 'ssh-ed25519 AAAA opendeploy', createdAt: '2026-12-28T10:00:00Z' } })
  })
  await page.goto('/servers')
  await page.getByRole('button', { name: 'SSH key' }).click()
  const dialog = page.getByRole('dialog', { name: 'SSH key' })
  await dialog.getByRole('button', { name: 'Create another key' }).click()
  await dialog.getByRole('button', { name: 'Create another key' }).click()
  await expect(dialog.getByRole('alert')).toHaveText('Something is changing on the server, as a stack or a container.')
  await expect(dialog).toContainText('What does not end in a few seconds is left in the middle.')
  await dialog.getByRole('button', { name: 'Create it anyway' }).click()
  await expect(page.getByText('The panel has a new key. Add it to each server.')).toBeVisible()
  expect(sent).toEqual(['?force=false', '?force=true'])
})

test('an administrator can restart a server', async ({ page }) => {
  // It never gets to the panel: the server of a run with Docker is a real one.
  const sent: string[] = []
  await page.route('**/api/v1/servers/*/restart?*', (route) => {
    sent.push(new URL(route.request().url()).search)
    const refuse = (code: string) => route.fulfill({ status: 409, json: { code, title: 'Conflict', status: 409, detail: '' } })
    return sent.length === 1 ? refuse('server.restart_blocked') : sent.length === 2 ? refuse('server.busy') : route.fulfill({ status: 204 })
  })
  let rootless = false
  await page.route('**/api/v1/servers', async (route) => {
    const response = await route.fetch()
    const servers = (await response.json()) as object[]
    await route.fulfill({ response, json: servers.map((server) => ({ ...server, engineState: 'ready', rootless })) })
  })
  await page.route('**/api/v1/servers/overview', async (route) => {
    const response = await route.fetch()
    const all = (await response.json()) as { server: object }[]
    await route.fulfill({ response, json: all.map((one) => ({ ...one, server: { ...one.server, engineState: 'ready', rootless } })) })
  })

  await page.goto('/')
  await page.getByRole('button', { name: 'Restart the server' }).click()
  await page.getByRole('dialog', { name: 'Restart the server?' }).getByRole('button', { name: 'Cancel' }).click()
  await page.goto('/servers')
  await cardOf(page, 'This server').getByRole('button', { name: 'Actions for This server' }).click()
  await page.getByRole('menuitem', { name: 'Restart the server' }).click()
  const dialog = page.getByRole('dialog', { name: 'Restart the server?' })
  await expect(dialog).toContainText('Afterwards, only the containers with “Start again” in “Always” start.')
  await expect(dialog).toContainText('The panel stops too')
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await dialog.getByRole('button', { name: 'Restart', exact: true }).click()
  await expect(dialog.getByRole('alert')).toHaveText('The server asks to wait, as when it updates its system. Try again in a few minutes.')
  await dialog.getByRole('button', { name: 'Restart', exact: true }).click()
  await expect(dialog.getByRole('alert')).toHaveText('Something is changing on the server, as a stack or a container.')
  await dialog.getByRole('button', { name: 'Restart anyway' }).click()
  await expect(page.getByText('The server is restarting. It takes a few minutes.')).toBeVisible()
  await expect(dialog).toBeHidden()
  expect(sent).toEqual(['?force=false', '?force=false', '?force=true'])

  // An engine without root has no power over its server.
  rootless = true
  await page.reload()
  await cardOf(page, 'This server').getByRole('button', { name: 'Actions for This server' }).click()
  await expect(page.getByRole('menuitem', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Restart the server' })).toHaveCount(0)
  await expect(page.getByRole('menuitem', { name: 'Open the terminal' })).toHaveCount(0)
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  await expect(page.getByRole('main').getByRole('button', { name: /^(Restart the server|Open the terminal)$/ })).toHaveCount(0)
})

test.describe('with a second server', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  // Each test starts from what the one before left.
  test.describe.configure({ mode: 'serial', timeout: 120_000 })
  const run = testName()
  const second = `${run}-second`
  const stack = `${run}-shop`
  let id = 0

  test.afterAll(async ({ browser }) => {
    // The other files have a panel with one server.
    await asAdmin(browser, async (request) => {
      for (const server of (await (await request.get('/api/v1/servers')).json()) as { id: number; local: boolean }[]) {
        if (!server.local) {
          await request.delete(`/api/v1/servers/${server.id}`)
        }
      }
    })
    await removeContainers(run)
  })

  test('is added with its address, and the panel says that it has no Docker', async ({ page }) => {
    const form = await openForm(page)
    const key = (await form.getByText(/^ssh-ed25519 /).textContent()) ?? ''
    await startServer(second, key)
    await form.getByLabel('Name').fill('Shop')
    await form.getByLabel('Address').fill(serverAddress)
    await form.getByLabel('Port').fill(String(serverPort))
    await form.getByLabel('Tags').fill('production, web')
    await expect(async () => {
      await form.getByRole('button', { name: 'Test the connection' }).click()
      await expect(form.getByRole('status')).toContainText('The panel can enter this server', { timeout: 3_000 })
    }).toPass({ timeout: 60_000 })
    await expect(form.getByRole('status')).toContainText('Alpine Linux')
    await expect(form.getByRole('status')).toContainText('This server does not have Docker or Podman')
    await expect(form.getByRole('status')).toContainText(/Fingerprint: SHA256:\S{43}/)

    await form.getByRole('button', { name: 'Add the server' }).click()
    await expect(form).toBeHidden()
    await expect(page.getByText('The server Shop was added.')).toBeVisible()
    await expect(cardOf(page, 'Shop')).toContainText('Without Docker or Podman')
    await expect(cardOf(page, 'Shop')).toContainText(`${serverAddress} · Alpine Linux`)
    await expect(cardOf(page, 'This server')).toContainText('Connected')

    // A tag finds the servers that have it.
    await cardOf(page, 'Shop').getByRole('button', { name: 'production' }).click()
    await expect(cardOf(page, 'This server')).toBeHidden()
    await expect(page.getByRole('searchbox')).toHaveValue('production')
  })

  test('shows the pages of Docker when somebody installs it', async ({ page }) => {
    await page.goto('/')
    await expect(page).toHaveURL(/\/servers$/)
    await cardOf(page, 'Shop').getByRole('link', { name: 'Shop' }).click()
    await expect(page.getByRole('heading', { name: 'Shop', level: 1 })).toBeVisible()
    await expect(page).toHaveURL(/\/servers\/\d+$/)
    id = Number(/\d+$/.exec(page.url())?.[0])
    await expect(page.getByRole('heading', { name: 'This server does not have Docker or Podman' })).toBeVisible()
    await expect(sections(page).getByRole('link', { name: 'Containers' })).toHaveCount(0)
    // The server says how it is without Docker.
    await expect(page.getByRole('region', { name: 'Server', exact: true }).getByRole('group', { name: 'Memory' })).toContainText(/\d+% of/)

    // A terminal of the server needs no engine.
    await page.getByRole('button', { name: 'Open the terminal' }).click()
    await expect(page.getByRole('main').getByRole('status')).toHaveText('Open')
    await page.keyboard.type('echo "from $(hostname) as $(id -un)"; exit 5\n')
    await expect(page.locator('.xterm-rows')).toContainText('from second as root')
    await expect(page.getByRole('main').getByRole('status')).toHaveText('The command ended with the code 5')
    await expect(page.getByRole('alert')).toHaveCount(0)
    await page.goto(`/servers/${id}`)

    await installDocker(second)
    await expect(async () => {
      const again = page.getByRole('button', { name: 'Look again' })
      if (await again.isVisible()) {
        await again.click()
      }
      await expect(sections(page).getByRole('link', { name: 'Containers' })).toBeVisible({ timeout: 2_000 })
    }).toPass({ timeout: 40_000 })
    // The page that was open finds it too.
    await expect(page.getByRole('heading', { name: 'This server does not have Docker or Podman' })).toBeHidden({ timeout: 20_000 })
    await sections(page).getByRole('link', { name: 'System' }).click()
    await expect(page.getByRole('group', { name: 'Docker Engine' })).toContainText('second')
  })

  test('has its own stacks and containers', async ({ page }) => {
    await page.goto(`/servers/${id}/stacks/_new`)
    await page.getByRole('textbox', { name: 'Name', exact: true }).fill(stack)
    await showVariables(page)
    await page.getByRole('textbox', { name: 'Variables' }).fill('PORT=8080\n')
    await page.getByRole('textbox', { name: 'Compose file' }).fill(`x-opendeploy:
  title: Shop site
  category: web
  variables:
    PORT: {type: port, opens: http, label: Port}
services:
  web:
    image: ${image}
    command: sh -c 'echo "hello from $$(hostname)"; exec httpd -f -p 80 -h /etc'
    hostname: far-away
    init: true
    ports: ["\${PORT}:80"]
`)
    await page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/servers/${id}/stacks/${stack}$`))
    await expect(page.getByRole('group', { name: 'Last deployment' })).toContainText('Deployed', { timeout: 60_000 })
    // The application is on that server, and not on the one of the panel.
    await expect(page.getByRole('main').getByRole('link', { name: 'Open', exact: true })).toHaveAttribute('href', `http://${serverAddress}:8080`)
    const container = `${stack}-web-1`
    expect(await containersOf(second)).toEqual([container])
    expect((await docker('GET', `/containers/${container}/json`)).status).toBe(404)

    // The log, the statistics and the terminal go through SSH too.
    await page.goto(`/servers/${id}/containers/${container}/logs`)
    await expect(page.getByRole('log')).toContainText('hello from far-away')
    await page.getByRole('link', { name: 'Statistics' }).click()
    await expect(page.getByRole('main')).toContainText(/\d+(\.\d+)? (KiB|MiB)/)
    await page.getByRole('main').getByRole('link', { name: 'Terminal', exact: true }).click()
    await page.getByRole('button', { name: 'Open the terminal' }).click()
    await expect(page.getByRole('main').getByRole('status')).toHaveText('Open')
    await page.keyboard.type('echo "from $(hostname)"\n')
    await expect(page.getByRole('main')).toContainText('from far-away')

    // The other server has the same sections, and not the same resources.
    await sections(page).getByRole('button', { name: 'Server: Shop' }).click()
    await page.getByRole('menuitemradio', { name: 'This server' }).click()
    await expect(page).toHaveURL(/\/servers\/1\/containers$/)
    await expect(cardOf(page, second)).toBeVisible()
    await expect(cardOf(page, container)).toHaveCount(0)

    // What cannot be undone says on which server it is.
    await page.goto(`/servers/${id}/containers`)
    await cardOf(page, container).getByRole('button', { name: `Actions for ${container}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await expect(page.getByRole('dialog')).toContainText('On the server Shop')
  })

  test('is only for who has a role on it', async ({ browser }) => {
    const user = { email: `only-${run.slice(-8)}@example.com`, password: newPassword() }
    await asAdmin(browser, async (request) => {
      const created = await request.post('/api/v1/users', { data: { ...user, admin: false, roles: [{ server: id, role: 'viewer' }] } })
      expect(created.status(), await created.text()).toBe(201)
    })
    const context = await browser.newContext({ storageState: anonymous, locale: 'en-US' })
    const page = await context.newPage()
    await logIn(page, user)
    // It has one server: the panel does not ask for one.
    await expect(sections(page).getByRole('button', { name: /^Server:/ })).toHaveCount(0)
    await sections(page).getByRole('link', { name: 'Containers' }).click()
    await expect(cardOf(page, `${stack}-web-1`)).toBeVisible()
    await expect(page.getByRole('button', { name: 'New container' })).toHaveCount(0)
    await page.goto('/servers/1/containers')
    await expect(page.getByRole('heading', { name: 'You do not have this server' })).toBeVisible()

    // The API says the same, as if the server did not exist.
    for (const path of ['containers', 'stacks', 'system/overview', 'containers/any', 'system/metrics']) {
      const refused = await api(page).get(`/api/v1/servers/1/${path}`)
      expect(refused.status(), path).toBe(404)
      expect(await refused.json()).toMatchObject({ code: 'server.not_found' })
    }
    expect((await api(page).post(`/api/v1/servers/${id}/containers/${stack}-web-1/stop`)).status()).toBe(403)
    expect((await api(page).get('/api/v1/servers/key')).status()).toBe(403)
    const seen = (await (await api(page).get('/api/v1/servers')).json()) as { id: number; connection?: unknown }[]
    expect(seen.map((server) => server.id)).toEqual([id])
    expect(seen[0]?.connection).toBeNull()
    await context.close()
  })

  test('can lose its connection in the middle of a deployment', async ({ page }) => {
    await page.goto(`/servers/${id}/stacks/${stack}/file`)
    await page.getByRole('textbox', { name: 'Compose file' }).fill(`services:
  web:
    image: ${image}
    command: sh -c 'sleep 8; touch /tmp/up; exec sleep 600'
    init: true
    healthcheck: {test: test -e /tmp/up, interval: 1s, retries: 60}
  last:
    image: ${image}
    command: sleep 600
    init: true
    depends_on: {web: {condition: service_healthy}}
`)
    await page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true }).click()
    const deployment = page.getByRole('group', { name: 'Last deployment' })
    await expect(deployment.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('Checking', { timeout: 30_000 })

    await connections(second, false)
    const watcher = await page.context().newPage()
    await watcher.goto('/servers')
    await expect(cardOf(watcher, 'Shop')).toContainText('Not connected', { timeout: 30_000 })
    await watcher.close()
    await expect(page.getByRole('main')).toContainText('What this page shows is from before.', { timeout: 20_000 })
    await connections(second, true)

    // It goes on where it was, and the page follows it without help.
    await expect(deployment).toContainText('Deployed', { timeout: 60_000 })
    await expect(page.getByRole('group', { name: 'Containers' }).getByRole('listitem')).toHaveCount(2)
    expect(await containersOf(second)).toEqual([`${stack}-last-1`, `${stack}-web-1`])
  })

  test('is not trusted when it has another fingerprint', async ({ page }) => {
    await page.goto(`/servers/${id}/containers`)
    await expect(cardOf(page, `${stack}-web-1`)).toBeVisible()
    await renewServer(second)
    // The page that was open says it, and keeps what it had.
    await expect(page.getByText('This server has another fingerprint')).toBeVisible({ timeout: 20_000 })
    await expect(page.getByText('What this page shows is from before.')).toBeVisible()
    await expect(cardOf(page, `${stack}-web-1`)).toBeVisible()
    await page.reload()
    await expect(page.getByRole('heading', { name: 'This server has another fingerprint' })).toBeVisible()
    await expect(page.getByText('What this page shows is from before.')).toBeHidden()
    const watcher = page
    page = await page.context().newPage()

    await page.goto('/servers')
    await cardOf(page, 'Shop').getByRole('button', { name: 'Actions for Shop' }).click()
    await page.getByRole('menuitem', { name: 'Compare the fingerprints' }).click()
    const dialog = page.getByRole('dialog', { name: 'Is it still Shop?' })
    const fingerprints = dialog.getByRole('definition')
    await expect(fingerprints).toHaveText([/^SHA256:/, /^SHA256:/])
    expect(await fingerprints.first().textContent()).not.toBe(await fingerprints.last().textContent())
    await dialog.getByRole('button', { name: 'Accept the new one' }).click()
    await expect(dialog).toBeHidden()
    await expect(cardOf(page, 'Shop')).toContainText('Connected', { timeout: 20_000 })
    await expect(cardOf(page, 'Shop')).toContainText('2 containers', { timeout: 20_000 })
    // The other page finds the server again without help.
    await watcher.bringToFront()
    await expect(cardOf(watcher, `${stack}-web-1`)).toBeVisible({ timeout: 20_000 })
  })

  test('is deleted, and what it runs goes on', async ({ page }) => {
    await page.goto('/servers')
    await cardOf(page, 'Shop').getByRole('button', { name: 'Actions for Shop' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('dialog', { name: 'Delete Shop?' })
    await expect(dialog).toContainText('Its containers go on as they are.')
    await expect(dialog).toContainText('Delete it from ~/.ssh/authorized_keys of the user root.')
    await dialog.getByRole('button', { name: 'Delete the server' }).click()
    await expect(page.getByText('The server Shop was deleted.')).toBeVisible()
    await expect(cardOf(page, 'Shop')).toHaveCount(0)
    expect(await containersOf(second)).toHaveLength(2)

    // The panel is again as it was with one server.
    await expect(sections(page).getByRole('button', { name: /^Server:/ })).toHaveCount(0)
    await page.goto(`/servers/${id}/containers`)
    await expect(page.getByRole('heading', { name: 'You do not have this server' })).toBeVisible()
  })
})
