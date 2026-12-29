import { expect, test } from './support.ts'

// The pods of a server with Podman. The answers of the engine are of the test, so
// it needs none: internal/docker has the tests with a real Podman.

const created = '2026-12-28T10:00:00Z'

interface Pod {
  id: string
  name: string
  state: string
  self: boolean
  containers: { id: string; name: string; state: string }[]
}

function pod(name: string, state: string, more: Partial<Pod> = {}) {
  return {
    id: name, name, state, created, self: false, networks: ['podman'],
    ports: [{ hostIp: '127.0.0.1', hostPort: 8080, containerPort: 80, protocol: 'tcp' }],
    containers: [{ id: `${name}-1`, name: `${name}-web`, state: state === 'running' ? 'running' : 'exited' }],
    ...more,
  }
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/v1/servers', async (route) => {
    const answer = await route.fetch()
    const servers = (await answer.json()) as Record<string, unknown>[]
    await route.fulfill({ response: answer, json: servers.map((server) => ({ ...server, state: 'connected', engineState: 'ready', engine: 'podman' })) })
  })
})

// A page that closes can leave a question without its answer.
test.afterEach(({ page }) => page.unrouteAll({ behavior: 'ignoreErrors' }))

test('the pods are in the menu of a server with Podman, and they start, stop and go away', async ({ page }) => {
  let pods = [pod('shop', 'running'), pod('blog', 'exited'), pod('panel', 'running', { self: true })]
  const asked: string[] = []
  await page.route('**/api/v1/servers/1/pods**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    if (request.method() === 'GET') {
      await route.fulfill({ json: pods })
      return
    }
    const [, name, action] = /pods\/([^/]+)\/?(.*)$/.exec(url.pathname) ?? []
    asked.push(`${request.method()} ${name} ${action}${url.search}`)
    pods = request.method() === 'DELETE' ? pods.filter((one) => one.name !== name) : pods.map((one) => (one.name === name ? pod(one.name, action === 'stop' ? 'exited' : 'running') : one))
    await route.fulfill({ status: 204 })
  })

  await page.goto('/')
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Pods' }).click()
  await expect(page.getByRole('heading', { name: 'Pods', level: 1 })).toBeVisible()

  const shop = page.getByRole('group', { name: 'shop' })
  await expect(shop).toContainText('127.0.0.1:8080 → 80/tcp')
  await expect(shop.getByRole('link', { name: 'shop-web' })).toHaveAttribute('href', '/containers/shop-web')
  await shop.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText('shop stopped.')).toBeVisible()
  await expect(shop.getByRole('button', { name: 'Start' })).toBeVisible()

  // The pod of the panel is only to look at.
  const own = page.getByRole('group', { name: 'panel' })
  await expect(own).toContainText('This panel')
  await expect(own.getByRole('button')).toHaveCount(0)

  // One that runs says so before it goes, with what goes with it.
  const blog = page.getByRole('group', { name: 'blog' })
  await blog.getByRole('button', { name: 'Start' }).click()
  await expect(blog.getByRole('button', { name: 'Restart' })).toBeVisible()
  await blog.getByRole('button', { name: 'Actions for blog' }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  const dialog = page.getByRole('dialog', { name: 'Delete blog?' })
  await expect(dialog).toContainText('Its containers are deleted too: blog-web.')
  await expect(dialog).toContainText('It is running, and it stops now.')
  await dialog.getByRole('button', { name: 'Delete the pod' }).click()
  await expect(blog).toBeHidden()
  expect(asked).toEqual(['POST shop stop', 'POST blog start', 'DELETE blog ?force=true'])
})

test('a page about pods fits in the screen, and says what to do without them', async ({ page }) => {
  const long = 'a-long-name-'.repeat(8)
  let pods = [pod(long, 'degraded')]
  await page.route('**/api/v1/servers/1/pods', (route) => route.fulfill({ json: pods }))
  await page.setViewportSize({ width: 320, height: 640 })
  await page.goto('/pods')
  await expect(page.getByRole('group', { name: long })).toContainText('Only some run')
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  pods = []
  await page.reload()
  await expect(page.getByRole('heading', { name: 'There are no pods' })).toBeVisible()
})
