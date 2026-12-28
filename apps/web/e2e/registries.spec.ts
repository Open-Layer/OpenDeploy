import { docker, needImage, publishImage, removeContainers, startRegistry, testName, type PrivateRegistry } from './docker.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, newPassword, test, type Credentials } from './support.ts'

const run = testName()

test('a registry is added, changed and deleted', async ({ page }) => {
  await page.goto('/registries')
  await expect(page.getByRole('heading', { name: 'Docker Hub works without adding anything' })).toBeVisible()
  await page.getByRole('button', { name: 'Add a registry' }).click()
  let dialog = page.getByRole('dialog', { name: 'Add a registry' })
  // The name follows the registry until somebody writes another one.
  await expect(dialog.getByLabel('Name in the panel')).toHaveValue('Docker Hub')
  await dialog.getByLabel('Registry', { exact: true }).selectOption('GitHub')
  await expect(dialog.getByLabel('Name in the panel')).toHaveValue('GitHub')
  await dialog.getByLabel('Registry', { exact: true }).selectOption('Another one')
  await dialog.getByLabel('Address').fill('not an address')
  await dialog.getByLabel('Name in the panel').fill(`Team ${run}`)
  await dialog.getByLabel('Username').fill('ana')
  await dialog.getByRole('button', { name: 'Add the registry' }).click()
  await expect(dialog.getByText('Write a host, as ghcr.io or registry.example.com:5000.')).toBeVisible()
  await expect(dialog.getByText('Write a password.')).toBeVisible()
  await dialog.getByLabel('Address').fill('https://Registry.Example.com:5000/')
  await dialog.getByLabel('Password or token').fill(newPassword())
  await dialog.getByRole('button', { name: 'Add the registry' }).click()
  await expect(dialog).toBeHidden()

  const card = page.getByRole('group', { name: `Team ${run}` })
  await expect(card).toContainText('registry.example.com:5000')
  await expect(card).toContainText('With the user ana')

  // Another address needs the password again, so it cannot go to another server.
  await card.getByRole('button', { name: `Actions for Team ${run}` }).click()
  await page.getByRole('menuitem', { name: 'Edit' }).click()
  dialog = page.getByRole('dialog', { name: `Edit Team ${run}` })
  await expect(dialog.getByLabel('Password or token')).toHaveValue('')
  await dialog.getByLabel('Address').fill('other.example.com')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog.getByText('Write a password.')).toBeVisible()
  await dialog.getByLabel('Address').fill('registry.example.com:5000')
  await dialog.getByLabel('Username').fill('ana.p')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toContainText('With the user ana.p')

  await card.getByRole('button', { name: `Actions for Team ${run}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await page.getByRole('dialog', { name: `Delete Team ${run}?` }).getByRole('button', { name: 'Delete the registry' }).click()
  await expect(card).toBeHidden()
})

test.describe('a private registry', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  let registry: PrivateRegistry
  let repository: string

  test.beforeAll(async () => {
    if (dockerHost) {
      await needImage()
      registry = await startRegistry(`${run}-registry`)
      repository = await publishImage(registry, 'team/site', 'one')
    }
  })
  test.afterAll(async () => {
    if (dockerHost) {
      await removeContainers(run)
      await docker('DELETE', `/images/${repository}:one`)
    }
  })

  test('its images can only be downloaded with its credentials', async ({ page }) => {
    const pull = async () => {
      await page.goto('/images')
      await page.getByRole('button', { name: 'Download an image' }).click()
      const dialog = page.getByRole('dialog', { name: 'Download an image' })
      await dialog.getByLabel('Name of the image').fill(`${repository}:one`)
      await dialog.getByRole('button', { name: 'Download', exact: true }).click()
      return dialog
    }
    await expect((await pull()).getByRole('alert')).toContainText('it needs a registry with credentials')

    await page.goto('/registries')
    await page.getByRole('button', { name: 'Add a registry' }).click()
    const dialog = page.getByRole('dialog', { name: 'Add a registry' })
    await dialog.getByLabel('Registry', { exact: true }).selectOption('Another one')
    await dialog.getByLabel('Address').fill(registry.address)
    await dialog.getByLabel('Name in the panel').fill('Private')
    const check = dialog.getByRole('button', { name: 'Try the connection' })
    await check.click()
    await expect(dialog.getByRole('alert')).toContainText('This registry needs a username and a password.')
    await dialog.getByLabel('Username').fill(registry.username)
    await dialog.getByLabel('Password or token').fill('not the password')
    await check.click()
    await expect(dialog.getByRole('alert')).toContainText('The registry does not accept this username and password.')
    await dialog.getByLabel('Password or token').fill(registry.password)
    await check.click()
    await expect(dialog.getByText('The registry accepts the connection')).toBeVisible()
    await dialog.getByRole('button', { name: 'Add the registry' }).click()
    await expect(dialog).toBeHidden()

    // The card tries it with the stored password.
    const card = page.getByRole('group', { name: 'Private', exact: true })
    await card.getByRole('button', { name: 'Actions for Private' }).click()
    await page.getByRole('menuitem', { name: 'Try the connection' }).click()
    await expect(card.getByText('The registry accepts the connection')).toBeVisible()

    await expect(await pull()).toBeHidden()
    await expect(page.getByRole('listitem').getByText(`${repository}:one`, { exact: true })).toBeVisible()
    expect((await docker('GET', `/images/${repository}:one/json`)).status).toBe(200)
  })
})

test.describe('an operator', () => {
  test.use({ storageState: anonymous })
  let operator: Credentials
  test.beforeAll(async ({ browser }) => {
    operator = await asAdmin(browser, (request) => createUser(request, 'operator.registries', 'operator'))
  })

  test('does not see the registries', async ({ page }) => {
    await logIn(page, operator)
    await expect(page.getByRole('navigation').getByRole('link', { name: 'Images' })).toBeVisible()
    await expect(page.getByRole('navigation').getByRole('link', { name: 'Registries' })).toHaveCount(0)
    expect((await api(page).get('/api/v1/registries')).status()).toBe(403)
  })
})
