import type { Page } from '@playwright/test'
import { createHmac } from 'node:crypto'
import { createServer, type IncomingMessage } from 'node:http'
import type { AddressInfo } from 'node:net'
import { networkInterfaces } from 'node:os'
import { api, asAdmin, createUser, expect, logIn, newVisitor, test } from './support.ts'

// The history, the health checks, the alerts and who receives them. None of it
// needs Docker. The panel looks at everything once each minute, so one of the
// tests waits for that.

/** An address of this computer that is not localhost, which the panel never visits. */
const address = Object.values(networkInterfaces())
  .flat()
  .find((one) => one !== undefined && one.family === 'IPv4' && !one.internal)?.address

interface Received {
  headers: IncomingMessage['headers']
  body: string
}

/** A site that a health check visits, and that receives the messages of a webhook. */
async function startSite() {
  const received: Received[] = []
  const state = { status: 200 }
  const server = createServer((request, response) => {
    let body = ''
    request.on('data', (part: Buffer) => (body += part.toString()))
    request.on('end', () => {
      if (request.method === 'POST') {
        received.push({ headers: request.headers, body })
      }
      response.writeHead(state.status, { 'content-type': 'text/plain' }).end('the shop is open')
    })
  })
  await new Promise<void>((resolve) => server.listen(0, address, resolve))
  return { url: `http://${address}:${(server.address() as AddressInfo).port}`, received, state, close: () => new Promise((resolve) => server.close(resolve)) }
}

/** The card of something, by its name. */
const card = (page: Page, name: string) => page.getByRole('group', { name, exact: true })

async function choose(page: Page, name: string, action: string) {
  await page.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: action }).click()
}

test.skip(address === undefined, 'this computer has no network')

test('a webhook receives the alert of a site that fails', async ({ page }) => {
  // The panel looks each minute.
  test.setTimeout(150_000)
  const site = await startSite()
  const key = 'a key for the signature of the tests'
  try {
    await test.step('an administrator adds the webhook, and tries it first', async () => {
      await page.goto('/notifications')
      await page.getByRole('button', { name: 'Add a channel' }).click()
      const dialog = page.getByRole('dialog', { name: 'Add a channel' })
      await dialog.getByLabel('How', { exact: true }).selectOption('webhook')
      await dialog.getByLabel('Address').fill('nothing')
      await dialog.getByRole('button', { name: 'Add the channel', exact: true }).click()
      await expect(dialog.getByText('Write an address, as https://example.com/alerts.')).toBeVisible()

      await dialog.getByLabel('Address').fill(`${site.url}/hooks/secret-path`)
      await dialog.getByLabel('Sign the messages').check()
      await dialog.getByLabel('Key of the signature').fill(key)
      await dialog.getByLabel('Name').fill('Team')
      await dialog.getByRole('button', { name: 'Send a test' }).click()
      await expect(dialog.getByText('The test went out. Look whether it arrived.')).toBeVisible()
      expect(site.received).toHaveLength(1)
      const { headers, body } = site.received[0]!
      const expected = createHmac('sha256', key).update(`${String(headers['x-opendeploy-timestamp'])}.${body}`).digest('hex')
      expect(headers['x-opendeploy-signature']).toBe(`sha256=${expected}`)

      await dialog.getByRole('button', { name: 'Add the channel', exact: true }).click()
      await expect(dialog).toBeHidden()
      // The address of a webhook can have a password: the card only has its server.
      await expect(card(page, 'Team')).toContainText(site.url)
      await expect(card(page, 'Team')).not.toContainText('secret-path')
      await expect(card(page, 'Team').getByText('On', { exact: true })).toBeVisible()
    })

    await test.step('it says why a message does not arrive', async () => {
      site.state.status = 500
      await choose(page, 'Team', 'Send a test')
      await expect(card(page, 'Team').getByText('It does not arrive')).toBeVisible()
      await expect(card(page, 'Team').getByText('It received the message and answered with an error.')).toBeVisible()
      site.state.status = 200
      await choose(page, 'Team', 'Send a test')
      await expect(card(page, 'Team').getByText('On', { exact: true })).toBeVisible()
    })

    await test.step('a health check of a site that works', async () => {
      await page.goto('/checks')
      await page.getByRole('button', { name: 'Add a health check' }).click()
      const dialog = page.getByRole('dialog', { name: 'Add a health check' })
      await dialog.getByLabel('Address').fill('http://127.0.0.1:9700')
      await dialog.getByRole('button', { name: 'Try it' }).click()
      await expect(dialog.getByText('The panel does not visit this address: it is its own, or one of the system.')).toBeVisible()
      await dialog.getByLabel('Address').fill(`${site.url}/shop?key=secret`)
      await dialog.getByRole('button', { name: 'Try it' }).click()
      await expect(dialog.getByText(/^It works: it answered in/)).toBeVisible()
      await dialog.getByLabel('Name', { exact: true }).fill('Shop')
      await dialog.getByLabel('Visit it every').selectOption('1 minute')
      await dialog.getByRole('button', { name: 'Add a health check' }).click()
      await expect(dialog).toBeHidden()
      await expect(card(page, 'Shop').getByText('Not visited yet')).toBeVisible()
    })

    await test.step('and another one that fails', async () => {
      await page.getByRole('button', { name: 'Add a health check' }).click()
      const dialog = page.getByRole('dialog', { name: 'Add a health check' })
      await dialog.getByLabel('Address').fill(site.url)
      await dialog.getByLabel('Name', { exact: true }).fill('Warehouse')
      await dialog.getByLabel('Visit it every').selectOption('1 minute')
      await dialog.getByLabel('Failures in a row').fill('1')
      await dialog.getByText('More options').click()
      await dialog.getByLabel('Expected text').fill('the warehouse is open')
      await dialog.getByRole('button', { name: 'Try it' }).click()
      await expect(dialog.getByText('It answered without the text that it has to have.')).toBeVisible()
      await dialog.getByRole('button', { name: 'Add a health check' }).click()
      await expect(dialog).toBeHidden()
    })

    await test.step('the panel visits them, and tells the webhook', async () => {
      const told = () => site.received.map(({ body }) => JSON.parse(body) as { event: string; alerts: { kind: string; subject: string }[] }).filter(({ alerts }) => alerts?.some(({ subject }) => subject === 'Warehouse'))
      await expect.poll(told, { timeout: 90_000 }).toHaveLength(1)
      expect(told()[0]!.alerts).toMatchObject([{ kind: 'check_failed', subject: 'Warehouse' }])
      await page.reload()
      await expect(card(page, 'Shop').getByText('Works')).toBeVisible()
      await expect(card(page, 'Shop').getByText('100% in the last day')).toBeVisible()
      await expect(card(page, 'Warehouse').getByText('Fails')).toBeVisible()
      // All the card opens the check, and not only its name.
      await card(page, 'Warehouse').click({ position: { x: 8, y: 8 } })
      await expect(page.getByRole('dialog', { name: 'Warehouse' })).toBeVisible()
      await page.keyboard.press('Escape')

      await page.getByRole('button', { name: 'Shop', exact: true }).click()
      const dialog = page.getByRole('dialog', { name: 'Shop' })
      await expect(dialog.getByRole('img', { name: /^(\d) of \1 visits went well$/ })).toBeVisible()
      await dialog.getByRole('button', { name: 'Close' }).click()
    })

    await test.step('the alert is in its page and in the menu, until somebody silences it', async () => {
      const menu = page.getByRole('navigation', { name: 'Sections' })
      // A panel without Docker has another problem after some minutes.
      const count = async () => {
        const said = await menu.getByRole('link', { name: 'Alerts' }).getByText(/^\d+ problems?$/).allTextContents()
        return Number.parseInt(said[0] ?? '0', 10)
      }
      await expect.poll(count).toBeGreaterThan(0)
      const before = await count()
      await menu.getByRole('link', { name: 'Alerts' }).click()
      const row = page.getByRole('list', { name: 'Now' }).getByRole('listitem').filter({ hasText: 'Warehouse does not answer' })
      await expect(row).toContainText('It answered without the text that it has to have.')
      await row.getByRole('button', { name: 'Silence' }).click()
      await expect(row.getByText(/^Silenced by/)).toBeVisible()
      await expect.poll(count).toBe(before - 1)
      await expect(row.getByRole('button', { name: 'Notify again' })).toBeVisible()
      await row.getByRole('link', { name: 'Warehouse does not answer' }).click()
      await expect(page.getByRole('heading', { name: 'Health checks', level: 1 })).toBeVisible()
    })

    await test.step('what somebody deletes is not a problem anymore', async () => {
      for (const name of ['Shop', 'Warehouse']) {
        await choose(page, name, 'Delete')
        await page.getByRole('dialog', { name: `Delete ${name}?` }).getByRole('button', { name: 'Delete' }).click()
        await expect(card(page, name)).toBeHidden()
      }
      await page.goto('/notifications')
      await choose(page, 'Team', 'Turn off')
      await expect(card(page, 'Team').getByText('Off', { exact: true })).toBeVisible()
      await choose(page, 'Team', 'Delete')
      await page.getByRole('dialog', { name: 'Delete Team?' }).getByRole('button', { name: 'Delete' }).click()
      await expect(page.getByText('Nobody receives the alerts yet')).toBeVisible()
    })
  } finally {
    await site.close()
  }
})

test('an administrator chooses when there is an alert', async ({ page }) => {
  await page.goto('/notifications/alerts')
  const disk = page.getByRole('group', { name: 'Little space left' })
  await expect(disk.getByLabel('Over (%)')).toHaveValue('85')
  await disk.getByLabel('Over (%)').fill('200')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(disk.getByText('From 1 to 99.')).toBeVisible()
  await disk.getByLabel('Over (%)').fill('70')
  const processor = page.getByRole('group', { name: 'Busy processor' })
  await processor.getByRole('checkbox').uncheck()
  await expect(processor.getByLabel('Over (%)')).toBeHidden()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('The alerts changed.')).toBeVisible()
  await page.reload()
  await expect(disk.getByLabel('Over (%)')).toHaveValue('70')
  await expect(processor.getByRole('checkbox')).not.toBeChecked()

  // The rest of the run has the usual ones.
  await processor.getByRole('checkbox').check()
  await disk.getByLabel('Over (%)').fill('85')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('The alerts changed.').first()).toBeVisible()
})

test('the form of Telegram finds the chat of the bot', async ({ page }) => {
  // The answers are of the test: it does not go to Telegram.
  await page.route('**/api/v1/notifications/telegram/chats', (route) =>
    route.fulfill({ json: { bot: 'opendeploy_bot', chats: [{ id: '-1001', title: 'Operations', kind: 'supergroup' }, { id: '42', title: 'Ana', kind: 'private' }] } }),
  )
  await page.goto('/notifications')
  await page.getByRole('button', { name: 'Add a channel' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add a channel' })
  await dialog.getByLabel('How', { exact: true }).selectOption('telegram')
  await expect(dialog.getByRole('button', { name: 'Look for the chat' })).toBeDisabled()
  await dialog.getByLabel('Token of the bot').fill('not a token of telegram')
  await dialog.getByRole('button', { name: 'Look for the chat' }).click()
  await dialog.getByRole('button', { name: /^Operations/ }).click()
  await expect(dialog.getByLabel('Chat', { exact: true })).toHaveValue('-1001')
  await dialog.getByLabel('All the alerts').uncheck()
  await dialog.getByRole('button', { name: 'Add the channel', exact: true }).click()
  await expect(dialog.getByText('Choose at least one alert.')).toBeVisible()
  await dialog.getByLabel('Backup that fails').check()
  await dialog.getByRole('button', { name: 'Add the channel', exact: true }).click()
  await expect(dialog.getByText(/^It does not have the expected format/)).toBeVisible()
})

test('who does not administer the panel sees the health checks, and not who receives the alerts', async ({ browser, page }) => {
  const target = `http://${address}:9/health?password=hidden`
  await page.goto('/')
  const made = await api(page).post('/api/v1/servers/1/checks', { name: 'Private', kind: 'http', target, every: 60, timeout: 5, tries: 3, enabled: false })
  expect(made.status(), await made.text()).toBe(201)
  const { id } = (await made.json()) as { id: number }

  const viewer = await asAdmin(browser, (request) => createUser(request, 'monitor.viewer', 'viewer'))
  const visitor = await newVisitor(browser)
  const theirs = await visitor.newPage()
  await logIn(theirs, viewer)
  const menu = theirs.getByRole('navigation', { name: 'Sections' })
  await expect(menu.getByRole('link', { name: 'Notifications' })).toHaveCount(0)
  await menu.getByRole('link', { name: 'Health checks' }).click()
  await expect(card(theirs, 'Private')).toContainText(`http://${address}:9/health`)
  await expect(card(theirs, 'Private')).not.toContainText('hidden')
  await expect(theirs.getByRole('button', { name: 'Add a health check' })).toHaveCount(0)
  await theirs.goto('/notifications')
  await expect(theirs.getByText('You cannot open this section')).toBeVisible()
  await theirs.goto('/notifications/alerts')
  await expect(theirs.getByText('You cannot open this section')).toBeVisible()
  await visitor.close()

  // An operator manages the ones of the Internet, and not the ones of a private network.
  const operator = await asAdmin(browser, (request) => createUser(request, 'monitor.operator', 'operator'))
  const other = await newVisitor(browser)
  const operators = await other.newPage()
  await logIn(operators, operator)
  await operators.goto('/checks')
  await operators.getByRole('button', { name: 'Add a health check' }).click()
  const dialog = operators.getByRole('dialog', { name: 'Add a health check' })
  await dialog.getByLabel('Address').fill(`http://${address}:9`)
  await dialog.getByRole('button', { name: 'Try it' }).click()
  await expect(dialog.getByText('This address is of a private network. Only an administrator can add it.')).toBeVisible()
  await other.close()

  expect((await api(page).delete(`/api/v1/servers/1/checks/${id}`)).status()).toBe(204)
})

test('the history says how much the server used', async ({ page }) => {
  // The answers are of the test: a new panel did not measure anything yet.
  const asked: string[] = []
  await page.route('**/api/v1/servers/1/usage*', async (route) => {
    const last = new URL(route.request().url()).searchParams.get('last') ?? 'day'
    asked.push(last)
    const { length, step } = { hour: { length: 3600, step: 60 }, day: { length: 86_400, step: 600 }, month: { length: 30 * 86_400, step: 21_600 } }[last as 'hour' | 'day' | 'month']
    const to = Date.now()
    const from = to - length * 1000
    const total = 8 * 1024 ** 3
    const points = Array.from({ length: Math.floor(length / step) }, (_, index) => ({
      at: new Date(from + index * step * 1000).toISOString(), cpu: 20, cpuMax: index === 10 ? 80 : 25, memory: total / 2, memoryMax: total / 2, disk: total,
    }))
    await route.fulfill({ json: { step, from: new Date(from).toISOString(), to: new Date(to).toISOString(), memoryTotal: total, diskTotal: total * 10, points } })
  })
  await page.goto('/')
  const history = page.getByRole('region', { name: 'History' })
  const processor = history.getByRole('group', { name: 'Processor' })
  await expect(processor).toContainText(/Average 20%\s+Highest 80%/)
  await expect(history.getByRole('group', { name: 'Memory' })).toContainText('Average 50% (4 GiB)')
  await expect(history.getByRole('group', { name: 'Storage' })).toContainText('Average 10% (8 GiB)')

  // What the pointer is on says its values.
  await processor.getByRole('img', { name: 'History of the processor' }).hover()
  await expect(processor.getByText('Average', { exact: true })).toBeVisible()
  await expect(processor.getByText('25%', { exact: true })).toBeVisible()

  await history.getByRole('button', { name: '30 days' }).click()
  await expect.poll(() => asked).toContain('month')
  await expect(history.getByRole('button', { name: '30 days' })).toHaveAttribute('aria-pressed', 'true')
})
