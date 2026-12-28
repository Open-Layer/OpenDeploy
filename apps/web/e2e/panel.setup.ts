import { adminState, expect, newPassword, saveAdmin, test as setup } from './support.ts'

// A new panel has no users. Its first page creates the first administrator, and
// asks for nothing else.

setup('a new panel asks for its first administrator', async ({ page }) => {
  const credentials = { email: 'admin@example.com', password: newPassword() }

  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Create the first administrator' })).toBeVisible()
  await expect(page).toHaveTitle('Create the first administrator · OpenDeploy')

  const email = page.getByLabel('Email')
  const password = page.getByLabel('Password', { exact: true })
  const confirm = page.getByLabel('Repeat the password')
  const submit = page.getByRole('button', { name: 'Create the administrator' })

  // The name goes first, and a person can start to write at once.
  await expect(page.getByRole('textbox').first()).toHaveAccessibleName(/^Name/)
  await expect(page.getByLabel(/^Name/)).toBeFocused()

  await setup.step('two different passwords are refused before asking the server', async () => {
    await email.fill(credentials.email)
    await password.fill(credentials.password)
    await confirm.fill('another password, not the same')
    await submit.click()
    await expect(page.getByText('The two passwords are not the same.')).toBeVisible()
  })

  await setup.step('each wrong field says what is wrong', async () => {
    await email.fill('Not an address')
    await password.fill('short')
    await confirm.fill('short')
    await submit.click()
    await expect(page.getByText('It is not an address, as ana@example.com.')).toBeVisible()
    await expect(page.getByText('Use at least 12 characters.')).toBeVisible()
    await expect(email).toHaveAttribute('aria-invalid', 'true')
  })

  await setup.step('a name and a password are enough', async () => {
    await email.fill(credentials.email)
    await page.getByLabel(/^Name/).fill('Ada Admin')
    await password.fill(credentials.password)
    await confirm.fill(credentials.password)
    await submit.click()
    await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Account of Ada Admin' })).toBeVisible()
  })

  saveAdmin(credentials)
  await page.context().storageState({ path: adminState })

  await setup.step('the panel does not offer the setup again', async () => {
    const status = await page.request.get('/api/v1/status')
    expect(await status.json()).toEqual({ setupRequired: false, setupClosed: false })
    const again = await page.request.post('/api/v1/setup', {
      data: { email: 'intruder@example.com', password: newPassword() },
    })
    expect(again.status()).toBe(409)
  })
})
