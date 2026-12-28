import { readFileSync } from 'node:fs'
import path from 'node:path'
import { anonymous, expect, test } from './support.ts'

const written = JSON.parse(readFileSync(path.resolve(import.meta.dirname, '../../../docs/openapi.json'), 'utf8')) as { paths: Record<string, unknown> }

test('the panel documents its API', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('navigation').getByRole('link', { name: 'API' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'API' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Containers' }).getByRole('listitem')).not.toHaveCount(0)

  await page.getByRole('searchbox', { name: 'Search by path or by what it does' }).fill('/images/pull')
  const images = page.getByRole('region', { name: 'Images' })
  await expect(images.getByRole('listitem')).toHaveCount(1)
  await images.getByText('Downloads an image and follows its progress.').click()
  await expect(images).toContainText('(resources.write)')
  await expect(images).toContainText('Events (text/event-stream)')
  await expect(images.getByText('waiting | downloading | verifying | extracting | done')).toBeVisible()

  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Download the contract' }).click()
  const file = await (await download).path()
  expect((JSON.parse(readFileSync(file, 'utf8')) as typeof written).paths).toEqual(written.paths)
})

test.describe('without a session', () => {
  test.use({ storageState: anonymous })
  test('the contract is not there', async ({ request }) => {
    expect((await request.get('/api/v1/openapi.json')).status()).toBe(401)
  })
})
