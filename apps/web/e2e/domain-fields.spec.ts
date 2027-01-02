import type { Page } from '@playwright/test'
import { asAdmin, createUser, expect, logIn, newVisitor, test } from './support.ts'

// The domain of an application, in the forms that create it and in the list of
// all of them. These tests answer for the server, and need no Docker.

const at = '2027-01-01T10:00:00Z'
const off = { on: false, panel: true, address: '', httpPort: 0, httpsPort: 0, authority: '', authorityRoot: '', state: '', version: '', problem: null }
const on = { ...off, on: true, httpPort: 80, httpsPort: 443, state: 'running', version: '2.11.0' }

const certificate = (state: string, more: object = {}) => ({ state, issuer: '', endsAt: null, refused: '', detail: '', ...more })
const domain = (id: number, host: string, more: object = {}) => ({
  id, host, kind: 'container', container: 'pma1', stack: '', service: '', redirect: '', port: 80, tls: 'none', certificateId: 0, protected: false, problem: '', certificate: certificate('none'), createdAt: at, updatedAt: at, ...more,
})
const container = (name: string, more: object = {}) => ({
  id: name, name, image: 'phpmyadmin:latest', imageId: '', state: 'running', status: 'Up 2 hours', health: '', createdAt: at, ports: [{ containerPort: 80, hostPort: 0, hostIp: '', protocol: 'tcp' }], networks: [], stack: '', service: '', pod: '', self: false, ...more,
})
const service = (name: string, ports: number[]) => ({ name, image: 'nginx:1', replicas: 1, built: false, ports })

interface Server {
  proxy?: typeof off
  domains?: object[]
  containers?: object[]
  services?: object[]
  /** What the server says when somebody turns the proxy on, or creates an application. */
  refuses?: Partial<Record<'proxy' | 'domains', string>>
}

interface Sent {
  what: string
  body: Record<string, unknown>
}

/** A server that keeps what the forms send, in its order. */
async function serve(page: Page, { proxy = on, domains = [], containers = [], services = [], refuses = {} }: Server = {}): Promise<Sent[]> {
  const sent: Sent[] = []
  let current = proxy
  const answer = (method: string, what: string, body: unknown): { status: number; json: object } => {
    const code = refuses[what.split('/')[0] as 'proxy' | 'domains']
    if (method !== 'GET' && code) {
      return { status: 409, json: { status: 409, code, title: 'Conflict', detail: '' } }
    }
    switch (what.split('/')[0]) {
      case 'proxy':
        current = method === 'PUT' ? on : method === 'DELETE' ? off : current
        return { status: 200, json: current }
      case 'domains':
        return method === 'GET' ? { status: 200, json: domains } : { status: 201, json: domain(99, (body as { host: string }).host) }
      case 'containers':
        return method === 'GET' ? { status: 200, json: containers } : { status: 201, json: { id: 'new', recreated: false, warnings: [] } }
      default:
        return method === 'GET' ? { status: 200, json: [] } : { status: 202, json: {} }
    }
  }
  for (const list of ['proxy', 'domains', 'containers', 'stacks', 'images', 'volumes', 'networks', 'ports', 'projects']) {
    await page.route(new RegExp(`/api/v1/servers/1/${list}(/\\d+)?(\\?.*)?$`), async (route) => {
      const method = route.request().method()
      const body = route.request().postDataJSON() as Record<string, unknown> | null
      const what = new URL(route.request().url()).pathname.replace('/api/v1/servers/1/', '')
      if (method !== 'GET') {
        sent.push({ what: `${method} ${what}`, body: body ?? {} })
      }
      const { status, json } = answer(method, what, body)
      return route.fulfill({ status, json, contentType: status < 400 ? 'application/json' : 'application/problem+json' })
    })
  }
  await page.route('**/api/v1/servers/1/stacks/check', (route) => route.fulfill({ json: { services, removed: [], missing: [], ports: [], unset: [], disabled: [], access: [] } }))
  return sent
}

const newContainer = async (page: Page) => {
  await page.goto('/containers')
  await page.getByRole('main').getByRole('button', { name: 'New container' }).first().click()
  const form = page.getByRole('dialog', { name: 'New container' })
  await form.getByLabel('Name', { exact: true }).fill('pma1')
  await form.getByLabel('Image', { exact: true }).fill('phpmyadmin')
  return form
}

test('a container gets its domain while somebody creates it, and the first one installs the proxy', async ({ page }) => {
  const sent = await serve(page, { proxy: off })
  const form = await newContainer(page)
  // The rest appears when there is a domain.
  await expect(form.getByLabel('Port of the application')).toBeHidden()
  await form.getByLabel('Domain').fill('https://PMA1.example.com/')
  await expect(form.getByLabel('Port of the application')).toHaveValue('80')
  await expect(form.getByLabel("HTTPS with Let's Encrypt")).not.toBeChecked()
  await expect(form.getByText('passwords travel without encryption')).toBeVisible()
  await expect(form.getByText('uses the ports 80 and 443')).toBeVisible()
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form).toBeHidden()

  // The proxy goes first: without its ports, there is no container.
  expect(sent.map(({ what }) => what)).toEqual(['PUT proxy', 'POST containers', 'POST domains'])
  expect(sent[1]?.body.ports ?? []).toEqual([])
  expect(sent[2]?.body).toEqual({ host: 'pma1.example.com', kind: 'container', container: 'pma1', port: 80, tls: 'none' })
})

test('a container without a domain asks nothing about it', async ({ page }) => {
  const sent = await serve(page)
  const form = await newContainer(page)
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form).toBeHidden()
  expect(sent.map(({ what }) => what)).toEqual(['POST containers'])
})

test('nothing is created when the domain cannot be', async ({ page }) => {
  const sent = await serve(page, { proxy: off, domains: [domain(1, 'pma2.example.com')], refuses: { proxy: 'proxy.port_taken' } })
  const form = await newContainer(page)
  const host = form.getByLabel('Domain')
  const create = form.getByRole('button', { name: 'Create and start' })
  for (const [name, message] of [
    ['not a name', 'Write a name, as shop.example.com.'],
    ['203.0.113.4', 'An IP address cannot be a domain.'],
    ['pma2.example.com', 'Another application of this server has this domain.'],
  ] as const) {
    await host.fill(name)
    // What is wrong is in the first part of the form.
    await form.getByRole('button', { name: 'Ports' }).click()
    await create.click()
    await expect(form.getByText(message)).toBeVisible()
    await expect(host).toBeFocused()
  }
  await host.fill('pma1.local')
  await form.getByLabel("HTTPS with Let's Encrypt").check()
  await create.click()
  await expect(form.getByText("Let's Encrypt only signs")).toBeVisible()
  expect(sent).toEqual([])

  // Something else has the ports.
  await host.fill('pma1.example.com')
  await create.click()
  await expect(form.getByRole('alert')).toContainText('something on the server already uses one')
  expect(sent.map(({ what }) => what)).toEqual(['PUT proxy'])
})

test('the container stays when only its domain fails', async ({ page }) => {
  const sent = await serve(page, { refuses: { domains: 'domain.target_no_network' } })
  const form = await newContainer(page)
  await form.getByLabel('Domain').fill('pma1.example.com')
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form).toBeHidden()
  await expect(page.getByText('The domain pma1.example.com was not added. The proxy cannot reach this application')).toBeVisible()
  expect(sent.map(({ what }) => what)).toEqual(['POST containers', 'POST domains'])
})

test('a stack asks which service has the domain, only when there can be several', async ({ page }) => {
  const services = [service('db', []), service('web', [3000])]
  const sent = await serve(page, { services })
  await page.route(/\/stacks\/shop$/, (route) => route.fulfill({ status: 404, contentType: 'application/problem+json', json: { status: 404, code: 'stack.not_found', title: '', detail: '' } }))
  await page.goto('/stacks/_new')
  const main = page.getByRole('main')
  await main.getByRole('textbox', { name: 'Name', exact: true }).fill('shop')
  await main.getByLabel(/^Domain/).fill('shop.example.com')
  await main.getByRole('textbox', { name: 'Compose file' }).fill('services: {}')
  // Only one of them has a port.
  await expect(main.getByLabel('Service of the domain')).toHaveValue('web')
  await expect(main.getByLabel('Port of the application')).toHaveValue('3000')

  services.push(service('admin', [8080]))
  await main.getByRole('textbox', { name: 'Compose file' }).fill('services: {admin: {}}')
  await expect(main.getByLabel('Service of the domain')).toHaveValue('')
  await main.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(main.getByLabel('Service of the domain')).toBeFocused()
  await expect(main.getByText('Choose a service', { exact: true }).last()).toBeVisible()
  expect(sent).toEqual([])
  await main.getByLabel('Service of the domain').selectOption('admin')
  await expect(main.getByLabel('Port of the application')).toHaveValue('8080')
  await main.getByLabel("HTTPS with Let's Encrypt").check()
  await main.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(page).toHaveURL(/\/stacks\/shop$/)
  expect(sent.map(({ what }) => what)).toEqual(['POST stacks', 'POST domains'])
  expect(sent[1]?.body).toEqual({ host: 'shop.example.com', kind: 'service', stack: 'shop', service: 'admin', port: 8080, tls: 'automatic' })
})

test('code with a domain opens no port on the server', async ({ page }) => {
  const sent = await serve(page)
  const look = { repository: 'ana/shop', kind: 'github', address: 'https://github.com', branch: 'main', commit: { hash: 'a'.repeat(40), message: 'First', author: 'Ana', at }, folders: [], ports: [3000], compose: '', dockerfile: true, language: '', builders: [] }
  await page.route('**/api/v1/servers/*/repositories/accounts', (route) => route.fulfill({ json: [{ id: 9, kind: 'github', name: 'Work', address: 'https://github.com' }] }))
  await page.route('**/api/v1/servers/*/repositories?*', (route) => route.fulfill({ json: [{ archived: false, branch: 'main', changedAt: at, description: '', path: 'ana/shop', private: true }] }))
  await page.route('**/api/v1/servers/*/repositories/branches?*', (route) => route.fulfill({ json: ['main'] }))
  await page.route('**/api/v1/servers/*/repositories/inspect', (route) => route.fulfill({ json: look }))
  await page.goto('/stacks/_git')
  await page.getByRole('button', { name: 'ana/shop' }).click()
  const form = page.getByRole('group', { name: 'Application' })
  await expect(form.getByLabel('Port of the server')).toBeVisible()
  await form.getByLabel('Domain').fill('shop.example.com')
  await expect(form.getByLabel('Port of the server')).toBeHidden()
  await expect(form.getByLabel('Who can open it')).toBeHidden()
  await expect(form.getByLabel('Port of the application')).toHaveValue('3000')
  await form.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect.poll(() => sent.map(({ what }) => what)).toEqual(['POST stacks', 'POST domains'])
  expect(sent[0]?.body.file).toContain('expose:\n      - "3000"')
  expect(sent[0]?.body.file).not.toContain('ports:')
  expect(sent[1]?.body).toEqual({ host: 'shop.example.com', kind: 'service', stack: 'shop', service: 'app', port: 3000, tls: 'none' })
})

test('the list says how each domain is, and turns HTTPS on', async ({ page }) => {
  const own = { tls: 'own', kind: 'service', container: '', stack: 'shop', service: 'web', certificate: certificate('valid', { endsAt: '2027-06-01T10:00:00Z' }) }
  const sent = await serve(page, {
    containers: [container('pma1'), container('pma2')],
    domains: [
      domain(1, 'pma1.example.com'),
      domain(2, 'pma2.example.com', { container: 'pma2', tls: 'automatic', certificate: certificate('failed', { refused: 'dns', detail: 'no A record' }) }),
      domain(3, 'shop.example.com', own),
      domain(4, 'www.example.com', { kind: 'redirect', container: '', redirect: 'example.com', port: 0, tls: 'automatic', certificate: certificate('valid') }),
      domain(5, 'nas.home.arpa', { container: 'pma2', problem: 'stopped' }),
    ],
  })
  await page.goto('/domains')
  const card = (name: string) => page.getByRole('main').getByRole('group', { name, exact: true })
  const menu = (name: string) => page.getByRole('button', { name: `Actions for ${name}` }).click()
  await expect(card('pma1.example.com')).toContainText('Port 80')
  await expect(card('pma1.example.com')).toContainText('Without HTTPS')
  await expect(card('pma1.example.com').getByRole('link', { name: 'pma1.example.com' })).toHaveAttribute('href', 'http://pma1.example.com')
  await expect(card('pma1.example.com').getByRole('link', { name: 'pma1', exact: true })).toHaveAttribute('href', '/containers/pma1')
  await expect(card('pma2.example.com')).toContainText('HTTPS does not work')
  await expect(card('pma2.example.com')).toContainText('Create in its DNS an A record')
  await expect(card('pma2.example.com')).toContainText('no A record')
  await expect(card('shop.example.com')).toContainText('HTTPS, until')
  await expect(card('www.example.com')).toContainText('Sends to example.com')
  await expect(card('nas.home.arpa')).toContainText('The application is not running.')

  await menu('pma1.example.com')
  await page.getByRole('menuitem', { name: 'Turn on HTTPS' }).click()
  await expect.poll(() => sent.at(-1)).toEqual({ what: 'PUT domains/1', body: { host: 'pma1.example.com', kind: 'container', container: 'pma1', port: 80, tls: 'automatic' } })
  await menu('pma2.example.com')
  await page.getByRole('menuitem', { name: 'Turn off HTTPS' }).click()
  await expect.poll(() => sent.at(-1)).toMatchObject({ what: 'PUT domains/2', body: { tls: 'none' } })

  // Only the API changes the other kinds, and nobody signs a private name.
  await menu('shop.example.com')
  await expect(page.getByRole('menuitem')).toHaveText(['Delete'])
  await page.keyboard.press('Escape')
  await menu('www.example.com')
  await expect(page.getByRole('menuitem')).toHaveText(['Delete'])
  await page.keyboard.press('Escape')
  await menu('nas.home.arpa')
  await expect(page.getByRole('menuitem')).toHaveText(['Edit', 'Delete'])
  await page.getByRole('menuitem', { name: 'Edit' }).click()
  const form = page.getByRole('dialog', { name: 'Edit nas.home.arpa' })
  await expect(form.getByLabel('Application', { exact: true })).toHaveValue('container/pma2')
  await form.getByLabel('Port of the application').fill('8080')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toBeHidden()
  expect(sent.at(-1)).toEqual({ what: 'PUT domains/5', body: { host: 'nas.home.arpa', kind: 'container', container: 'pma2', port: 8080, tls: 'none' } })

  await page.getByRole('searchbox').fill('shop')
  await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(1)
  await expect(page).toHaveURL(/search=shop$/)
})

test('the list says when the proxy does not work, and turns it on', async ({ page }) => {
  const sent = await serve(page, { proxy: off, domains: [domain(1, 'pma1.example.com')] })
  await page.goto('/domains')
  await expect(page.getByText('The proxy is off, so no domain answers.')).toBeVisible()
  await page.getByRole('button', { name: 'Turn on' }).click()
  await expect(page.getByText('The proxy is off, so no domain answers.')).toBeHidden()
  expect(sent.map(({ what }) => what)).toEqual(['PUT proxy'])
  await page.getByRole('button', { name: 'Actions for the proxy' }).click()
  await page.getByRole('menuitem', { name: 'Turn off the proxy' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Turn off' }).click()
  await expect(page.getByText('The proxy is off, so no domain answers.')).toBeVisible()
  expect(sent.at(-1)?.what).toBe('DELETE proxy')
})

test('without the proxy, an operator reads who adds the first domain', async ({ browser }) => {
  const operator = await asAdmin(browser, (request) => createUser(request, 'operator.names', 'operator'))
  const context = await newVisitor(browser)
  const page = await context.newPage()
  await logIn(page, operator)
  const sent = await serve(page, { proxy: off })
  await page.goto('/domains')
  const ask = 'An administrator has to add the first domain of this server.'
  await expect(page.getByText(ask)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Add a domain' })).toHaveCount(0)
  const form = await newContainer(page)
  await expect(form.getByLabel('Domain')).toBeDisabled()
  await expect(form.getByText(ask)).toBeVisible()
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form).toBeHidden()
  expect(sent.map(({ what }) => what)).toEqual(['POST containers'])
  await context.close()
})
