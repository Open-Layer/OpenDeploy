import type { Page } from '@playwright/test'
import { FakeGitea } from './gitea.ts'
import { api, expect, test } from './support.ts'

// What the server refuses gets the focus, also in a browser that is so busy
// that React draws later than the next frame. These tests need no Docker.

const gitea = new FakeGitea()

test.beforeAll(() => gitea.start())
test.afterAll(() => gitea.stop())

/** Makes React draw late: what it leaves for later goes through a channel of messages. */
async function slowDown(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const post = MessagePort.prototype.postMessage as (this: MessagePort, message: unknown) => void
    MessagePort.prototype.postMessage = function (this: MessagePort, message: unknown) {
      setTimeout(() => post.call(this, message), 60)
    }
  })
}

/** A server without anything, which says that the name is taken. */
async function refuse(page: Page, kind: 'stacks' | 'containers', code: string): Promise<void> {
  for (const list of ['stacks', 'containers', 'images', 'volumes', 'networks']) {
    await page.route(`**/api/v1/servers/1/${list}`, (route) =>
      route.request().method() === 'GET'
        ? route.fulfill({ json: [] })
        : list === kind
          ? route.fulfill({ status: 409, contentType: 'application/problem+json', json: { status: 409, code, title: 'Conflict', detail: '' } })
          : route.abort(),
    )
  }
  await page.route('**/api/v1/servers/1/stacks/check', (route) => route.fulfill({ json: { services: [], removed: [], missing: [], ports: [], unset: [], disabled: [], access: [] } }))
}

test.beforeEach(({ page }) => slowDown(page))

test('the form of a container goes to the name that is taken, in its part', async ({ page }) => {
  await refuse(page, 'containers', 'container.name_taken')
  await page.goto('/containers')
  await page.getByRole('button', { name: 'New container' }).first().click()
  const form = page.getByRole('dialog', { name: 'New container' })
  await form.getByLabel('Name', { exact: true }).fill('shop')
  await form.getByLabel('Image', { exact: true }).fill('example/shop:1')
  await form.getByRole('button', { name: 'Ports' }).click()
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form.getByLabel('Name', { exact: true })).toHaveAttribute('aria-invalid', 'true')
  await expect(form.getByLabel('Name', { exact: true })).toBeFocused()
})

test('the form of a stack goes to the service of its domain', async ({ page }) => {
  await refuse(page, 'stacks', 'stack.name_taken')
  const services = ['web', 'admin'].map((name) => ({ name, image: 'nginx:1', replicas: 1, built: false, ports: [80] }))
  await page.route('**/api/v1/servers/1/stacks/check', (route) => route.fulfill({ json: { services, removed: [], missing: [], ports: [], unset: [], disabled: [], access: [] } }))
  await page.goto('/stacks/_new')
  const main = page.getByRole('main')
  await main.getByRole('textbox', { name: 'Name', exact: true }).fill('shop')
  await main.getByLabel(/^Domain/).fill('shop.example.com')
  await main.getByRole('textbox', { name: 'Compose file' }).fill('services: {}')
  await main.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(main.getByLabel('Service of the domain')).toBeFocused()
})

test('the form of a repository goes to the name that is taken', async ({ page }) => {
  await refuse(page, 'stacks', 'stack.name_taken')
  gitea.commit('acme/focus', 'First version', { Dockerfile: 'FROM scratch\nEXPOSE 3000\n' })
  await page.goto('/stacks')
  const added = await api(page).post('/api/v1/git/accounts', { name: 'Focus', kind: 'gitea', address: gitea.address, token: gitea.token })
  expect(added.status()).toBe(201)
  const account = (await added.json()) as { id: number }
  try {
    await page.goto('/stacks/_git')
    await page.getByRole('radio', { name: 'Gitea' }).check()
    await page.getByRole('button', { name: /acme\/focus/ }).click()
    const application = page.getByRole('group', { name: 'Application' })
    await expect(application.getByLabel('Name')).toHaveValue('focus')
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page.getByText('Another stack has this name.')).toBeVisible()
    await expect(application.getByLabel('Name')).toBeFocused()
  } finally {
    expect((await api(page).delete(`/api/v1/git/accounts/${account.id}`)).status()).toBe(204)
  }
})
