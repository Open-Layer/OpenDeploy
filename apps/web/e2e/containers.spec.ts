import { docker, forgetImage, image, needImage, removeContainers, runContainer, testName } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, test, type Credentials } from './support.ts'

// The containers, against a real Docker: a person creates one, looks at it,
// changes it and deletes it.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()

test.afterAll(async () => {
  if (dockerHost) {
    await removeContainers(run)
    await docker('DELETE', `/networks/${run}-new-net`)
  }
})

test('a container is created with an image that the server does not have', async ({ page }) => {
  test.slow()
  const name = `${run}-new`
  await forgetImage()
  await page.goto('/containers')
  await page.getByRole('button', { name: 'New container' }).first().click()
  const form = page.getByRole('dialog', { name: 'New container' })

  // The form says what is wrong next to each field, and goes to its part.
  await form.getByRole('button', { name: 'Variables' }).click()
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form.getByLabel('Name', { exact: true })).toBeFocused()
  await expect(form.getByText('Write a name.')).toBeVisible()
  await expect(form.getByText('Write the name of an image.')).toBeVisible()

  await form.getByLabel('Name', { exact: true }).fill(name)
  await form.getByLabel('Image', { exact: true }).fill(image)

  // The lines of a .env file become lines of the form.
  await form.getByRole('button', { name: 'Variables' }).click()
  await form.getByRole('button', { name: 'Add a variable' }).click()
  await form.getByLabel('Name', { exact: true }).focus()
  await page.evaluate(() => {
    const data = new DataTransfer()
    data.setData('text', '# a comment\nGREETING="hello world"\nTOKEN=s3cret\n')
    document.activeElement?.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
  })
  await expect(form.getByLabel('Name', { exact: true })).toHaveCount(2)
  await expect(form.getByLabel('Value', { exact: true }).nth(0)).toHaveValue('hello world')

  await form.getByRole('button', { name: 'Ports' }).click()
  await form.getByRole('button', { name: 'Publish a port' }).click()
  await form.getByRole('button', { name: 'Publish a port' }).click()
  // Only the first line has the names above. The others have them too, for who does not see the page.
  await expect(form.getByLabel('Container port')).toHaveCount(2)
  await form.getByRole('button', { name: 'Remove' }).last().click()
  await form.getByLabel('Container port').fill('8080')
  await form.getByLabel('Server address').fill('127.0.0.1')

  // A network without leaving the form. It takes the place of the usual one.
  await form.getByRole('button', { name: 'Networks' }).click()
  await form.getByRole('button', { name: 'Create a network' }).click()
  await form.getByLabel('Name of the network').fill('not a name')
  await page.keyboard.press('Enter')
  await expect(form.getByLabel('Name of the network')).toHaveAttribute('aria-invalid', 'true')
  await form.getByLabel('Name of the network').fill(`${name}-net`)
  await page.keyboard.press('Enter')
  await expect(form.getByLabel('Network', { exact: true })).toHaveValue(`${name}-net`)
  await expect(form.getByLabel('Network', { exact: true })).toHaveCount(1)

  await form.getByRole('button', { name: 'Limits' }).click()
  await form.getByLabel('Memory, in MiB').fill('32')

  await form.getByRole('button', { name: 'Advanced' }).click()
  await form.getByLabel('Command').fill(`sh -c 'echo "ready: $GREETING"; echo oops >&2; exec sleep 600'`)
  await form.getByLabel('Init process').check()
  await form.getByRole('button', { name: 'Add a label' }).click()
  await form.getByLabel('Name', { exact: true }).fill('io.opendeploy.test')
  await form.getByLabel('Value', { exact: true }).fill('1')

  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form.getByText(`Downloading ${image}`)).toBeVisible()
  await expect(form).toBeHidden({ timeout: 60_000 })
  await expect(page.getByText(`The container ${name} was created and started.`)).toBeVisible()

  const card = page.getByRole('group', { name, exact: true })
  await expect(card.getByText('Running', { exact: true })).toBeVisible()
  await expect(card.getByText(/^127\.0\.0\.1:\d+ → 8080\/tcp$/)).toBeVisible()

  // Its page, with the values of the variables hidden until they are asked for.
  await card.getByRole('link', { name }).click()
  await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
  const variables = page.getByRole('group', { name: 'Environment variables' })
  await expect(variables.getByText('GREETING')).toBeVisible()
  await expect(variables.getByText('s3cret')).toHaveCount(0)
  await variables.getByRole('button', { name: 'Show the values' }).click()
  await expect(variables.getByText('s3cret')).toBeVisible()
  await expect(page.getByRole('group', { name: 'Configuration' })).toContainText('32.0 MiB')

  await page.getByRole('link', { name: 'Logs', exact: true }).click()
  const log = page.getByRole('log', { name: `Log of ${name}` })
  await expect(log).toContainText('ready: hello world')
  await expect(log).toContainText('oops')
  await page.getByRole('searchbox', { name: 'Search in the log' }).fill('OOPS')
  await expect(log).not.toContainText('ready')
  await expect(log).toContainText('oops')
})

test('an image that somebody left on the server does not get access to it', async ({ page }) => {
  const [name, left] = [`${run}-access`, `${run}-left`]
  await needImage()
  expect((await docker('POST', `/images/${image}/tag?repo=${left}&tag=1`)).status).toBe(201)
  try {
    const { Id: id } = (await docker<{ Id: string }>('GET', `/images/${left}:1/json`)).body
    await page.goto('/containers')
    await page.getByRole('button', { name: 'New container' }).first().click()
    const form = page.getByRole('dialog', { name: 'New container' })
    await form.getByLabel('Name', { exact: true }).fill(name)
    await form.getByLabel('Image', { exact: true }).fill(`${left}:1`)
    await form.getByRole('button', { name: 'Advanced' }).click()
    await form.getByLabel('Command').fill('sleep 600')
    await form.getByLabel('Init process').check()
    await form.getByLabel('Privileged mode').check()
    await form.getByRole('button', { name: 'Create and start' }).click()
    // The panel looks for it in its registry first, where it is not.
    await expect(form.getByRole('alert')).toContainText('The server has an image with this name that anybody could have put there', { timeout: 30_000 })
    expect((await docker('GET', `/containers/${name}/json`)).status).toBe(404)

    // Whoever knows that it is the good one says which one it is.
    await form.getByRole('button', { name: 'General' }).click()
    await form.getByLabel('Image', { exact: true }).fill(id)
    await form.getByRole('button', { name: 'Create and start' }).click()
    await expect(form).toBeHidden({ timeout: 30_000 })
    await expect(page.getByRole('group', { name, exact: true }).getByText('Running', { exact: true })).toBeVisible()
  } finally {
    await docker('DELETE', `/images/${left}:1`)
  }
})

test('the statistics and the terminal of a container work', async ({ page }) => {
  const name = `${run}-live`
  await needImage()
  await runContainer(name, { env: ['WHO=world'] })

  await page.goto(`/containers/${name}/stats`)
  await expect(page.getByText('Live', { exact: true })).toBeVisible()
  // The first one is of now. The one of the history comes after a minute.
  await expect(page.getByRole('group', { name: 'Memory' }).first()).toContainText(/\d+(\.\d+)? (KiB|MiB)/)
  await expect(page.getByRole('group', { name: 'Network' })).toContainText(/\d+(\.\d+)? (B|KiB)\/s/)

  await page.getByRole('main').getByRole('link', { name: 'Terminal', exact: true }).click()
  await page.getByRole('button', { name: 'Open the terminal' }).click()
  const status = page.getByRole('main').getByRole('status')
  await expect(status).toHaveText('Open')
  const screen = page.locator('.xterm-rows')
  await page.keyboard.type('echo "hello $WHO $((40 + 2))"; stty size\n')
  await expect(screen).toContainText('hello world 42')
  // The terminal has the size of its box, and not the one of a new terminal.
  await expect(screen).not.toContainText('24 80')
  await page.keyboard.type('exit 3\n')
  await expect(status).toHaveText('The command ended with the code 3')
  await expect(page.getByRole('button', { name: 'Open it again' })).toBeVisible()

  // Another command, with another user.
  await page.getByLabel('Command').selectOption({ label: 'Another one' })
  await page.getByLabel('Which one').fill('id -un')
  await page.getByLabel('User').fill('nobody')
  await page.getByRole('button', { name: 'Open it again' }).click()
  await expect(screen).toContainText('nobody')
  await expect(status).toHaveText('The command ended with the code 0')
})

test('the list says which container uses more', async ({ page }) => {
  const idle = `${run}-use-a`
  const busy = `${run}-use-b`
  await needImage()
  await runContainer(idle)
  const id = await runContainer(busy, { command: ['sh', '-c', 'while :; do :; done'], cpus: 0.5 })

  await page.goto('/containers')
  await page.getByRole('searchbox').fill(`${run}-use`)
  const cards = page.getByRole('main').getByRole('group', { name: new RegExp(`^${run}-use`) })
  await expect(cards).toHaveCount(2)
  await expect(cards.first()).toHaveAccessibleName(idle)
  // Around the half of a processor that it has.
  const use = page.getByRole('group', { name: busy, exact: true })
  await expect(use.getByRole('meter', { name: 'Processor' })).toHaveAttribute('aria-valuetext', /^[3-7]\d%$/)
  await expect(use.getByRole('meter', { name: 'Memory' })).toHaveAttribute('aria-valuetext', /^\d+(\.\d+)? (KiB|MiB)$/)

  await page.getByRole('group', { name: 'Sort by' }).getByRole('button', { name: 'Processor' }).click()
  await expect(cards.first()).toHaveAccessibleName(busy)

  // The other one uses more now. The cards wait while somebody points at
  // them, so nobody presses the button of another container.
  await cards.first().getByRole('button', { name: 'Stop', exact: true }).hover()
  await docker('POST', `/containers/${id}/pause`)
  // The first measurement after the pause still has some work from before.
  await expect(use.getByRole('meter', { name: 'Processor' })).toHaveAttribute('aria-valuetext', '0%', { timeout: 15_000 })
  await page.waitForTimeout(500)
  await expect(cards.first()).toHaveAccessibleName(busy)
  await page.getByRole('searchbox').hover()
  await expect(cards.first()).toHaveAccessibleName(idle)

  // Nothing measures a container that is stopped.
  await docker('POST', `/containers/${id}/unpause`)
  await docker('POST', `/containers/${id}/kill`)
  await expect(use.getByRole('meter')).toHaveCount(0)
})

test('a page shows the changes of a server where something happens all the time', async ({ page }) => {
  const name = `${run}-busy`
  await needImage()
  await runContainer(name)
  await page.goto(`/containers/${name}`)
  await expect(page.getByRole('main').getByText('Running', { exact: true })).toBeVisible()

  // Each answer takes longer than the time between two events.
  await page.route(`**/api/v1/servers/1/containers/${name}`, async (route) => {
    await new Promise((wait) => setTimeout(wait, 1_000))
    await route.continue()
  })
  await runContainer(`${run}-noise`)
  let noise = true
  const loop = (async () => {
    while (noise) {
      await docker('POST', `/containers/${run}-noise/pause`)
      await docker('POST', `/containers/${run}-noise/unpause`)
    }
  })()
  try {
    await docker('POST', `/containers/${name}/pause`)
    await expect(page.getByRole('main').getByText('Paused', { exact: true })).toBeVisible({ timeout: 8_000 })
  } finally {
    noise = false
    await loop
  }
})

test('a change makes a new container, and a wrong one brings the old one back', async ({ page }) => {
  test.slow()
  const name = `${run}-edit`
  await needImage()
  const before = await runContainer(name, { env: ['VERSION=1'] })
  await page.goto(`/containers/${name}`)
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  let form = page.getByRole('dialog', { name: `Edit ${name}` })

  // A command that ends with an error. Docker's words are in the message.
  await form.getByRole('button', { name: 'Advanced' }).click()
  await form.getByLabel('Command').fill(`sh -c 'echo there is no configuration; exit 4'`)
  await form.getByRole('button', { name: 'Save' }).click()
  const alert = form.getByRole('alert')
  await expect(alert).toContainText('the previous one is running again', { timeout: 30_000 })
  await expect(alert).toContainText('exit code 4')
  await expect(alert).toContainText('there is no configuration')
  expect((await docker<{ State: { Running: boolean } }>('GET', `/containers/${before}/json`)).body.State.Running).toBe(true)

  // The form keeps what the person wrote. Correct it, and change a variable.
  await form.getByLabel('Command').fill('sleep 500')
  await form.getByRole('button', { name: 'Variables' }).click()

  // While the panel changes a container, nobody has its name for a moment. The form stays.
  const address = `**/api/v1/servers/1/containers/${name}`
  await page.route(address, (route) => route.fulfill({ status: 404, json: { code: 'container.not_found', title: 'Not Found', status: 404, detail: '' } }))
  await page.waitForResponse((response) => response.url().endsWith(`/containers/${name}`) && response.status() === 404)
  await page.unroute(address)

  // After a change that failed, the page has the container that is gone until it asks again. Saving at once works.
  const shown = (await (await api(page).get(`/api/v1/servers/1/containers/${name}`)).json()) as object
  const gone = 'f'.repeat(64)
  await page.route(address, (route) => route.fulfill({ json: { ...shown, id: gone } }))
  await page.waitForResponse(async (response) => response.url().endsWith(`/containers/${name}`) && (await response.text()).includes(gone))
  await form.getByLabel('Value', { exact: true }).fill('2')
  const sent = page.waitForRequest((request) => request.method() === 'PUT')
  await form.getByRole('button', { name: 'Save' }).click()
  await page.unroute(address)
  expect((await (await sent).response())?.status()).toBe(200)
  await expect(form).toBeHidden({ timeout: 30_000 })
  await expect(page.getByText(`The container ${name} was updated with a new one.`)).toBeVisible()
  await expect(page.getByRole('group', { name: 'Configuration' })).toContainText('sleep 500')
  const after = await docker<{ Id: string; Config: { Env: string[] } }>('GET', `/containers/${name}/json`)
  expect(after.body.Id).not.toBe(before)
  expect(after.body.Config.Env).toContain('VERSION=2')

  // A new name stays in the same container, and the address follows it.
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  form = page.getByRole('dialog', { name: `Edit ${name}` })
  await form.getByLabel('Name', { exact: true }).fill(`${name}-2`)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: `${name}-2`, level: 1 })).toBeVisible()
  await expect(page).toHaveURL(new RegExp(`/containers/${name}-2$`))
  expect((await docker<{ Id: string }>('GET', `/containers/${name}-2/json`)).body.Id).toBe(after.body.Id)
})

test('a container is stopped, started and deleted', async ({ page }) => {
  test.slow()
  const name = `${run}-life`
  await needImage()
  await runContainer(name)
  await page.goto('/containers')
  await page.getByRole('searchbox', { name: 'Search by name or image' }).fill(name)
  const card = page.getByRole('group', { name, exact: true })
  await expect(page.getByRole('main').getByRole('listitem').filter({ has: page.getByRole('heading') })).toHaveCount(1)

  await card.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText(`${name} stopped.`)).toBeVisible({ timeout: 20_000 })
  await expect(card.getByText(/Stopped|Ended with the code/)).toBeVisible()
  await page.getByRole('group', { name: 'State' }).getByRole('button', { name: 'Running' }).click()
  await expect(card).toBeHidden()
  await page.getByRole('button', { name: 'Show everything' }).click()
  await page.getByRole('searchbox', { name: 'Search by name or image' }).fill(name)
  await card.getByRole('button', { name: 'Start' }).click()
  await expect(card.getByText('Running', { exact: true })).toBeVisible()

  // Something else pauses it, and the page shows it without asking again.
  await docker('POST', `/containers/${name}/pause`)
  await expect(card.getByText('Paused', { exact: true })).toBeVisible()
  await card.getByRole('button', { name: 'Resume' }).click()
  await expect(card.getByText('Running', { exact: true })).toBeVisible()

  await card.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  const dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await expect(dialog).toContainText('It is running.')
  await dialog.getByRole('button', { name: 'Delete the container' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toBeHidden()
  expect((await docker('GET', `/containers/${name}/json`)).status).toBe(404)
})

test.describe('the other roles', () => {
  test.use({ storageState: anonymous })
  let operator: Credentials
  let viewer: Credentials
  const plain = `${run}-roles`
  const powerful = `${run}-host`

  test.beforeAll(async ({ browser }) => {
    ;[operator, viewer] = await asAdmin(browser, async (request) => [
      await createUser(request, 'operator.e2e', 'operator'),
      await createUser(request, 'viewer.e2e', 'viewer'),
    ])
    await needImage()
    await runContainer(plain, { env: ['TOKEN=s3cret'] })
    await runContainer(powerful, { binds: ['/tmp:/host:ro'] })
  })

  test('a viewer only looks', async ({ page }) => {
    await logIn(page, viewer)
    await page.goto('/containers')
    const card = page.getByRole('group', { name: plain, exact: true })
    await expect(card).toBeVisible()
    await expect(page.getByRole('button', { name: 'New container' })).toHaveCount(0)
    await expect(card.getByRole('button', { name: 'Stop' })).toHaveCount(0)

    await card.getByRole('link', { name: plain }).click()
    const parts = page.getByRole('navigation', { name: `Parts of ${plain}` })
    await expect(parts.getByRole('link')).toHaveText(['Overview', 'Logs', 'Statistics', 'Backup'])
    const variables = page.getByRole('group', { name: 'Environment variables' })
    await expect(variables.getByText('TOKEN')).toBeVisible()
    await expect(variables.getByRole('button', { name: 'Show the values' })).toHaveCount(0)

    // The server does not send the values, whatever the page shows.
    const detail = await api(page).get(`/api/v1/servers/1/containers/${plain}`)
    expect(detail.status()).toBe(200)
    expect(await detail.text()).not.toContain('s3cret')
    const configuration = page.getByRole('group', { name: 'Configuration' })
    await expect(configuration.getByText('••••••')).toHaveCount(2)
    const container = `/api/v1/servers/1/containers/${plain}`
    for (const attempt of [
      await api(page).get(`${container}/inspect`),
      await api(page).post(`${container}/stop`),
      await api(page).post(`${container}/start`),
      await api(page).delete(container),
    ]) {
      expect(attempt.status(), attempt.url()).toBe(403)
    }
  })

  test('an operator cannot give a container access to the server', async ({ page }) => {
    await logIn(page, operator)
    await page.goto(`/containers/${powerful}`)
    await expect(page.getByText('This container has access to the server: paths of the server.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Edit', exact: true })).toBeDisabled()
    await page.getByRole('main').getByRole('link', { name: 'Terminal', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Only for administrators' })).toBeVisible()

    // The form does not offer those options.
    await page.goto('/containers')
    await page.getByRole('button', { name: 'New container' }).first().click()
    const form = page.getByRole('dialog', { name: 'New container' })
    await form.getByRole('button', { name: 'Volumes' }).click()
    await form.getByRole('button', { name: 'Add a volume' }).click()
    await expect(form.getByLabel('Type').getByRole('option')).toHaveText(['Volume', 'Memory'])
    await form.getByRole('button', { name: 'Advanced' }).click()
    await expect(form.getByText('Privileged mode')).toHaveCount(0)

    // And the server refuses them.
    const refused = await api(page).post('/api/v1/servers/1/containers', { name: `${run}-no`, image, privileged: true })
    expect(refused.status()).toBe(403)
    expect(await refused.json()).toMatchObject({ code: 'container.host_access' })

    // A range of addresses could take the traffic of the server.
    await page.goto('/networks')
    await page.getByRole('button', { name: 'New network' }).click()
    const network = page.getByRole('dialog', { name: 'New network' })
    await expect(network.getByLabel('Name', { exact: true })).toBeVisible()
    await expect(network.getByLabel('Range of addresses')).toHaveCount(0)
    for (const [path, data] of [
      ['/api/v1/servers/1/networks', { name: `${run}-no`, subnets: [{ range: '198.51.100.0/24' }] }],
      ['/api/v1/servers/1/volumes', { name: `${run}-no`, options: { type: 'tmpfs', device: '/', o: 'bind' } }],
    ] as const) {
      const attempt = await api(page).post(path, data)
      expect(attempt.status(), path).toBe(403)
      expect(await attempt.json()).toMatchObject({ code: 'container.host_access' })
    }
  })

  test('an operator only deletes the containers without access to the server', async ({ page }) => {
    await logIn(page, operator)
    await page.goto(`/containers/${powerful}`)
    await expect(page.getByText('Only an administrator can change it or delete it.')).toBeVisible()
    await page.getByRole('button', { name: `Actions for ${powerful}` }).click()
    await expect(page.getByRole('menuitem', { name: 'Pause' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)

    // The list does not know which ones have it. The server does.
    await page.goto('/containers')
    for (const [name, deleted] of [
      [powerful, false],
      [plain, true],
    ] as const) {
      const card = page.getByRole('group', { name, exact: true })
      await card.getByRole('button', { name: `Actions for ${name}` }).click()
      await page.getByRole('menuitem', { name: 'Delete' }).click()
      const dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
      await dialog.getByRole('button', { name: 'Delete the container' }).click()
      if (deleted) {
        await expect(card).toBeHidden()
      } else {
        await expect(dialog.getByRole('alert')).toContainText('Only an administrator can do this, because it involves access to the server.')
        await dialog.getByRole('button', { name: 'Cancel' }).click()
      }
      expect((await docker('GET', `/containers/${name}/json`)).status).toBe(deleted ? 404 : 200)
    }
  })
})
