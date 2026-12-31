import type { Page } from '@playwright/test'
import { expect, test } from './support.ts'

// What somebody creates in a project has its name in front, and the forms say
// what another container has already. These tests answer for the server, and
// need no Docker.

interface Lists {
  containers?: string[]
  stacks?: string[]
  volumes?: { name: string; usedBy: string[] }[]
}

const container = (name: string) => ({
  id: name, name, image: 'mariadb:11', imageId: '', state: 'running', status: '', health: '', createdAt: '2026-01-01T00:00:00Z', ports: [], networks: [], stack: '', service: '', pod: '', self: false,
})
const project = { id: 7, name: 'PHP', prefix: 'php', description: '', network: 'php', stacks: [], containers: [], createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z' }
const port = { port: 3306, protocol: 'tcp', address: '', container: 'mariadb', containerId: 'mariadb', containerPort: 3306, service: '', stack: '', self: false, state: 'in_use', clashesWith: [] }
const network = (name: string) => ({ id: name, name, driver: 'bridge', scope: 'local', internal: false, builtin: name === 'bridge', attachable: true, ipv6: false, subnets: [], containers: 0, stack: '', createdAt: '2026-01-01T00:00:00Z', labels: {} })

/** A server with the project PHP and a MariaDB. It keeps what the forms send. */
async function serve(page: Page, { containers = ['mariadb'], stacks = [], volumes = [{ name: 'data', usedBy: ['mariadb'] }] }: Lists = {}) {
  const sent: { url: string; body: Record<string, unknown> }[] = []
  const lists: Record<string, unknown[]> = {
    containers: containers.map(container),
    stacks: stacks.map((name) => ({ name, managed: true, status: 'running', services: [], containers: 1, running: 1, updatedAt: '2026-01-01T00:00:00Z', repository: null })),
    volumes: volumes.map((volume) => ({ ...volume, driver: 'local', scope: 'local', createdAt: '2026-01-01T00:00:00Z', stack: '', labels: {}, options: {}, mountpoint: '', anonymous: false, internal: false, onHost: false, panel: false })),
    networks: [network('bridge'), network('php')],
    images: [],
    ports: [port],
    projects: [project],
  }
  for (const [list, json] of Object.entries(lists)) {
    await page.route(new RegExp(`/api/v1/servers/1/${list}(\\?.*)?$`), async (route) => {
      if (route.request().method() === 'GET') {
        return route.fulfill({ json })
      }
      sent.push({ url: route.request().url(), body: route.request().postDataJSON() as Record<string, unknown> })
      return route.fulfill({ status: 503, contentType: 'application/problem+json', json: { status: 503, code: 'docker.unavailable', title: 'Unavailable', detail: '' } })
    })
  }
  await page.route('**/api/v1/servers/1/stacks/check', (route) =>
    route.fulfill({
      json: { services: [], removed: [], missing: [], ports: [{ service: 'db', port: 3306, protocol: 'tcp', container: 'mariadb' }], unset: [], disabled: [], access: [] },
    }),
  )
  return sent
}

test('a container of a project has its name in front, its network and its own volume', async ({ page }) => {
  const sent = await serve(page)
  await page.goto('/projects/7')
  await page.getByRole('main').getByRole('button', { name: 'Add to PHP' }).first().click()
  await page.getByRole('menuitem', { name: 'New container' }).click()
  const form = page.getByRole('dialog', { name: 'New container' })
  const name = form.getByLabel('Name', { exact: true })
  await expect(form.getByLabel('Project', { exact: true })).toHaveValue('7')
  await expect(form.getByText('php-', { exact: true })).toBeVisible()
  await expect(name).toHaveAccessibleDescription(/^php-/)
  await name.fill('MariaDB')
  await expect(name).toHaveValue('mariadb')
  await form.getByLabel('Image', { exact: true }).fill('mariadb:11')

  // The port of the other one is not free, and the form offers the next one.
  await form.getByRole('button', { name: 'Ports' }).click()
  await form.getByRole('button', { name: 'Publish a port' }).click()
  await form.getByLabel('Container port').fill('3306')
  await form.getByLabel('Server port').fill('3306')
  await expect(form.getByText('mariadb uses it.')).toBeVisible()
  await form.getByRole('button', { name: 'Use 3307' }).click()
  await expect(form.getByLabel('Server port')).toHaveValue('3307')
  await expect(form.getByText('mariadb uses it.')).toBeHidden()

  // Two databases cannot have the same volume. A new one is of the project.
  await form.getByRole('button', { name: 'Volumes' }).click()
  await form.getByRole('button', { name: 'Add a volume' }).click()
  const volume = form.getByLabel('Volume name')
  await volume.fill('data')
  await expect(form.getByText('mariadb uses it too.')).toBeVisible()
  await volume.fill('files')
  await expect(form.getByText('It is created as php-files.')).toBeVisible()
  await form.getByLabel('Path in the container').fill('/var/lib/mysql')

  await form.getByRole('button', { name: 'Networks' }).click()
  await expect(form.getByLabel('Network', { exact: true })).toHaveValue('php')

  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect.poll(() => sent.length).toBe(1)
  expect(new URL(sent[0]?.url ?? '').searchParams.get('project')).toBe('7')
  expect(sent[0]?.body).toMatchObject({ name: 'php-mariadb', networks: ['php'], mounts: [{ type: 'volume', source: 'php-files', target: '/var/lib/mysql' }] })
})

test('a new volume is of the project, also when the server is slow to say which ones it has', async ({ page }) => {
  const sent = await serve(page)
  let asked = 0
  await page.route(/\/api\/v1\/servers\/1\/volumes$/, async (route) => {
    asked++
    // The form never gets its list. Only who creates the container asks again.
    return asked === 1 ? undefined : route.fallback()
  })
  await page.goto('/projects/7')
  await page.getByRole('main').getByRole('button', { name: 'Add to PHP' }).first().click()
  await page.getByRole('menuitem', { name: 'New container' }).click()
  const form = page.getByRole('dialog', { name: 'New container' })
  await form.getByLabel('Name', { exact: true }).fill('mariadb')
  await form.getByLabel('Image', { exact: true }).fill('mariadb:11')
  await form.getByRole('button', { name: 'Volumes' }).click()
  for (const name of ['files', 'data']) {
    await form.getByRole('button', { name: 'Add a volume' }).click()
    await form.getByLabel('Volume name').last().fill(name)
    await form.getByLabel('Path in the container').last().fill(`/${name}`)
  }
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect.poll(() => sent.length).toBe(1)
  expect(sent[0]?.body).toMatchObject({ mounts: [{ source: 'php-files' }, { source: 'data' }] })
})

test('without a project, a name that somebody has gets a number', async ({ page }) => {
  await serve(page, { containers: ['mariadb', 'mariadb-2', 'php-mariadb'] })
  await page.goto('/containers')
  await page.getByRole('main').getByRole('button', { name: 'New container' }).click()
  const form = page.getByRole('dialog', { name: 'New container' })
  const name = form.getByLabel('Name', { exact: true })
  await expect(form.getByLabel('Project', { exact: true })).toHaveValue('')
  await name.fill('mariadb')
  await expect(form.getByText('mariadb already exists.')).toBeVisible()
  await form.getByRole('button', { name: 'Use mariadb-3' }).click()
  await expect(name).toHaveValue('mariadb-3')
  await expect(form.getByText('already exists')).toBeHidden()

  // The project changes the name, and the network goes with it.
  await name.fill('mariadb')
  await form.getByLabel('Project', { exact: true }).selectOption('PHP')
  await expect(form.getByText('php-mariadb already exists.')).toBeVisible()
  await expect(form.getByRole('button', { name: 'Use php-mariadb-2' })).toBeVisible()
  await form.getByLabel('Project', { exact: true }).selectOption('')
  await form.getByRole('button', { name: 'Networks' }).click()
  await expect(form.getByLabel('Network', { exact: true })).toHaveValue('bridge')
})

test('a stack starts with the project of the list, and says which ports are not free', async ({ page }) => {
  const sent = await serve(page, { stacks: ['mariadb', 'php-mariadb'] })
  await page.goto('/projects/7')
  await page.getByRole('main').getByRole('button', { name: 'Add to PHP' }).first().click()
  await page.getByRole('menuitem', { name: 'New stack' }).click()
  await expect(page).toHaveURL(/\/stacks\/_new\?project=7$/)
  const name = page.getByRole('textbox', { name: 'Name', exact: true })
  await name.fill('MariaDB')
  await expect(page.getByText('php-mariadb already exists.')).toBeVisible()
  await page.getByRole('button', { name: 'Use php-mariadb-2' }).click()
  await expect(name).toHaveValue('mariadb-2')
  await expect(name).toBeFocused()

  await page.getByRole('button', { name: 'Use an example' }).click()
  await page.getByRole('button', { name: 'Review' }).click()
  await expect(page.getByRole('status', { name: 'Review' })).toContainText('Ports that another container uses3306 (mariadb)')
  await page.getByRole('button', { name: 'Deploy', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Before deploying php-mariadb-2' })
  await expect(dialog).toContainText('Another container uses these ports: 3306 (mariadb).')
  await dialog.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect.poll(() => sent.length).toBe(1)
  expect(sent[0]?.body).toMatchObject({ name: 'php-mariadb-2', project: 7 })
})
