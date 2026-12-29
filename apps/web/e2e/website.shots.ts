import type { Page } from '@playwright/test'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { removeContainers, testName } from './docker.ts'
import { installDocker, onServer, serverAddress, serverPort, startServer } from './server.ts'
import { adminState, asAdmin, dockerHost, expect, origin, test } from './support.ts'
import { texts } from '../../website/src/texts.ts'
import { en } from '../src/locales/en.ts'
import { texts as spanish } from '../src/locales/es.ts'

// Takes the images of the website, in its two languages and its two themes. It is
// not a test: "make shots" runs it, on a disposable machine. What they show is
// invented: a server that only exists here, with the image of the tests under the
// names of others.

const folder = path.resolve(import.meta.dirname, '../../website/public/shots')
const serverName = { en: 'Production', es: 'Producción' }

/** The applications of that server, and how much of the server each part uses. */
const stacks: Record<string, Record<string, { image: string; load: number; memory: number; port?: string }>> = {
  shop: {
    web: { image: 'ghcr.io/example/shop-web:2.4.1', load: 12, memory: 60, port: '8080:80' },
    api: { image: 'ghcr.io/example/shop-api:2.4.1', load: 25, memory: 140 },
    database: { image: 'postgres:19', load: 8, memory: 210 },
  },
  blog: {
    wordpress: { image: 'wordpress:7', load: 6, memory: 120, port: '8081:80' },
    database: { image: 'mariadb:13', load: 3, memory: 160 },
  },
  status: { monitor: { image: 'louislam/uptime-kuma:2', load: 2, memory: 90, port: '3001:3001' } },
}

const variables = 'DATABASE_PASSWORD=write-yours-here'
const file = [
  'services:',
  '  web:',
  '    image: ghcr.io/example/shop-web:2.4.1',
  '    ports:',
  '      - "8080:80"',
  '    environment:',
  '      API_URL: http://api:3000',
  '    depends_on:',
  '      api:',
  '        condition: service_healthy',
  '',
  '  api:',
  '    image: ghcr.io/example/shop-api:2.4.1',
  '    environment:',
  '      DATABASE_HOST: database',
  '      DATABASE_PASSWORD: $DATABASE_PASSWORD',
  '    healthcheck:',
  '      test: wget -qO- http://localhost:3000/health',
  '      interval: 10s',
  '',
  '  database:',
  '    image: postgres:19',
  '    environment:',
  '      POSTGRES_PASSWORD: $DATABASE_PASSWORD',
  '    volumes:',
  '      - data:/var/lib/postgresql',
  '',
  'volumes:',
  '  data:',
  '',
].join('\n')

/** A Compose file whose services keep some memory, and work a part of each second. */
function working(services: (typeof stacks)[string]): string {
  const lines = ['services:']
  for (const [service, { image, load, memory, port }] of Object.entries(services)) {
    // Two $ are one for the shell: Compose reads the other as a variable.
    const work = [
      `head -c ${memory}m /dev/zero | tail -c ${memory}m | (sleep 1000000; cat) >/dev/null &`,
      `while true; do i=0; while [ $$i -lt ${load * 10_000} ]; do i=$$((i + 1)); done; sleep 1; done`,
    ].join(' ')
    lines.push(`  ${service}:`, `    image: ${image}`, '    init: true', `    command: ["sh", "-c", ${JSON.stringify(work)}]`, '    volumes: ["data:/data"]')
    if (port) {
      lines.push(`    ports: ["${port}"]`)
    }
  }
  return [...lines, 'volumes: {data: {}}', ''].join('\n')
}

/** Writes a picture of the page as WebP, which the browser itself converts. */
async function write(page: Page, name: string): Promise<void> {
  const png = (await page.screenshot({ animations: 'disabled', caret: 'hide' })).toString('base64')
  const blank = await page.context().newPage()
  const webp = await blank.evaluate(async (data) => {
    const image = new Image()
    image.src = `data:image/png;base64,${data}`
    await image.decode()
    const canvas = document.createElement('canvas')
    canvas.width = image.width
    canvas.height = image.height
    canvas.getContext('2d')?.drawImage(image, 0, 0)
    return canvas.toDataURL('image/webp', 0.86).split(',')[1] ?? ''
  }, png)
  await blank.close()
  writeFileSync(path.join(folder, `${name}.webp`), Buffer.from(webp, 'base64'))
}

test('the images of the website', async ({ browser }) => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  test.setTimeout(600_000)
  const run = testName()
  mkdirSync(folder, { recursive: true })
  try {
    const id = await asAdmin(browser, async (request) => {
      const { publicKey } = (await (await request.get('/api/v1/servers/key')).json()) as { publicKey: string }
      await startServer(run, publicKey, 'production')
      await onServer(run, 'until pgrep sshd >/dev/null; do sleep 0.2; done')
      await installDocker(run)
      await onServer(run, 'until docker version >/dev/null 2>&1; do sleep 0.2; done; docker pull -q busybox:stable')
      const images = Object.values(stacks).flatMap((services) => Object.values(services).map(({ image }) => image))
      await onServer(run, images.map((image) => `docker tag busybox:stable ${image}`).join(' && '))

      const added = await request.post('/api/v1/servers', { data: { name: serverName.en, address: serverAddress, port: serverPort, username: 'root' } })
      expect(added.status(), await added.text()).toBe(201)
      const server = ((await added.json()) as { id: number }).id
      for (const [name, services] of Object.entries(stacks)) {
        const made = await request.post(`/api/v1/servers/${server}/stacks`, { data: { name, file: working(services) } })
        expect(made.status(), await made.text()).toBeLessThan(300)
      }
      const running = async () => ((await (await request.get(`/api/v1/servers/${server}/containers`)).json()) as { state: string }[]).filter(({ state }) => state === 'running').length
      await expect.poll(running, { timeout: 60_000 }).toBe(6)
      return server
    })
    const at = `/servers/${id}`

    // The charts of the dashboard start when somebody opens it, so the four stay
    // open while the other images are taken.
    const views = await Promise.all(
      (['en', 'es'] as const).flatMap((locale) =>
        (['light', 'dark'] as const).map(async (theme) => {
          const context = await browser.newContext({
            storageState: adminState,
            baseURL: origin,
            viewport: { width: 1280, height: 800 },
            deviceScaleFactor: 2,
            locale,
            colorScheme: theme,
          })
          // The server is a container of the tests, and the image shows one of a person.
          await context.route(/\/api\/v1\/servers(\/\d+)?$/, async (route) => {
            const answer = await route.fetch()
            const body = (await answer.text())
              .replaceAll(JSON.stringify(serverName.en), JSON.stringify(serverName[locale]))
              .replaceAll(JSON.stringify(serverAddress), '"203.0.113.10"')
              .replaceAll(/"Alpine Linux[^"]*"/g, '"Debian GNU/Linux 13 (trixie)"')
            await route.fulfill({ response: answer, body })
          })
          const dashboard = await context.newPage()
          await dashboard.goto(at)
          await expect(dashboard.getByRole('heading', { level: 1 })).toHaveText(serverName[locale])
          return { locale, theme, context, dashboard }
        }),
      ),
    )
    const opened = Date.now()
    for (const { locale, theme, context } of views) {
      const page = await context.newPage()
      const words = { en, es: spanish.messages }[locale].stacks.form

      await page.goto(`${at}/containers`)
      await expect(page.getByRole('main')).toContainText('shop-web-1')
      await page.waitForTimeout(4_000)
      await write(page, `containers-${locale}-${theme}`)

      await page.goto(`${at}/stacks/_new`)
      await page.getByRole('textbox', { name: words.name, exact: true }).fill('shop')
      await page.getByRole('textbox', { name: words.variables, exact: true }).fill(variables)
      await page.getByRole('textbox', { name: words.file }).fill(file)
      await page.getByRole('heading', { level: 1 }).click()
      await page.waitForTimeout(1_500)
      await write(page, `stack-${locale}-${theme}`)

      await page.goto(`${at}/catalog`)
      await expect(page.getByRole('main')).toContainText('WordPress')
      await write(page, `catalog-${locale}-${theme}`)
      await page.close()
    }
    await views[0]?.dashboard.waitForTimeout(Math.max(0, 130_000 - (Date.now() - opened)))
    for (const { locale, theme, context, dashboard } of views) {
      await write(dashboard, `dashboard-${locale}-${theme}`)
      await context.close()
    }

    // The images that a social network shows with the address of the website.
    const logo = readFileSync(path.resolve(import.meta.dirname, '../public/favicon.svg'), 'utf8').replace('<svg ', '<svg width="52" ')
    for (const locale of ['en', 'es'] as const) {
      const context = await browser.newContext({ viewport: { width: 1200, height: 630 } })
      const page = await context.newPage()
      const shown = readFileSync(path.join(folder, `dashboard-${locale}-light.webp`)).toString('base64')
      await page.setContent(`<style>
        body { margin: 0; height: 630px; overflow: hidden; background: #f8f9fc; color: #14182a; font-family: system-ui, sans-serif }
        header { display: flex; align-items: center; gap: 18px; padding: 52px 64px 0; font-size: 34px; font-weight: 650 }
        h1 { margin: 20px 64px 34px; font-size: 62px; letter-spacing: -.035em; line-height: 1.05 }
        img { display: block; width: 1072px; margin: 0 64px; border: 1px solid #e1e4ea; border-radius: 14px }
      </style><header>${logo}OpenDeploy</header><h1>${texts[locale].hero.title}</h1><img src="data:image/webp;base64,${shown}">`)
      await page.waitForTimeout(300)
      await page.screenshot({ path: path.join(folder, `social-${locale}.png`) })
      await context.close()
    }
  } finally {
    await removeContainers(run)
  }
})
