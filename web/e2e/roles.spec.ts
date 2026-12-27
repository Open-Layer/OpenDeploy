import { anonymous, asAdmin, createUser, expect, logIn, newVisitor, test, type Credentials } from './support.ts'

// What a user without the role of administrator sees, and what the server
// refuses whatever the page shows.

let viewer: Credentials & { id: number }

test.beforeAll(async ({ browser }) => {
  // The administrator creates the user of these tests.
  viewer = await asAdmin(browser, (request) => createUser(request, 'viewer.e2e', 'viewer'))
})

test.describe('a viewer', () => {
  test.use({ storageState: anonymous })

  test('does not see the administration', async ({ page }) => {
    await logIn(page, viewer)
    const menu = page.getByRole('navigation', { name: 'Sections' })
    await expect(menu.getByRole('link', { name: 'Containers' })).toBeVisible()
    await expect(menu.getByRole('link', { name: 'Settings' })).toBeVisible()
    await expect(menu.getByRole('link', { name: 'Users' })).toHaveCount(0)
    await expect(menu.getByRole('link', { name: 'Registries' })).toHaveCount(0)
  })

  test('is told that it cannot open a section of administrators', async ({ page }) => {
    await logIn(page, viewer)
    await page.goto('/users')
    await expect(page.getByRole('heading', { name: 'You cannot open this section' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New user' })).toHaveCount(0)
  })

  test('is refused by the server, whatever the page shows', async ({ page }) => {
    await logIn(page, viewer)
    const attempts = [
      await page.request.get('/api/v1/users'),
      await page.request.post('/api/v1/users', { data: { username: 'sneaky', password: 'a password of twelve', role: 'admin' } }),
      await page.request.patch(`/api/v1/users/${viewer.id}`, { data: { role: 'admin' } }),
      await page.request.delete(`/api/v1/users/${viewer.id}`),
    ]
    for (const attempt of attempts) {
      expect(attempt.status(), attempt.url()).toBe(403)
      expect(await attempt.json()).toMatchObject({ code: 'auth.forbidden' })
    }
    // It cannot give itself another role through its own account either.
    const escalate = await page.request.patch('/api/v1/account', { data: { role: 'admin' } })
    expect(escalate.status()).toBe(422)
  })
})

test('a user that an administrator disables loses its session', async ({ browser, request }) => {
  const context = await newVisitor(browser)
  const page = await context.newPage()
  await logIn(page, viewer)

  const disabled = await request.patch(`/api/v1/users/${viewer.id}`, { data: { disabled: true } })
  expect(disabled.status()).toBe(200)

  await page.getByRole('link', { name: 'Settings' }).click()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Log in' })).toBeVisible()
  await context.close()
})
