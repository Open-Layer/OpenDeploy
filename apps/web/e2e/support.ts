import { expect, test as base, type APIRequestContext, type APIResponse, type Browser, type BrowserContext, type Download, type Page } from '@playwright/test'
import { randomBytes } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { text } from 'node:stream/consumers'

// What the end-to-end tests share: where the panel of the run lives, the
// users that the tests create, and a few steps that many tests repeat.
//
// No password is written in the tests. Each run creates its own, for a panel
// that only exists during the run.

/** Two runs with different ports can go at the same time. */
export const port = Number(process.env.ODTEST_PORT ?? 19800)
/** The engine of the browser: the one of Chrome, "firefox", or "webkit", which is the one of Safari. */
export const engine = process.env.ODTEST_BROWSER ?? 'chromium'
/** Only Safari does not keep over plain HTTP the cookie of a panel in localhost. */
export const secure = engine === 'webkit'
export const origin = `${secure ? 'https' : 'http'}://localhost:${port}`

const work = path.resolve(import.meta.dirname, `../test-results/e2e-${port}`)
/** The data directory of the panel of the run. */
export const dataDir = path.join(work, 'data')
/** The session of the first administrator, for the tests that start logged in. */
export const adminState = path.join(work, 'admin-state.json')
const adminFile = path.join(work, 'admin.json')

/**
 * The Docker that the panel of the run uses, as unix:///var/run/docker.sock.
 * It is empty unless the run was asked to use one, on a disposable machine
 * or on a CI runner: some tests create and delete resources in it.
 */
export const dockerHost = process.env.ODTEST_DOCKER_HOST ?? ''
/** Whether the run may delete every unused resource of that Docker. */
export const allowPrune = dockerHost !== '' && process.env.ODTEST_ALLOW_PRUNE === '1'
/** An address where no Docker answers, for the runs without one. */
export const noDockerHost = 'unix:///nonexistent/opendeploy-e2e.sock'

export interface Credentials {
  email: string
  password: string
}

export function newPassword(): string {
  return randomBytes(18).toString('base64url')
}

export function saveAdmin(credentials: Credentials): void {
  mkdirSync(work, { recursive: true })
  writeFileSync(adminFile, JSON.stringify(credentials), { mode: 0o600 })
}

/** The first administrator, which the setup of the run created. */
export function admin(): Credentials {
  return JSON.parse(readFileSync(adminFile, 'utf8')) as Credentials
}

/** A browser without a session. */
export const anonymous = { cookies: [], origins: [] }

/**
 * The tests of the panel fail when a page reports an error that nobody
 * expected, as a script that the content security policy blocked.
 */
export const test = base.extend<{ pageErrors: string[] }>({
  pageErrors: [
    async ({ page }, use) => {
      const errors: string[] = []
      page.on('pageerror', (error) => errors.push(`${error.name}: ${error.message}`))
      page.on('console', (message) => {
        // A request that the API refuses is in the console too, and some
        // tests cause those on purpose.
        if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) {
          errors.push(message.text())
        }
      })
      await use(errors)
      expect(errors, 'the page reported errors').toEqual([])
    },
    { auto: true },
  ],
})

export { expect }

/** What a file that the browser downloaded says. The browser can be on another machine. */
export const textOf = async (file: Download): Promise<string> => text(await file.createReadStream())

/** The half of a session that only the pages of the panel have, and where they keep it. */
const keyHeader = 'OpenDeploy-Session-Key'
const storedKey = 'opendeploy.session-key'

/** Calls the API as the page that is open does, with the two halves of its session. */
export function api(page: Page) {
  const send = async (method: string, path: string, data?: unknown): Promise<APIResponse> => {
    const key = await page.evaluate((name) => localStorage.getItem(name), storedKey)
    return page.request.fetch(path, { method, data, headers: key === null ? {} : { [keyHeader]: key } })
  }
  return {
    get: (path: string) => send('GET', path),
    post: (path: string, data?: unknown) => send('POST', path, data),
    patch: (path: string, data: unknown) => send('PATCH', path, data),
    put: (path: string, data: unknown) => send('PUT', path, data),
    delete: (path: string) => send('DELETE', path),
  }
}

/** What a tool of the agents answers. */
export interface ToolAnswer {
  failed: boolean
  text: string
}

/** Connects an agent with a new token of the user of the page, and returns how it uses a tool. */
export async function newAgent(page: Page, token: { name: string; scope: 'viewer' | 'operator' | 'sandboxes' | 'all' }) {
  const created = await api(page).post('/api/v1/account/tokens', token)
  expect(created.status(), await created.text()).toBe(201)
  const { text: key } = (await created.json()) as { text: string }
  const use = async (name: string, args: object = {}): Promise<ToolAnswer> => {
    const answer = await page.request.post(`${origin}/mcp`, {
      headers: { Authorization: `Bearer ${key}`, 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } },
      // The first time, the server downloads the image that reads a volume.
      timeout: 120_000,
    })
    expect(answer.status(), name).toBe(200)
    // A tool that takes long answers with a stream, whose last event is the result.
    const body = await answer.text()
    const last = body.startsWith('{') ? body : (body.split('\n').findLast((line) => line.startsWith('data: {')) ?? '').slice('data: '.length)
    const { result } = JSON.parse(last) as { result: { isError?: boolean; content: { text: string }[] } }
    return { failed: result.isError === true, text: result.content.map(({ text }) => text).join('') }
  }
  return {
    use,
    /** Uses a tool that has to work, and returns what it says. */
    done: async (name: string, args: object = {}): Promise<string> => {
      const { failed, text } = await use(name, args)
      expect(failed, `${name}: ${text}`).toBe(false)
      return text
    },
    /** Uses a tool that the panel has to refuse, for a reason. */
    refused: async (name: string, args: object, why: string): Promise<void> => {
      const { failed, text } = await use(name, args)
      expect(text, name).toContain(why)
      expect(failed, name).toBe(true)
    },
  }
}

/** Runs something with the API, as the first administrator. */
export async function asAdmin<T>(browser: Browser, run: (request: APIRequestContext) => Promise<T>): Promise<T> {
  const state = JSON.parse(readFileSync(adminState, 'utf8')) as { origins: { localStorage: { name: string; value: string }[] }[] }
  const key = state.origins.flatMap((saved) => saved.localStorage).find((item) => item.name === storedKey)?.value ?? ''
  const context = await browser.newContext({ storageState: adminState, baseURL: origin, extraHTTPHeaders: { [keyHeader]: key } })
  try {
    return await run(context.request)
  } finally {
    await context.close()
  }
}

/** Shows the variables of the form of a stack, which are hidden at first. */
export async function showVariables(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'Show the variables' }).click()
}

/** Opens another browser without a session, as another person would. */
export function newVisitor(browser: Browser): Promise<BrowserContext> {
  return browser.newContext({ storageState: anonymous, baseURL: origin, locale: 'en-US', colorScheme: 'light' })
}

/**
 * Creates a user through the API, as the administrator.
 *
 * When a test fails, the run starts again the preparation of its file. So
 * this also works when the user exists: it gets a new password and its role,
 * and it is enabled again.
 */
export async function createUser(request: APIRequestContext, name: string, role: 'admin' | 'operator' | 'viewer'): Promise<Credentials & { id: number }> {
  const email = `${name}@example.com`
  const password = newPassword()
  // The first server is the one of the panel.
  const access = { admin: role === 'admin', roles: role === 'admin' ? [] : [{ server: 1, role }] }
  const created = await request.post('/api/v1/users', { data: { email, password, ...access } })
  if (created.status() === 201) {
    const user = (await created.json()) as { id: number }
    return { id: user.id, email, password }
  }
  expect(created.status(), await created.text()).toBe(409)

  const users = (await (await request.get('/api/v1/users')).json()) as { id: number; email: string }[]
  const existing = users.find((user) => user.email === email)
  expect(existing, `the user ${email}`).toBeDefined()
  const id = existing!.id
  expect((await request.post(`/api/v1/users/${id}/password`, { data: { password } })).status()).toBe(204)
  expect((await request.patch(`/api/v1/users/${id}`, { data: { ...access, disabled: false, displayName: '' } })).status()).toBe(200)
  expect((await request.patch(`/api/v1/users/${id}`, { data: {} })).status()).toBe(200)
  return { id, email, password }
}

/** Logs in through the page of the panel. */
export async function logIn(page: Page, credentials: Credentials): Promise<void> {
  await page.goto('/')
  await page.getByLabel('Email').fill(credentials.email)
  await page.getByLabel('Password', { exact: true }).fill(credentials.password)
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
}
