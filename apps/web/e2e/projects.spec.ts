import { createProject, docker, image, needImage, removeContainers, removeStacks, runContainer, testName } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, test } from './support.ts'

// The projects group what a server has. The only thing that they have in Docker
// is a network.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
const stack = `${run}-shop`
const cache = `${run}-cache`

test.beforeAll(async () => {
  if (dockerHost) {
    await needImage()
    await createProject(stack, ['web', 'db'])
    await runContainer(cache)
  }
})

test.afterAll(async ({ browser }) => {
  if (dockerHost) {
    // A project goes with its network when nobody uses it.
    await removeContainers(run)
    await asAdmin(browser, async (request) => {
      const list = (await (await request.get('/api/v1/servers/1/projects')).json()) as { id: number }[]
      for (const { id } of list) {
        await request.delete(`/api/v1/servers/1/projects/${id}`)
      }
    })
    await removeContainers(run)
    await removeStacks(run)
    for (const letter of ['a', 'b']) {
      await docker('DELETE', `/volumes/${run}-${letter}-files`)
    }
  }
})

test('a project groups a stack and a container', async ({ page }) => {
  const main = page.getByRole('main')
  await page.goto('/projects')
  await main.getByRole('button', { name: 'New project' }).click()
  let dialog = page.getByRole('dialog', { name: 'New project' })
  await dialog.getByRole('button', { name: 'Create the project' }).click()
  await expect(dialog.getByLabel('Name', { exact: true })).toHaveAttribute('aria-invalid', 'true')
  await dialog.getByLabel('Name', { exact: true }).fill('Shop')
  await dialog.getByLabel('Description').fill('What we sell')
  await dialog.getByRole('button', { name: 'Create the project' }).click()
  await expect(main.getByRole('heading', { name: 'Shop', level: 1 })).toBeVisible()
  await expect(main.getByText('This project is empty')).toBeVisible()
  // It has its own network. Another one can have the name already.
  const network = (await main.getByText(/^shop(-\d+)?$/).textContent()) ?? ''
  const members = async () => Object.values((await docker<{ Containers: Record<string, { Name: string }> }>('GET', `/networks/${network}`)).body.Containers).map((one) => one.Name)
  expect(await members()).toEqual([])

  await main.getByRole('button', { name: 'Add to Shop' }).first().click()
  await page.getByRole('menuitem', { name: 'Something that exists' }).click()
  dialog = page.getByRole('dialog', { name: 'Add to Shop' })
  await dialog.getByLabel(stack, { exact: true }).check()
  await expect(dialog.getByLabel(`Connect to the network ${network}`)).toHaveCount(0)
  await dialog.getByLabel(cache, { exact: true }).check()
  await expect(dialog.getByLabel(`Connect to the network ${network}`)).toBeChecked()
  // The containers of a stack go with it.
  await expect(dialog.getByLabel(`${stack}-web-1`)).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(dialog).toBeHidden()
  await expect(main.getByRole('group', { name: stack, exact: true })).toBeVisible()
  await expect(main.getByRole('group', { name: cache, exact: true })).toBeVisible()
  await expect(main.getByText('3 of 3 running')).toBeVisible()
  expect(await members()).toEqual([cache])

  // The lists say it, and can show only what is in the project.
  await page.goto('/containers')
  await expect(main.getByRole('group', { name: cache, exact: true }).getByRole('link', { name: 'Shop', exact: true })).toBeVisible()
  await expect(main.getByRole('group', { name: `${stack}-web-1`, exact: true }).getByRole('link', { name: 'Shop', exact: true })).toBeVisible()
  await main.getByLabel('Project', { exact: true }).selectOption('Shop')
  await expect(main.getByRole('listitem').filter({ has: page.getByRole('group') })).toHaveCount(3)

  // Another project takes it from the first one.
  await main.getByRole('button', { name: `Actions for ${cache}` }).click()
  await page.getByRole('menuitem', { name: 'Project' }).click()
  dialog = page.getByRole('dialog', { name: `Project of ${cache}` })
  await dialog.getByLabel('Project', { exact: true }).selectOption('New project')
  await dialog.getByLabel('Name', { exact: true }).fill('Tools')
  await dialog.getByLabel('Connect to the network of the project').uncheck()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(main.getByRole('group', { name: cache, exact: true })).toBeHidden()

  await page.goto('/projects')
  await expect(main.getByRole('group', { name: 'Shop' })).toContainText('2 of 2 running')
  const tools = main.getByRole('group', { name: 'Tools' })
  await expect(tools).toContainText('1 container')
  await tools.getByRole('link', { name: 'Tools' }).click()

  // Somebody deletes the container without the panel.
  await expect(main.getByRole('group', { name: cache, exact: true })).toContainText('Running')
  await docker('DELETE', `/containers/${cache}?force=1`)
  await expect(main.getByRole('heading', { name: 'Not on the server anymore' })).toBeVisible()
  await main.getByRole('group', { name: cache, exact: true }).getByRole('button', { name: 'Take out of the project' }).click()
  await expect(main.getByText('This project is empty')).toBeVisible()

  await main.getByRole('button', { name: 'Actions for Tools' }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  dialog = page.getByRole('dialog', { name: 'Delete the project Tools?' })
  await dialog.getByRole('button', { name: 'Delete the project' }).click()
  await expect(main.getByRole('group', { name: 'Shop' })).toBeVisible()
  await expect(tools).toBeHidden()
})

test('what somebody creates in a project has its name, and shares its network', async ({ page }) => {
  // Two projects can have a cache each.
  const main = page.getByRole('main')
  await page.goto('/projects')
  const made: { id: number; prefix: string; network: string }[] = []
  for (const letter of ['a', 'b']) {
    const added = await api(page).post('/api/v1/servers/1/projects', { name: `${run} ${letter}` })
    expect(added.status()).toBe(201)
    made.push((await added.json()) as (typeof made)[number])
  }
  for (const { id, prefix, network } of made) {
    expect(prefix.length).toBeLessThanOrEqual(30)
    await page.goto(`/projects/${id}`)
    await main.getByRole('button', { name: /^Add to / }).first().click()
    await page.getByRole('menuitem', { name: 'New container' }).click()
    const form = page.getByRole('dialog', { name: 'New container' })
    await form.getByLabel('Name', { exact: true }).fill('store')
    await form.getByLabel('Image', { exact: true }).fill(image)
    await form.getByRole('button', { name: 'Volumes' }).click()
    await form.getByRole('button', { name: 'Add a volume' }).click()
    await form.getByLabel('Volume name').fill('files')
    await form.getByLabel('Path in the container').fill('/files')
    await form.getByRole('button', { name: 'Advanced' }).click()
    await form.getByLabel('Command').fill('sleep 600')
    await form.getByLabel('Init process').check()
    await form.getByRole('button', { name: 'Create and start' }).click()
    await expect(form).toBeHidden()
    await expect(main.getByRole('group', { name: `${prefix}-store`, exact: true })).toBeVisible()
    const { body } = await docker<{ Mounts: { Name: string }[]; NetworkSettings: { Networks: Record<string, unknown> } }>('GET', `/containers/${prefix}-store/json`)
    expect(body.Mounts.map((mount) => mount.Name)).toEqual([`${prefix}-files`])
    expect(Object.keys(body.NetworkSettings.Networks)).toEqual([network])
  }

  // A stack too. Nothing of what it has inside changes its name.
  const [first] = made
  await main.getByRole('button', { name: /^Add to / }).first().click()
  await page.getByRole('menuitem', { name: 'New stack' }).click()
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('web')
  await page.getByLabel('Project', { exact: true }).selectOption(String(first?.id))
  await page.getByRole('textbox', { name: 'Compose file' }).fill(`services:
  db:
    image: ${image}
    command: sleep 600
    init: true
`)
  await page.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/stacks/${first?.prefix}-web$`))
  await expect.poll(async () => (await docker('GET', `/containers/${first?.prefix}-web-db-1/json`)).status, { timeout: 30_000 }).toBe(200)
  await page.goto(`/projects/${first?.id}`)
  await expect(main.getByRole('group', { name: `${first?.prefix}-web`, exact: true })).toBeVisible()
})

test.describe('a viewer', () => {
  test.use({ storageState: anonymous })

  test('sees the projects and changes nothing', async ({ page, browser }) => {
    const viewer = await asAdmin(browser, async (request) => {
      await request.post('/api/v1/servers/1/projects', { data: { name: 'Seen' } })
      return createUser(request, 'viewer.projects', 'viewer')
    })
    await logIn(page, viewer)
    await page.goto('/projects')
    const main = page.getByRole('main')
    await expect(main.getByRole('group', { name: 'Seen' })).toContainText('It has nothing yet')
    await expect(main.getByRole('button', { name: /New project|Actions for/ })).toHaveCount(0)
    await main.getByRole('link', { name: 'Seen' }).click()
    await expect(main.getByText('This project is empty')).toBeVisible()
    await expect(main.getByRole('button')).toHaveCount(0)
    expect((await api(page).post('/api/v1/servers/1/projects', { name: 'Mine' })).status()).toBe(403)
  })
})
