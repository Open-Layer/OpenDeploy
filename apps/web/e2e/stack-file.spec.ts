import type { Locator, Page } from '@playwright/test'
import { anonymous, api, asAdmin, createUser, expect, logIn, showVariables, test, type Credentials } from './support.ts'

// The form of a stack: the editor of its Compose file, and what the panel
// says about it. The panel reads the file before it asks Docker, so these
// tests need none.

async function openForm(page: Page): Promise<{ name: Locator; file: Locator; variables: Locator }> {
  await page.goto('/stacks/_new')
  await expect(page.getByRole('heading', { name: 'New stack', level: 1 })).toBeVisible()
  return {
    name: page.getByRole('textbox', { name: 'Name', exact: true }),
    file: page.getByRole('textbox', { name: 'Compose file' }),
    variables: page.getByRole('textbox', { name: 'Variables' }),
  }
}

/** The position of the cursor in an editor, as its line, from 1. */
function lineOfCursor(editor: Locator): Promise<number> {
  return editor.evaluate((field: HTMLTextAreaElement) => field.value.slice(0, field.selectionStart).split('\n').length)
}

test('the editor writes YAML as a person expects', async ({ page }) => {
  const { file } = await openForm(page)
  await file.click()

  // Enter keeps the indentation, and adds one after a name without a value.
  await page.keyboard.type('services:\nweb:\nimage: nginx\nports:\n- "80:80"')
  await expect(file).toHaveValue('services:\n  web:\n    image: nginx\n    ports:\n      - "80:80"')

  // The tabulator writes spaces, because YAML does not accept tabs.
  await page.keyboard.press('Enter')
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.type('tty:')
  await page.keyboard.press('Tab')
  await page.keyboard.type('true')
  const written = await file.inputValue()
  expect(written).not.toContain('\t')
  expect(written.split('\n').at(-1)).toMatch(/^ {4}tty: +true$/)

  // Several lines move together, and stay selected.
  await file.evaluate((field: HTMLTextAreaElement) => field.setSelectionRange(field.value.indexOf('    image'), field.value.length))
  await page.keyboard.press('Tab')
  await expect(file).toHaveValue(/^ {6}image: nginx\n {6}ports:\n {8}- "80:80"\n {6}tty: +true$/m)
  await page.keyboard.press('Shift+Tab')
  await expect(file).toHaveValue(written)
})

test('the keyboard undoes what the editor wrote', async ({ page }) => {
  const { file } = await openForm(page)
  await file.click()
  await page.keyboard.type('services:')
  await page.keyboard.press('Enter')
  await page.keyboard.press('Tab')
  const longest = 'services:\n    '
  await expect(file).toHaveValue(longest)

  // Each key of the editor is a step of the history of the browser.
  await page.keyboard.press('ControlOrMeta+z')
  await expect(file).toHaveValue('services:\n  ')
  await page.keyboard.press('ControlOrMeta+z')
  await expect(file).toHaveValue('services:')
  await page.keyboard.press('ControlOrMeta+Shift+z')
  await page.keyboard.press('ControlOrMeta+Shift+z')
  await expect(file).toHaveValue(longest)
})

test('a person with only a keyboard can leave the editor', async ({ page }) => {
  const { file, variables } = await openForm(page)
  await expect(variables).toHaveCount(0)
  await showVariables(page)
  await file.focus()
  await expect(file).toHaveAccessibleDescription(/press Escape and then Tab/)
  await page.keyboard.press('Tab')
  await expect(file).toBeFocused()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Tab')
  const toggle = page.getByRole('button', { name: 'Hide the variables' })
  await expect(toggle).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(variables).toBeFocused()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Shift+Tab')
  await expect(toggle).toBeFocused()
})

test('the form says what is missing, and takes the person there', async ({ page }) => {
  const { name, file } = await openForm(page)
  await page.getByRole('button', { name: 'Deploy', exact: true }).click()
  await expect(name).toBeFocused()
  await expect(page.getByText('Write a name.')).toBeVisible()
  await expect(page.getByText('Write a Compose file.')).toBeVisible()

  await name.fill('Not A Name')
  await page.getByRole('button', { name: 'Use an example' }).click()
  await expect(file).toHaveValue(/image: nginx:alpine/)
  await page.getByRole('button', { name: 'Review' }).click()
  await expect(page.getByText('Use lower case letters, digits, dashes and underscores.', { exact: true })).toBeVisible()
  await expect(name).toHaveAttribute('aria-invalid', 'true')
})

test('a mistake in the file is explained next to its line', async ({ page }) => {
  const { name, file } = await openForm(page)
  await name.fill('mistakes')
  await file.fill('services:\n  web:\n    imagen: nginx\n')
  const review = page.getByRole('button', { name: 'Review' })
  const problems = page.getByRole('main').getByRole('alert')

  // A name that Compose does not know.
  await review.click()
  await expect(problems).toContainText('services.web.imagen')
  await expect(file).toHaveAttribute('aria-invalid', 'true')
  await expect(file).toBeFocused()
  await expect.poll(() => lineOfCursor(file)).toBe(3)

  // Writing takes the message away: it was about another text.
  await file.fill('services:\n  web:\n    image: nginx\n    build: .\n  db:\n    image: postgres\n    runtime: runc\n')
  await expect(problems).toHaveCount(0)

  // What Compose has and the panel does not do. Each one has its line.
  await review.click()
  await expect(problems.getByRole('listitem')).toHaveCount(2)
  await expect(problems.getByRole('listitem').filter({ hasText: 'services.web.build' })).toContainText('Line 4 · The panel only builds an image from the repository of a stack.')
  await expect.poll(() => lineOfCursor(file)).toBe(4)
  await problems.getByRole('button', { name: 'Line 7' }).click()
  await expect(file).toBeFocused()
  await expect.poll(() => lineOfCursor(file)).toBe(7)

  // The panel has no folder of the project, so a path has to be complete.
  await file.fill('services:\n  web:\n    image: nginx\n    volumes:\n      - ./data:/data\n')
  await review.click()
  await expect(problems).toContainText('Line 5 · Write the complete path of the server, as /srv/data.')

  // Something that is not YAML.
  await file.fill('services:\n  web:\n    image: "nginx\n')
  await review.click()
  await expect(problems).toContainText('The panel cannot use this file.')
  await expect(problems.getByRole('button', { name: /^Line \d+$/ })).toBeVisible()
})

test('a mistake in the variables is explained under them', async ({ page }) => {
  const { name, file, variables } = await openForm(page)
  await name.fill('mistakes')
  await file.fill('services:\n  web:\n    image: "nginx:$TAG"\n')
  await showVariables(page)
  await variables.fill('TAG=1\nnot a variable\n')
  await page.getByRole('button', { name: 'Review' }).click()
  await expect(variables).toHaveAttribute('aria-invalid', 'true')
  await expect(file).not.toHaveAttribute('aria-invalid')
  await expect(page.getByRole('main').getByRole('alert')).toBeVisible()
})

test('a file of the computer opens in the editor', async ({ page }) => {
  const { file } = await openForm(page)
  const chooser = page.locator('input[type=file]')
  await chooser.setInputFiles({ name: 'compose.yaml', mimeType: 'application/yaml', buffer: Buffer.from('services:\r\n  web:\r\n    image: ñandú\r\n') })
  await expect(file).toHaveValue('services:\n  web:\n    image: ñandú\n')

  // What the panel cannot use does not replace what is there.
  await chooser.setInputFiles({ name: 'photo.yaml', mimeType: 'application/yaml', buffer: Buffer.from([0xff, 0xd8, 0xff, 0xe0]) })
  await expect(page.getByText('The panel cannot read this file. It has to be a text.')).toBeVisible()
  await chooser.setInputFiles({ name: 'large.yaml', mimeType: 'application/yaml', buffer: Buffer.alloc(256 * 1024 + 1, 'a') })
  await expect(page.getByText(/^The file is too large\./)).toBeVisible()
  await expect(file).toHaveValue('services:\n  web:\n    image: ñandú\n')
})

test('what a person wrote waits for them, and only while the page is open', async ({ page }) => {
  let { name, file } = await openForm(page)
  await name.fill('draft')
  await file.fill('services: {}')
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Settings' }).click()
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()
  await page.goBack()
  await expect(page.getByText('These are the changes that you did not deploy.')).toBeVisible()
  await expect(name).toHaveValue('draft')
  await expect(file).toHaveValue('services: {}')

  // The text can have passwords, so the browser does not store it.
  const stored = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, history.state]))
  expect(stored).not.toContain('services')

  await page.getByRole('button', { name: 'Discard them' }).click()
  await expect(name).toHaveValue('')
  await expect(file).toHaveValue('')

  await file.fill('services: {}')
  page.once('dialog', (dialog) => void dialog.accept())
  ;({ name, file } = await openForm(page))
  await expect(file).toHaveValue('')
})

test.describe('a viewer', () => {
  test.use({ storageState: anonymous })
  let viewer: Credentials

  test.beforeAll(async ({ browser }) => {
    viewer = await asAdmin(browser, (request) => createUser(request, 'viewer.e2e', 'viewer'))
  })

  test('cannot write a stack', async ({ page }) => {
    await logIn(page, viewer)
    await page.goto('/stacks')
    await expect(page.getByRole('heading', { name: 'Stacks', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New stack' })).toHaveCount(0)
    await page.goto('/stacks/_new')
    await expect(page.getByRole('heading', { name: 'You cannot open this section' })).toBeVisible()

    // The server refuses it too, before it looks for the stack.
    const draft = { name: 'sneaky', file: 'services: {web: {image: nginx}}', variables: '' }
    for (const attempt of [
      await api(page).post('/api/v1/servers/1/stacks', { ...draft, import: false }),
      await api(page).post('/api/v1/servers/1/stacks/check', draft),
      await api(page).get('/api/v1/servers/1/stacks/any/source'),
      await api(page).post('/api/v1/servers/1/stacks/any/stop'),
      await api(page).delete('/api/v1/servers/1/stacks/any?volumes=true'),
    ]) {
      expect(attempt.status(), attempt.url()).toBe(403)
      expect(await attempt.json()).toMatchObject({ code: 'auth.forbidden' })
    }
  })
})
