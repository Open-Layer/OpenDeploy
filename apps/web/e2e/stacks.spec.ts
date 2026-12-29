import type { Page } from '@playwright/test'
import { createProject, docker, forgetImage, image, needImage, removeStacks, testName } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, showVariables, test, type Credentials } from './support.ts'

// The stacks, against a real Docker: a person writes one, deploys it, changes
// it, imports one that exists and deletes them. The editor and the messages
// about the file are in stack-file.spec.ts, which needs no Docker.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()

test.afterAll(async () => {
  if (dockerHost) {
    await removeStacks(run)
  }
})

interface Inspected {
  Id: string
  State: { Running: boolean }
  Config: { Env: string[] }
}

const inspect = async (name: string) => (await docker<Inspected>('GET', `/containers/${name}/json`)).body

/** What a container wrote. The answer of Docker has some bytes between the lines. */
const logsOf = async (name: string) => String((await docker('GET', `/containers/${name}/logs?stdout=1&stderr=1`)).body)

const marked = "labels: {io.opendeploy.test: '1'}"

/** A stack with a container that adds a line to its volume each time that it is created. */
const small = `services:
  web:
    image: ${image}
    command: sh -c 'echo "version $$VERSION" >> /data/history; cat /data/history; exec sleep 600'
    init: true
    environment:
      VERSION: \${VERSION}
    volumes:
      - data:/data
    ${marked}

volumes:
  data:
    ${marked}

networks:
  default:
    ${marked}
`

/** Deploys a stack with the API, and waits for it. */
async function deployed(page: Page, name: string, file = small, variables = 'VERSION=1\n'): Promise<void> {
  await needImage()
  await page.goto('/stacks')
  await expect(page.getByRole('heading', { name: 'Stacks', level: 1 })).toBeVisible()
  const started = await api(page).post('/api/v1/servers/1/stacks', { name, file, variables, import: false })
  expect(started.status(), await started.text()).toBe(202)
  await expect(async () => {
    const stack = (await (await api(page).get(`/api/v1/servers/1/stacks/${name}`)).json()) as { state: string }
    expect(stack.state).not.toBe('deploying')
  }).toPass({ timeout: 60_000 })
}

/** The parts of the form of a stack. */
function formOf(page: Page) {
  return {
    file: page.getByRole('textbox', { name: 'Compose file' }),
    variables: page.getByRole('textbox', { name: 'Variables' }),
    deploy: page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true }),
    versions: page.getByRole('group', { name: 'Versions' }),
  }
}

test('a person writes a stack, reviews it and follows its deployment', async ({ page }) => {
  test.slow()
  const name = `${run}-shop`
  await forgetImage()
  await page.goto('/stacks')
  await page.getByRole('button', { name: 'New stack' }).first().click()
  await expect(page).toHaveURL(/\/stacks\/_new$/)
  const { file, variables, deploy } = formOf(page)
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill(name)
  await file.fill(`services:
  web:
    image: ${image}
    command: sh -c 'ping -c 1 db && echo "ready $$GREETING"; exec sleep 600'
    init: true
    environment:
      GREETING: \${GREETING}
    depends_on:
      db: {condition: service_healthy}
    scale: 2
    ${marked}
  db:
    image: ${image}
    command: sh -c 'sleep 3; touch /tmp/up; exec sleep 600'
    init: true
    environment: {PASSWORD: "$PASSWORD"}
    healthcheck: {test: test -e /tmp/up, interval: 1s, retries: 20}
    volumes: [data:/data]
    ${marked}
volumes: {data: {${marked}}}
networks: {default: {${marked}}}
`)
  await showVariables(page)
  await variables.fill('PASSWORD=s3cret\n')

  await page.getByRole('button', { name: 'Review' }).click()
  const review = page.getByRole('status', { name: 'Review' })
  await expect(review.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('2 containers')
  await expect(review.getByRole('listitem').filter({ hasText: /^db/ })).toContainText('1 container')
  await expect(review).toContainText(`Images to download${image}`)
  await expect(review).toContainText('Variables without a valueGREETING')
  // The review changes nothing.
  expect((await docker('GET', `/networks/${name}_default`)).status).toBe(404)

  // The panel asks before it deploys something that looks like a mistake.
  await deploy.click()
  const dialog = page.getByRole('dialog', { name: `Before deploying ${name}` })
  await expect(dialog).toContainText('These variables have no value, and they are empty: GREETING.')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  await variables.fill('PASSWORD=s3cret\nGREETING="to all"\n')
  await deploy.click()

  // The page of the stack follows the deployment by itself. The page waits for the database.
  await expect(page).toHaveURL(new RegExp(`/stacks/${name}$`))
  const deployment = page.getByRole('group', { name: 'Last deployment' })
  const service = (service: string) => deployment.getByRole('listitem').filter({ hasText: new RegExp(`^${service}`) })
  await expect(deployment).toContainText('Deploying')
  await expect(service('db')).toContainText('Checking', { timeout: 60_000 })
  await expect(service('web')).toContainText('Waiting')
  await expect(deployment).toContainText('0 of 2 services are ready')
  await expect(service('db')).toContainText('Created', { timeout: 30_000 })
  await expect(service('web')).toContainText('Created', { timeout: 30_000 })
  await expect(deployment).toContainText('Deployed')

  const members = page.getByRole('group', { name: 'Containers' })
  await expect(members.getByRole('listitem')).toHaveCount(3)
  await expect(members).toContainText(`${name}-web-2`)
  await expect(page.getByRole('group', { name: 'Networks' })).toContainText(`${name}_default`)
  await expect(page.getByRole('group', { name: 'Volumes' })).toContainText(`${name}_data`)
  expect((await inspect(`${name}-db-1`)).Config.Env).toContain('PASSWORD=s3cret')

  // The services find each other by their name.
  await members.getByRole('button', { name: `Log of ${name}-web-1` }).click()
  await expect(page.getByRole('log', { name: `Log of ${name}-web-1` })).toContainText('ready to all')

  // A container of a stack changes with its stack, whoever asks.
  await page.goto(`/containers/${name}-web-1`)
  await expect(page.getByText(`This container is part of the stack ${name}.`)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Edit', exact: true })).toHaveCount(0)
  const container = `/api/v1/servers/1/containers/${name}-web-1`
  const { config } = (await (await api(page).get(container)).json()) as { config: object }
  const attempt = await api(page).put(container, config)
  expect(attempt.status()).toBe(409)
  expect(await attempt.json()).toMatchObject({ code: 'container.in_stack' })
  await page.getByRole('button', { name: 'Edit the stack' }).click()
  await expect(page).toHaveURL(new RegExp(`/stacks/${name}/file$`))
  await showVariables(page)
  await expect(formOf(page).variables).toHaveValue('PASSWORD=s3cret\nGREETING="to all"\n')
})

test('a change that does not start brings the previous container back', async ({ page }) => {
  test.slow()
  const name = `${run}-edit`
  await deployed(page, name)
  const before = await inspect(`${name}-web-1`)
  expect(before.State.Running).toBe(true)

  await page.goto(`/stacks/${name}/file`)
  const { file, variables, deploy, versions } = formOf(page)
  await file.fill(small.replace('exec sleep 600', 'echo there is no configuration; exit 4'))
  await showVariables(page)
  await variables.fill('VERSION=2\n')
  await deploy.click()

  const deployment = page.getByRole('group', { name: 'Last deployment' })
  await expect(deployment).toContainText('The deployment failed', { timeout: 60_000 })
  const alert = deployment.getByRole('alert')
  await expect(alert).toContainText('Service web')
  await expect(alert).toContainText('there is no configuration')
  await expect(alert).toContainText('The previous container is running again.')
  const back = await inspect(`${name}-web-1`)
  expect(back.Id).toBe(before.Id)
  expect(back.State.Running).toBe(true)

  // The text that failed is still there, and the one in use is a click away.
  await deployment.getByRole('button', { name: 'Edit the file' }).click()
  await showVariables(page)
  await expect(variables).toHaveValue('VERSION=2\n')
  await expect(versions.getByRole('listitem').filter({ hasText: 'Last one written' })).toContainText('Its deployment did not work.')
  await versions.getByRole('button', { name: 'Load the version: In use' }).click()
  await expect(file).toHaveValue(small)
  await expect(variables).toHaveValue('VERSION=1\n')

  await variables.fill('VERSION=3\n')
  await deploy.click()
  await expect(deployment).toContainText('Deployed', { timeout: 60_000 })
  await expect(deployment.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('Replaced')
  const after = await inspect(`${name}-web-1`)
  expect(after.Id).not.toBe(before.Id)
  expect(after.Config.Env).toContain('VERSION=3')
  // The volume is the same one, with what every version wrote.
  await expect.poll(() => logsOf(`${name}-web-1`)).toMatch(/version 1\n[^]*version 2\n[^]*version 3\n/)

  // The panel asks before a version takes the place of something that is not saved.
  await page.getByRole('navigation', { name: `Parts of the stack ${name}` }).getByRole('link', { name: 'File' }).click()
  await showVariables(page)
  await variables.fill('VERSION=4\n')
  await versions.getByRole('button', { name: 'Load the version: Previous' }).click()
  const dialog = page.getByRole('dialog', { name: 'Replace what you wrote?' })
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(variables).toHaveValue('VERSION=4\n')
  await versions.getByRole('button', { name: 'Load the version: Previous' }).click()
  await dialog.getByRole('button', { name: 'Replace' }).click()
  await expect(variables).toHaveValue('VERSION=1\n')

  // The same text again changes no container, unless the person asks for it.
  await variables.fill('VERSION=3\n')
  await deploy.click()
  await expect(deployment.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('No changes', { timeout: 60_000 })
  expect((await inspect(`${name}-web-1`)).Id).toBe(after.Id)
  await page.getByRole('navigation', { name: `Parts of the stack ${name}` }).getByRole('link', { name: 'File' }).click()
  await page.getByLabel('Create every container again').check()
  await deploy.click()
  await expect(deployment.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('Replaced', { timeout: 60_000 })
  expect((await inspect(`${name}-web-1`)).Id).not.toBe(after.Id)
})

test('a project of Docker Compose is imported with its data', async ({ page }) => {
  test.slow()
  const name = `${run}-blog`
  await needImage()
  await createProject(name, ['web', 'old'])
  const file = `services:
  web:
    image: ${image}
    command: sh -c 'cat /data/history; exec sleep 600'
    init: true
    volumes: [data:/data]
    ${marked}
volumes: {data: {${marked}}}
networks: {default: {${marked}}}
`

  // A new stack does not take a project by mistake.
  await page.goto('/stacks/_new')
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill(name)
  await formOf(page).file.fill(file)
  await formOf(page).deploy.click()
  const dialog = page.getByRole('dialog', { name: `Before deploying ${name}` })
  await expect(dialog).toContainText('The server already has a Docker Compose project with this name.')
  await expect(dialog).toContainText('The file does not have these services, and they are deleted: old.')
  await expect(dialog.getByRole('button', { name: 'Import and deploy' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByRole('status', { name: 'Review' })).toContainText('The server already has a Docker Compose project with this name.')
  expect((await inspect(`${name}-old-1`)).State.Running).toBe(true)

  await page.goto('/stacks')
  const card = page.getByRole('group', { name, exact: true })
  await expect(card).toContainText('Outside of the panel')
  await expect(card).toContainText('2 containers')
  await card.getByRole('link', { name }).click()
  await expect(page.getByText('Docker Compose created this project outside of the panel.')).toBeVisible()
  await page.getByRole('button', { name: 'Import', exact: true }).click()
  await expect(page.getByRole('heading', { name: `Import ${name}`, level: 1 })).toBeVisible()

  await page.locator('input[type=file]').setInputFiles({ name: 'compose.yaml', mimeType: 'application/yaml', buffer: Buffer.from(file) })
  await page.getByRole('button', { name: 'Review' }).click()
  await expect(page.getByRole('status', { name: 'Review' })).toContainText('Services to deleteold')
  await formOf(page).deploy.click()
  await expect(dialog).toContainText('The file does not have these services, and they are deleted: old.')
  await dialog.getByRole('button', { name: 'Deploy', exact: true }).click()

  const deployment = page.getByRole('group', { name: 'Last deployment' })
  await expect(deployment).toContainText('Deployed', { timeout: 60_000 })
  await expect(deployment.getByRole('listitem').filter({ hasText: /^web/ })).toContainText('Replaced')
  await expect(deployment.getByRole('listitem').filter({ hasText: /^old/ })).toContainText('Deleted')
  await expect(page.getByRole('main').getByText('Outside of the panel')).toHaveCount(0)
  await expect(page.getByRole('group', { name: 'Containers' }).getByRole('listitem')).toHaveCount(1)
  expect((await docker('GET', `/containers/${name}-old-1/json`)).status).toBe(404)
  // The new container reads what the ones of the project wrote.
  const history = await logsOf(`${name}-web-1`)
  expect(history).toContain('written by web')
  expect(history).toContain('written by old')

  await page.getByRole('navigation', { name: `Parts of the stack ${name}` }).getByRole('link', { name: 'File' }).click()
  await expect(formOf(page).file).toHaveValue(file)

  // From here on, the name is taken.
  await page.goto('/stacks/_new')
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill(name)
  await formOf(page).file.fill(file)
  await formOf(page).deploy.click()
  await expect(page.getByText('Another stack has this name.')).toBeVisible()
  await expect(dialog).toBeHidden()
})

test('a stack stops, starts, and leaves its data when it is deleted', async ({ page }) => {
  test.slow()
  const name = `${run}-life`
  await deployed(page, name, small.replace('    init: true\n', '    init: true\n    scale: 2\n'))
  await page.goto('/stacks')
  await page.getByRole('searchbox', { name: 'Search by name' }).fill(name)
  const card = page.getByRole('group', { name, exact: true })
  await expect(card.getByText('Running', { exact: true })).toBeVisible()

  await card.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText(`${name} stopped.`)).toBeVisible({ timeout: 30_000 })
  await expect(card.getByText('Stopped', { exact: true })).toBeVisible()
  expect((await inspect(`${name}-web-1`)).State.Running).toBe(false)
  await card.getByRole('button', { name: 'Start' }).click()
  await expect(card.getByText('Running', { exact: true })).toBeVisible({ timeout: 30_000 })

  // Something else stops one of its containers, and the page shows it.
  await docker('POST', `/containers/${name}-web-2/stop`)
  await expect(card.getByText('1 of 2 running')).toBeVisible()
  await card.getByRole('button', { name: 'Restart' }).click()
  await expect(card.getByText('Running', { exact: true })).toBeVisible({ timeout: 30_000 })

  const askToDelete = async () => {
    await page.getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
    await expect(dialog).toContainText('It is running, and it stops now.')
    await expect(dialog).toContainText('Its Compose file and its variables are deleted too.')
    return dialog
  }
  let dialog = await askToDelete()
  await expect(dialog).toContainText(`Its volume stays, with its data: ${name}_data.`)
  await expect(dialog.getByLabel('Delete also its volumes')).not.toBeChecked()
  await dialog.getByRole('button', { name: 'Delete the stack' }).click()
  await expect(page.getByText(`The stack ${name} was deleted.`)).toBeVisible({ timeout: 30_000 })
  await expect(card).toBeHidden()
  expect((await docker('GET', `/containers/${name}-web-1/json`)).status).toBe(404)
  expect((await docker('GET', `/networks/${name}_default`)).status).toBe(404)
  expect((await docker('GET', `/volumes/${name}_data`)).status).toBe(200)

  // A stack with the same name finds its data.
  await deployed(page, name, small, 'VERSION=5\n')
  await expect.poll(() => logsOf(`${name}-web-1`)).toMatch(/version 1\n[^]*version 5\n/)

  await page.goto(`/stacks/${name}`)
  dialog = await askToDelete()
  await dialog.getByLabel('Delete also its volumes').check()
  await expect(dialog).not.toContainText('Its volume stays')
  await dialog.getByRole('button', { name: 'Delete the stack' }).click()
  await expect(page).toHaveURL(/\/stacks$/, { timeout: 30_000 })
  expect((await docker('GET', `/volumes/${name}_data`)).status).toBe(404)
  await page.goto(`/stacks/${name}`)
  await expect(page.getByRole('heading', { name: 'This stack does not exist' })).toBeVisible()
})

test.describe('the other roles', () => {
  test.use({ storageState: anonymous })
  let operator: Credentials
  let viewer: Credentials

  test.beforeAll(async ({ browser }) => {
    ;[operator, viewer] = await asAdmin(browser, async (request) => [
      await createUser(request, 'operator.e2e', 'operator'),
      await createUser(request, 'viewer.e2e', 'viewer'),
    ])
  })

  test('an operator manages stacks without access to the server', async ({ page }) => {
    test.slow()
    const name = `${run}-team`
    await needImage()
    await logIn(page, operator)
    await page.goto('/stacks/_new')
    const { file, variables, deploy } = formOf(page)
    await page.getByRole('textbox', { name: 'Name', exact: true }).fill(name)
    await showVariables(page)
    await variables.fill('VERSION=s3cret\n')
    await file.fill(small.replace('      - data:/data', '      - data:/data\n      - /etc:/host:ro'))
    await deploy.click()
    const alert = page.getByRole('main').getByRole('alert')
    await expect(alert).toContainText('Only an administrator can do this, because it involves access to the server.')
    await expect(alert).toContainText('paths of the server')
    await expect(alert.getByRole('button', { name: /^Line \d+$/ })).toBeVisible()
    expect((await docker('GET', `/networks/${name}_default`)).status).toBe(404)

    // Something that does not start, to see what each role reads about it.
    await file.fill(small.replace('exec sleep 600', 'exit 4'))
    await deploy.click()
    await expect(page).toHaveURL(new RegExp(`/stacks/${name}$`))
    const deployment = page.getByRole('group', { name: 'Last deployment' })
    await expect(deployment).toContainText('The deployment failed', { timeout: 60_000 })
    await expect(deployment).toContainText('version s3cret')
  })

  test('an operator does not delete a stack with access to the server', async ({ page, browser }) => {
    test.slow()
    const name = `${run}-host`
    await needImage()
    const powerful = small.replace('      - data:/data', '      - data:/data\n      - /etc/hostname:/of-the-server:ro')
    await asAdmin(browser, async (request) => {
      const started = await request.post('/api/v1/servers/1/stacks', { data: { name, file: powerful, variables: 'VERSION=1\n', import: false } })
      expect(started.status(), await started.text()).toBe(202)
      await expect(async () => {
        expect(await (await request.get(`/api/v1/servers/1/stacks/${name}`)).json()).toMatchObject({ state: 'deployed', running: 1 })
      }).toPass({ timeout: 60_000 })
    })
    const before = (await inspect(`${name}-web-1`)).Id

    await logIn(page, operator)
    await page.goto('/stacks')
    const card = page.getByRole('group', { name, exact: true })
    await card.getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
    await dialog.getByRole('button', { name: 'Delete the stack' }).click()
    await expect(dialog.getByRole('alert')).toContainText('Only an administrator can do this, because it involves access to the server.')
    await dialog.getByRole('button', { name: 'Cancel' }).click()

    // Nor does another file take the service away.
    const other = small.replace('  web:', '  other:')
    const refused = await api(page).put(`/api/v1/servers/1/stacks/${name}`, { file: other, variables: 'VERSION=1\n' })
    expect(refused.status()).toBe(403)
    expect(await refused.json()).toMatchObject({ code: 'container.host_access' })
    expect(await inspect(`${name}-web-1`)).toMatchObject({ Id: before, State: { Running: true } })
  })

  test('a viewer only looks', async ({ page }) => {
    const name = `${run}-team`
    await logIn(page, viewer)
    await page.goto('/stacks')
    const card = page.getByRole('group', { name, exact: true })
    await expect(card).toContainText('The deployment failed')
    await expect(card.getByRole('button')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'New stack' })).toHaveCount(0)

    await card.getByRole('link', { name }).click()
    await expect(page.getByRole('heading', { name, level: 1 })).toBeVisible()
    const deployment = page.getByRole('group', { name: 'Last deployment' })
    await expect(deployment).toContainText('Your role cannot see the details.')
    await expect(deployment.getByRole('button')).toHaveCount(0)
    await expect(page.getByRole('navigation', { name: `Parts of the stack ${name}` })).toHaveCount(0)
    for (const control of ['Start', 'Stop', 'Restart']) {
      await expect(page.getByRole('button', { name: control, exact: true })).toHaveCount(0)
    }
    // The address of the file shows only the summary.
    await page.goto(`/stacks/${name}/file`)
    await expect(page.getByRole('group', { name: 'Containers' })).toBeVisible()
    await expect(page.getByRole('textbox', { name: 'Compose file' })).toHaveCount(0)

    // What the containers write and the values of the variables stay in the server.
    for (const path of ['/api/v1/servers/1/stacks', `/api/v1/servers/1/stacks/${name}`]) {
      const answer = await api(page).get(path)
      expect(answer.status(), path).toBe(200)
      expect(await answer.text(), path).not.toContain('s3cret')
    }
    const stack = `/api/v1/servers/1/stacks/${name}`
    for (const attempt of [
      await api(page).get(`${stack}/source`),
      await api(page).post(`${stack}/start`),
      await api(page).delete(`${stack}?volumes=true`),
    ]) {
      expect(attempt.status(), attempt.url()).toBe(403)
    }
  })
})
