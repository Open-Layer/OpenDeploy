import type { Page } from '@playwright/test'
import { permissions } from '../src/api/schema.ts'
import { api, asAdmin, createUser, expect, newPassword, test } from './support.ts'

// The administration of the users, as the first administrator.

/** The card of a user, by its address. */
function card(page: Page, email: string) {
  return page.getByRole('listitem').filter({ hasText: email })
}

test('an administrator creates, edits and deletes a user', async ({ page }) => {
  const password = newPassword()
  await page.goto('/users')
  await expect(page.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible()

  await test.step('create', async () => {
    await page.getByRole('button', { name: 'New user' }).click()
    const dialog = page.getByRole('dialog', { name: 'New user' })
    await dialog.getByLabel('Email').fill('Grace@example.com')
    await dialog.getByLabel(/^Name/).fill('Grace Hopper')
    await dialog.getByLabel('Role').selectOption('Operator')
    await dialog.getByLabel('Password', { exact: true }).fill(password)
    await dialog.getByRole('button', { name: 'Create the user' }).click()

    await expect(dialog).toBeHidden()
    await expect(page.getByRole('status').filter({ hasText: 'The user Grace Hopper was created.' })).toBeVisible()
    await expect(card(page, 'grace@example.com')).toContainText('Operator')
    // Only a user who cannot log in says how it is.
    await expect(card(page, 'grace@example.com')).not.toContainText('Disabled')
    await expect(card(page, 'grace@example.com')).toContainText('Never logged in')
  })

  await test.step('edit', async () => {
    await page.getByRole('button', { name: 'Actions for Grace Hopper' }).click()
    await page.getByRole('menuitem', { name: 'Edit' }).click()
    const dialog = page.getByRole('dialog', { name: 'Edit Grace Hopper' })
    await dialog.getByLabel(/^Name/).fill('Rear Admiral Grace')
    await dialog.getByLabel('Email').fill('admiral@example.com')
    await dialog.getByLabel('Role').selectOption('Viewer')
    await dialog.getByLabel('Can log in').uncheck()
    await dialog.getByRole('button', { name: 'Save' }).click()

    await expect(dialog).toBeHidden()
    await expect(card(page, 'admiral@example.com')).toContainText('Rear Admiral Grace')
    await expect(card(page, 'admiral@example.com')).toContainText('Viewer')
    await expect(card(page, 'admiral@example.com')).toContainText('Disabled')
  })

  await test.step('a disabled user cannot log in', async () => {
    const refused = await page.request.post('/api/v1/auth/login', { data: { email: 'admiral@example.com', password } })
    expect(refused.status()).toBe(401)
  })

  await test.step('a new password', async () => {
    await page.getByRole('button', { name: 'Actions for Rear Admiral Grace' }).click()
    await page.getByRole('menuitem', { name: 'New password' }).click()
    const dialog = page.getByRole('dialog', { name: 'New password for Rear Admiral Grace' })
    await dialog.getByLabel('Password', { exact: true }).fill('short')
    await dialog.getByRole('button', { name: 'Set the password' }).click()
    await expect(dialog.getByText('Use at least 12 characters.')).toBeVisible()
    await dialog.getByLabel('Password', { exact: true }).fill(newPassword())
    await dialog.getByRole('button', { name: 'Set the password' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('status').filter({ hasText: 'has a new password' })).toBeVisible()
  })

  await test.step('delete, after asking', async () => {
    await page.getByRole('button', { name: 'Actions for Rear Admiral Grace' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('dialog', { name: 'Delete Rear Admiral Grace?' })
    await expect(dialog).toContainText('This cannot be undone.')

    // Cancel keeps the user.
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(dialog).toBeHidden()
    await expect(card(page, 'admiral@example.com')).toBeVisible()

    await page.getByRole('button', { name: 'Actions for Rear Admiral Grace' }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await dialog.getByRole('button', { name: 'Delete the user' }).click()
    await expect(dialog).toBeHidden()
    await expect(card(page, 'admiral@example.com')).toHaveCount(0)
  })
})

test('the form of a new user says what is wrong with each field', async ({ page, browser }) => {
  await asAdmin(browser, (request) => createUser(request, 'taken', 'viewer'))
  await page.goto('/users')
  await page.getByRole('button', { name: 'New user' }).click()
  const dialog = page.getByRole('dialog', { name: 'New user' })
  const submit = dialog.getByRole('button', { name: 'Create the user' })

  await dialog.getByLabel('Email').fill('No Spaces Please')
  await dialog.getByLabel('Password', { exact: true }).fill('short')
  await submit.click()
  await expect(dialog.getByText('It is not an address, as ana@example.com.')).toBeVisible()
  await expect(dialog.getByText('Use at least 12 characters.')).toBeVisible()

  await dialog.getByLabel('Email').fill('TAKEN@example.com')
  await dialog.getByLabel('Password', { exact: true }).fill(newPassword())
  await submit.click()
  await expect(dialog.getByRole('alert')).toHaveText('Another user has this email.')

  // Escape closes the dialog without creating anything.
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
})

test('an administrator cannot lock itself out', async ({ page }) => {
  await page.goto('/users')
  await expect(card(page, 'admin@example.com')).toContainText('You')

  await page.getByRole('button', { name: 'Actions for Ada Admin' }).click()
  await expect(page.getByRole('menuitem', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)

  await page.getByRole('menuitem', { name: 'Edit' }).click()
  const dialog = page.getByRole('dialog', { name: 'Edit Ada Admin' })
  await expect(dialog.getByLabel('Role')).toBeDisabled()
  await expect(dialog.getByLabel('Can log in')).toBeDisabled()

  // The server refuses it too, whatever the page allows.
  const session = (await (await api(page).get('/api/v1/auth/session')).json()) as { user: { id: number } }
  const demote = await api(page).patch(`/api/v1/users/${session.user.id}`, { admin: false, roles: [{ server: 1, role: 'viewer' }] })
  expect(demote.status()).toBe(409)
  expect(await demote.json()).toMatchObject({ code: 'user.self_change' })
  const remove = await api(page).delete(`/api/v1/users/${session.user.id}`)
  expect(remove.status()).toBe(409)
})

test('the page shows what each role can do', async ({ page }) => {
  await page.goto('/users')
  const table = page.getByRole('table')
  await expect(table.getByRole('columnheader')).toHaveText(['Permission', 'Administrator', 'Operator', 'Viewer'])
  await expect(table.getByRole('row')).toHaveCount(permissions.length)

  // Each cell has a mark for the eye and a word for a screen reader.
  const terminal = table.getByRole('row', { name: /Use the interactive terminal/ })
  await expect(terminal.getByRole('cell')).toHaveText([/Yes$/, /Yes$/, /No$/])
  for (const name of [/Add, edit and delete servers/, /Restart servers/]) {
    await expect(table.getByRole('row', { name }).getByRole('cell')).toHaveText([/Yes$/, /No$/, /No$/])
  }
  const users = table.getByRole('row', { name: /Manage users and roles/ })
  await expect(users.getByRole('cell')).toHaveText([/Yes$/, /No$/, /No$/])
  const domains = table.getByRole('row', { name: /Manage domains/ })
  await expect(domains.getByRole('cell')).toHaveText([/Yes$/, /Yes$/, /No$/])
  const audit = table.getByRole('row', { name: /See the audit log/ })
  await expect(audit.getByRole('cell')).toHaveText([/Yes$/, /No$/, /No$/])
})
