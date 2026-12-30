import { dockerHost, expect, test } from './support.ts'

// The dashboard: the state of the server, live, and the counts of Docker.

test('the dashboard follows the server', async ({ page }) => {
  await page.goto('/')
  const server = page.getByRole('region', { name: 'Server' })
  await expect(server.getByText('Live', { exact: true })).toBeVisible()

  // Every system reports the disk of the data directory.
  const storage = server.getByRole('group', { name: 'Storage' })
  await expect(storage).toContainText(/\d+([.,]\d+)? (B|KiB|MiB|GiB|TiB)/)
  await expect(storage.getByRole('meter', { name: 'Storage in use' })).toBeVisible()

  // Linux reports the processor and the memory too. The first value of the
  // processor needs two samples.
  await expect(server.getByRole('group', { name: 'Processor' })).toContainText(/\d+%|This system does not report it\./)
  await expect(server.getByRole('group', { name: 'Memory' })).toContainText(/\d+% of \d|This system does not report it\./)
  await expect(server.getByRole('img', { name: 'Use of the processor in the last minutes' })).toBeVisible()

  // The panel only speaks of itself when it does not work.
  await expect(server.getByRole('group', { name: 'Panel' })).toHaveCount(0)
  await page.route('**/api/v1/health', (route) => route.fulfill({ status: 503, json: { code: 'health.unavailable', title: 'Service Unavailable', status: 503, detail: '' } }))
  await page.reload()
  await expect(server.getByRole('group', { name: 'Panel' }).getByRole('alert')).toContainText('Not working')
})

test('the dashboard counts the resources of Docker', async ({ page }) => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST')
  await page.goto('/')
  const docker = page.getByRole('region', { name: 'Docker' })
  for (const name of ['Containers', 'Images', 'Volumes', 'Networks']) {
    await expect(docker.getByRole('link', { name: new RegExp(`^${name}`) })).toContainText(/\d+/)
  }

  // Each count leads to its section.
  await docker.getByRole('link', { name: /^Networks/ }).click()
  await expect(page.getByRole('heading', { name: 'Networks', level: 1 })).toBeVisible()
})

test('the panel says when Docker does not answer, and still shows the server', async ({ page }) => {
  test.skip(Boolean(dockerHost), 'this run has a Docker')
  await page.goto('/')
  await expect(page.getByRole('region', { name: 'Docker' }).getByRole('heading', { name: 'Docker does not answer' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Server' }).getByRole('group', { name: 'Storage' })).toContainText(/\d/)

  await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'System' }).click()
  await expect(page.getByRole('heading', { name: 'System', level: 1 })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Docker does not answer' })).toBeVisible()
  // Nothing to clean up in a Docker that does not answer.
  await expect(page.getByRole('button', { name: 'Clean up' })).toHaveCount(0)
})
