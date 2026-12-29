import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { admin, anonymous, api, expect, logIn, origin, secure, test } from './support.ts'

// These tests start without a session, and log in with one of their own.
// The session that the other tests share is never ended here.
test.use({ storageState: anonymous })

test('the panel asks to log in', async ({ page }) => {
  await page.goto('/users')
  await expect(page.getByRole('heading', { name: 'Log in' })).toBeVisible()
  await expect(page.getByRole('navigation')).toHaveCount(0)

  const refused = await api(page).get('/api/v1/users')
  expect(refused.status()).toBe(401)
  expect(await refused.json()).toMatchObject({ code: 'auth.required' })
})

// The panel of the tests has an administrator, so the answer is one of a panel
// that waited for more than an hour. The unit tests check when it says it.
test('a panel that nobody finished to install says how to open its setup again', async ({ page }) => {
  let closed = true
  await page.route('**/api/v1/status', (route) => route.fulfill({ json: { setupRequired: true, setupClosed: closed } }))
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'The setup is closed' })).toBeVisible()
  await expect(page.getByText('docker compose -p opendeploy restart')).toBeVisible()
  await expect(page.getByLabel('Email')).toHaveCount(0)

  closed = false
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(page.getByRole('heading', { name: 'Create the first administrator' })).toBeVisible()
})

test('a wrong password is refused without saying what was wrong', async ({ page }) => {
  await page.goto('/')
  const email = page.getByLabel('Email')
  const password = page.getByLabel('Password', { exact: true })
  const submit = page.getByRole('button', { name: 'Log in' })

  for (const [name, secret] of [
    [admin().email, 'this is not the password'],
    ['nobody.here', 'this is not the password'],
  ] as const) {
    await email.fill(name)
    await password.fill(secret)
    await submit.click()
    await expect(page.getByRole('alert')).toHaveText('The email or the password is wrong.')
  }

  await email.fill('')
  await password.fill('')
  await submit.click()
  await expect(page.getByText('This field is required.')).toBeVisible()
  await expect(page.getByText('Write a password.')).toBeVisible()
})

test('the password can be shown while typing it', async ({ page }) => {
  await page.goto('/')
  const password = page.getByLabel('Password', { exact: true })
  await password.fill('something secret')
  await expect(password).toHaveAttribute('type', 'password')
  await page.getByRole('button', { name: 'Show the password' }).click()
  await expect(password).toHaveAttribute('type', 'text')
  await page.getByRole('button', { name: 'Hide the password' }).click()
  await expect(password).toHaveAttribute('type', 'password')
})

test('a user logs in and out', async ({ page }) => {
  await logIn(page, admin())
  await expect(page).toHaveTitle('Dashboard · OpenDeploy')
  const key = (await page.evaluate(() => localStorage.getItem('opendeploy.session-key'))) ?? ''
  const cookies = await page.context().cookies()
  const session = () => page.request.get('/api/v1/auth/session', { headers: { 'OpenDeploy-Session-Key': key } })
  expect((await session()).status()).toBe(200)

  await page.getByRole('button', { name: 'Account of Ada Admin' }).click()
  await page.getByRole('menuitem', { name: 'Log out' }).click()
  await expect(page.getByRole('heading', { name: 'Log in' })).toBeVisible()

  // The session is over on the server too, and not only in the page.
  expect(await page.evaluate(() => localStorage.getItem('opendeploy.session-key'))).toBeNull()
  await page.context().addCookies(cookies)
  expect((await session()).status()).toBe(401)
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Log in' })).toBeVisible()
})

test('the session cookie cannot be read by scripts', async ({ page, context }) => {
  await logIn(page, admin())
  const cookies = await context.cookies()
  const session = cookies.find((cookie) => cookie.name === '__Host-opendeploy_session')
  expect(session).toMatchObject({ httpOnly: true, secure: true, sameSite: 'Strict', path: '/' })
  expect(await page.evaluate(() => document.cookie)).not.toContain('opendeploy_session')
})

test('the cookie of the session does nothing without its key', async ({ page, context }) => {
  await logIn(page, admin())

  // Another application of the same server, on another port. The browser
  // sends it the cookie of the panel, and it tries to use it.
  let received = ''
  const other = createServer((request, response) => {
    received = request.headers.cookie ?? ''
    response.end('another application')
  })
  await new Promise<void>((resolve) => other.listen(0, '127.0.0.1', resolve))
  const visitor = await context.newPage()
  try {
    await visitor.goto(`http://localhost:${(other.address() as AddressInfo).port}/`)
    if (secure) {
      // Safari keeps the cookie away from what has no HTTPS. Somebody can have it in another way.
      expect(received).toBe('')
      received = (await context.cookies(origin)).map(({ name, value }) => `${name}=${value}`).join('; ')
    }
    expect(received).toContain('__Host-opendeploy_session=')
    expect(await visitor.evaluate(() => localStorage.length)).toBe(0)
  } finally {
    await visitor.close()
    other.closeAllConnections()
    other.close()
  }
  const stolen = await fetch(`${origin}/api/v1/users`, { headers: { Cookie: received } })
  expect(stolen.status).toBe(401)

  // The panel keeps working, also after a reload and in another tab.
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
  const tab = await context.newPage()
  await tab.goto('/users')
  await expect(tab.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible()
  await tab.close()
})

test('a session that ended sends the user to the login', async ({ page, context }) => {
  await logIn(page, admin())
  // The session ends on its own: here, the browser loses its cookie.
  await context.clearCookies()
  // The page finds it with its next request. It can be one of its own, before
  // the click.
  await page.getByRole('link', { name: 'Users' }).click({ timeout: 2_000 }).catch(() => undefined)
  await expect(page.getByRole('heading', { name: 'Log in' })).toBeVisible()
  await expect(page.getByText('Your session ended. Log in again.')).toBeVisible()
})

test('a request that another site starts is refused', async ({ page }) => {
  await logIn(page, admin())
  const response = await page.request.post('/api/v1/auth/logout', {
    headers: { 'Sec-Fetch-Site': 'cross-site', Origin: 'https://other.example' },
  })
  expect(response.status()).toBe(403)
  expect(await response.json()).toMatchObject({ code: 'request.cross_origin' })
  // The session is still open.
  expect((await api(page).get('/api/v1/auth/session')).status()).toBe(200)
})

test('every page has the headers that protect the browser', async ({ page }) => {
  const response = await page.goto('/')
  const headers = response?.headers() ?? {}
  expect(headers['content-security-policy']).toContain("default-src 'none'")
  expect(headers['content-security-policy']).toContain("script-src 'self'")
  expect(headers['content-security-policy']).not.toContain('unsafe')
  expect(headers['x-content-type-options']).toBe('nosniff')
  expect(headers['x-frame-options']).toBe('DENY')
  expect(headers['referrer-policy']).toBe('no-referrer')
})
