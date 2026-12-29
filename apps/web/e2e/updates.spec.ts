import { docker, needImage, pushImage, removeContainers, removeStacks, runContainer, runIn, startRegistry, testLabels, testName, type PrivateRegistry } from './docker.ts'
import { api, dockerHost, expect, test } from './support.ts'

// The panel finds that a registry has a newer image, and updates a container and
// a stack with it. The registry is a private one of the run.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
let registry: PrivateRegistry
let repository: string

/** An image with a file that says its version. */
async function build(version: string): Promise<string> {
  const name = `${run}-${version}`
  await runContainer(name)
  await runIn(name, ['sh', '-c', `echo ${version} > /version`])
  const made = await docker('POST', `/commit?container=${name}&repo=${run}&tag=${version}`, { Cmd: ['sleep', '600'], Labels: testLabels })
  expect(made.status).toBe(201)
  await docker('DELETE', `/containers/${name}?force=1`)
  return `${run}:${version}`
}

test.beforeAll(async () => {
  if (dockerHost) {
    await needImage()
    registry = await startRegistry(`${run}-registry`)
    repository = await pushImage(registry, 'team/site', 'stable', await build('one'))
  }
})

test.afterAll(async () => {
  if (dockerHost) {
    await removeContainers(run)
    await removeStacks(run)
    for (const name of [`${repository}:stable`, `${run}:one`, `${run}:two`]) {
      await docker('DELETE', `/images/${name}?force=1`)
    }
  }
})

test('a container and a stack are updated when their image has a newer one', async ({ page }) => {
  test.setTimeout(120_000)
  const main = page.getByRole('main')
  const reference = `${repository}:stable`
  const [web, shop] = [`${run}-web`, `${run}-shop`]
  await page.goto('/images')
  const panel = api(page)
  // An address as localhost is another registry on each server.
  const added = await panel.post('/api/v1/registries', { name: run, server: 1, address: registry.address, username: registry.username, password: registry.password })
  expect(added.status(), await added.text()).toBe(201)
  const created = await panel.post('/api/v1/servers/1/containers', { name: web, image: reference, init: true, env: [{ name: 'KEPT', value: 'yes' }], labels: testLabels })
  expect(created.status(), await created.text()).toBe(201)
  const labels = "labels: {io.opendeploy.test: '1'}"
  const file = `services:\n  site:\n    image: ${reference}\n    init: true\n    ${labels}\nnetworks:\n  default:\n    ${labels}\n`
  expect((await panel.post('/api/v1/servers/1/stacks', { name: shop, file })).status()).toBe(202)
  await page.goto(`/stacks/${shop}`)
  await expect(main.getByText('Running', { exact: true }).first()).toBeVisible({ timeout: 30_000 })

  // Somebody publishes another one. The server still has the one of before.
  await pushImage(registry, 'team/site', 'stable', await build('two'))
  await docker('POST', `/images/${run}:one/tag?repo=${repository}&tag=stable`)
  const versionOf = async (name: string) => /one|two/.exec(await runIn(name, ['cat', '/version']))?.[0]
  expect(await versionOf(web)).toBe('one')

  await page.goto('/images')
  await main.getByRole('link', { name: 'Updates' }).click()
  const row = main.getByRole('listitem').filter({ hasText: reference })
  await expect(row).toContainText('Not checked')

  // The page of the container checks its image, and the one of the stack knows it too.
  await page.goto(`/containers/${web}`)
  await expect(main.getByText('Not checked')).toBeVisible()
  await main.getByRole('button', { name: 'Check for updates' }).click()
  await expect(main.getByText('Update available')).toBeVisible({ timeout: 60_000 })
  await expect(main.getByText(/^Last check: /)).toBeVisible()
  await expect(main.getByRole('button', { name: 'Update', exact: true })).toBeVisible()
  await page.goto(`/stacks/${shop}`)
  await expect(main.getByText('Update available')).toBeVisible()
  await expect(main.getByRole('button', { name: 'Check for updates' })).toBeVisible()

  await page.goto('/images/updates')
  await main.getByRole('button', { name: 'Check now' }).click()
  await expect(row).toContainText('Update available', { timeout: 60_000 })
  await expect(row).toContainText(web)
  await expect(row).toContainText(`${shop}-site-1`)

  // The container, from its card.
  await page.goto('/containers')
  const card = main.getByRole('group', { name: web, exact: true })
  await expect(card.getByText('Update available')).toBeVisible()
  await card.getByRole('button', { name: `Actions for ${web}` }).click()
  await page.getByRole('menuitem', { name: 'Update', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: `Update ${web}?` })
  await dialog.getByRole('button', { name: 'Update', exact: true }).click()
  await expect(dialog).toBeHidden({ timeout: 60_000 })
  await expect(card.getByText('Update available')).toBeHidden()
  expect(await versionOf(web)).toBe('two')
  expect(await runIn(web, ['printenv', 'KEPT'])).toContain('yes')

  // The stack, from the list of the images.
  await page.goto('/images/updates')
  await expect(row).toContainText('Update available')
  await row.getByRole('button', { name: `Update ${shop}` }).click()
  await page.getByRole('dialog', { name: `Update ${shop}?` }).getByRole('button', { name: 'Update', exact: true }).click()
  await expect(main.getByRole('heading', { name: shop, level: 1 })).toBeVisible()
  await expect(async () => {
    expect(await versionOf(`${shop}-site-1`)).toBe('two')
  }).toPass({ timeout: 60_000 })
  await expect(main.getByText('Update available')).toBeHidden({ timeout: 30_000 })
  // In the middle of the update it has no container for a moment.
  await expect(main.getByText(/^Up to date · Last check: /)).toBeVisible({ timeout: 30_000 })
  await page.goto('/images/updates')
  // The container of before uses the old image until the new one was running for a
  // moment. The page finds out by itself.
  await expect(row).toContainText('Up to date', { timeout: 30_000 })
  await expect(row).not.toContainText('previous')
})
