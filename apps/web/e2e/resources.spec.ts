import { docker, forgetCopier, image, needImage, removeContainers, runContainer, testLabels, testName } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, test, textOf, type Credentials } from './support.ts'

// The images, the volumes and the networks, against a real Docker.

test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
const started = Math.floor(Date.now() / 1000)

test.beforeAll(async () => {
  if (dockerHost) {
    await needImage()
  }
})

test.afterAll(async () => {
  if (dockerHost) {
    await removeContainers(run)
    await docker('DELETE', `/images/${run}:one`)
    await docker('DELETE', `/images/${run}:two`)
    await docker('DELETE', `/volumes/${run}-data?force=1`)
    await docker('DELETE', `/networks/${run}-net`)
    await docker('DELETE', `/volumes/${run}-files?force=1`)
    await forgetCopier(started)
  }
})

test('an image is downloaded, described, named and deleted', async ({ page }) => {
  test.slow()
  await page.goto('/images')
  await page.getByRole('button', { name: 'Download an image' }).click()
  let dialog = page.getByRole('dialog', { name: 'Download an image' })
  await dialog.getByLabel('Name of the image').fill('opendeploy-test/does-not-exist:1')
  await dialog.getByRole('button', { name: 'Download', exact: true }).click()
  // Docker says why better than the panel. The answer comes from Docker Hub.
  await expect(dialog.getByRole('alert')).toContainText('This image does not exist, or it needs a registry with credentials.', { timeout: 60_000 })
  await expect(dialog.getByRole('alert')).toContainText('opendeploy-test/does-not-exist')
  await dialog.getByLabel('Name of the image').fill(image)
  await dialog.getByRole('button', { name: 'Download', exact: true }).click()
  await expect(dialog).toBeHidden({ timeout: 60_000 })
  await expect(page.getByText(`The image ${image} is in the server.`)).toBeVisible()

  const card = page.getByRole('group', { name: image, exact: true })
  await card.getByRole('button', { name: image, exact: true }).click()
  dialog = page.getByRole('dialog', { name: image })
  await expect(dialog).toContainText('linux/amd64')
  await expect(dialog.getByText('PATH', { exact: true })).toBeVisible()
  await expect(dialog.getByRole('heading', { name: /^\d+ layers?$/ })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()

  // Two more names, and then only one of them goes.
  for (const tag of ['one', 'two']) {
    await card.getByRole('button', { name: `Actions for ${image}` }).click()
    await page.getByRole('menuitem', { name: 'Add a name' }).click()
    dialog = page.getByRole('dialog', { name: `Another name for ${image}` })
    await dialog.getByLabel('New name').fill(`${run}:${tag}`)
    await dialog.getByRole('button', { name: 'Add the name' }).click()
    await expect(dialog).toBeHidden()
    await expect(card.getByText(`${run}:${tag}`)).toBeVisible()
  }
  await card.getByRole('button', { name: `Actions for ${image}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  dialog = page.getByRole('dialog', { name: `Delete ${image}?` })
  await dialog.getByLabel('What to delete').selectOption({ label: `Only the name ${run}:one` })
  await dialog.getByRole('button', { name: 'Delete the name' }).click()
  await expect(dialog).toBeHidden()
  await expect(card.getByText(`${run}:one`)).toHaveCount(0)
  await expect(card.getByText(`${run}:two`)).toBeVisible()
  expect((await docker('GET', `/images/${run}:one/json`)).status).toBe(404)
  expect((await docker('GET', `/images/${run}:two/json`)).status).toBe(200)
})

test('a volume is created, used and deleted', async ({ page }) => {
  const name = `${run}-data`
  await page.goto('/volumes')
  await page.getByRole('button', { name: 'New volume' }).click()
  let dialog = page.getByRole('dialog', { name: 'New volume' })
  await dialog.getByLabel('Name', { exact: true }).fill('not a name')
  await dialog.getByRole('button', { name: 'Create the volume' }).click()
  await expect(dialog.getByText('Use letters, digits, dots, dashes and underscores.')).toBeVisible()
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  await dialog.getByRole('button', { name: 'Create the volume' }).click()
  await expect(dialog).toBeHidden()

  const card = page.getByRole('group', { name, exact: true })
  await expect(card).toContainText('No container uses it')
  await runContainer(`${run}-user`, { binds: [`${name}:/data`], command: ['sh', '-c', 'dd if=/dev/zero of=/data/file bs=1024 count=2048; exec sleep 600'] })
  // The page learns it by itself.
  await expect(card.getByRole('link', { name: `${run}-user` })).toBeVisible()

  // Docker does not delete it while a container uses it, and says so.
  await card.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
  await expect(dialog).toContainText(`It is the one of: ${run}-user.`)
  await dialog.getByRole('button', { name: 'Delete the volume' }).click()
  await expect(dialog.getByRole('alert')).toContainText('volume is in use')
  await dialog.getByRole('button', { name: 'Cancel' }).click()

  await removeContainers(`${run}-user`)
  await expect(card).toContainText('No container uses it')
  await expect(card).toContainText('2 MiB')
  await card.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await expect(dialog).toContainText('All its data is deleted.')
  await dialog.getByRole('button', { name: 'Delete the volume' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toBeHidden()
})

test('the files of a volume are explored, read and downloaded', async ({ page }) => {
  // The first time, the server builds the image that reads them.
  test.slow()
  const name = `${run}-files`
  const maker = `${run}-maker`
  await docker('POST', '/volumes/create', { Name: name, Labels: testLabels })
  await runContainer(maker, {
    binds: [`${name}:/data`],
    command: ['sh', '-c', 'mkdir -p "/data/my site/empty"; echo "<h1>hello</h1>" > "/data/my site/index.html"; head -c 3000 /dev/zero > /data/image; ln -s /etc/passwd /data/link; exec sleep 600'],
  })
  await page.goto('/volumes')
  await page.getByRole('group', { name, exact: true }).getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Browse the files' }).click()
  const dialog = page.getByRole('dialog', { name })
  const files = dialog.getByRole('list', { name: 'Files' }).getByRole('listitem')
  await expect(files).toHaveText([/^my site/, /^image/, /^link → \/etc\/passwd/], { timeout: 90_000 })
  // A link can go to anywhere, so it says where and does not open.
  await expect(files.nth(2).getByRole('button')).toHaveCount(0)

  await files.nth(0).getByRole('button', { name: 'my site' }).click()
  await expect(files).toHaveText([/^empty/, /^index\.html/])
  await files.nth(1).getByRole('button', { name: 'index.html', exact: true }).click()
  await expect(dialog.getByText('<h1>hello</h1>')).toBeVisible()
  const waiting = page.waitForEvent('download')
  await dialog.getByRole('button', { name: 'Download', exact: true }).click()
  const file = await waiting
  expect(file.suggestedFilename()).toBe('index.html')
  expect(await textOf(file)).toBe('<h1>hello</h1>\n')

  const where = dialog.getByRole('navigation', { name: 'Current folder' })
  await where.getByRole('button', { name: 'my site' }).click()
  await files.nth(0).getByRole('button', { name: 'empty' }).click()
  await expect(dialog.getByText('This folder is empty.')).toBeVisible()
  await where.getByRole('button', { name: 'Volume' }).click()
  await files.nth(1).getByRole('button', { name: 'image', exact: true }).click()
  await expect(dialog.getByText('This file is not text.')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()

  // The audit log says who read each file.
  const log = await (await api(page).get('/api/v1/audit?action=volumes.download')).text()
  expect(log).toContain('/my site/index.html')
  await removeContainers(maker)
  await docker('DELETE', `/volumes/${name}?force=1`)
})

test('a network is created, and containers join it and leave it', async ({ page }) => {
  const name = `${run}-net`
  await runContainer(`${run}-member`)
  await page.goto('/networks')
  await expect(page.getByRole('group', { name: 'bridge', exact: true }).getByText('Of Docker')).toBeVisible()
  await page.getByRole('button', { name: 'New network' }).click()
  let dialog = page.getByRole('dialog', { name: 'New network' })
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  await dialog.getByLabel('Range of addresses').fill('10.214.0.0')
  await dialog.getByRole('button', { name: 'Create the network' }).click()
  await expect(dialog.getByText('Write a range, as 172.28.0.0/16.')).toBeVisible()
  await dialog.getByLabel('Range of addresses').fill('10.214.9.0/24')
  await dialog.getByLabel('Without a way out').check()
  await dialog.getByRole('button', { name: 'Create the network' }).click()
  await expect(dialog).toBeHidden()

  const card = page.getByRole('group', { name, exact: true })
  await expect(card).toContainText('10.214.9.0/24')
  await expect(card).toContainText('No way out')
  await card.getByRole('button', { name, exact: true }).click()
  dialog = page.getByRole('dialog', { name })
  await expect(dialog).toContainText('No container is in this network.')
  await dialog.getByLabel('Container', { exact: true }).selectOption(`${run}-member`)
  await dialog.getByLabel('Another name in it').fill('store')
  await dialog.getByRole('button', { name: 'Connect', exact: true }).click()
  await expect(dialog.getByRole('listitem').filter({ hasText: `${run}-member` })).toContainText(/10\.214\.9\.\d+/)
  const inside = await docker<{ Containers: Record<string, unknown> }>('GET', `/networks/${name}`)
  expect(Object.keys(inside.body.Containers)).toHaveLength(1)

  await dialog.getByRole('button', { name: `Disconnect ${run}-member` }).click()
  await expect(dialog).toContainText('No container is in this network.')
  await page.keyboard.press('Escape')
  await card.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  dialog = page.getByRole('dialog', { name: `Delete ${name}?` })
  await dialog.getByRole('button', { name: 'Delete the network' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toBeHidden()
})

test('the ports in use say which containers cannot run at the same time', async ({ page }) => {
  // The first one takes a port that the engine chooses, and the second one asks for the same one.
  const first = `${run}-port-a`
  const second = `${run}-port-b`
  const create = (name: string, port: string) =>
    docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
      Image: image, Cmd: ['sleep', '600'], Labels: testLabels, ExposedPorts: { '80/tcp': {} }, HostConfig: { PortBindings: { '80/tcp': [{ HostIp: '127.0.0.1', HostPort: port }] } },
    })
  await create(first, '')
  try {
    await docker('POST', `/containers/${first}/start`)
    const inside = await docker<{ NetworkSettings: { Ports: Record<string, { HostPort: string }[]> } }>('GET', `/containers/${first}/json`)
    const port = inside.body.NetworkSettings.Ports['80/tcp']![0]!.HostPort
    await create(second, port)

    await page.goto('/networks')
    await page.getByRole('link', { name: 'Ports in use' }).click()
    await page.getByRole('searchbox').fill(port)
    const used = page.getByRole('row').filter({ hasText: `Conflict with ${second}` })
    await expect(used).toContainText('127.0.0.1')
    await expect(used).not.toContainText('Reserved')
    await expect(page.getByRole('row').filter({ hasText: `Conflict with ${first}` })).toContainText('Reserved')
    // The page follows what happens in the server.
    await docker('DELETE', `/containers/${second}?force=1`)
    await expect(used).toBeHidden()
    await expect(page.getByRole('row').filter({ hasText: first })).toBeVisible()
    await expect(page.getByText(/^\d+ ports? with a conflict$/)).toBeHidden()
  } finally {
    await docker('DELETE', `/containers/${first}?force=1`)
    await docker('DELETE', `/containers/${second}?force=1`)
  }
})

test.describe('a viewer', () => {
  test.use({ storageState: anonymous })
  let viewer: Credentials
  const volume = `${run}-look`

  test.beforeAll(async ({ browser }) => {
    viewer = await asAdmin(browser, (request) => createUser(request, 'viewer.e2e', 'viewer'))
    await docker('POST', '/volumes/create', { Name: volume, Labels: testLabels })
  })
  test.afterAll(async () => {
    await docker('DELETE', `/volumes/${volume}?force=1`)
  })

  test('looks at the resources and changes nothing', async ({ page }) => {
    await logIn(page, viewer)
    for (const [path, name, action] of [
      ['/images', image, 'Download an image'],
      ['/volumes', volume, 'New volume'],
      ['/networks', 'bridge', 'New network'],
    ] as const) {
      await page.goto(path)
      const card = page.getByRole('group', { name, exact: true })
      await expect(card).toBeVisible()
      await expect(page.getByRole('button', { name: action })).toHaveCount(0)
      await card.getByRole('button', { name: `Actions for ${name}` }).click()
      await expect(page.getByRole('menuitem')).toHaveText(['Inspect'])
    }
    expect((await api(page).delete(`/api/v1/servers/1/volumes/${volume}`)).status()).toBe(403)
    expect((await api(page).post('/api/v1/servers/1/networks', { name: `${run}-no` })).status()).toBe(403)
    expect((await api(page).post('/api/v1/servers/1/images/pull', { image })).status()).toBe(403)
  })
})
