import { anonymous, asAdmin, createUser, expect, logIn, newPassword, newVisitor, test, type Credentials } from './support.ts'

// The settings of a user: its language, its theme, its name and its
// password. They use a user of their own, so the session that the other
// tests share stays as it is.

test.use({ storageState: anonymous })

let user: Credentials

test.beforeAll(async ({ browser }) => {
  user = await asAdmin(browser, (request) => createUser(request, 'prefs.e2e', 'operator'))
})

test('the language follows the user', async ({ page, browser }) => {
  await logIn(page, user)

  await page.getByRole('button', { name: 'Language' }).click()
  await page.getByRole('menuitemradio', { name: 'Español' }).click()
  await expect(page.getByRole('heading', { name: 'Resumen' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'es')
  await expect(page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: 'Contenedores' })).toBeVisible()

  await page.reload()
  await expect(page.getByRole('heading', { name: 'Resumen' })).toBeVisible()

  // Another browser, whose own language is English, gets Spanish after the
  // login, because the panel remembers it for the user.
  const other = await newVisitor(browser)
  const otherPage = await other.newPage()
  await otherPage.goto('/')
  await expect(otherPage.getByRole('heading', { name: 'Log in' })).toBeVisible()
  await otherPage.getByLabel('Email').fill(user.email)
  await otherPage.getByLabel('Password', { exact: true }).fill(user.password)
  await otherPage.getByRole('button', { name: 'Log in' }).click()
  await expect(otherPage.getByRole('heading', { name: 'Resumen' })).toBeVisible()
  await other.close()

  // Back to English, for the tests that follow.
  await page.getByRole('button', { name: 'Idioma' }).click()
  await page.getByRole('menuitemradio', { name: 'English' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
})

test('a user changes its email', async ({ page }) => {
  await logIn(page, user)
  await page.goto('/settings')
  await page.getByRole('button', { name: 'Change', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Change your email' })
  await expect(dialog.getByLabel('New email')).toHaveValue(user.email)
  const submit = dialog.getByRole('button', { name: 'Change the email' })

  await dialog.getByLabel('New email').fill('not an address')
  await dialog.getByLabel('Current password', { exact: true }).fill(user.password)
  await submit.click()
  await expect(dialog.getByText('It is not an address, as ana@example.com.')).toBeVisible()
  const next = `moved.${user.email}`
  await dialog.getByLabel('New email').fill(next)
  await dialog.getByLabel('Current password', { exact: true }).fill('this is not the password')
  await submit.click()
  await expect(dialog.getByLabel('Current password', { exact: true })).toHaveAttribute('aria-invalid', 'true')

  await dialog.getByLabel('Current password', { exact: true }).fill(user.password)
  await submit.click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: `You log in as ${next} from now on.` })).toBeVisible()
  const before = await page.request.post('/api/v1/auth/login', { data: { email: user.email, password: user.password } })
  expect(before.status()).toBe(401)
  user = { ...user, email: next }
  const now = await page.request.post('/api/v1/auth/login', { data: { email: user.email, password: user.password } })
  expect(now.status()).toBe(200)
})

test('the theme can be light, dark or the one of the system', async ({ page }) => {
  await logIn(page, user)
  const html = page.locator('html')
  await expect(html).toHaveAttribute('data-theme', 'light')

  await page.getByRole('button', { name: 'Theme' }).click()
  await page.getByRole('menuitemradio', { name: 'Dark' }).click()
  await expect(html).toHaveAttribute('data-theme', 'dark')
  await page.reload()
  await expect(html).toHaveAttribute('data-theme', 'dark')

  // "Same as the system" follows the browser.
  await page.getByRole('button', { name: 'Theme' }).click()
  await page.getByRole('menuitemradio', { name: 'Same as the system' }).click()
  await expect(html).toHaveAttribute('data-theme', 'light')
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(html).toHaveAttribute('data-theme', 'dark')
})

test('a user changes its name in its settings', async ({ page }) => {
  await logIn(page, user)
  await page.getByRole('link', { name: 'Settings' }).click()
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()
  await expect(page.getByRole('main').getByText('prefs.e2e')).toBeVisible()

  const save = page.getByRole('button', { name: 'Save' })
  await expect(save).toBeDisabled()
  await page.getByLabel(/^Name/).fill('Pat Preferences')
  await save.click()
  await expect(page.getByRole('status').filter({ hasText: 'Your profile was saved.' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Account of Pat Preferences' })).toBeVisible()
})

test('a user changes its password', async ({ page }) => {
  await logIn(page, user)
  await page.getByRole('link', { name: 'Settings' }).click()
  const next = newPassword()
  const current = page.getByLabel('Current password')
  const fresh = page.getByLabel('New password', { exact: true })
  const confirm = page.getByLabel('Repeat the new password')
  const submit = page.getByRole('button', { name: 'Change the password' })

  await current.fill(user.password)
  await fresh.fill(next)
  await confirm.fill('something else entirely')
  await submit.click()
  await expect(page.getByText('The two passwords are not the same.')).toBeVisible()

  await current.fill('this is not my password')
  await confirm.fill(next)
  await submit.click()
  await expect(page.getByText('It is not your current password.')).toBeVisible()

  await current.fill(user.password)
  await submit.click()
  await expect(page.getByRole('status').filter({ hasText: 'Your password was changed.' })).toBeVisible()
  await expect(current).toHaveValue('')

  // This browser is still logged in, with a new session.
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()

  // The old password is over, and the new one works.
  const old = await page.request.post('/api/v1/auth/login', { data: { email: user.email, password: user.password } })
  expect(old.status()).toBe(401)
  user = { ...user, password: next }
  const renewed = await page.request.post('/api/v1/auth/login', { data: { email: user.email, password: next } })
  expect(renewed.status()).toBe(200)
})
