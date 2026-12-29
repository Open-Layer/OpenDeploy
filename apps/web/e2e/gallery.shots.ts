import type { BrowserContext, Page } from '@playwright/test'
import { mkdirSync } from 'node:fs'
import { folder, serverName, write } from './shots.ts'
import { adminState, asAdmin, expect, origin, test } from './support.ts'
import type {
  AlertPage,
  Backup,
  BackupPlace,
  BackupRun,
  Domain,
  HealthCheck,
  ImageUpdate,
  Port,
  Proxy,
  Server,
  ServerOverview,
  StackDetail,
  StackRelease,
  StackRepository,
  StackSummary,
  StackWebhook,
} from '../src/api/schema.ts'
import { texts as english } from '../src/locales/en.ts'
import { texts as spanish } from '../src/locales/es.ts'

// Takes the smaller images of the website, as website.shots.ts takes the others.
// It needs no Docker: the panel shows what this file answers in the place of its
// API, and all of it is invented.

type Locale = 'en' | 'es'

const now = Date.now()
const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString()
const hours = 60
const days = 24 * hours
const gib = 1024 ** 3

const words = {
  en: { second: 'Backups in Berlin', third: 'Tests', daily: 'Every night', stack: 'The shop', weekly: 'The whole server', nas: 'NAS of the office', cloud: 'Storage in the cloud', shop: 'Shop', blog: 'Blog', api: 'API of the shop', database: 'Database', person: 'Ada Admin' },
  es: { second: 'Copias en Berlín', third: 'Pruebas', daily: 'Cada noche', stack: 'La tienda', weekly: 'Todo el servidor', nas: 'NAS de la oficina', cloud: 'Almacenamiento en la nube', shop: 'Tienda', blog: 'Blog', api: 'API de la tienda', database: 'Base de datos', person: 'Ada Admin' },
}

const repository: StackRepository = { account: 1, address: 'https://github.com', automatic: true, branch: 'main', builder: '', file: 'compose.yaml', folder: '', kind: 'github', path: 'example/shop' }

/** What the API says, for each part of its address. */
function answersIn(locale: Locale, real: Server): Record<string, unknown> {
  const t = words[locale]
  const server = (id: number, name: string, address: string, system: string, tags: string[]): Server => ({
    ...real, id, name, address, system, tags, local: id === 1, state: 'connected', engine: 'docker', engineState: 'ready', rootless: false, problem: '', since: ago(9 * days),
    connection: id === 1 ? null : { access: 'key', fingerprint: 'SHA256:invented', port: 22, username: 'root' },
  })
  const servers = [
    server(1, serverName[locale], '', 'Debian GNU/Linux 13 (trixie)', ['web']),
    server(2, t.second, '198.51.100.24', 'Ubuntu 26.04 LTS', ['backups']),
    server(3, t.third, '203.0.113.80', 'Fedora Linux 44', ['tests']),
  ]
  const use = (cores: number, percent: number, memory: number, total: number, disk: number, size: number): ServerOverview['host'] => ({
    at: ago(0), uptimeSeconds: 41 * 86_400, cpu: { cores, percent }, load: { one: 0.6, five: 0.5, fifteen: 0.4 },
    memory: { total: total * gib, used: memory * gib, available: (total - memory) * gib, swapTotal: 0, swapUsed: 0 },
    storage: { total: size * gib, used: disk * gib, available: (size - disk) * gib },
  })
  const overview: ServerOverview[] = [
    { server: servers[0]!, host: use(4, 31, 3.4, 8, 46, 160), counts: { containers: 9, running: 9, problems: 0 } },
    { server: servers[1]!, host: use(2, 4, 0.9, 4, 212, 500), counts: { containers: 2, running: 2, problems: 0 } },
    { server: servers[2]!, host: use(8, 57, 9.8, 16, 88, 240), counts: { containers: 14, running: 12, problems: 1 } },
  ]

  const stack = (name: string, containers: number, minutes: number, from: StackRepository | null = null): StackSummary => ({
    name, containers, running: containers, unhealthy: 0, managed: true, self: false, state: 'deployed', deployedAt: ago(minutes), updatedAt: ago(minutes), repository: from,
  })
  const stacks = [stack('blog', 2, 6 * days), stack('chat', 3, 12 * days), stack('shop', 3, 18, repository), stack('status', 1, 20 * days)]

  const release = (number: number, message: string, hash: string, minutes: number, more: Partial<StackRelease> = {}): StackRelease => ({
    number, branch: 'main', commit: { at: ago(minutes + 2), author: 'ana', hash: hash.padEnd(40, '0'), message }, startedAt: ago(minutes), finishedAt: ago(minutes - 1),
    goesBack: 0, images: [], origin: 'push', problem: null, state: 'deployed', user: t.person, ...more,
  })
  const releases = [
    release(12, 'feat: pay with a card in two steps', '8c1f04b9e', 18),
    release(11, 'fix: show the total with its taxes', 'd27ab1c60', 26 * hours),
    release(10, 'feat: search the products by color', '51e9f3a77', 3 * days, { state: 'failed', problem: { code: 'build.failed', detail: '', field: '', restored: true } }),
    release(9, 'chore: update the dependencies', 'a90c44de2', 5 * days, { origin: 'person' }),
  ]
  const shop: StackDetail = {
    ...stacks[2]!, about: null, members: [], networks: ['shop_default'], volumes: ['shop_data'], repository, release: releases[0]!,
    deployment: { startedAt: ago(18), finishedAt: ago(17), problem: null, release: 12, services: [], state: 'deployed' },
  }

  const webhook: StackWebhook = { address: 'https://panel.example.com/webhooks/invented', created: true, enabled: true, panel: 'https://panel.example.com', problem: '', secret: '' }

  const domain = (id: number, host: string, name: string, service: string, port: number, left: number, more: Partial<Domain> = {}): Domain => ({
    id, host, kind: 'service', stack: name, service, container: '', port, redirect: '', tls: 'automatic', certificateId: 0, problem: '', protected: false,
    createdAt: ago(40 * days), updatedAt: ago(40 * days), certificate: { state: 'valid', issuer: "Let's Encrypt", endsAt: ago(-left * days), detail: '', refused: '' }, ...more,
  })
  const domains = [
    domain(1, 'shop.example.com', 'shop', 'web', 80, 71),
    domain(2, 'www.shop.example.com', '', '', 0, 71, { kind: 'redirect', redirect: 'shop.example.com' }),
    domain(3, 'blog.example.com', 'blog', 'wordpress', 80, 58),
    domain(4, 'status.example.com', 'status', 'monitor', 3001, 83),
    domain(5, 'panel.example.com', '', '', 0, 64, { kind: 'panel' }),
  ]
  const proxy: Proxy = { on: true, state: 'running', version: '2.11.9', address: '', authority: '', authorityRoot: '', httpPort: 80, httpsPort: 443, panel: true, problem: null }

  /** The last time that a clock said that hour, some days before, or the next one with fewer than none. */
  const at = (hour: number, before: number, minute = 0) => {
    const day = new Date(now)
    day.setUTCHours(hour, minute, 0, 0)
    return new Date(day.getTime() - (before + (day.getTime() > now ? 1 : 0)) * 86_400_000).toISOString()
  }
  const sunday = new Date(at(4, 0)).getUTCDay()
  const run = (id: number, backup: number, name: string, kind: BackupRun['kind'], hour: number, before: number, size: number, place: string): BackupRun => ({
    id, backup, backupName: name, kind, action: 'copy', state: 'done', origin: 'schedule', user: '', createdAt: at(hour, before), startedAt: at(hour, before), finishedAt: at(hour, before, 3), detail: '', problem: '', progress: null,
    folder: '', fromGit: [], incomplete: false, kept: true, place: 1, placeName: place, protected: false, sent: size / 40, size, stack: kind === 'stack' ? 'shop' : '', stacks: [], targets: [], volumes: [],
  })
  const plan = (id: number, name: string, kind: Backup['kind'], every: 'day' | 'week', hour: number, places: number[], last: BackupRun): Backup => ({
    id, name, kind, enabled: true, every, schedule: `0 ${hour} * * ${every === 'week' ? 0 : '*'}`, hour, minute: 0, weekday: 0, day: 1, keep: 14, mode: 'versions', places, folder: '', stack: kind === 'stack' ? 'shop' : '', stop: false, volumes: kind === 'volumes' ? ['blog_data', 'blog_files'] : [],
    exclude: [], compress: true, bandwidth: 0, zone: 'UTC', protected: false, nextAt: at(hour, every === 'week' ? sunday - 7 : -1), last, createdAt: ago(60 * days), updatedAt: ago(60 * days),
  })
  const runs = [run(41, 1, t.stack, 'stack', 3, 0, 1.8 * gib, t.nas), run(40, 2, t.daily, 'volumes', 2, 0, 640 * 1024 ** 2, t.cloud), run(39, 3, t.weekly, 'server', 4, sunday, 14.2 * gib, t.nas)]
  const place = (id: number, name: string, kind: BackupPlace['kind'], address: string): BackupPlace => ({
    id, name, kind, address, area: '', createdAt: ago(60 * days), updatedAt: ago(60 * days), fingerprint: '', owners: 'saved', path: '/copies', port: 22, publicKey: '', region: '', server: 0, username: 'copies', flags: [],
  })
  const places = [place(1, t.nas, 'ssh', 'nas.example.com'), place(2, t.cloud, 's3', 'https://s3.example.com')]

  const check = (id: number, name: string, target: string, took: number, month: number, more: Partial<HealthCheck> = {}): HealthCheck => ({
    id, name, target, took, month, day: 100, kind: 'http', enabled: true, every: 60, timeout: 10, tries: 3, status: 200, text: '', anyCertificate: false, private: false, answered: 200, problem: '', state: 'up',
    certificateAt: ago(-70 * days), changedAt: ago(33 * days), checkedAt: ago(0.4), ...more,
  })
  const checks = [
    check(1, t.shop, 'https://shop.example.com', 84, 99.98),
    check(2, t.api, 'https://shop.example.com/api/health', 41, 99.95),
    check(3, t.blog, 'https://blog.example.com', 132, 99.7, { day: 99.6 }),
    check(4, t.database, 'db.example.com:5432', 6, 100, { kind: 'tcp', answered: 0, certificateAt: null }),
  ]

  const update = (image: string, state: ImageUpdate['state'], name: string, service: string): ImageUpdate => ({
    image, state, problem: '', downloaded: false, imageId: `sha256:${name}`, checkedAt: ago(3 * hours),
    containers: [{ id: `${name}-${service}`, name: `${name}-${service}-1`, service, stack: name, outdated: state === 'outdated', self: false }],
  })
  const updates = [
    update('wordpress:7', 'outdated', 'blog', 'wordpress'), update('postgres:19', 'outdated', 'shop', 'database'), update('mariadb:13', 'current', 'blog', 'database'),
    update('louislam/uptime-kuma:2', 'current', 'status', 'monitor'), update('valkey/valkey:9', 'current', 'chat', 'cache'),
  ]

  const listen = (number: number, name: string, service: string, inside: number, more: Partial<Port> = {}): Port => ({
    port: number, containerPort: inside, address: '0.0.0.0', protocol: 'tcp', container: `${name}-${service}-1`, containerId: `${name}-${service}`, stack: name, service, self: false, state: 'in_use', clashesWith: [], ...more,
  })
  const ports = [
    listen(80, 'opendeploy-proxy', '', 80, { container: 'opendeploy-proxy', stack: '' }), listen(443, 'opendeploy-proxy', '', 443, { container: 'opendeploy-proxy', stack: '' }), listen(3001, 'status', 'monitor', 3001),
    listen(5432, 'shop', 'database', 5432, { address: '127.0.0.1' }), listen(8080, 'shop', 'web', 80), listen(8081, 'blog', 'wordpress', 80), listen(9700, 'opendeploy', 'opendeploy', 9700, { self: true }),
  ]

  const alerts: AlertPage = {
    next: 0,
    open: [
      { id: 9, kind: 'server_disk', server: 3, serverName: t.third, subject: '', silencedBy: '', startedAt: ago(34), endedAt: null, facts: { limit: '85', percent: '88', free: '28.8 GiB' } },
      { id: 8, kind: 'container_unhealthy', server: 3, serverName: t.third, subject: 'forge-web-1', silencedBy: '', startedAt: ago(12), endedAt: null, facts: {} },
    ],
    past: [
      { id: 7, kind: 'check_failed', server: 1, serverName: serverName[locale], subject: t.blog, silencedBy: '', startedAt: ago(9 * hours), endedAt: ago(9 * hours - 6), facts: { reason: 'timeout' } },
      { id: 6, kind: 'server_cpu', server: 1, serverName: serverName[locale], subject: '', silencedBy: '', startedAt: ago(2 * days), endedAt: ago(2 * days - 11), facts: { limit: '90', percent: '96', minutes: '5' } },
    ],
  }

  return {
    'servers': servers, 'servers/overview': overview, 'alerts': alerts, 'backup-places': places,
    'servers/1/stacks': stacks, 'servers/1/stacks/shop': shop, 'servers/1/stacks/shop/releases': releases, 'servers/1/stacks/shop/webhook': webhook, 'servers/1/projects': [],
    'servers/1/domains': domains, 'servers/1/proxy': proxy, 'servers/1/certificates': [],
    'servers/1/backups': [plan(1, t.stack, 'stack', 'day', 3, [1, 2], runs[0]!), plan(2, t.daily, 'volumes', 'day', 2, [2], runs[1]!), plan(3, t.weekly, 'server', 'week', 4, [1], runs[2]!)],
    'servers/1/backup-runs': runs, 'servers/1/backup-places': places.map(({ id, kind, name, owners }) => ({ id, kind, name, owners })), 'servers/1/backup-state': { moved: false },
    'servers/1/checks': checks, 'servers/1/updates': updates, 'servers/1/images': [], 'servers/1/ports': ports, 'servers/1/networks': [], 'servers/1/containers': [],
  }
}

/** Answers what the tests invent, and nothing at all for the engine that is not there. */
async function invent(context: BrowserContext, answers: Record<string, unknown>): Promise<void> {
  await context.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url())
    const answer = answers[pathname.split('/api/v1/')[1] ?? '']
    await (answer !== undefined && route.request().method() === 'GET' ? route.fulfill({ json: answer }) : route.fallback())
  })
}

interface Shot {
  name: string
  path: string
  /** What the page has when it is complete. */
  ready: string | RegExp
  phone?: boolean
  before?: (page: Page) => Promise<void>
}

const pages: Shot[] = [
  { name: 'servers', path: '/servers', ready: '198.51.100.24' },
  { name: 'git', path: '/servers/1/stacks/shop/deployments', ready: 'feat: pay with a card' },
  { name: 'domains', path: '/servers/1/domains', ready: 'status.example.com' },
  { name: 'backups', path: '/servers/1/backups', ready: /NAS/ },
  { name: 'checks', path: '/servers/1/checks', ready: 'db.example.com' },
  { name: 'updates', path: '/servers/1/images/updates', ready: 'valkey/valkey:9' },
  { name: 'ports', path: '/servers/1/networks/ports', ready: '8081' },
  {
    name: 'agents',
    path: '/agents',
    ready: 'claude mcp add',
    // The panel of the tests is at an address of this computer.
    before: (page) =>
      page.evaluate((address) => {
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
        while (walker.nextNode()) {
          walker.currentNode.textContent = (walker.currentNode.textContent ?? '').replaceAll(address, 'https://panel.example.com')
        }
      }, origin),
  },
  { name: 'phone-stacks', path: '/servers/1/stacks', ready: 'status', phone: true },
  { name: 'phone-alerts', path: '/alerts', ready: 'forge-web-1', phone: true },
]

test('the gallery of the website', async ({ browser }) => {
  test.setTimeout(300_000)
  mkdirSync(folder, { recursive: true })
  const [real] = await asAdmin(browser, async (request) => (await (await request.get('/api/v1/servers')).json()) as Server[])
  if (!real) {
    throw new Error('the panel has no server')
  }
  await Promise.all(
    (['en', 'es'] as const).flatMap((locale) =>
      (['light', 'dark'] as const).map(async (theme) => {
        for (const phone of [false, true]) {
          const context = await browser.newContext({
            storageState: adminState,
            baseURL: origin,
            viewport: phone ? { width: 390, height: 780 } : { width: 1120, height: 700 },
            deviceScaleFactor: 2,
            locale,
            timezoneId: 'UTC',
            colorScheme: theme,
          })
          await invent(context, answersIn(locale, real))
          const page = await context.newPage()
          for (const shot of pages.filter((one) => (one.phone ?? false) === phone)) {
            await page.goto(shot.path)
            await expect(page.getByRole('main')).toContainText(shot.ready)
            // No page shows an error of what this file forgot.
            await expect(page.getByRole('main')).not.toContainText((locale === 'en' ? english : spanish).problems.unknown ?? '')
            await shot.before?.(page)
            await page.waitForTimeout(600)
            await write(page, `${shot.name}-${locale}-${theme}`, phone ? 780 : 1400)
          }
          await context.close()
        }
      }),
    ),
  )
})
