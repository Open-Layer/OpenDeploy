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
  await expect(page.getByRole('menuitem')).toHaveText(['Edit'])
})

test('the form of a server says what is wrong with each field', async ({ page }) => {
  const form = await openForm(page)
  await expect(form.getByRole('group', { name: 'SSH key' })).toContainText(/ssh-ed25519 \S+ opendeploy/)
  await expect(form.getByLabel('SSH user')).toHaveValue('root')
  await expect(form.getByLabel('Port')).toHaveValue('22')

  await form.getByRole('button', { name: 'Add the server' }).click()
  await expect(form.getByText('Write a name.')).toBeVisible()
  await expect(form.getByText('Write a name or an IP address, as shop.example.com.')).toBeVisible()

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
    await page.getByRole('link', { name: 'Terminal', exact: true }).click()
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
