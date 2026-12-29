import { docker, image, needImage, testName } from './docker.ts'
import { api, dockerHost, expect, test } from './support.ts'

// The sandboxes, from the page and with a token as the one of an agent.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName().replace(/^opendeploy-test-/, '').slice(0, 30)

test.beforeAll(async () => {
  if (dockerHost) {
    await needImage()
  }
})

test.afterAll(async () => {
  if (dockerHost) {
    for (const name of [`${run}-page`, `${run}-agent`]) {
      await docker('DELETE', `/containers/opendeploy-sandbox-${name}?force=1`)
    }
  }
})

test('somebody opens a sandbox, runs a command and deletes it', async ({ page }) => {
  test.setTimeout(120_000)
  const main = page.getByRole('main')
  const name = `${run}-page`
  await page.goto('/sandboxes')
  await main.getByRole('button', { name: 'New sandbox' }).click()
  const form = page.getByRole('dialog', { name: 'New sandbox' })
  await form.getByLabel('Name', { exact: false }).first().fill('Not Good')
  await form.getByLabel('Image', { exact: true }).selectOption({ label: 'Another image' })
  await form.getByLabel('Name of the image').fill(image)
  await form.getByLabel('Memory (MB)').fill('64')
  await form.getByLabel('Environment variables').fill('GREETING=hello there')
  await form.getByRole('button', { name: 'Open the sandbox' }).click()
  const field = form.getByLabel('Name', { exact: false }).first()
  await expect(field).toHaveAttribute('aria-invalid', 'true')
  await field.fill(name)
  await form.getByRole('button', { name: 'Open the sandbox' }).click()

  const terminal = page.getByRole('dialog', { name: `Run in ${name}` })
  await expect(terminal).toBeVisible({ timeout: 60_000 })
  await terminal.getByLabel('Command').fill('echo "$GREETING from $(pwd)"; echo wrong >&2; exit 3')
  await terminal.getByRole('button', { name: 'Run', exact: true }).click()
  await expect(terminal.getByText('It ended with the code 3')).toBeVisible()
  await expect(terminal.getByText('hello there from /workspace')).toBeVisible()
  await expect(terminal.getByLabel('Errors')).toHaveText('wrong\n')
  await terminal.getByRole('button', { name: 'Close' }).last().click()

  const card = main.getByRole('group', { name, exact: true })
  await expect(card).toContainText('Without network')
  await expect(card).toContainText('left')
  await card.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  const dialog = page.getByRole('dialog', { name: `Delete the sandbox ${name}?` })
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toBeHidden()
  // The card goes when the container stops, and Docker deletes it a moment later.
  await expect.poll(async () => (await docker('GET', `/containers/opendeploy-sandbox-${name}/json`)).status).toBe(404)
})

test('an agent with its token works in a sandbox, and sees nothing else', async ({ page, playwright, baseURL }) => {
  test.setTimeout(120_000)
  const name = `${run}-agent`
  await page.goto('/settings')
  await page.getByRole('button', { name: 'New token' }).click()
  const form = page.getByRole('dialog', { name: 'New token' })
  await form.getByLabel('Name', { exact: true }).fill(name)
  await form.getByLabel('What it can do').selectOption({ label: 'Only sandboxes' })
  await form.getByRole('button', { name: 'Create the token' }).click()
  const token = await form.locator('p.font-mono').textContent()
  await form.getByRole('button', { name: 'Done' }).click()

  const agent = await playwright.request.newContext({ baseURL, ignoreHTTPSErrors: true, extraHTTPHeaders: { Authorization: `Bearer ${token}` }, storageState: { cookies: [], origins: [] } })
  const all = '/api/v1/servers/1/sandboxes'
  expect((await agent.post(all, { data: { name, image } })).status()).toBe(403)
  expect((await agent.get('/api/v1/servers/1/containers')).status()).toBe(403)

  // The administrator opened it with an image that the server of the tests has:
  // the token is of the same user, so it can work there.
  expect((await api(page).post(all, { name, image, memory: 64 << 20, minutes: 5 })).status()).toBe(201)
  const files = `${all}/${name}/files`
  expect((await agent.put(files, { data: { files: [{ path: 'app/run.sh', content: 'echo "made by an agent: $1"', executable: true }] } })).status()).toBe(204)
  const answer = await agent.post(`${all}/${name}/run`, { data: { command: 'sh app/run.sh now > app/out && wc -l < app/out' } })
  expect(await answer.json()).toMatchObject({ exitCode: 0, stdout: '1\n', stderr: '', timedOut: false })
  expect(await (await agent.get(`${files}?path=app/out`)).json()).toMatchObject({ content: 'made by an agent: now\n', base64: false })
  expect((await agent.delete(`${all}/${name}`)).status()).toBe(204)
  await agent.dispose()
})
