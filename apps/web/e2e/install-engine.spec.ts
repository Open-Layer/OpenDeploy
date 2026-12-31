import type { Page } from '@playwright/test'
import type { Server } from '../src/api/schema.ts'
import { expect, test } from './support.ts'

// The panel installs Docker or Podman on another server. These tests answer for
// the panel: deploy/test-install.sh does it for real, on servers that it starts.

type Connection = NonNullable<Server['connection']>

/** The panel with another server, which has no engine and is what these tests say. */
class OtherServer {
  added = false
  connection: Connection = { access: 'key', fingerprint: 'SHA256:abc', port: 22, username: 'ana', installable: ['docker', 'podman'], installation: null }
  ready: Server['engine'] = ''
  readonly asked: unknown[] = []

  async serve(page: Page): Promise<void> {
    await page.route(/\/api\/v1\/servers(\/overview)?$/, async (route) => {
      if (route.request().method() === 'POST') {
        this.added = true
        return route.fulfill({ status: 201, json: this.describe((await this.own(page)) as Server) })
      }
      const response = await route.fetch()
      const list = (await response.json()) as (Server & { server: Server; host: object })[]
      const overview = route.request().url().endsWith('/overview')
      const other = this.describe(overview ? list[0]!.server : list[0]!)
      const more = overview ? { server: other, counts: null, host: { ...list[0]!.host, cpu: null, memory: null, storage: null } } : other
      return route.fulfill({ response, json: this.added ? [...list, more] : list })
    })
    await page.route('**/api/v1/servers/78/**', (route) => {
      if (route.request().url().endsWith('/engine')) {
        this.asked.push(route.request().postDataJSON())
        this.connection = { ...this.connection, installation: { engine: (this.asked.at(-1) as { engine: 'docker' }).engine, running: true, startedAt: new Date().toISOString(), problem: '', detail: 'Installing it\n' } }
        return route.fulfill({ status: 202, json: {} })
      }
      return route.fulfill({ status: 503, contentType: 'application/problem+json', json: { status: 503, code: 'server.no_docker', title: 'Unavailable', detail: '' } })
    })
  }

  /** Ends the installation, without an engine. */
  fail(problem: 'needs_root' | 'lost' | 'failed', detail = ''): void {
    this.connection = { ...this.connection, installation: { ...this.connection.installation!, running: false, problem, detail } }
  }

  private describe(own: Server): Server {
    return {
      ...own, id: 78, name: 'Shop', address: '192.0.2.8', local: false, state: 'connected', problem: '', system: 'Ubuntu 24.04 LTS', engine: this.ready,
      engineState: this.ready ? 'ready' : 'missing', connection: this.connection,
    }
  }

  private async own(page: Page): Promise<unknown> {
    return ((await (await page.request.get('/api/v1/servers')).json()) as unknown[])[0]
  }
}

test('a new server without an engine gets the one that the person chooses', async ({ page }) => {
  const other = new OtherServer()
  await other.serve(page)
  let installable = ['docker']
  await page.route('**/api/v1/servers/check', (route) =>
    route.fulfill({ json: { engine: '', engineState: 'missing', engineVersion: '', engines: [], installable, fingerprint: 'SHA256:abc', rootless: false, system: 'Ubuntu 22.04 LTS' } }),
  )
  await page.goto('/servers')
  await page.getByRole('button', { name: 'Add a server' }).click()
  const form = page.getByRole('dialog', { name: 'Add a server' })
  await form.getByLabel('Name').fill('Shop')
  await form.getByLabel('Address').fill('192.0.2.8')
  await form.getByLabel('SSH user').fill('ana')
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(form.getByRole('status')).toContainText('This server does not have Docker or Podman')
  const choice = form.getByLabel('Install', { exact: true })
  // An old system has no Podman that the panel can use.
  await expect(choice.getByRole('option')).toHaveText(['Nothing for now', 'Docker'])
  installable = ['docker', 'podman']
  await form.getByRole('button', { name: 'Test the connection' }).click()
  await expect(choice.getByRole('option')).toHaveText(['Nothing for now', 'Docker', 'Podman'])
  await expect(form.getByRole('button', { name: 'Add the server' })).toBeVisible()
  await choice.selectOption('Docker')
  await expect(form).toContainText('The user ana enters the group docker')
  await choice.selectOption('Podman')
  await expect(form).toContainText('The containers will be of the user ana, without root.')
  await form.getByRole('button', { name: 'Add and install Podman' }).click()

  // The page of the server says how it goes.
  await expect(page).toHaveURL(/\/servers\/78$/)
  const main = page.getByRole('main')
  await expect(main.getByRole('heading', { name: 'Installing Podman' })).toBeVisible()
  await expect(main.getByLabel('What the installation says')).toContainText('Installing it')
  await expect(main.getByRole('button', { name: /^Install|Look again/ })).toHaveCount(0)
  expect(other.asked).toEqual([{ engine: 'podman', language: 'en' }])
  other.connection = { ...other.connection, installation: null }
  other.ready = 'podman'
  await expect(main.getByRole('heading', { name: 'Installing Podman' })).toBeHidden()
})

test('the page of a server without an engine installs one, and says why it could not', async ({ page }) => {
  const other = new OtherServer()
  other.added = true
  await other.serve(page)
  await page.goto('/servers/78')
  const main = page.getByRole('main')
  await expect(main.getByRole('heading', { name: 'This server does not have Docker or Podman' })).toBeVisible()
  const install = async () => {
    await main.getByRole('button', { name: 'Install Docker' }).click()
    const dialog = page.getByRole('dialog', { name: 'Install Docker?' })
    await expect(dialog).toContainText('On the server Shop')
    await expect(dialog).toContainText('The panel runs the official script of Docker on the server, as root.')
    await dialog.getByRole('button', { name: 'Install Docker' }).click()
    await expect(dialog).toBeHidden()
    await expect(main.getByRole('heading', { name: 'Installing Docker' })).toBeVisible()
  }
  await install()
  other.fail('failed', 'Stopped: this server runs K3s\n')
  await expect(main.getByRole('alert')).toContainText('Docker could not be installed.')
  await expect(main.getByLabel('What the installation says')).toContainText('this server runs K3s')

  await install()
  other.fail('needs_root')
  await expect(main.getByRole('alert')).toContainText('The user ana needs a password to install Docker.')
  await expect(main.getByRole('alert')).toContainText('install.sh | sudo sh -s -- --only-engine docker')

  // A system that the panel does not know only has the guides.
  other.connection = { ...other.connection, installable: [], installation: null }
  await page.reload()
  await expect(main.getByRole('link', { name: 'How to install Docker' })).toBeVisible()
  await expect(main.getByRole('button', { name: /^Install/ })).toHaveCount(0)
})
