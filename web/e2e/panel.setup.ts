import { adminState, expect, newPassword, saveAdmin, setupToken, test as setup } from './support.ts'

// A new panel has no users. Its first page creates the first administrator,
// with the setup token that the panel wrote when it started.

setup('a new panel asks for its first administrator', async ({ page }) => {
  const credentials = { username: 'admin', password: newPassword() }

  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Create the first administrator' })).toBeVisible()
  await expect(page).toHaveTitle('Create the first administrator · OpenDeploy')

  const token = page.getByLabel('Setup token')
  const username = page.getByLabel('Username')
  const password = page.getByLabel('Password', { exact: true })
  const confirm = page.getByLabel('Repeat the password')
  const submit = page.getByRole('button', { name: 'Create the administrator' })

  await setup.step('a wrong token is refused', async () => {
    await token.fill('AAAAA-BBBBB-CCCCC-DDDDD')
    await username.fill(credentials.username)
    await password.fill(credentials.password)
    await confirm.fill(credentials.password)
    await submit.click()
    await expect(page.getByRole('alert')).toHaveText('The setup token is not the one of the log of the panel.')
  })

  await setup.step('two different passwords are refused before asking the server', async () => {
    await token.fill(setupToken())
    await confirm.fill('another password, not the same')
    await submit.click()
    await expect(page.getByText('The two passwords are not the same.')).toBeVisible()
  })

  await setup.step('each wrong field says what is wrong', async () => {
    await username.fill('Not A Username!')
    await password.fill('short')
    await confirm.fill('short')
    await submit.click()
    await expect(page.getByText('Use 3 to 32 characters: lower case letters, digits, dots, dashes and underscores.')).toBeVisible()
    await expect(page.getByText('Use at least 12 characters.')).toBeVisible()
    await expect(username).toHaveAttribute('aria-invalid', 'true')
  })

  await setup.step('the token works typed by hand, in lower case and without dashes', async () => {
    await token.fill(setupToken().toLowerCase().replaceAll('-', ' '))
    await username.fill(credentials.username)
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
    expect(await status.json()).toEqual({ setupRequired: false })
    const again = await page.request.post('/api/v1/setup', {
      data: { token: 'AAAAA-BBBBB-CCCCC-DDDDD', username: 'intruder', password: newPassword() },
    })
    expect(again.status()).toBe(409)
  })
})
