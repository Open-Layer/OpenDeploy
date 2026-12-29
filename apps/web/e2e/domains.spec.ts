import type { Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { docker, image, needImage, removeContainers, removeStacks, runIn, testLabels, testName } from './docker.ts'
import { asAdmin, createUser, dockerHost, expect, logIn, newVisitor, test } from './support.ts'

// The domains of the applications, against a real Docker: an administrator
// turns the proxy on, and an application answers with its name. Only the server
// itself reaches the ports of this proxy. The certificates of an authority are
// in the integration tests of internal/proxy, which have one of their own.

test.describe.configure({ mode: 'serial' })
test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
const app = `${run}-app`
const stack = `${run}-shop`
const network = `${run}-net`
const domain = `${run}.example.com`
const ports = { http: 19884, https: 19885 }

test.beforeAll(async () => {
  if (!dockerHost) {
    return
  }
  // This is a disposable machine, and there is one proxy on each server.
  await forgetProxy()
  await needImage()
  await docker('POST', '/networks/create', { Name: network, Labels: testLabels })
  await docker('POST', `/containers/create?name=${app}`, {
    Image: image,
    Cmd: ['sh', '-c', 'mkdir -p /www && echo "it is the application" > /www/index.html && exec httpd -f -p 8080 -h /www'],
    ExposedPorts: { '8080/tcp': {} },
    Labels: testLabels,
    HostConfig: { Init: true, NetworkMode: network },
  })
  await docker('POST', `/containers/${app}/start`)
})

test.afterAll(async () => {
  if (dockerHost) {
    await removeContainers(run)
    await removeStacks(run)
    await forgetProxy()
    await docker('DELETE', `/networks/${network}`)
  }
})

async function forgetProxy(): Promise<void> {
  await docker('DELETE', '/containers/opendeploy-proxy?force=1')
  await docker('DELETE', '/volumes/opendeploy-proxy')
}

const dialogOf = (page: Page) => page.getByRole('dialog')
const cardOf = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

/** Opens an action of the menu of a card. */
async function choose(page: Page, name: string, action: string): Promise<void> {
  await page.getByRole('button', { name: `Actions for ${name}`, exact: true }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

/** What the proxy answers for a name, asked from inside of the network of the application. */
const ask = (name: string) => runIn(app, ['wget', '-q', '-T', '5', '-O', '-', '--header', `Host: ${name}`, 'http://opendeploy-proxy:80/'])

test('an administrator turns the proxy on, and nobody else can', async ({ page, browser }) => {
  test.slow()
  const operator = await asAdmin(browser, (request) => createUser(request, 'operator.domains', 'operator'))
  const context = await newVisitor(browser)
  const other = await context.newPage()
  await logIn(other, operator)
  await other.goto('/domains')
  await expect(other.getByRole('heading', { name: 'Turn on the domains of this server' })).toBeVisible()
  await expect(other.getByText('An administrator has to turn on the proxy')).toBeVisible()
  await expect(other.getByRole('button', { name: 'Turn on' })).toHaveCount(0)
  await context.close()

  await page.goto('/domains')
  await page.getByRole('button', { name: 'Turn on' }).click()
  const dialog = dialogOf(page)
  await expect(dialog.getByText("the agreement of Let's Encrypt")).toBeVisible()
  await dialog.getByText('Other ports, address or authority').click()
  await dialog.getByLabel('Who reaches the domains').selectOption('Only the server itself')
  await dialog.getByLabel('Port of HTTP', { exact: true }).fill(String(ports.http))
  await dialog.getByLabel('Port of HTTPS').fill(String(ports.http))
  await dialog.getByRole('button', { name: 'Turn on' }).click()
  await expect(dialog.getByText('Each one needs its own port.')).toBeVisible()
  await dialog.getByLabel('Port of HTTPS').fill(String(ports.https))
  await dialog.getByRole('button', { name: 'Turn on' }).click()
  await expect(dialog).toBeHidden({ timeout: 90_000 })
  await expect(cardOf(page, 'Caddy').getByText('The proxy is running')).toBeVisible()
  await expect(cardOf(page, 'Caddy').getByText(`ports ${ports.http} and ${ports.https}`)).toBeVisible()
  await expect(page.getByRole('heading', { name: 'No domains yet' })).toBeVisible()
})

test('a container answers with its domain', async ({ page }) => {
  await page.goto('/domains')
  await page.getByRole('button', { name: 'Add a domain' }).click()
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog.getByText('Write a name, as shop.example.com.')).toBeVisible()

  // People paste the address of a page.
  await dialog.getByLabel('Domain', { exact: true }).fill(`https://${domain.toUpperCase()}/`)
  await dialog.getByLabel('Where it goes').selectOption(app)
  await expect(dialog.getByLabel('Port of the application')).toHaveValue('8080')
  await expect(dialog.getByLabel('Certificate')).toHaveValue('automatic')
  await dialog.getByLabel('Certificate').selectOption('None, only HTTP')
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()

  const card = cardOf(page, domain)
  await expect(card.getByText('Only HTTP')).toBeVisible()
  await expect(card.getByRole('link', { name: app })).toBeVisible()
  await expect(card.getByRole('link', { name: domain })).toHaveAttribute('href', `http://${domain}:${ports.http}`)
  expect(await ask(domain)).toContain('it is the application')
  expect(await ask(`other.${domain}`)).toContain('404')

  // The same name is one application.
  await page.getByRole('button', { name: 'Add a domain' }).click()
  await dialog.getByLabel('Domain', { exact: true }).fill(domain)
  await dialog.getByLabel('Where it goes').selectOption(app)
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog.getByText('Another application of this server has this domain.')).toBeVisible()
})

test('a domain says when its application does not answer', async ({ page }) => {
  await page.goto('/domains')
  const card = cardOf(page, domain)
  await expect(card).toBeVisible()
  await docker('POST', `/containers/${app}/stop?t=1`)
  await expect(card.getByText('The application is not running.')).toBeVisible()
  await docker('POST', `/containers/${app}/start`)
  await expect(card.getByText('The application is not running.')).toBeHidden()
  await expect(async () => expect(await ask(domain)).toContain('it is the application')).toPass({ timeout: 20_000 })
})

test('a domain changes to HTTPS and sends another one to it', async ({ page }) => {
  await page.goto('/domains')
  await choose(page, domain, 'Edit')
  const dialog = dialogOf(page)
  await expect(dialog.getByLabel('Certificate')).toHaveValue('none')
  await dialog.getByLabel('Certificate').selectOption('Of the proxy itself')
  await expect(dialog.getByText('The browsers warn about it.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, domain).getByText('HTTPS', { exact: true })).toBeVisible({ timeout: 30_000 })

  await page.getByRole('button', { name: 'Add a domain' }).click()
  await dialog.getByLabel('Domain', { exact: true }).fill(`www.${domain}`)
  await dialog.getByLabel('Where it goes').selectOption('Another domain')
  await dialog.getByLabel('Send to').fill(domain)
  await dialog.getByLabel('Certificate').selectOption('None, only HTTP')
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, `www.${domain}`).getByText(`Sends to ${domain}`)).toBeVisible()

  await choose(page, `www.${domain}`, 'Delete')
  await dialog.getByRole('button', { name: 'Delete the domain' }).click()
  await expect(cardOf(page, `www.${domain}`)).toBeHidden()
})

test('a person brings a certificate and uses it', async ({ page }) => {
  const pem = execFileSync(
    'openssl',
    ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '60', '-keyout', '-', '-subj', `/CN=${run}`, '-addext', `subjectAltName=DNS:*.${domain}`],
    { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] },
  )
  const [key = '', chain = ''] = [/-----BEGIN (?:RSA )?PRIVATE KEY-----[\s\S]*?-----END (?:RSA )?PRIVATE KEY-----/, /-----BEGIN CERTIFICATE-----[\s\S]*?-----END CERTIFICATE-----/].map((part) => part.exec(pem)?.[0])

  await page.goto('/domains')
  await page.getByRole('link', { name: 'Your certificates' }).click()
  await expect(page.getByRole('heading', { name: 'You have no certificates of your own' })).toBeVisible()
  await page.getByRole('button', { name: 'Add a certificate' }).click()
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Add the certificate' }).click()
  await expect(dialog.getByText('Paste the certificate.')).toBeVisible()
  await dialog.getByLabel('Certificate').fill(chain)
  await dialog.getByLabel('Private key').fill('it is not a key')
  await dialog.getByRole('button', { name: 'Add the certificate' }).click()
  await expect(dialog.getByText('It is not a private key in PEM.')).toBeVisible()
  await dialog.getByLabel('Private key').fill(key)
  await dialog.getByRole('button', { name: 'Add the certificate' }).click()
  await expect(dialog).toBeHidden()
  const card = cardOf(page, `*.${domain}`)
  await expect(card.getByText('Valid', { exact: true })).toBeVisible()
  await expect(card.getByText('No domain uses it')).toBeVisible()

  await page.getByRole('navigation', { name: 'Parts of the domains' }).getByRole('link', { name: 'Domains' }).click()
  await page.getByRole('button', { name: 'Add a domain' }).click()
  await dialog.getByLabel('Domain', { exact: true }).fill(`shop.${domain}`)
  await dialog.getByLabel('Where it goes').selectOption(app)
  await dialog.getByLabel('Certificate').selectOption(`Yours: *.${domain}`)
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, `shop.${domain}`).getByText('HTTPS', { exact: true })).toBeVisible()

  await page.getByRole('link', { name: 'Your certificates' }).click()
  await expect(card.getByText(`Used by shop.${domain}`)).toBeVisible()
  await choose(page, `*.${domain}`, 'Delete')
  await dialog.getByRole('button', { name: 'Delete the certificate' }).click()
  await expect(dialog.getByText('A domain uses this certificate.')).toBeVisible()
})

test('a stack receives its domain in its page, and loses it with the stack', async ({ page }) => {
  test.slow()
  await page.goto('/stacks/_new')
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill(stack)
  await page.getByRole('textbox', { name: 'Compose file' }).fill(`services:
  web:
    image: ${image}
    command: sh -c 'mkdir -p /www && echo "it is the stack" > /www/index.html && exec httpd -f -p 3000 -h /www'
    init: true
    expose: ['3000']
    labels: {io.opendeploy.test: '1'}
networks: {default: {labels: {io.opendeploy.test: '1'}}}
`)
  await page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true }).click()
  const card = cardOf(page, 'Domains')
  await expect(card.getByText('This application has no domain yet.')).toBeVisible({ timeout: 60_000 })
  await expect(cardOf(page, 'Containers').getByText('Running')).toBeVisible({ timeout: 60_000 })

  await card.getByRole('button', { name: 'Add a domain' }).click()
  const dialog = dialogOf(page)
  await expect(dialog.getByLabel('Where it goes')).toHaveValue(`service/${stack}/web`)
  await expect(dialog.getByLabel('Port of the application')).toHaveValue('3000')
  await dialog.getByLabel('Domain', { exact: true }).fill(`stack.${domain}`)
  await dialog.getByLabel('Certificate').selectOption('None, only HTTP')
  await dialog.getByRole('button', { name: 'Add the domain' }).click()
  await expect(dialog).toBeHidden()
  await expect(card.getByRole('link', { name: `stack.${domain}` })).toBeVisible()
  await expect(async () => expect(await ask(`stack.${domain}`)).toContain('it is the stack')).toPass({ timeout: 20_000 })

  // Nobody deletes a stack while it is deployed.
  await expect(page.getByRole('group', { name: 'Last deployment' })).toContainText('Deployed', { timeout: 60_000 })
  await page.getByRole('button', { name: `Actions for ${stack}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await dialog.getByRole('button', { name: 'Delete the stack' }).click()
  await expect(page).toHaveURL(/\/stacks$/, { timeout: 60_000 })
  await page.goto('/domains')
  await expect(cardOf(page, domain)).toBeVisible()
  await expect(cardOf(page, `stack.${domain}`)).toHaveCount(0)
})

test('the domains stay when the proxy is off', async ({ page }) => {
  await page.goto('/domains')
  await choose(page, 'Caddy', 'Turn off the proxy')
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Turn off' }).click()
  await expect(dialog).toBeHidden({ timeout: 30_000 })
  await expect(page.getByRole('heading', { name: 'Turn on the domains of this server' })).toBeVisible()
  await expect(cardOf(page, domain)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Add a domain' })).toHaveCount(0)
  expect((await docker('GET', '/containers/opendeploy-proxy/json')).status).toBe(404)
})
