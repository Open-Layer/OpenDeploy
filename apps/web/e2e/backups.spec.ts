import type { Page, Route } from '@playwright/test'
import { docker, forgetCopier, image, needImage, removeContainers, removeStacks, runContainer, runIn, testName } from './docker.ts'
import { asAdmin, createUser, dockerHost, expect, logIn, newVisitor, test } from './support.ts'

// The copies of the data, against a real Docker: an administrator adds a
// folder of the server as a destination, an operator copies a stack there,
// loses its data and brings it back. The copies through SSH, through a server
// of rsync and to S3 are in the integration tests of internal/backups.

test.describe.configure({ mode: 'serial' })
test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

const run = testName()
const disk = `${run}-disk`
const stack = `${run}-notes`
const volume = `${stack}_data`
const service = `${stack}-web-1`
const folder = `/tmp/${run}`
const started = Math.floor(Date.now() / 1000)

test.beforeAll(async () => {
  if (!dockerHost) {
    return
  }
  await needImage()
  // The folder of the copies is one of the server.
  await runContainer(disk, { command: ['sleep', '3600'], binds: ['/tmp:/disk'] })
  await runIn(disk, ['mkdir', `/disk/${run}`])
})

test.afterAll(async () => {
  if (dockerHost) {
    await runIn(disk, ['rm', '-rf', `/disk/${run}`])
    await removeContainers(run)
    await removeStacks(run)
    await docker('DELETE', `/volumes/${volume}-old`)
    await forgetCopier(started)
  }
})

const dialogOf = (page: Page) => page.getByRole('dialog')
const cardOf = (page: Page, name: string) => page.getByRole('main').getByRole('group', { name, exact: true })

/** Opens an action of the menu of something. */
async function choose(page: Page, name: string | RegExp, action: string): Promise<void> {
  await page.getByRole('button', { name: typeof name === 'string' ? `Actions for ${name}` : name, exact: typeof name === 'string' }).first().click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

const notes = () => runIn(service, ['cat', '/data/notes'])

test('an administrator says where the copies go', async ({ page, browser }) => {
  // The first time, the server builds the image of rsync.
  test.slow()
  const operator = await asAdmin(browser, (request) => createUser(request, 'operator.backups', 'operator'))
  const context = await newVisitor(browser)
  const other = await context.newPage()
  await logIn(other, operator)
  await other.goto('/backups')
  await expect(other.getByRole('heading', { name: 'First, where the copies go' })).toBeVisible()
  await expect(other.getByText('An administrator has to add a destination')).toBeVisible()
  await expect(other.getByRole('button', { name: 'New destination' })).toHaveCount(0)
  await expect(other.getByRole('link', { name: 'Destinations' })).toHaveCount(0)
  await context.close()

  await page.goto('/backups')
  await page.getByRole('button', { name: 'New destination' }).click()
  const dialog = dialogOf(page)
  await expect(dialog.getByText('Add this line to ~/.ssh/authorized_keys')).toBeVisible()
  await dialog.getByLabel('Type').selectOption('Folder of this server')
  await dialog.getByLabel('Folder', { exact: true }).fill('/')
  await dialog.getByLabel('Name').fill('Second disk')
  await dialog.getByRole('button', { name: 'Add the destination', exact: true }).click()
  await expect(dialog.getByText('Write the complete path of a folder')).toBeVisible()
  await dialog.getByLabel('Folder', { exact: true }).fill(`${folder}-nothing`)
  await dialog.getByRole('button', { name: 'Add the destination', exact: true }).click()
  await expect(dialog.getByText('The folder of the destination does not exist.')).toBeVisible({ timeout: 90_000 })
  await dialog.getByLabel('Folder', { exact: true }).fill(folder)
  await dialog.getByRole('button', { name: 'Add the destination', exact: true }).click()
  await expect(dialog).toBeHidden({ timeout: 30_000 })

  await page.getByRole('link', { name: 'Destinations' }).click()
  await expect(cardOf(page, 'Second disk').getByText(folder)).toBeVisible()
})

test('an operator copies a stack and brings its data back', async ({ browser }) => {
  test.slow()
  const operator = await asAdmin(browser, async (request) => {
    const file = `services:\n  web:\n    image: ${image}\n    init: true\n    command: ["sh", "-c", "[ -f /data/notes ] || echo first > /data/notes; exec sleep 3600"]\n    volumes: ["data:/data"]\nvolumes:\n  data:\n`
    expect((await request.post('/api/v1/servers/1/stacks', { data: { name: stack, file } })).ok()).toBe(true)
    return createUser(request, 'operator.backups', 'operator')
  })
  await expect(async () => expect(await notes()).toContain('first')).toPass({ timeout: 60_000 })

  const context = await newVisitor(browser)
  const other = await context.newPage()
  await logIn(other, operator)
  await other.goto('/backups')
  await other.getByRole('button', { name: 'New plan' }).click()
  const dialog = dialogOf(other)
  await expect(dialog.getByLabel('What to copy').getByRole('option')).toHaveText(['A stack', 'Some volumes'])
  await dialog.getByLabel('Stack', { exact: true }).selectOption(stack)
  await expect(dialog.getByLabel('Name of the plan')).toHaveValue(stack)
  await expect(dialog.getByRole('checkbox', { name: /Second disk/ })).toBeChecked()
  await expect(dialog.getByRole('textbox', { name: /^Schedule/ })).toHaveValue('0 0 * * *')
  await dialog.getByRole('textbox', { name: /^Schedule/ }).fill('30 25 * * 0')
  await dialog.getByRole('button', { name: 'Create the plan' }).click()
  await expect(dialog.getByRole('textbox', { name: /^Schedule/ })).toHaveAttribute('aria-invalid', 'true')
  await dialog.getByRole('textbox', { name: /^Schedule/ }).fill('30 4 * * 0')
  await expect(dialog.getByText('Every Sunday at 04:30 UTC')).toBeVisible()
  await dialog.getByLabel('Name of the plan').fill('Notes')
  await dialog.getByRole('button', { name: 'Create the plan' }).click()
  await expect(dialog).toBeHidden()

  const card = cardOf(other, 'Notes')
  await expect(card.getByText(`Stack ${stack}`)).toBeVisible()
  await expect(card.getByText('Every Sunday at 04:30 UTC')).toBeVisible()
  await expect(card.getByText('Without copies yet')).toBeVisible()
  await choose(other, 'Notes', 'Copy now')
  await expect(card.getByText('Complete', { exact: true })).toBeVisible({ timeout: 90_000 })
  // It stopped only for a moment.
  await expect(async () => expect(await notes()).toContain('first')).toPass({ timeout: 20_000 })

  await runIn(service, ['sh', '-c', 'echo damaged > /data/notes'])
  await other.getByRole('link', { name: 'History' }).click()
  await other.getByRole('button', { name: 'Notes', exact: true }).click()
  await expect(dialog.getByText(volume)).toBeVisible()
  await expect(dialog.getByText('operator.backups')).toBeVisible()
  await dialog.getByRole('button', { name: 'Restore' }).click()
  await expect(dialog.getByText(`What these volumes have now is replaced: ${volume}.`)).toBeVisible()

  // First next to the current data, and then in its place.
  await dialog.getByLabel('Restore them in new volumes').check()
  await expect(dialog.getByText('is replaced')).toBeHidden()
  await dialog.getByLabel('What their names end with').fill('-old')
  await dialog.getByRole('button', { name: 'Restore' }).click()
  await expect(dialog).toBeHidden()
  const rows = other.getByRole('main').getByRole('listitem')
  await expect(rows.filter({ hasText: 'Restoration of Notes' }).filter({ hasText: 'Complete' })).toHaveCount(1, { timeout: 60_000 })
  expect(await notes()).toContain('damaged')

  await choose(other, /^Actions for Notes, /, 'Restore')
  await dialog.getByRole('button', { name: 'Restore' }).click()
  await expect(rows.filter({ hasText: 'Restoration of Notes' }).filter({ hasText: 'Complete' })).toHaveCount(2, { timeout: 60_000 })
  await expect(async () => expect(await notes()).toContain('first')).toPass({ timeout: 20_000 })
  await context.close()
})

test('a container has its own copies, and creates a plan for its volumes', async ({ page }) => {
  test.slow()
  await page.goto(`/containers/${service}`)
  await page.getByRole('link', { name: 'Backup', exact: true }).click()
  const main = page.getByRole('main')
  await expect(cardOf(page, 'Notes')).toBeVisible()
  await expect(main.getByRole('listitem').filter({ hasText: 'Restoration of Notes' })).toHaveCount(1)

  await main.getByRole('button', { name: 'New plan' }).click()
  const dialog = dialogOf(page)
  await expect(dialog.getByLabel('What to copy')).toHaveValue('volumes')
  await expect(dialog.getByRole('checkbox', { name: volume, exact: true })).toBeChecked()
  await expect(dialog.getByLabel('Make the first copy now')).toBeChecked()
  await dialog.getByRole('button', { name: 'Only by hand' }).click()
  await dialog.getByLabel('Name of the plan').fill('Its volume')
  await dialog.getByRole('button', { name: 'Create the plan' }).click()
  await expect(dialog).toBeHidden()
  await expect(cardOf(page, 'Its volume').getByText('Complete', { exact: true })).toBeVisible({ timeout: 90_000 })

  // The rest of the tests only count the copies of the other plan.
  await choose(page, /^Actions for Its volume, /, 'Delete the copy')
  await dialog.getByRole('button', { name: 'Delete the copy' }).click()
  await expect(dialog).toBeHidden({ timeout: 30_000 })
  await choose(page, 'Its volume', 'Delete')
  await dialog.getByRole('button', { name: 'Delete the plan' }).click()
  await expect(cardOf(page, 'Its volume')).toHaveCount(0)

  // One without volumes has nothing to copy.
  await page.goto(`/containers/${disk}/backup`)
  await expect(main.getByText('There is nothing to copy')).toBeVisible()
})

test('a copy that fails says why, and a viewer only looks', async ({ page, browser }) => {
  test.slow()
  await runIn(disk, ['mv', `/disk/${run}`, `/disk/${run}-away`])
  await page.goto('/backups')
  await choose(page, 'Notes', 'Copy now')
  const card = cardOf(page, 'Notes')
  await expect(card.getByText('Failed')).toBeVisible({ timeout: 60_000 })
  await expect(card.getByText('The folder of the destination does not exist. If it is another disk, check that it is mounted.')).toBeVisible()
  await runIn(disk, ['mv', `/disk/${run}-away`, `/disk/${run}`])

  const viewer = await asAdmin(browser, (request) => createUser(request, 'viewer.backups', 'viewer'))
  const context = await newVisitor(browser)
  const other = await context.newPage()
  await logIn(other, viewer)
  await other.goto('/backups')
  await expect(cardOf(other, 'Notes').getByText('Failed')).toBeVisible()
  await expect(other.getByRole('button', { name: 'New plan' })).toHaveCount(0)
  await expect(other.getByRole('button', { name: 'Actions for Notes' })).toHaveCount(0)
  await context.close()
})

test('the copies of another server wait for an administrator', async ({ page, browser }) => {
  // The Docker of the tests is always the same one, so only the answer changes.
  let moved = true
  const answer = (route: Route) => (moved ? route.fulfill({ json: { moved } }) : route.continue())
  await page.route('**/api/v1/servers/1/backup-state', answer)
  await page.goto('/backups')
  const notice = page.getByRole('status').filter({ hasText: 'This server is not the one of the last copies' })
  await expect(notice).toBeVisible()
  await notice.getByRole('button', { name: 'The data is here' }).click()
  const dialog = dialogOf(page)
  await expect(dialog.getByText('If a volume is empty, restore it first.')).toBeVisible()
  moved = false
  await dialog.getByRole('button', { name: 'Go on with the copies' }).click()
  await expect(page.getByText('The copies run again.')).toBeVisible()
  await expect(notice).toHaveCount(0)

  const operator = await asAdmin(browser, (request) => createUser(request, 'operator.moved', 'operator'))
  const context = await newVisitor(browser)
  const other = await context.newPage()
  await logIn(other, operator)
  await other.route('**/api/v1/servers/1/backup-state', (route) => route.fulfill({ json: { moved: true } }))
  await other.goto('/backups')
  await expect(other.getByText('An administrator has to check it.')).toBeVisible()
  await expect(other.getByRole('button', { name: 'The data is here' })).toHaveCount(0)
  await context.close()
})

test('the copies stay when their plan goes, and another panel finds them', async ({ page }) => {
  test.slow()
  await page.goto('/backups/destinations')
  // Each copy is one file, and what it has.
  expect(await runIn(disk, ['find', `/disk/${run}`, '-type', 'f'])).toMatch(/backup\.tar\.gz[^]*opendeploy\.json|opendeploy\.json[^]*backup\.tar\.gz/)
  await choose(page, 'Second disk', 'Delete')
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Delete the destination' }).click()
  await expect(dialog.getByText('A plan uses this destination.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Cancel' }).click()

  await page.getByRole('link', { name: 'Plans' }).click()
  await choose(page, 'Notes', 'Delete')
  await dialog.getByRole('button', { name: 'Delete the plan' }).click()
  await expect(cardOf(page, 'Notes')).toHaveCount(0)

  // Without the destination, the panel does not reach them.
  await page.getByRole('link', { name: 'Destinations' }).click()
  await choose(page, 'Second disk', 'Delete')
  await dialog.getByRole('button', { name: 'Delete the destination' }).click()
  await page.getByRole('button', { name: 'New destination' }).click()
  await dialog.getByLabel('Type').selectOption('Folder of this server')
  await dialog.getByLabel('Folder', { exact: true }).fill(folder)
  await dialog.getByLabel('Name').fill('Same disk')
  await dialog.getByRole('button', { name: 'Add the destination', exact: true }).click()
  await expect(dialog).toBeHidden({ timeout: 30_000 })

  await choose(page, 'Same disk', 'Search for copies')
  await dialog.getByRole('button', { name: 'Search', exact: true }).click()
  await expect(page.getByText('1 copy was found.')).toBeVisible({ timeout: 30_000 })
  await expect(page).toHaveURL(/\/backups\/history$/)
  const rows = page.getByRole('main').getByRole('listitem')
  await expect(rows.filter({ hasText: 'Second disk' }).filter({ hasText: 'Without its destination' })).toHaveCount(1)
  const found = rows.filter({ hasText: 'Same disk' })
  await found.getByRole('button', { name: 'Notes', exact: true }).click()
  await expect(dialog.getByText('Found in the destination')).toBeVisible()
  await dialog.getByRole('button', { name: 'Close' }).last().click()

  await found.getByRole('button', { name: /^Actions for Notes, / }).click()
  await page.getByRole('menuitem', { name: 'Delete the copy', exact: true }).click()
  await dialog.getByRole('button', { name: 'Delete the copy' }).click()
  await expect(dialog).toBeHidden({ timeout: 30_000 })
  expect(await runIn(disk, ['find', `/disk/${run}`, '-type', 'f'])).not.toContain('backup.tar.gz')
})
