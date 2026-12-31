import type { Locator, Page } from '@playwright/test'
import { tarOf } from './archive.ts'
import { docker, image, needImage, removeBuilt, removeStacks, testName } from './docker.ts'
import { api, dockerHost, expect, test } from './support.ts'

const run = testName()
const file = (name: string, files: Record<string, string>) => ({ name, mimeType: 'application/gzip', buffer: tarOf(files) })

test.afterAll(async () => {
  if (dockerHost) {
    await removeStacks(run)
    await removeBuilt(run)
  }
})

async function choose(page: Page, place: Page | Locator, chosen: { name: string; mimeType: string; buffer: Buffer }): Promise<void> {
  const chooser = page.waitForEvent('filechooser')
  await place.getByRole('button', { name: 'Choose a file' }).click()
  await (await chooser).setFiles(chosen)
}

test('the code of a file is looked at before it is deployed', async ({ page }) => {
  test.skip(!dockerHost, 'needs a Docker: the form asks it for the names and the ports in use')
  await page.goto('/stacks/_git')
  await page.getByRole('radio', { name: 'File' }).check()
  await choose(page, page, { name: 'shop.zip', mimeType: 'application/zip', buffer: Buffer.from('not one') })
  await expect(page.getByRole('alert')).toContainText('The file is not a .zip or a .tar.gz.')

  await choose(page, page, file('My shop.tar.gz', { 'shop-1/README.md': '# Shop\n', 'shop-1/web/Dockerfile': 'FROM scratch\nEXPOSE 3000\n', 'shop-1/api/go.mod': 'module api\n' }))
  const code = page.getByRole('group', { name: 'Code', exact: true })
  await expect(code).toContainText('My shop.tar.gz')
  await expect(code).toContainText('3 files')
  await expect(page.getByLabel('Branch')).toBeHidden()
  const application = page.getByRole('group', { name: 'Application' })
  await expect(application).toContainText('The panel does not recognize what is in this folder.')
  await code.getByLabel('Folder').selectOption('api')
  await expect(application.getByLabel('Build with')).toHaveValue('builder:railpack')
  await expect(application).not.toContainText('The panel does not recognize what is in this folder.')
  await code.getByLabel('Folder').selectOption('The main one')
  await expect(application).toContainText('The panel does not recognize what is in this folder.')
  await code.getByLabel('Folder').selectOption('web')
  await expect(application.getByLabel('Build with')).toHaveValue('builder:')
  await expect(application.getByLabel('Port of the application')).toHaveValue('3000')
  await expect(application.getByLabel('Name')).toHaveValue('my-shop')

  // Another file starts again.
  await code.getByRole('button', { name: 'Change' }).click()
  await expect(application).toBeHidden()
  const data = await page.evaluateHandle(
    (bytes) => {
      const transfer = new DataTransfer()
      transfer.items.add(new File([new Uint8Array(bytes)], 'other.tgz'))
      return transfer
    },
    [...tarOf({ Dockerfile: 'FROM scratch\n' })],
  )
  await page.getByRole('group', { name: 'File with the code' }).dispatchEvent('drop', { dataTransfer: data })
  await expect(code).toContainText('other.tgz')
  await expect(code).toContainText('1 file')
  await expect(application.getByLabel('Name')).toHaveValue('other')
})

test.describe('an application of a file', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')

  const name = `${run}-files`
  const code = (version: number) => ({ 'README.md': '# Shop\n', 'web/Dockerfile': `FROM ${image}\nCOPY page.html /page.html\nCMD exec sleep 600\n`, 'web/page.html': `version ${version}\n` })
  const entry = (page: Page, number: number): Locator =>
    page.getByRole('group', { name: 'Deployments' }).getByRole('listitem').filter({ has: page.getByRole('heading', { name: `Deployment ${number}`, exact: true }) })
  async function versionOf(): Promise<string> {
    const [container] = (await docker<{ Id: string }[]>('GET', `/containers/json?filters=${encodeURIComponent(JSON.stringify({ label: [`com.docker.compose.project=${name}`] }))}`)).body
    if (!container) {
      return ''
    }
    const exec = await docker<{ Id: string }>('POST', `/containers/${container.Id}/exec`, { AttachStdout: true, Tty: true, Cmd: ['cat', '/page.html'] })
    return String((await docker('POST', `/exec/${exec.body.Id}/start`, { Tty: true })).body)
  }

  test('it is built, it gets another version, and it goes back', async ({ page }) => {
    test.slow()
    await needImage()
    await page.goto('/stacks/_git')
    await page.getByRole('radio', { name: 'File' }).check()
    await choose(page, page, file('first.tar.gz', code(1)))
    await page.getByLabel('Folder').selectOption('web')
    const application = page.getByRole('group', { name: 'Application' })
    await application.getByLabel('Name').fill(name)
    await application.getByLabel('Port of the application').fill('')
    await application.getByRole('button', { name: 'Deploy' }).click()
    await expect(entry(page, 1)).toContainText('In use', { timeout: 60_000 })
    await expect(entry(page, 1)).toContainText('first.tar.gz')
    expect(await versionOf()).toContain('version 1')
    // Nobody pushes to a file.
    await expect(page.getByRole('group', { name: 'Automatic deployment' })).toBeHidden()

    const card = page.getByRole('group', { name: 'Uploaded code' })
    await card.getByRole('button', { name: 'Upload another version' }).click()
    const dialog = page.getByRole('dialog', { name: 'Upload another version' })
    await choose(page, dialog, file('second.tar.gz', code(2)))
    // The folder of before is in the new one too.
    await expect(dialog.getByLabel('Folder')).toHaveValue('web')
    await dialog.getByRole('button', { name: 'Deploy this version' }).click()
    await expect(dialog).toBeHidden()
    await expect(entry(page, 2)).toContainText('In use', { timeout: 60_000 })
    await expect(card).toContainText('second.tar.gz')
    await expect.poll(versionOf, { timeout: 30_000 }).toContain('version 2')

    await entry(page, 1).getByRole('button', { name: 'Go back to the deployment 1' }).click()
    await page.getByRole('dialog', { name: 'Go back to the deployment 1?' }).getByRole('button', { name: 'Go back' }).click()
    await expect(entry(page, 3)).toContainText('In use', { timeout: 60_000 })
    await expect(entry(page, 3)).toContainText('first.tar.gz')
    await expect.poll(versionOf, { timeout: 30_000 }).toContain('version 1')

    await page.goto('/stacks')
    await expect(page.getByRole('main').getByRole('listitem').filter({ hasText: name })).toContainText('Uploaded code')
    expect((await api(page).get(`/api/v1/servers/1/stacks/${name}/webhook`)).ok()).toBe(false)
  })
})
