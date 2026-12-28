import { createNetwork, docker, removeNetwork } from './docker.ts'
import { allowPrune, anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, test, type Credentials } from './support.ts'

// The section of the system: what Docker Engine is, what happens in it, and
// the cleanup of what is not in use.

test.describe('with a Docker', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

  test('the page describes Docker Engine and its disk usage', async ({ page }) => {
    await page.goto('/system')
    const engine = page.getByRole('group', { name: 'Docker Engine' })
    await expect(engine).toContainText(/Version\s*\d+\.\d+/)
    await expect(engine).toContainText('Operating system')
    await expect(engine).toContainText('Data directory')

    const usage = page.getByRole('group', { name: 'Disk usage' })
    await expect(usage).toContainText('Images')
    await expect(usage).toContainText('Total')
    await usage.getByRole('button', { name: 'Measure again' }).click()
    await expect(usage).toContainText('Total')
  })

  test('the events arrive as they happen, and a cleanup deletes what is not in use', async ({ page }) => {
    test.skip(!allowPrune, 'a cleanup deletes every unused network of this Docker: ODTEST_ALLOW_PRUNE=1')
    await page.goto('/system')
    const events = page.getByRole('group', { name: 'Events' })
    await expect(events.getByText('Live', { exact: true })).toBeVisible()

    // Something else creates a network in Docker, and the page shows it.
    const network = await createNetwork()
    try {
      const row = events.getByRole('listitem').filter({ hasText: network.name })
      await expect(row.filter({ hasText: 'created' })).toBeVisible()

      await page.getByRole('button', { name: 'Clean up' }).click()
      const dialog = page.getByRole('dialog', { name: 'Delete what is not in use' })
      const submit = dialog.getByRole('button', { name: 'Delete', exact: true })
      // Nothing is chosen at the start, and nothing can be deleted by mistake.
      await expect(submit).toBeDisabled()
      await dialog.getByLabel('Networks that no container uses').check()
      await submit.click()

      await expect(dialog.getByText('Cleanup finished')).toBeVisible()
      await expect(dialog.getByText(/^\d+ networks?$/)).toBeVisible()
      await dialog.locator('button', { hasText: 'Close' }).click()
      await expect(dialog).toBeHidden()

      await expect(row.filter({ hasText: 'deleted' })).toBeVisible()
      expect((await docker('GET', `/networks/${network.id}`)).status).toBe(404)
    } finally {
      await removeNetwork(network.id)
    }
  })

  test('the commands inside the containers are hidden until they are asked for', async ({ page }) => {
    await page.goto('/system')
    const events = page.getByRole('group', { name: 'Events' })
    await expect(events.getByText('Live', { exact: true })).toBeVisible()
    const commands = events.getByLabel('Commands')
    await expect(commands).not.toBeChecked()
    await expect(events.getByRole('listitem').filter({ hasText: /command (prepared|started|ended)/ })).toHaveCount(0)
    await commands.check()
    await expect(commands).toBeChecked()
  })
})

test.describe('an operator', () => {
  test.use({ storageState: anonymous })
  let operator: Credentials & { id: number }

  test.beforeAll(async ({ browser }) => {
    operator = await asAdmin(browser, (request) => createUser(request, 'operator.e2e', 'operator'))
  })

  test('sees the system and cannot clean it up', async ({ page }) => {
    await logIn(page, operator)
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'System' }).click()
    await expect(page.getByRole('heading', { name: 'System', level: 1 })).toBeVisible()
    await expect(page.getByRole('heading', { name: dockerHost ? 'Docker Engine' : 'Docker does not answer' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Clean up' })).toHaveCount(0)

    // The server refuses it, whatever the page shows.
    const refused = await api(page).post('/api/v1/servers/1/system/prune', { networks: true })
    expect(refused.status()).toBe(403)
    expect(await refused.json()).toMatchObject({ code: 'auth.forbidden' })
  })
})
