import type { Page } from '@playwright/test'
import { createHmac } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { asAdmin, createUser, expect, logIn, newVisitor, origin, test, type Credentials } from './support.ts'

// How a user protects its access: the second factor and the access tokens. And
// what the audit log says of all of it.

/** The code that an application shows, as RFC 6238 describes it. It is not the code of the panel. */
function codeOf(secret: string, at = Date.now()): string {
  const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  const bits = [...secret].map((letter) => letters.indexOf(letter).toString(2).padStart(5, '0')).join('')
  const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((byte) => Number.parseInt(byte, 2)))
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(at / 30_000)))
  const hash = createHmac('sha1', key).update(counter).digest()
  return String((hash.readUInt32BE((hash.at(-1) ?? 0) & 15) & 0x7fffffff) % 1_000_000).padStart(6, '0')
}

/** Writes the email and the password, and nothing else. */
async function enter(page: Page, credentials: Credentials) {
  await page.goto('/')
  await page.getByLabel('Email').fill(credentials.email)
  await page.getByLabel('Password', { exact: true }).fill(credentials.password)
  await page.getByRole('button', { name: 'Log in' }).click()
}

test('a user turns on a second factor, and enters with it', async ({ browser, page }) => {
  const user = await asAdmin(browser, (request) => createUser(request, 'second.user', 'viewer'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  let secret = ''
  let codes: string[] = []

  await test.step('it needs the password, and a code of the application', async () => {
    await logIn(theirs, user)
    await theirs.goto('/settings')
    await theirs.getByRole('button', { name: 'Turn it on' }).click()
    const dialog = theirs.getByRole('dialog', { name: 'Turn on the second factor' })
    await dialog.getByLabel('Current password').fill('this is not the password')
    await dialog.getByRole('button', { name: 'Next' }).click()
    await expect(dialog.getByText('It is not your current password.')).toBeVisible()
    await dialog.getByLabel('Current password').fill(user.password)
    await dialog.getByRole('button', { name: 'Next' }).click()

    await expect(dialog.getByRole('img', { name: 'QR code for the application' })).toBeVisible()
    const address = new URL((await dialog.getByRole('link', { name: 'Open it in this device' }).getAttribute('href')) ?? '')
    expect(address.protocol).toBe('otpauth:')
    secret = address.searchParams.get('secret') ?? ''
    await expect(dialog.getByText(secret.match(/.{1,4}/g)!.join(' '))).toBeVisible()

    await dialog.getByLabel('Code of the application').fill('000000')
    await dialog.getByRole('button', { name: 'Turn it on' }).click()
    await expect(dialog.getByText('The code is wrong, or it was already used.')).toBeVisible()
    await dialog.getByLabel('Code of the application').fill(codeOf(secret))
    await dialog.getByRole('button', { name: 'Turn it on' }).click()

    codes = await dialog.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem').allTextContents()
    expect(new Set(codes).size).toBe(10)
    const [file] = await Promise.all([theirs.waitForEvent('download'), dialog.getByRole('button', { name: 'Download them' }).click()])
    expect(readFileSync(await file.path(), 'utf8')).toContain(codes.join('\n'))
    await dialog.getByRole('button', { name: 'I kept them' }).click()
    await expect(theirs.getByText('10 recovery codes left')).toBeVisible()
  })

  await test.step('a login asks for a code', async () => {
    await theirs.getByRole('button', { name: `Account of ${user.email}` }).click()
    await theirs.getByRole('menuitem', { name: 'Log out' }).click()
    await enter(theirs, user)
    await expect(theirs.getByRole('heading', { name: 'Write your code' })).toBeVisible()
    await expect(theirs.getByLabel('Code')).toBeFocused()

    await theirs.getByRole('button', { name: 'Log in' }).click()
    await expect(theirs.getByText('This field is required.')).toBeVisible()
    await theirs.getByLabel('Code').fill('000000')
    await theirs.getByRole('button', { name: 'Log in' }).click()
    await expect(theirs.getByText('The code is wrong, or it was already used.')).toBeVisible()
    // The next one: nobody can use the one of the start again.
    await theirs.getByLabel('Code').fill(codeOf(secret, Date.now() + 30_000))
    await theirs.getByRole('button', { name: 'Log in' }).click()
    await expect(theirs.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
  })

  await test.step('a recovery code works once, and turns it off', async () => {
    const other = await newVisitor(browser)
    const again = await other.newPage()
    await enter(again, user)
    await again.getByLabel('Code').fill(codes[0]!)
    await again.getByRole('button', { name: 'Log in' }).click()
    await expect(again.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
    await other.close()

    await theirs.goto('/settings')
    await expect(theirs.getByText('9 recovery codes left')).toBeVisible()
    await theirs.getByRole('button', { name: 'Turn it off' }).click()
    const dialog = theirs.getByRole('dialog', { name: 'Turn off the second factor?' })
    await dialog.getByLabel('Current password').fill(user.password)
    await dialog.getByLabel('Code').fill(codes[0]!)
    await dialog.getByRole('button', { name: 'Turn it off' }).click()
    await expect(dialog.getByText('The code is wrong, or it was already used.')).toBeVisible()
    await dialog.getByLabel('Code').fill(codes[1]!)
    await dialog.getByRole('button', { name: 'Turn it off' }).click()
    await expect(theirs.getByRole('status').filter({ hasText: 'The second factor is off.' })).toBeVisible()
    await expect(theirs.getByRole('button', { name: 'Turn it on' })).toBeVisible()
  })
  await visitor.close()

  await test.step('the audit log has all of it, without a secret', async () => {
    await page.goto('/audit')
    await page.getByLabel('Person').selectOption(user.email)
    const list = page.getByRole('list', { name: 'Audit log' })
    // The wrong code, and then the good one.
    const on = list.getByRole('listitem').filter({ has: page.getByText(/^Turn on its second factor/) })
    await expect(on).toHaveCount(2)
    await expect(on.last()).toContainText('The code is wrong, or it was already used.')
    await expect(list.getByRole('listitem').filter({ has: page.getByText(/^Turn off its second factor/) })).toHaveCount(2)
    await expect(list.getByRole('listitem').filter({ hasText: 'With a recovery code' }).first()).toBeVisible()
    const text = (await list.textContent()) ?? ''
    for (const hidden of [user.password, secret, ...codes]) {
      expect(text).not.toContain(hidden)
    }
  })
})

test('an administrator turns off the second factor of a user who lost the phone', async ({ browser, page }) => {
  const user = await asAdmin(browser, (request) => createUser(request, 'lost.phone', 'viewer'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  await logIn(theirs, user)
  await theirs.goto('/settings')
  await theirs.getByRole('button', { name: 'Turn it on' }).click()
  await theirs.getByRole('dialog').getByLabel('Current password').fill(user.password)
  await theirs.getByRole('button', { name: 'Next' }).click()
  const address = new URL((await theirs.getByRole('link', { name: 'Open it in this device' }).getAttribute('href')) ?? '')
  await theirs.getByLabel('Code of the application').fill(codeOf(address.searchParams.get('secret') ?? ''))
  await theirs.getByRole('dialog').getByRole('button', { name: 'Turn it on' }).click()
  await expect(theirs.getByRole('list', { name: 'Recovery codes' })).toBeVisible()

  await page.goto('/users')
  const card = page.getByRole('listitem').filter({ hasText: user.email })
  await expect(card.getByText('Second factor', { exact: true })).toBeVisible()
  await card.getByRole('button', { name: `Actions for ${user.email}` }).click()
  await page.getByRole('menuitem', { name: 'Turn off the second factor' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Turn off the second factor' }).click()
  await expect(page.getByRole('status').filter({ hasText: `${user.email} has no second factor now.` })).toBeVisible()
  await expect(card.getByText('Second factor', { exact: true })).toHaveCount(0)

  await visitor.clearCookies()
  await logIn(theirs, user)
  await visitor.close()
})

test('a program uses an access token, and no more than it can', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('button', { name: 'New token' }).click()
  const dialog = page.getByRole('dialog', { name: 'New token' })
  await dialog.getByRole('button', { name: 'Create the token' }).click()
  await expect(dialog.getByText('Write a name.')).toBeVisible()
  await dialog.getByLabel('Name').fill('Reports')
  await expect(dialog.getByLabel('What it can do')).toHaveValue('viewer')
  await expect(dialog.getByLabel('It works for')).toHaveValue('90')
  await dialog.getByRole('button', { name: 'Create the token' }).click()
  const token = (await dialog.getByText(/^odp_/).textContent()) ?? ''
  await dialog.getByRole('button', { name: 'Done' }).click()

  const row = page.getByRole('listitem').filter({ hasText: 'Reports' })
  await expect(row).toContainText('Only see')
  await expect(row).toContainText('Nobody used it yet')
  await expect(page.getByText(token)).toHaveCount(0)

  const use = (method: string, path: string, body?: unknown) =>
    fetch(`${origin}/api/v1${path}`, {
      method,
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    })
  expect((await use('GET', '/servers')).status).toBe(200)
  const refused = await use('GET', '/audit')
  expect(refused.status).toBe(403)
  const users = await use('POST', '/users', { email: 'from.a.token@example.com', password: 'a long enough password', admin: true, roles: [] })
  expect(users.status).toBe(403)

  await page.reload()
  await expect(row).toContainText('Used on')

  await test.step('the audit log says which token it was', async () => {
    await page.goto('/audit')
    const entry = page.getByRole('listitem').filter({ hasText: 'With the token Reports' })
    await expect(entry.filter({ hasText: 'Create a user' })).toContainText('Refused')
    await expect(entry.filter({ hasText: 'See something without permission' })).toContainText('audit.list')
  })

  await test.step('a deleted token does nothing', async () => {
    await page.goto('/settings')
    await row.getByRole('button', { name: 'Delete Reports' }).click()
    await page.getByRole('dialog', { name: 'Delete the token Reports?' }).getByRole('button', { name: 'Delete the token' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'The token Reports was deleted.' })).toBeVisible()
    await expect(row).toHaveCount(0)
    expect((await use('GET', '/servers')).status).toBe(401)
  })
})

test('the audit log can be filtered and downloaded', async ({ browser, page }) => {
  await asAdmin(browser, (request) => createUser(request, 'audited.user', 'viewer'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  for (const email of ['audited.user@example.com', 'my-password-by-mistake']) {
    await enter(theirs, { email, password: 'this is not the password' })
    await expect(theirs.getByRole('alert')).toBeVisible()
  }
  await visitor.close()

  await page.goto('/audit')
  const entries = page.getByRole('list', { name: 'Audit log' }).getByRole('listitem')
  const wrong = entries.filter({ hasText: 'audited.user' }).filter({ hasText: 'did not enter' })
  await expect(wrong).toContainText('Log in')
  // People write their password in the wrong field.
  await expect(entries.filter({ hasText: 'Unknown' }).filter({ hasText: 'Log in' }).first()).toBeVisible()
  await expect(page.getByText('my-password-by-mistake')).toHaveCount(0)
  await expect(entries.filter({ hasText: 'audited.user' }).filter({ hasText: 'Create a user' }).first()).toBeVisible()

  await page.getByLabel('Only what was refused or failed').check()
  await expect(entries.filter({ hasText: 'Create a user' }).filter({ hasText: 'audited.user' })).toHaveCount(0)
  await expect(wrong).toBeVisible()

  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Download CSV' }).click()])
  expect(file.suggestedFilename()).toMatch(/^opendeploy-audit-\d{4}-\d{2}-\d{2}\.csv$/)
  const rows = readFileSync(await file.path(), 'utf8').split('\r\n')
  expect(rows[0]).toContain('at,last_at,times,user')
  expect(rows.some((row) => row.includes(',audited.user@example.com,false,') && row.includes('auth.login'))).toBe(true)
  expect(rows.some((row) => row.includes('users.create,done'))).toBe(false)

  await page.getByLabel('About').selectOption('Volumes')
  await page.getByRole('button', { name: 'Show everything' }).click()
  await expect(entries.first()).toBeVisible()
  // Nothing happened tomorrow.
  const tomorrow = new Date(Date.now() + 36 * 3_600_000).toISOString().slice(0, 10)
  await page.getByLabel('From').fill(tomorrow)
  await expect(page.getByText('Nothing matches what you are looking for.')).toBeVisible()
})

test('only an administrator reads the audit log', async ({ browser }) => {
  const user = await asAdmin(browser, (request) => createUser(request, 'curious.user', 'operator'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  await logIn(theirs, user)
  await expect(theirs.getByRole('link', { name: 'Audit log' })).toHaveCount(0)
  await theirs.goto('/audit')
  await expect(theirs.getByRole('heading', { name: 'You cannot open this section' })).toBeVisible()
  await visitor.close()
})
