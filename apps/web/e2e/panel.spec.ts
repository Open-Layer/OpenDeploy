import type { Page } from '@playwright/test'
import { asAdmin, createUser, expect, logIn, newVisitor, test } from './support.ts'

// Updating the panel with its button. The panel of a run is not one that the
// script installed, so this file answers in its place. deploy/test-install.sh
// updates a real one.

const old = { version: '1.2.0', latest: '1.3.0', newer: true, checkedAt: '2026-12-28T10:00:00Z', checkFailed: false, updates: true, updating: '', failure: null }

/** Answers as a panel that can update itself, and changes with what the test says. */
async function answer(page: Page, now: { panel: object | undefined }): Promise<void> {
  await page.route('**/api/v1/panel/version', (route) => (now.panel ? route.fulfill({ json: now.panel }) : route.abort()))
}

const section = (page: Page) => page.getByRole('main').locator('div', { has: page.getByRole('heading', { name: 'Version of the panel' }) }).last()

test('an administrator updates the panel with a button', async ({ page }) => {
  const now: { panel: object | undefined } = { panel: old }
  const sent: unknown[] = []
  await answer(page, now)
  await page.route('**/api/v1/panel/update', (route) => {
    sent.push(route.request().postDataJSON())
    if (sent.length === 1) {
      return route.fulfill({ status: 409, json: { code: 'server.busy', title: 'Conflict', status: 409, detail: '' } })
    }
    now.panel = { ...old, updating: '1.3.0' }
    return route.fulfill({ status: 204 })
  })

  // The menu says it, beside the name of the panel.
  await page.goto('/')
  const menu = page.getByRole('complementary')
  await menu.getByRole('link', { name: 'Update to 1.3.0' }).click()
  await expect(page).toHaveURL(/\/settings$/)
  await expect(section(page)).toContainText('There is a new version: 1.3.0.')
  await expect(section(page).getByRole('link', { name: 'What is new' })).toHaveAttribute('href', 'https://github.com/Open-Layer/OpenDeploy/releases/tag/v1.3.0')

  await section(page).getByRole('button', { name: 'Update to 1.3.0' }).click()
  const dialog = page.getByRole('dialog', { name: 'Update to 1.3.0?' })
  await expect(dialog).toContainText('The panel stops for a few seconds. Your applications keep running.')
  await dialog.getByRole('button', { name: 'Update', exact: true }).click()
  await expect(dialog.getByRole('alert')).toHaveText('Something is changing on the server, as a stack or a container.')
  await dialog.getByRole('button', { name: 'Update anyway' }).click()
  await expect(dialog).toBeHidden()
  expect(sent).toEqual([
    { version: '1.3.0', language: 'en', force: false },
    { version: '1.3.0', language: 'en', force: true },
  ])
  await expect(section(page)).toContainText('Updating to 1.3.0')
  await expect(section(page).getByRole('button')).toHaveCount(0)

  // Nobody answers while the new one starts. The page waits for it, and loads its interface.
  now.panel = undefined
  await page.waitForTimeout(2_500)
  await expect(section(page)).toContainText('Updating to 1.3.0')
  const loaded = page.waitForEvent('load')
  now.panel = { ...old, version: '1.3.0', newer: false }
  await loaded
  await expect(section(page)).toContainText('It is the last version.')
  await expect(section(page).getByRole('button', { name: 'Look for updates' })).toBeVisible()
})

test('an update that did not work is explained', async ({ page }) => {
  await answer(page, { panel: { ...old, failure: { version: '1.3.0', at: '2026-12-28T11:00:00Z', detail: 'Stopped: there is no space in the disk' } } })
  await page.goto('/settings')
  await expect(section(page).getByRole('alert')).toContainText('The panel could not be updated to 1.3.0. It still has the version of before.')
  await expect(section(page).getByRole('alert')).toContainText('Stopped: there is no space in the disk')
  await expect(section(page).getByRole('button', { name: 'Update to 1.3.0' })).toBeVisible()
})

test('a panel that the script did not install is updated by hand', async ({ browser, page }) => {
  await answer(page, { panel: { ...old, updates: false } })
  await page.goto('/settings')
  await expect(section(page)).toContainText('The script did not install this panel, so it is updated by hand.')
  await expect(section(page).getByRole('link', { name: 'How to update' })).toHaveAttribute('href', 'https://github.com/Open-Layer/OpenDeploy/blob/main/deploy/README.md#upgrade')
  await expect(section(page).getByRole('button', { name: 'Update to 1.3.0' })).toHaveCount(0)

  // Whoever does not manage the panel sees nothing of it.
  const user = await asAdmin(browser, (request) => createUser(request, 'no.updates', 'operator'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  const asked: string[] = []
  theirs.on('request', (request) => asked.push(new URL(request.url()).pathname))
  await logIn(theirs, user)
  await theirs.goto('/settings')
  await expect(theirs.getByRole('heading', { name: 'Appearance' })).toBeVisible()
  await expect(theirs.getByRole('heading', { name: 'Version of the panel' })).toHaveCount(0)
  await theirs.goto('/')
  await expect(theirs.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  await expect(theirs.getByRole('main').getByRole('button', { name: /^(Restart the server|Open the terminal)$/ })).toHaveCount(0)
  expect(asked.filter((path) => path.startsWith('/api/v1/panel/'))).toEqual([])
  await visitor.close()
})
