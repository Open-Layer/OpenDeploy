import type { Page } from '@playwright/test'
import { docker, image, needImage, removeContainers, removeStacks, runIn, testLabels, testName } from './docker.ts'
import { dockerHost, expect, newAgent, test } from './support.ts'

// The domains of the applications, against a real Docker: several containers
// answer by their names, and none of them publishes a port. The certificates of
// an authority are in the integration tests of internal/proxy, which have one
// of their own. What the forms say is in domain-fields.spec.ts.

test.describe.configure({ mode: 'serial' })
test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
const names = ['one', 'two', 'three'].map((name) => `${run}-${name}`)
const [first = '', second = '', third = ''] = names
const stack = `${run}-shop`
const network = `${run}-net`
const nameOf = (application: string) => `${application}.example.com`

/**
 * The proxy of this run. Only the server itself reaches its ports, and who signs
 * its certificates does not exist, so no test asks Let's Encrypt for one.
 */
const settings = { address: '127.0.0.1', httpPort: 19884, httpsPort: 19885, authority: 'https://acme.invalid/directory' }

test.beforeAll(async () => {
  if (!dockerHost) {
    return
  }
  // This is a disposable machine, and there is one proxy on each server.
  await forgetProxy()
  await needImage()
  await docker('POST', '/networks/create', { Name: network, Labels: testLabels })
  for (const name of [second, third]) {
    await docker('POST', `/containers/create?name=${name}`, {
      Image: image,
      Cmd: ['sh', '-c', serving(name)],
      ExposedPorts: { '80/tcp': {} },
      Labels: testLabels,
      HostConfig: { Init: true, NetworkMode: network },
    })
    await docker('POST', `/containers/${name}/start`)
  }
})

test.afterAll(async () => {
  if (dockerHost) {
    await removeContainers(run)
    await removeStacks(run)
    await forgetProxy()
    await docker('DELETE', `/networks/${network}`)
  }
})

// The form turns the proxy on with the ports 80 and 443, and somebody can use
// them in this machine. So the test only changes what the page sends.
test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/servers/1/proxy', (route) =>
    route.request().method() === 'PUT' ? route.continue({ postData: JSON.stringify({ ...(route.request().postDataJSON() as object), ...settings }) }) : route.continue(),
  )
})

async function forgetProxy(): Promise<void> {
  await docker('DELETE', '/containers/opendeploy-proxy?force=1')
  await docker('DELETE', '/volumes/opendeploy-proxy')
}

/** A web server that says who it is. */
function serving(name: string, port = 80): string {
  return `mkdir -p /www && echo "it is ${name}" > /www/index.html && exec httpd -f -p ${port} -h /www`
}

const dialogOf = (page: Page) => page.getByRole('dialog')
const cardOf = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

/** Opens an action of the menu of a card. */
async function choose(page: Page, name: string, action: string): Promise<void> {
  await page.getByRole('button', { name: `Actions for ${name}`, exact: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

/** What the proxy answers for a name, asked from inside of the network of the applications. */
const ask = (name: string) => runIn(second, ['wget', '-q', '-T', '5', '-O', '-', '--header', `Host: ${name}`, 'http://opendeploy-proxy:80/'])

/** Waits until a name has the answer of its application. */
const answers = (name: string, text: string) => expect(async () => expect(await ask(name)).toContain(text)).toPass({ timeout: 20_000 })

test('the first container with a domain installs the proxy, and answers by its name', async ({ page }) => {
  test.slow()
  await page.goto('/containers')
  await page.getByRole('main').getByRole('button', { name: 'New container' }).first().click()
  const form = dialogOf(page)
  await form.getByLabel('Name', { exact: true }).fill(first)
  await form.getByLabel('Image', { exact: true }).fill(image)
  await form.getByLabel('Domain').fill(nameOf(first))
  await expect(form.getByLabel('Port of the application')).toHaveValue('80')
  await form.getByRole('button', { name: 'Advanced' }).click()
  await form.getByLabel('Command').fill(`sh -c '${serving(first)}'`)
  await form.getByLabel('Init process').check()
  await form.getByRole('button', { name: 'Networks' }).click()
  await form.getByLabel('Network', { exact: true }).selectOption(network)
  await form.getByRole('button', { name: 'Create and start' }).click()
  await expect(form).toBeHidden({ timeout: 90_000 })
  await answers(nameOf(first), `it is ${first}`)

  // The proxy reaches it from inside, so the server has no port for it.
  const { body } = await docker<{ HostConfig: { PortBindings: object | null } }>('GET', `/containers/${first}/json`)
  expect(Object.keys(body.HostConfig.PortBindings ?? {})).toEqual([])
})

test('several containers share the ports of the proxy', async ({ page }) => {
  await page.goto(`/containers/${second}`)
  await cardOf(page, 'Domains').getByRole('button', { name: 'Add a domain' }).click()
  const dialog = dialogOf(page)
  await dialog.getByLabel('Domain', { exact: true }).fill(nameOf(second))
  await expect(dialog.getByLabel('Port of the application')).toHaveValue('80')
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, 'Domains').getByRole('link', { name: nameOf(second) })).toHaveAttribute('href', `http://${nameOf(second)}:${settings.httpPort}`)

  await page.goto('/domains')
  await page.getByRole('button', { name: 'Add a domain' }).click()
  await dialog.getByLabel('Domain', { exact: true }).fill(nameOf(third))
  await dialog.getByLabel('Application', { exact: true }).selectOption(third)
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, nameOf(third))).toContainText('Without HTTPS')

  for (const name of names) {
    await answers(nameOf(name), `it is ${name}`)
  }
  expect(await ask('nobody.example.com')).toContain('404')
})

test('HTTPS is turned on and off', async ({ page }) => {
  await page.goto('/domains')
  const card = cardOf(page, nameOf(first))
  await expect(card).toContainText('Without HTTPS')
  await choose(page, nameOf(first), 'Turn on HTTPS')
  await expect(card).not.toContainText('Without HTTPS')
  // Nobody signs this name, so nothing waits for its certificate.
  await expect(async () => expect(await ask(nameOf(first))).not.toContain(`it is ${first}`)).toPass({ timeout: 20_000 })
  await choose(page, nameOf(first), 'Turn off HTTPS')
  await expect(card).toContainText('Without HTTPS')
  await answers(nameOf(first), `it is ${first}`)
})

test('a domain follows its container, and says when it is stopped', async ({ page }) => {
  await page.goto('/domains')
  const card = cardOf(page, nameOf(third))
  await expect(card).toContainText(third)
  await docker('POST', `/containers/${third}/stop?t=1`)
  await expect(card).toContainText('The application is not running.')
  await docker('POST', `/containers/${third}/start`)
  await expect(card).not.toContainText('The application is not running.')

  await page.goto(`/containers/${third}`)
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  const form = dialogOf(page)
  await form.getByLabel('Name', { exact: true }).fill(`${third}-new`)
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form).toBeHidden({ timeout: 30_000 })
  await expect(cardOf(page, 'Domains').getByRole('link', { name: nameOf(third) })).toBeVisible()
  await answers(nameOf(third), `it is ${third}`)
})

test('a stack gets its domain in its form, and loses it with the stack', async ({ page }) => {
  test.slow()
  await page.goto('/stacks/_new')
  const main = page.getByRole('main')
  await main.getByRole('textbox', { name: 'Name', exact: true }).fill(stack)
  await main.getByRole('textbox', { name: 'Compose file' }).fill(`services:
  web:
    image: ${image}
    command: sh -c '${serving('the stack', 3000)}'
    init: true
    expose: ['3000']
    labels: {io.opendeploy.test: '1'}
  worker:
    image: ${image}
    command: sleep 600
    init: true
    labels: {io.opendeploy.test: '1'}
networks: {default: {labels: {io.opendeploy.test: '1'}}}
`)
  await main.getByLabel(/^Domain/).fill(nameOf(stack))
  await expect(main.getByLabel('Service of the domain')).toHaveValue('web')
  await expect(main.getByLabel('Port of the application')).toHaveValue('3000')
  await main.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(cardOf(page, 'Domains').getByRole('link', { name: nameOf(stack) })).toBeVisible({ timeout: 60_000 })
  await expect(page.getByRole('group', { name: 'Last deployment' })).toContainText('Deployed', { timeout: 60_000 })
  await answers(nameOf(stack), 'it is the stack')

  await choose(page, stack, 'Delete')
  await dialogOf(page).getByRole('button', { name: 'Delete the stack' }).click()
  await expect(page).toHaveURL(/\/stacks$/, { timeout: 60_000 })
  await page.goto('/domains')
  await expect(cardOf(page, nameOf(first))).toBeVisible()
  await expect(cardOf(page, nameOf(stack))).toHaveCount(0)
})

test('the domains stay when the proxy is off, and answer again after it', async ({ page }) => {
  await page.goto('/domains')
  await choose(page, 'the proxy', 'Turn off the proxy')
  await dialogOf(page).getByRole('button', { name: 'Turn off' }).click()
  await expect(page.getByText('The proxy is off, so no domain answers.')).toBeVisible({ timeout: 30_000 })
  await expect(cardOf(page, nameOf(first))).toBeVisible()
  expect((await docker('GET', '/containers/opendeploy-proxy/json')).status).toBe(404)

  await page.getByRole('button', { name: 'Turn on' }).click()
  await expect(page.getByText('The proxy is off, so no domain answers.')).toBeHidden({ timeout: 60_000 })
  await answers(nameOf(first), `it is ${first}`)
})

test('an agent gives a name to an application, and takes it to another one', async ({ page }) => {
  await page.goto('/')
  const agent = await newAgent(page, { name: run, scope: 'operator' })
  const host = nameOf(`${run}-agent`)
  const wanted = { host, kind: 'container', container: first, port: 80, tls: 'none' }
  const { id } = JSON.parse(await agent.done('add_domain', wanted)) as { id: number }
  await answers(host, `it is ${first}`)
  await agent.done('update_domain', { ...wanted, id, container: second })
  await answers(host, `it is ${second}`)
  expect(await agent.done('list_domains')).toContain(host)
  await agent.done('delete_domain', { id })
  await expect(async () => expect(await ask(host)).not.toContain('it is')).toPass({ timeout: 20_000 })
})
