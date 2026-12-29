import type { Page } from '@playwright/test'
import { docker, image, needImage, removeStacks, runContainer, removeContainers, testName } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, test, type Credentials } from './support.ts'

// The catalog: the templates of the project, the ones that a person writes,
// and the form that installs them. Only the last tests need Docker. The ten
// templates themselves are installed by the integration tests.

const project = ['Adminer', 'Gitea', 'Grafana', 'MariaDB', 'Metabase', 'PostgreSQL', 'Umami', 'Uptime Kuma', 'Valkey', 'WordPress']

const card = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

/** Deletes the custom templates of a test, also after it failed. */
async function clean(page: Page, prefix: string): Promise<void> {
  const all = (await (await api(page).get('/api/v1/templates')).json()) as { id: string; name: string; custom: boolean }[]
  for (const template of all) {
    if (template.custom && template.name.startsWith(prefix)) {
      expect((await api(page).delete(`/api/v1/templates/${template.id}`)).status()).toBe(204)
    }
  }
}

/** Gives the form what the server has, for the tests without Docker. The server also says that the files are right. */
async function pretend(page: Page, stacks: string[], ports: Record<string, number>): Promise<void> {
  await page.route('**/api/v1/servers/1/stacks', (route) =>
    route.request().method() === 'GET' ? route.fulfill({ json: stacks.map((name) => ({ name, managed: true })) }) : route.fallback(),
  )
  await page.route('**/api/v1/servers/1/stacks/check', (route) => route.fulfill({ json: { services: [], removed: [], missing: [], unset: [], disabled: [], access: [] } }))
  await page.route('**/api/v1/servers/1/containers', (route) =>
    route.fulfill({ json: Object.entries(ports).map(([name, hostPort]) => ({ name, ports: [{ containerPort: 80, hostIp: '0.0.0.0', hostPort, protocol: 'tcp' }] })) }),
  )
}

test('the catalog shows the applications by their category', async ({ page }) => {
  await page.goto('/catalog')
  await expect(page.getByRole('heading', { name: 'Catalog', level: 1 })).toBeVisible()
  for (const name of project) {
    await expect(card(page, name)).toBeVisible()
    await expect(card(page, name).getByRole('button', { name: `Install ${name}` })).toBeVisible()
    await expect(card(page, name).getByRole('link', { name: `Website of ${name}` })).toHaveAttribute('href', /^https:\/\//)
  }
  await expect(page.getByRole('region', { name: 'Databases' }).getByRole('group')).toHaveCount(3)

  const search = page.getByRole('searchbox', { name: 'Search in the catalog' })
  await search.fill('blog')
  await expect(page.getByRole('main').getByRole('group')).toHaveCount(1)
  await expect(card(page, 'WordPress')).toBeVisible()
  await search.fill('nothing like this')
  await page.getByRole('button', { name: 'Show everything' }).click()
  await expect(card(page, 'Gitea')).toBeVisible()
})

test('the form of an application is already filled', async ({ page }) => {
  await pretend(page, ['gitea'], { web: 3000, other: 3001 })
  await page.goto('/catalog')
  await card(page, 'Gitea').getByRole('button', { name: 'Install Gitea' }).click()
  await expect(page.getByRole('heading', { name: 'Install Gitea', level: 1 })).toBeVisible()

  // Another stack has the name, and other containers have the port.
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('gitea-2')
  await expect(page.getByLabel('Port', { exact: true })).toHaveValue('3002')
  await expect(page.getByLabel('Port for Git over SSH')).toHaveValue('2222')
  await expect(page.getByLabel('Who can reach it')).toHaveValue('0.0.0.0')
  await expect(page.getByText('It answers without HTTPS')).toBeVisible()
  await expect(page.getByRole('group', { name: 'About it' })).toContainText('the first person who does completes the installation')

  // What is wrong is said before anything is sent.
  await page.getByLabel('Port', { exact: true }).fill('3000')
  await expect(page.getByText('The container web uses this port.')).toBeVisible()
  await page.getByLabel('Port for Git over SSH').fill('3000')
  await page.getByRole('button', { name: 'Install', exact: true }).click()
  await expect(page.getByLabel('Port for Git over SSH')).toBeFocused()
  await expect(page.getByText('Another port of this form has this number.')).toBeVisible()
  await page.getByLabel('Port for Git over SSH').fill('99999')
  await page.getByRole('button', { name: 'Install', exact: true }).click()
  await expect(page.getByText('Write a number from 1 to 65535.')).toBeVisible()

  // The request has what the form says.
  await page.getByLabel('Port', { exact: true }).fill('3005')
  await page.getByLabel('Port for Git over SSH').fill('3022')
  await page.getByLabel('Who can reach it').selectOption('One address of the server')
  await page.getByRole('button', { name: 'Install', exact: true }).click()
  await expect(page.getByLabel('Address of the server')).toBeFocused()
  await expect(page.getByText('Write a value.')).toBeVisible()
  await page.getByLabel('Address of the server').fill('192.0.2.10')
  let sent: { name: string; variables: string; file: string } | undefined
  await page.route('**/api/v1/servers/1/stacks', async (route) => {
    if (route.request().method() !== 'POST') {
      return route.fallback()
    }
    sent = route.request().postDataJSON() as typeof sent
    return route.fulfill({ status: 409, contentType: 'application/problem+json', json: { status: 409, code: 'stack.name_taken', title: 'Conflict', detail: '' } })
  })
  await page.getByRole('button', { name: 'Install', exact: true }).click()
  await expect(page.getByText('Another stack has this name.')).toBeVisible()
  await expect(page.getByLabel('Name', { exact: true })).toBeFocused()
  expect(sent).toMatchObject({ name: 'gitea-2', variables: 'PORT=3005\nSSH_PORT=3022\nADDRESS=192.0.2.10\n' })
  expect(sent?.file).toContain('image: gitea/gitea:')
})

test('the browser makes a new password for each installation', async ({ page }) => {
  await pretend(page, [], {})
  const made = new Set<string>()
  for (let time = 0; time < 2; time++) {
    await page.goto('/catalog/mariadb')
    const user = page.getByLabel('Password of the user')
    const root = page.getByLabel('Password of the root user of the database')
    await expect(user).toHaveAttribute('type', 'password')
    for (const field of [user, root]) {
      const value = await field.inputValue()
      expect(value).toMatch(/^[A-Za-z0-9]{32}$/)
      made.add(value)
    }
    // A database starts with only the server itself.
    await expect(page.getByLabel('Who can reach it')).toHaveValue('127.0.0.1')
    await expect(page.getByText('It answers without HTTPS')).toHaveCount(0)
  }
  expect(made.size).toBe(4)
})

test('a template with access to the server says it before it is installed', async ({ page }) => {
  await page.goto('/catalog')
  const name = `Root ${testName()}`
  const file = 'services: {web: {image: "nginx:1", privileged: "${CACHE:-true}"}}'
  const { id } = (await (await api(page).post('/api/v1/templates', { name, file })).json()) as { id: string }
  const sent: { pull?: boolean }[] = []
  await pretend(page, [], {})
  await page.route('**/api/v1/servers/1/stacks/check', (route) =>
    route.fulfill({ json: { services: [], removed: [], missing: [], unset: [], disabled: [], access: [{ field: 'services.web', reasons: ['privileged', 'host_paths'] }] } }),
  )
  await page.route('**/api/v1/servers/1/stacks', (route) => {
    if (route.request().method() !== 'POST') {
      return route.fallback()
    }
    sent.push(route.request().postDataJSON() as { pull?: boolean })
    return route.fulfill({ status: 503, contentType: 'application/problem+json', json: { status: 503, code: 'engine.unavailable', title: 'Docker does not answer', detail: '' } })
  })
  try {
    await page.goto(`/catalog/${id}`)
    const install = page.getByRole('button', { name: 'Install', exact: true })
    await install.click()
    const dialog = page.getByRole('dialog', { name: `Give ${name} access to the server?` })
    await expect(dialog).toContainText('services.web')
    await expect(dialog).toContainText('privileged mode, paths of the server')
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(dialog).toBeHidden()
    expect(sent).toEqual([])

    await install.click()
    await dialog.getByRole('button', { name: 'Give access and install' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('alert')).toBeVisible()
    expect(sent.map((body) => body.pull)).toEqual([true])
  } finally {
    await clean(page, name)
  }
})

test('an administrator writes, copies and deletes a template', async ({ page }) => {
  const name = `Site ${testName()}`
  await page.goto('/catalog')
  await page.getByRole('button', { name: 'New template' }).click()
  const file = page.getByRole('textbox', { name: 'Compose file' })
  await page.getByRole('button', { name: 'Use an example' }).click()
  await expect(file).toHaveValue(/x-opendeploy:/)

  // A mistake in the description is marked in its line.
  const good = await file.inputValue()
  await file.fill(good.replace('type: port', 'type: harbour').replace('image: nginx', 'imagen: nginx'))
  await page.getByRole('button', { name: 'Save' }).click()
  const alert = page.getByRole('alert')
  await expect(alert).toContainText('A Compose file has no field with this name here.')
  await file.fill(good.replace('type: port', 'type: harbour'))
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(alert).toContainText('x-opendeploy.variables.PORT.type')
  await expect(alert.getByRole('button', { name: /^line \d+$/i })).toBeVisible()

  try {
    // Without a name, it has the title of the file.
    await file.fill(good.replace('title: My application', `title: ${name}`))
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page).toHaveURL(/\/catalog$/)
    await expect(page.getByText(`The template ${name} was saved.`)).toBeVisible()
    await expect(card(page, name)).toContainText('Yours')
    await expect(card(page, name)).toContainText('What it is, in one sentence.')

    // The copy starts with the same file, and another name.
    await card(page, name).getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Make a copy' }).click()
    await expect(page.getByLabel('Name (optional)')).toHaveValue(`${name} (copy)`)
    await expect(file).toHaveValue(new RegExp(`title: ${name}`))
    await page.getByLabel('Name (optional)').fill(name)
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Another template has this name.')).toBeVisible()
    await page.getByLabel('Name (optional)').fill(`${name} two`)
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(card(page, `${name} two`)).toBeVisible()

    // The file can go to another panel.
    await card(page, name).getByRole('button', { name: `Actions for ${name}` }).click()
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('menuitem', { name: 'Download the file' }).click()])
    expect(download.suggestedFilename()).toMatch(/^site-.*\.yaml$/)

    await card(page, name).getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Edit' }).click()
    await expect(page.getByRole('heading', { name: `Edit ${name}`, level: 1 })).toBeVisible()
    await file.fill((await file.inputValue()).replace('in one sentence', 'in other words'))
    // Looking at another page does not lose what is written.
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Settings' }).click()
    await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()
    await page.goBack()
    await expect(page.getByText('These are the changes that you did not save.')).toBeVisible()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(card(page, name)).toContainText('What it is, in other words.')

    await card(page, name).getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Delete the template' }).click()
    await expect(card(page, name)).toHaveCount(0)
    await expect(card(page, `${name} two`)).toBeVisible()
  } finally {
    await clean(page, name)
  }
})

test('the templates of the project can only be copied', async ({ page }) => {
  await page.goto('/catalog')
  await card(page, 'Valkey').getByRole('button', { name: 'Actions for Valkey' }).click()
  await expect(page.getByRole('menuitem', { name: 'Make a copy' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Edit' })).toHaveCount(0)
  await expect(page.getByRole('menuitem', { name: 'Delete' })).toHaveCount(0)
  await page.goto('/catalog/valkey/edit')
  await expect(page.getByText('This template comes with the panel')).toBeVisible()
})

test.describe('the other roles', () => {
  test.use({ storageState: anonymous })
  let operator: Credentials
  let viewer: Credentials
  let secret = ''

  test.beforeAll(async ({ browser }) => {
    await asAdmin(browser, async (request) => {
      operator = await createUser(request, 'operator.catalog', 'operator')
      viewer = await createUser(request, 'viewer.catalog', 'viewer')
      const name = `Secret ${testName()}`
      const file = 'services: {web: {image: "nginx:1", environment: {PASSWORD: written-by-somebody}}}\n'
      const created = await request.post('/api/v1/templates', { data: { name, file } })
      secret = ((await created.json()) as { id: string }).id
    })
  })
  test.afterAll(async ({ browser }) => {
    await asAdmin(browser, (request) => request.delete(`/api/v1/templates/${secret}`))
  })

  test('a viewer only sees what there is', async ({ page }) => {
    await logIn(page, viewer)
    await page.goto('/catalog')
    await expect(card(page, 'WordPress')).toBeVisible()
    await expect(page.getByRole('button', { name: /^(Install|Actions for|New template)/ })).toHaveCount(0)
    await expect(card(page, 'WordPress').getByRole('link', { name: 'WordPress', exact: true })).toHaveCount(0)
    await page.goto('/catalog/wordpress')
    await expect(page.getByRole('heading', { name: 'You cannot open this section' })).toBeVisible()
    for (const id of ['wordpress', secret]) {
      expect((await api(page).get(`/api/v1/templates/${id}`)).status()).toBe(403)
    }
    expect(await (await api(page).get('/api/v1/templates')).text()).not.toContain('written-by-somebody')
  })

  test('an operator installs, and does not change the templates', async ({ page }) => {
    await logIn(page, operator)
    await page.goto('/catalog')
    await expect(card(page, 'WordPress').getByRole('button', { name: 'Install WordPress' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New template' })).toHaveCount(0)
    await card(page, 'WordPress').getByRole('button', { name: 'Actions for WordPress' }).click()
    await expect(page.getByRole('menuitem')).toHaveCount(1)
    await page.goto('/catalog/_new')
    await expect(page.getByRole('heading', { name: 'You cannot open this section' })).toBeVisible()
    const file = 'services: {web: {image: "nginx:1"}}'
    for (const attempt of [
      await api(page).post('/api/v1/templates', { name: 'x', file }),
      await api(page).put(`/api/v1/templates/${secret}`, { name: 'x', file }),
      await api(page).delete(`/api/v1/templates/${secret}`),
    ]) {
      expect(attempt.status(), attempt.url()).toBe(403)
    }
  })
})

test.describe('with Docker', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  const run = testName()

  test.afterAll(async () => {
    if (dockerHost) {
      await removeStacks(run)
      await removeContainers(run)
    }
  })

  const marked = "labels: {io.opendeploy.test: '1'}"
  const site = `services:
  web:
    image: ${image}
    command: sh -c 'mkdir /www && echo "$$GREETING" > /www/index.html && exec httpd -f -h /www -p 80'
    init: true
    environment:
      GREETING: \${GREETING:-hello}
      PASSWORD: \${PASSWORD:?}
    ports:
      - \${ADDRESS:-127.0.0.1}:\${PORT:-18080}:80
    volumes: [data:/data]
    ${marked}
volumes: {data: {${marked}}}
networks: {default: {${marked}}}

x-opendeploy:
  title: ${run} site
  category: web
  description: A small site.
  variables:
    PORT: {type: port, opens: http, label: Port}
    ADDRESS: {type: address, label: Who can reach it}
    GREETING: {label: Greeting}
    PASSWORD: {type: password, generate: 24, label: Password}
  after: Say hello to it.
`

  test('one click installs an application, and its stack can become a template', async ({ page }) => {
    test.slow()
    await needImage()
    await page.goto('/catalog')
    const created = await api(page).post('/api/v1/templates', { file: site })
    expect(created.status(), await created.text()).toBe(201)
    try {
      await page.reload()
      await card(page, `${run} site`).getByRole('button', { name: `Install ${run} site` }).click()
      const name = `${run}-site`
      await expect(page.getByLabel('Name', { exact: true })).toHaveValue(name)
      const greeting = `it's $5 "today"`
      await page.getByLabel('Greeting').fill(greeting)
      const password = await page.getByLabel('Password', { exact: true }).inputValue()
      await page.getByRole('button', { name: 'Install', exact: true }).click()

      // The stack says how to open it. This panel is on localhost, as the application.
      await expect(page).toHaveURL(new RegExp(`/stacks/${name}$`))
      const about = page.getByRole('group', { name: `${run} site` })
      await expect(about).toContainText('Say hello to it.', { timeout: 60_000 })
      await expect(about.getByRole('link', { name: 'Open' })).toHaveAttribute('href', 'http://127.0.0.1:18080')
      const inspected = (await docker<{ Config: { Env: string[] } }>('GET', `/containers/${name}-web-1/json`)).body
      expect(inspected.Config.Env).toEqual(expect.arrayContaining([`GREETING=${greeting}`, `PASSWORD=${password}`]))

      // The next one gets another port and another name.
      await page.goto('/catalog')
      await card(page, `${run} site`).getByRole('button', { name: `Install ${run} site` }).click()
      await expect(page.getByLabel('Name', { exact: true })).toHaveValue(`${name}-2`)
      await expect(page.getByLabel('Port', { exact: true })).toHaveValue('18081')

      // The template of a stack has its file, and not its values.
      await page.goto(`/stacks/${name}`)
      await page.getByRole('main').getByRole('button', { name: `Actions for ${name}` }).click()
      await page.getByRole('menuitem', { name: 'Save as a template' }).click()
      await expect(page.getByText('This is the file of the stack')).toBeVisible()
      await expect(page.getByLabel('Name (optional)')).toHaveValue(name)
      await expect(page.getByRole('textbox', { name: 'Compose file' })).toHaveValue(site)
      await page.getByRole('button', { name: 'Save' }).click()
      await expect(card(page, name)).toBeVisible()
      const copy = ((await (await api(page).get('/api/v1/templates')).json()) as { id: string; name: string }[]).find((template) => template.name === name)
      expect(await (await api(page).get(`/api/v1/templates/${copy?.id}`)).text()).not.toContain(password)
    } finally {
      await clean(page, run)
    }
  })

  test('an operator cannot install a template with access to the server', async ({ browser, page }) => {
    await needImage()
    const name = `${run} root`
    const { id, credentials } = await asAdmin(browser, async (request) => {
      const file = `services: {web: {image: "${image}", volumes: ["/:/host"], environment: {A: "\${A:-1}"}}}`
      const made = await request.post('/api/v1/templates', { data: { name, file } })
      return { id: ((await made.json()) as { id: string }).id, credentials: await createUser(request, 'operator.catalog', 'operator') }
    })
    try {
      await page.context().clearCookies()
      await page.goto('/')
      await logIn(page, credentials)
      await page.goto(`/catalog/${id}`)
      await page.getByRole('button', { name: 'Install', exact: true }).click()
      await expect(page.getByRole('alert')).toContainText('services.web')
      await expect(page.getByRole('alert')).toContainText(/access to the server/i)
      expect((await docker('GET', `/networks/${run}-root_default`)).status).toBe(404)
    } finally {
      await asAdmin(browser, (request) => request.delete(`/api/v1/templates/${id}`))
    }
  })

  test('an administrator gives a template access to the server', async ({ page }) => {
    await needImage()
    await page.goto('/catalog')
    const name = `${run} host`
    const file = `services: {web: {image: "${image}", command: sleep 600, init: true, volumes: ["\${NAME_FILE:-/etc/hostname}:/host:ro"], ${marked}}}\nnetworks: {default: {${marked}}}\n`
    const { id } = (await (await api(page).post('/api/v1/templates', { name, file })).json()) as { id: string }
    try {
      await page.goto(`/catalog/${id}`)
      await page.getByRole('button', { name: 'Install', exact: true }).click()
      const dialog = page.getByRole('dialog', { name: `Give ${name} access to the server?` })
      await expect(dialog).toContainText('paths of the server')
      expect((await docker('GET', `/networks/${run}-host_default`)).status).toBe(404)
      await dialog.getByRole('button', { name: 'Give access and install' }).click()
      await expect(page).toHaveURL(new RegExp(`/stacks/${run}-host$`))
      await expect(page.getByRole('main').getByText('Running', { exact: true }).first()).toBeVisible({ timeout: 60_000 })
    } finally {
      await clean(page, run)
    }
  })

  test('the form knows which ports are in use', async ({ page }) => {
    await needImage()
    await runContainer(`${run}-plain`)
    await page.goto('/catalog/uptime-kuma')
    await expect(page.getByLabel('Port', { exact: true })).toHaveValue(/^\d+$/)
    // The panel itself has a port, with or without a container.
    const own = new URL(page.url()).port
    await page.getByLabel('Port', { exact: true }).fill(own)
    await expect(page.getByText(/^The container .+ uses this port\.$/)).toBeVisible()
  })
})
