import { expect, test } from './support.ts'

// How the list of the files of a volume looks. resources.spec.ts reads the ones
// of a real volume.

test('a folder with many files has its own scroll', async ({ page }) => {
  const entry = (name: string, kind: string) => ({ name, kind, changedAt: '2026-12-28T10:00:00Z', group: 0, mode: '644', size: 1024, target: '', user: 0 })
  const volume = { anonymous: false, createdAt: null, driver: 'local', internal: false, labels: {}, mountpoint: '/data', name: 'shop', onHost: false, options: {}, panel: false, scope: 'local', stack: '', usedBy: [] }
  await page.route('**/api/v1/servers/*/volumes', (route) => route.fulfill({ json: [volume] }))
  await page.route('**/api/v1/servers/*/system/volume-sizes', (route) => route.fulfill({ json: { sizes: {} } }))
  await page.route('**/api/v1/servers/*/volumes/shop/files?*', (route) => {
    const path = new URL(route.request().url()).searchParams.get('path') ?? ''
    const entries = path.endsWith('mysql') ? Array.from({ length: 200 }, (_, index) => entry(`table-${index}.ibd`, 'file')) : [entry('mysql', 'folder')]
    return route.fulfill({ json: { path, entries, more: path.endsWith('mysql') } })
  })
  await page.goto('/volumes')
  await page.getByRole('button', { name: 'Actions for shop' }).click()
  await page.getByRole('menuitem', { name: 'Browse the files' }).click()
  const dialog = page.getByRole('dialog', { name: 'shop' })
  await dialog.getByRole('button', { name: 'mysql' }).click()
  const last = dialog.getByRole('button', { name: 'table-199.ibd', exact: true })
  await expect(last).not.toBeInViewport()
  // The person moves the list with the wheel, and the rest of the dialog stays.
  await dialog.getByRole('button', { name: 'table-3.ibd', exact: true }).hover()
  for (let turn = 0; turn < 20; turn++) {
    await page.mouse.wheel(0, 1000)
  }
  await expect(last).toBeInViewport({ ratio: 1 })
  await expect(dialog.getByRole('button', { name: 'Close' })).toBeInViewport({ ratio: 1 })
  await expect(dialog.getByText(/200/)).toBeInViewport()
})
