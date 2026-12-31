import type { Page } from '@playwright/test'
import { image, removeContainers, testName } from './docker.ts'
import { askPanel, asPodmanUser, installPanel, panelImage, podmanUser, startPodman, waitForPanel } from './podman.ts'
import { serverAddress, serverPort } from './server.ts'
import { asAdmin, dockerHost, expect, newPassword, test } from './support.ts'

// A server with a real Podman, which runs as a user that is not root.

const sections = (page: Page) => page.getByRole('navigation', { name: 'Sections' })
const groupOf = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

test.describe('with a server that has Podman', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  test.describe.configure({ mode: 'serial', timeout: 120_000 })
  const run = testName()
  const second = `${run}-podman`
  const stack = `${run}-shop`
  let id = 0

  test.afterAll(async ({ browser }) => {
    await asAdmin(browser, async (request) => {
      for (const server of (await (await request.get('/api/v1/servers')).json()) as { id: number; local: boolean }[]) {
        if (!server.local) {
          await request.delete(`/api/v1/servers/${server.id}?force=true`)
        }
      }
    })
    await removeContainers(run)
  })

  test('says that it runs without root, and its pages are about Podman', async ({ page }) => {
    await page.goto('/servers')
    await page.getByRole('button', { name: 'Add a server' }).click()
    const form = page.getByRole('dialog', { name: 'Add a server' })
    await startPodman(second, (await form.getByText(/^ssh-ed25519 /).textContent()) ?? '')
    await form.getByLabel('Name').fill('Forge')
    await form.getByLabel('Address').fill(serverAddress)
    await form.getByLabel('Port').fill(String(serverPort))
    await form.getByLabel('SSH user').fill(podmanUser)
    await form.getByRole('button', { name: 'Test the connection' }).click()
    await expect(form.getByRole('status')).toContainText(/Debian GNU\/Linux 13.*\s+Podman \d+\.\d+\.\d+\s+without root/, { timeout: 20_000 })
    await form.getByRole('button', { name: 'Add the server' }).click()
    await expect(page.getByText('The server Forge was added.')).toBeVisible()

    await groupOf(page, 'Forge').getByRole('link', { name: 'Forge' }).click()
    await expect(page.getByRole('region', { name: 'Podman' })).toBeVisible()
    id = Number(/\d+$/.exec(page.url())?.[0])
    await sections(page).getByRole('link', { name: 'System' }).click()
    await expect(groupOf(page, 'Podman')).toContainText('It runs without root')
    await expect(page.getByRole('main')).not.toContainText('Docker')
  })

  test('runs a stack, with its logs, its use and its terminal', async ({ page }) => {
    await page.goto(`/servers/${id}/stacks/_new`)
    await page.getByRole('textbox', { name: 'Name', exact: true }).fill(stack)
    await page.getByRole('textbox', { name: 'Compose file' }).fill(`services:
  web:
    image: ${image}
    command: sh -c 'echo "hello from podman"; touch /data/up; exec httpd -f -p 80 -h /etc'
    init: true
    ports: ["8080:80"]
    volumes: ["data:/data"]
    healthcheck: {test: test -e /data/up, interval: 1s, retries: 30}
  last:
    image: ${image}
    command: sleep 600
    init: true
    depends_on: {web: {condition: service_healthy}}
volumes: {data: {}}
`)
    await page.getByRole('main').getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(groupOf(page, 'Last deployment')).toContainText('Deployed', { timeout: 60_000 })
    expect((await asPodmanUser(second, 'podman ps --format {{.Names}}')).split(/\s+/).filter(Boolean).sort()).toEqual([`${stack}-last-1`, `${stack}-web-1`])

    await page.goto(`/servers/${id}/containers/${stack}-web-1/logs`)
    await expect(page.getByRole('log')).toContainText('hello from podman')
    await page.goto(`/servers/${id}/containers/${stack}-web-1/stats`)
    // The first one is of now. The one of the history comes after a minute.
    await expect(groupOf(page, 'Memory').first()).toContainText(/\d+(\.\d+)? [KMG]iB/, { timeout: 20_000 })
  })

  test('shows a pod that somebody created there, and controls it', async ({ page }) => {
    const pod = `${run}-pod`
    await page.goto(`/servers/${id}/pods`)
    await expect(page.getByRole('heading', { name: 'There are no pods' })).toBeVisible()
    await asPodmanUser(second, `podman pod create --name ${pod} --publish 127.0.0.1:18080:80 && podman run --detach --pod ${pod} --name ${pod}-web --init ${image} sleep 600`)
    // The page finds it without help.
    const card = groupOf(page, pod)
    await expect(card).toContainText('127.0.0.1:18080 → 80/tcp', { timeout: 20_000 })
    await expect(card).toContainText('Running')

    await card.getByRole('link', { name: `${pod}-web` }).click()
    await expect(page.getByRole('main')).toContainText(`This container is part of the pod ${pod}.`)
    await page.goBack()

    await card.getByRole('button', { name: 'Stop' }).click()
    await expect(page.getByText(`${pod} stopped.`)).toBeVisible({ timeout: 30_000 })
    await expect(card.getByRole('button', { name: 'Start' })).toBeVisible()
    await card.getByRole('button', { name: `Actions for ${pod}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Delete the pod' }).click()
    await expect(page.getByRole('heading', { name: 'There are no pods' })).toBeVisible({ timeout: 20_000 })
    expect(await asPodmanUser(second, 'podman pod ps --format {{.Name}}')).not.toContain(pod)
  })

  test('can have the panel itself', async () => {
    test.skip(panelImage === '', 'needs an image of the panel: ODTEST_PANEL_IMAGE, in that Docker')
    await installPanel(second)
    const created = await askPanel<{ key: string }>(second, 'POST', '/setup', {}, { email: 'ana@example.com', password: newPassword() })
    const session = { Cookie: /^set-cookie: ([^;\s]+)/im.exec(created.text)?.[1] ?? '', 'OpenDeploy-Session-Key': created.body.key }
    const { body: engine } = await askPanel<{ engine: string; rootless: boolean }>(second, 'GET', '/servers/1/system/info', session)
    expect(engine).toMatchObject({ engine: 'podman', rootless: true })
    // It knows which one is its own, and nobody stops it from the panel.
    const { body: containers } = await askPanel<{ id: string; name: string; self: boolean }[]>(second, 'GET', '/servers/1/containers', session)
    expect(containers.filter((item) => item.self).map((item) => item.name)).toEqual(['opendeploy'])
    const { body: refused } = await askPanel(second, 'POST', '/servers/1/containers/opendeploy/stop', session)
    expect(refused).toMatchObject({ code: 'container.is_panel' })
    // Its data is there after another start, and after a backup.
    await asPodmanUser(second, 'systemctl --user restart opendeploy')
    await waitForPanel(second)
    const isNew = async () => (await askPanel<{ setupRequired: boolean }>(second, 'GET', '/status')).body.setupRequired
    expect(await isNew()).toBe(false)
    await asPodmanUser(second, 'systemctl --user stop opendeploy && (umask 077 && podman volume export opendeploy_data > opendeploy-backup.tar)')
    await asPodmanUser(second, 'podman volume rm opendeploy_data && systemctl --user start opendeploy')
    await waitForPanel(second)
    expect(await isNew()).toBe(true)
    await asPodmanUser(second, 'systemctl --user stop opendeploy && podman volume rm opendeploy_data && podman volume create opendeploy_data && podman volume import opendeploy_data opendeploy-backup.tar && systemctl --user start opendeploy')
    await waitForPanel(second)
    expect(await isNew()).toBe(false)
    expect(await asPodmanUser(second, 'podman exec opendeploy /opendeploy admin reset-password ana@example.com >/dev/null && echo changed')).toContain('changed')
  })
})
