import type { Locator, Page } from '@playwright/test'
import { docker, image, needImage, removeBuilt, removeStacks, testName } from './docker.ts'
import { FakeGitea } from './gitea.ts'
import { anonymous, api, asAdmin, createUser, dockerHost, expect, logIn, origin, showVariables, test, type Credentials } from './support.ts'

const run = testName()
const gitea = new FakeGitea()

test.beforeAll(() => gitea.start())
test.afterAll(async () => {
  if (dockerHost) {
    await removeStacks(run)
    await removeBuilt(run)
  }
  await gitea.stop()
})

/** Adds the account of the server of the tests with the form. */
async function addAccount(page: Page, name: string): Promise<void> {
  await page.goto('/git')
  await page.getByRole('main').getByRole('button', { name: 'Add an account' }).click()
  const dialog = page.getByRole('dialog', { name: 'Add an account' })
  await dialog.getByLabel('Server', { exact: true }).selectOption('Another one')
  await dialog.getByLabel('Program of the server').selectOption('Gitea or Forgejo')
  await dialog.getByLabel('Address').fill(gitea.address)
  await dialog.getByLabel('Access token').fill(gitea.token)
  await dialog.getByLabel('Name in the panel').fill(name)
  await dialog.getByRole('button', { name: 'Add the account' }).click()
  await expect(dialog).toBeHidden()
}

async function deleteAccount(page: Page, name: string): Promise<void> {
  await page.goto('/git')
  await page.getByRole('button', { name: `Actions for ${name}` }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await page.getByRole('dialog', { name: `Delete ${name}?` }).getByRole('button', { name: 'Delete the account' }).click()
  await expect(page.getByRole('group', { name })).toBeHidden()
}

test('an account of Git is added, changed and deleted', async ({ page }) => {
  await page.goto('/git')
  await page.getByRole('main').getByRole('button', { name: 'Add an account' }).click()
  let dialog = page.getByRole('dialog', { name: 'Add an account' })
  // The person gets the page of the provider where the token is created.
  await expect(dialog.getByRole('link', { name: 'Create a token' })).toHaveAttribute('href', 'https://github.com/settings/personal-access-tokens/new?name=OpenDeploy&contents=read&repository_hooks=write')
  await expect(dialog).toContainText('In «Repository access», choose «All repositories».')
  await expect(dialog.getByLabel('Name in the panel')).toHaveValue('GitHub')
  await dialog.getByLabel('Server', { exact: true }).selectOption('Another one')
  await dialog.getByLabel('Program of the server').selectOption('Gitea or Forgejo')
  await dialog.getByLabel('Address').fill('not an address')
  await dialog.getByLabel('Name in the panel').fill(`Team ${run}`)
  await dialog.getByRole('button', { name: 'Add the account' }).click()
  await expect(dialog.getByText('Write the address of the server, as https://git.example.com.')).toBeVisible()

  // The panel tries the token before it stores the account.
  await dialog.getByLabel('Address').fill(`${gitea.address}/`)
  await dialog.getByLabel('Access token').fill('another-token')
  await dialog.getByRole('button', { name: 'Add the account' }).click()
  await expect(dialog.getByRole('alert')).toContainText('does not accept the token')
  await dialog.getByLabel('Access token').fill(gitea.token)
  await dialog.getByRole('button', { name: 'Add the account' }).click()
  await expect(dialog).toBeHidden()

  const card = page.getByRole('group', { name: `Team ${run}` })
  await expect(card).toContainText('With the user ana')
  await expect(card).toContainText('Gitea')

  // Opening it shows what its token reaches.
  gitea.commit('acme/shop', 'First version', { 'README.md': '# Shop\n' })
  gitea.commit('acme/blog', 'First version', { 'README.md': '# Blog\n' })
  await card.getByRole('button', { name: `Team ${run}`, exact: true }).click()
  dialog = page.getByRole('dialog', { name: `Repositories of Team ${run}` })
  await expect(dialog).toContainText('2 repositories')
  await expect(dialog.getByRole('link', { name: /acme\/shop/ })).toHaveAttribute('href', `${gitea.address}/acme/shop`)
  await dialog.getByRole('searchbox', { name: 'Search a repository' }).fill('blog')
  await expect(dialog.getByRole('list', { name: 'Repositories' }).getByRole('listitem')).toHaveText([/acme\/blog/])
  await expect(dialog).toContainText('1 repository')
  await dialog.getByRole('button', { name: 'Edit the account' }).click()
  dialog = page.getByRole('dialog', { name: `Edit Team ${run}` })
  // Nobody sees a token again.
  await expect(dialog.getByLabel('Access token')).toHaveValue('')
  await dialog.getByLabel('Name in the panel').fill(`Shop ${run}`)
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await deleteAccount(page, `Shop ${run}`)
})

test('a token of GitHub that leaves the private repositories out is explained', async ({ page }) => {
  const repository = { archived: false, branch: 'main', changedAt: '2026-12-28T10:00:00Z', description: '', path: 'ana/shop', private: false }
  let all = [repository]
  // The form needs the names and the ports that are taken, and a run without Docker has none.
  for (const list of ['stacks', 'containers']) {
    await page.route(`**/api/v1/servers/*/${list}`, (route) => route.fulfill({ json: [] }))
  }
  await page.route('**/api/v1/servers/*/repositories/accounts', (route) => route.fulfill({ json: [{ id: 9, kind: 'github', name: 'GitHub', address: 'https://github.com' }] }))
  await page.route('**/api/v1/servers/*/repositories?*', (route) => route.fulfill({ json: all }))
  await page.goto('/stacks/_git')
  await expect(page.getByRole('button', { name: 'ana/shop' })).toBeVisible()
  const help = page.getByText('Is one missing? In GitHub, choose «All repositories» in «Repository access» of your token.')
  await expect(help).toBeVisible()
  await expect(help.getByRole('link', { name: 'Open my tokens' })).toHaveAttribute('href', 'https://github.com/settings/personal-access-tokens')

  // With a private one, the token has them, and only a search that finds nothing needs it.
  all = [repository, { ...repository, path: 'ana/secret', private: true }]
  await page.reload()
  await expect(page.getByRole('button', { name: 'ana/secret' })).toBeVisible()
  await expect(help).toBeHidden()
  await page.getByRole('searchbox', { name: 'Search a repository' }).fill('another')
  await expect(help).toBeVisible()

  // The account says the same when somebody opens it. One without a token has nothing to list.
  all = [repository]
  const account = { id: 9, kind: 'github', name: 'GitHub', address: 'https://github.com', login: 'ana', unreadable: false }
  await page.route('**/api/v1/git/accounts', (route) => route.fulfill({ json: [account, { ...account, id: 10, name: 'Public', login: '' }] }))
  await page.goto('/git')
  await page.getByRole('button', { name: 'GitHub', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Repositories of GitHub' })
  await expect(dialog.getByRole('link', { name: 'ana/shop' })).toHaveAttribute('href', 'https://github.com/ana/shop')
  await expect(dialog.getByRole('link', { name: 'Open my tokens' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Close' }).last().click()
  await expect(dialog).toBeHidden()
  await page.getByRole('button', { name: 'Public', exact: true }).click()
  await expect(page.getByRole('dialog', { name: 'Edit Public' })).toBeVisible()
})

test('the form has the places of the code, and who builds it', async ({ page }) => {
  const repositories = ['ana/shop', 'ana/blog'].map((path) => ({ archived: false, branch: 'main', changedAt: '2026-12-28T10:00:00Z', description: '', path, private: true }))
  const sent: { repository: Record<string, unknown> }[] = []
  for (const list of ['stacks', 'containers']) {
    await page.route(`**/api/v1/servers/*/${list}`, (route) => route.fulfill({ json: [] }))
  }
  await page.route('**/api/v1/servers/*/repositories/accounts', (route) =>
    route.fulfill({
      json: [
        { id: 9, kind: 'github', name: 'Work', address: 'https://github.com' },
        { id: 10, kind: 'github', name: 'Mine', address: 'https://github.com' },
      ],
    }),
  )
  await page.route('**/api/v1/servers/*/repositories?*', (route) => route.fulfill({ json: repositories }))
  await page.route('**/api/v1/servers/*/repositories/branches?*', (route) => route.fulfill({ json: ['main', 'next'] }))
  await page.route('**/api/v1/servers/*/repositories/inspect', (route) => {
    const { repository, branch, folder } = route.request().postDataJSON() as { repository: string; branch: string; folder: string }
    const code = folder === 'web' ? { compose: 'compose.yaml', dockerfile: true, language: '', builders: [] } : { compose: '', dockerfile: false, language: 'node', builders: ['railpack', 'heroku'] }
    const path = repository.replace('https://github.com/', '')
    return route.fulfill({
      json: { repository: path, kind: 'github', address: 'https://github.com', branch: branch || 'main', commit: { hash: 'a'.repeat(40), message: 'First', author: 'Ana', at: '2026-12-28T10:00:00Z' }, folders: ['web'], ports: [], ...code },
    })
  })
  await page.route('**/api/v1/servers/*/stacks/check', (route) => {
    sent.push(route.request().postDataJSON() as (typeof sent)[number])
    return route.fulfill({ status: 500, json: { code: 'internal', message: 'enough' } })
  })
  await page.goto('/stacks/_git')

  // The place of the first account is there from the start, and it has two.
  const github = page.getByRole('radio', { name: 'GitHub' })
  await expect(github).toBeChecked()
  await expect(page.getByLabel('Account').getByRole('option')).toHaveText(['Work', 'Mine'])
  const list = page.getByRole('list', { name: 'Repositories' })
  await list.getByRole('button', { name: 'ana/shop' }).click()
  const picker = page.getByRole('button', { name: 'Repository ana/shop' })
  await expect(picker).toBeFocused()
  await expect(list).toBeHidden()
  await expect(page.getByRole('link', { name: 'See it in GitHub' })).toHaveAttribute('href', 'https://github.com/ana/shop')

  // Its list opens again, and the keyboard closes it.
  await picker.click()
  await expect(page.getByRole('searchbox', { name: 'Search a repository' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(list).toBeHidden()
  await expect(picker).toBeFocused()

  // Railpack comes first, and each choice says who builds the code.
  const way = page.getByLabel('Build with')
  await expect(way.getByRole('option')).toHaveText(['Railpack', 'Buildpacks of Heroku'])
  const deploy = page.getByRole('button', { name: 'Deploy', exact: true })
  await deploy.click()
  await expect.poll(() => sent.at(-1)?.repository).toMatchObject({ account: 9, path: 'ana/shop', branch: 'main', folder: '', file: '', builder: 'railpack' })
  await way.selectOption('Buildpacks of Heroku')
  await deploy.click()
  await expect.poll(() => sent.at(-1)?.repository).toMatchObject({ file: '', builder: 'heroku' })
  await page.getByLabel('Folder').selectOption('web')
  await expect(way.getByRole('option')).toHaveText(['Its file compose.yaml', 'Its Dockerfile', 'Railpack', 'Buildpacks of Heroku'])
  await way.selectOption('Its Dockerfile')
  await deploy.click()
  await expect.poll(() => sent.at(-1)?.repository).toMatchObject({ folder: 'web', file: '', builder: '' })
  await way.selectOption('Railpack')
  await expect(page.getByText('The panel does not recognize what is in this folder.')).toBeVisible()

  // Another place starts again. One without an account says where to add it.
  await github.focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('radio', { name: 'GitLab' })).toBeChecked()
  await expect(way).toBeHidden()
  await expect(page.getByRole('link', { name: 'Add an account' })).toHaveAttribute('href', '/git')
  await page.getByRole('radio', { name: 'Public repository' }).check()
  await page.getByLabel('Address of the repository').fill('https://github.com/ana/blog')
  await page.keyboard.press('Enter')
  await expect(way).toHaveValue('builder:railpack')
  await page.getByLabel('Address of the repository').fill('https://github.com/ana/other')
  await expect(way).toBeHidden()
})

test.describe('an application of a repository', () => {
  test.skip(!dockerHost, 'needs a Docker: ODTEST_DOCKER_HOST, on a disposable machine')
  test.describe.configure({ mode: 'serial' })

  const account = `Code ${run}`
  const name = `${run}-shop`
  let operator: Credentials

  /** An application that says its version, and the color of its variables. */
  const code = (version: number, extra = '') => ({
    'README.md': '# Shop\n',
    'web/Dockerfile': `FROM ${image}\n${extra}COPY page.html /www/index.html\nEXPOSE 3000\nCMD echo "color $COLOR" >> /www/index.html; exec httpd -f -p $PORT -h /www\n`,
    'web/page.html': `version ${version}\n`,
  })
  const history = (page: Page): Locator => page.getByRole('group', { name: 'Deployments' })
  const entry = (page: Page, number: number): Locator => history(page).getByRole('listitem').filter({ has: page.getByRole('heading', { name: `Deployment ${number}`, exact: true }) })
  /** What the application answers, asked from inside of its container. */
  async function answerOf(page: Page): Promise<string> {
    const [container] = (await docker<{ Id: string }[]>('GET', `/containers/json?filters=${encodeURIComponent(JSON.stringify({ label: [`com.docker.compose.project=${name}`] }))}`)).body
    if (!container) {
      return ''
    }
    const exec = await docker<{ Id: string }>('POST', `/containers/${container.Id}/exec`, { AttachStdout: true, Tty: true, Cmd: ['cat', '/www/index.html'] })
    void page
    return String((await docker('POST', `/exec/${exec.body.Id}/start`, { Tty: true })).body)
  }

  test.beforeAll(async ({ browser }) => {
    if (dockerHost) {
      await needImage()
      gitea.commit('acme/shop', 'First version\n\nWith more words.', code(1))
      operator = await asAdmin(browser, (request) => createUser(request, `git-${run.slice(-8)}`, 'operator'))
    }
  })

  test('the panel looks inside, builds the image and runs it', async ({ page }) => {
    test.slow()
    await addAccount(page, account)
    await page.goto('/stacks')
    await page.getByRole('main').getByRole('button', { name: 'From code' }).click()
    await expect(page).toHaveURL(/\/stacks\/_git$/)
    await page.getByRole('radio', { name: 'Gitea' }).check()
    await page.getByRole('searchbox', { name: 'Search a repository' }).fill('shop')
    await page.getByRole('button', { name: /acme\/shop/ }).click()

    // Nothing in the main folder says how to build it.
    const application = page.getByRole('group', { name: 'Application' })
    await expect(application).toContainText('The panel does not recognize what is in this folder.')
    await page.getByLabel('Folder').selectOption('web')
    await expect(application.getByLabel('Build with')).toHaveValue('builder:')
    await expect(page.getByText('First version')).toBeVisible()
    await expect(application.getByLabel('Name')).toHaveValue('shop')
    await expect(application.getByLabel('Port of the application')).toHaveValue('3000')
    await application.getByLabel('Name').fill(name)
    await application.getByLabel('Who can open it').selectOption({ label: 'Only the server itself' })
    await showVariables(page)
    await application.getByRole('textbox', { name: 'Variables' }).fill('COLOR=blue\n')
    await application.getByRole('button', { name: 'Deploy' }).click()

    await expect(page).toHaveURL(new RegExp(`/stacks/${name}/deployments$`))
    await expect(entry(page, 1)).toContainText('In use', { timeout: 60_000 })
    await expect(entry(page, 1)).toContainText('First version')
    await expect(history(page).getByRole('log')).toContainText('COPY page.html')
    expect(await answerOf(page)).toMatch(/version 1\s+color blue/)

    // Its file is a small one that a person can change.
    await page.getByRole('link', { name: 'File' }).click()
    await expect(page.getByRole('textbox', { name: 'Compose file' })).toHaveValue(/build: \.\n[\s\S]*:3000"/)
    await page.goto('/stacks')
    await expect(page.getByRole('group', { name })).toContainText('acme/shop main')
  })

  test('a push deploys it, and a person goes back', async ({ page }) => {
    test.slow()
    await page.goto(`/stacks/${name}/deployments`)
    const automatic = page.getByRole('group', { name: 'Automatic deployment' })
    await automatic.getByRole('button', { name: 'Turn it on' }).click()
    const dialog = page.getByRole('dialog', { name: 'Automatic deployment' })
    await expect(dialog.getByLabel('Address of the panel')).toHaveValue(origin)
    await expect(dialog).toContainText('it only works from the server itself')
    await dialog.getByRole('button', { name: 'Turn it on' }).click()
    await expect(automatic).toContainText('The panel created the webhook')

    expect(await gitea.push('acme/shop', 'Second version', code(2))).toEqual([202])
    await expect(entry(page, 2)).toContainText('In use', { timeout: 60_000 })
    await expect(entry(page, 2)).toContainText('By a push to main')
    await expect(entry(page, 1)).not.toContainText('In use')
    expect(await answerOf(page)).toMatch(/version 2\s+color blue/)

    // One that cannot be built changes nothing.
    expect(await gitea.push('acme/shop', 'A mistake', code(3, 'RUN echo "this is wrong" && false\n'))).toEqual([202])
    await expect(entry(page, 3)).toContainText('It failed', { timeout: 60_000 })
    await expect(entry(page, 3)).toContainText('The image could not be built.')
    // The page opens the log of a build that it sees running. This one can be too fast for that.
    const log = entry(page, 3).getByRole('button', { name: 'Log of the deployment 3' })
    if ((await log.getAttribute('aria-expanded')) === 'false') {
      await log.click()
    }
    await expect(entry(page, 3).getByRole('log')).toContainText('this is wrong')
    await expect(entry(page, 2)).toContainText('In use')
    expect(await answerOf(page)).toMatch(/version 2/)

    await entry(page, 1).getByRole('button', { name: 'Go back to the deployment 1' }).click()
    const question = page.getByRole('dialog', { name: 'Go back to the deployment 1?' })
    await expect(question).toContainText('the next push deploys the new code again')
    await question.getByRole('button', { name: 'Go back' }).click()
    await expect(entry(page, 4)).toContainText('In use', { timeout: 60_000 })
    await expect(entry(page, 4)).toContainText('went back to the deployment 1')
    expect(await answerOf(page)).toMatch(/version 1/)

    await automatic.getByRole('button', { name: 'Turn it off' }).click()
    await expect(automatic.getByRole('button', { name: 'Turn it on' })).toBeVisible()
    expect(gitea.hooks).toEqual([])
  })

  test('without the permission over the webhooks, the panel says what to write there', async ({ page }) => {
    gitea.allowsHooks = false
    await page.goto(`/stacks/${name}/deployments`)
    const automatic = page.getByRole('group', { name: 'Automatic deployment' })
    await automatic.getByRole('button', { name: 'Turn it on' }).click()
    await page.getByRole('dialog', { name: 'Automatic deployment' }).getByRole('button', { name: 'Turn it on' }).click()
    await expect(automatic).toContainText('The token does not have permission for this.')
    await expect(automatic).toContainText(`${origin}/api/v1/hooks/git/`)
    await expect(automatic.getByRole('link', { name: /^Open/ })).toHaveAttribute('href', `${gitea.address}/acme/shop/settings/hooks/gitea/new`)
    gitea.allowsHooks = true
  })

  test('the file can be the one of the repository', async ({ page }) => {
    test.slow()
    gitea.commit(
      'acme/shop',
      'A file of its own',
      { ...code(5), 'web/compose.yaml': `services:\n  site:\n    build: .\n    init: true\n    environment: {PORT: "3000", COLOR: "\${COLOR}"}\n` },
      'next',
    )
    await page.goto(`/stacks/${name}/deployments`)
    await page.getByRole('group', { name: 'Repository' }).getByRole('button', { name: 'Change' }).click()
    const dialog = page.getByRole('dialog', { name: 'Change the repository' })
    await dialog.getByLabel('Branch').selectOption('next')
    await expect(dialog).toContainText('A file of its own')
    await expect(dialog.getByLabel('Build with')).toHaveValue('builder:')
    await dialog.getByLabel('Build with').selectOption('Its file compose.yaml')
    await dialog.getByRole('button', { name: 'Change and deploy' }).click()
    await expect(dialog).toBeHidden()
    await expect(entry(page, 5)).toContainText('In use', { timeout: 60_000 })
    expect(await answerOf(page)).toMatch(/version 5\s+color blue/)

    // Its file is not changed here, and its variables are.
    await page.getByRole('link', { name: 'File' }).click()
    await expect(page.getByText('This file is compose.yaml of the code, and it changes there.')).toBeVisible()
    await expect(page.getByRole('textbox', { name: 'Compose file' })).toBeHidden()
    await showVariables(page)
    await page.getByRole('textbox', { name: 'Variables' }).fill('COLOR=green\n')
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/stacks/${name}$`))
    await expect(page.getByRole('group', { name: 'Last deployment' })).toContainText('Deployed', { timeout: 60_000 })
    await expect(async () => expect(await answerOf(page)).toMatch(/version 5\s+color green/)).toPass({ timeout: 30_000 })
  })

  test('a commit that asks for the server waits until an administrator accepts it', async ({ page }) => {
    test.slow()
    gitea.commit(
      'acme/shop',
      'It wants more',
      { ...code(6), 'web/compose.yaml': `services:\n  site:\n    build: .\n    init: true\n    cap_add: [SYS_TIME]\n    environment: {PORT: "3000", COLOR: "\${COLOR}"}\n` },
      'next',
    )
    await page.goto(`/stacks/${name}/deployments`)
    await page.getByRole('button', { name: 'Deploy the last commit' }).click()
    const question = page.getByRole('dialog', { name: `Before deploying ${name}` })
    await expect(question).toContainText('It wants more')
    await expect(question).toContainText('services.site')
    await question.getByRole('button', { name: 'Cancel' }).click()
    await expect(question).toBeHidden()
    await expect(entry(page, 7)).toBeHidden()

    await page.getByRole('button', { name: 'Deploy the last commit' }).click()
    await question.getByRole('button', { name: 'Accept and deploy' }).click()
    await expect(entry(page, 7)).toContainText('In use', { timeout: 90_000 })
    expect(await answerOf(page)).toMatch(/version 6\s+color green/)

    // Going back to a file without that access is not a question. The way there is.
    await entry(page, 6).getByRole('button', { name: 'Go back to the deployment 6' }).click()
    await page.getByRole('dialog', { name: 'Go back to the deployment 6?' }).getByRole('button', { name: 'Go back' }).click()
    await expect(entry(page, 8)).toContainText('In use', { timeout: 60_000 })
    await entry(page, 7).getByRole('button', { name: 'Go back to the deployment 7' }).click()
    const again = page.getByRole('dialog', { name: 'Go back to the deployment 7?' })
    await again.getByRole('button', { name: 'Go back' }).click()
    await expect(again).toContainText('services.site')
    await expect(again.getByRole('button', { name: 'Accept and deploy' })).toBeVisible()
    await again.getByRole('button', { name: 'Cancel' }).click()
  })

  test('an operator deploys, and does not see the accounts', async ({ browser }) => {
    const context = await browser.newContext({ storageState: anonymous, baseURL: origin, locale: 'en-US' })
    const page = await context.newPage()
    await logIn(page, operator)
    await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Git' })).toBeHidden()
    expect((await api(page).get('/api/v1/git/accounts')).status()).toBe(403)
    await page.goto('/stacks/_git')
    await expect(page.getByRole('radio', { name: 'Gitea' })).toBeChecked()
    await expect(page.getByRole('button', { name: /acme\/shop/ })).toBeVisible()
    await page.goto(`/stacks/${name}/deployments`)
    await expect(entry(page, 1).getByRole('button', { name: 'Go back to the deployment 1' })).toBeVisible()
    // The address of the panel is the one that the administrator wrote.
    await page.getByRole('group', { name: 'Automatic deployment' }).getByRole('button', { name: 'Create it again' }).click()
    const dialog = page.getByRole('dialog', { name: 'Automatic deployment' })
    await expect(dialog).toContainText(`The notices arrive at ${origin}`)
    await expect(dialog.getByLabel('Address of the panel')).toBeHidden()
    await context.close()
  })

  test('the stack goes away with its images, and the account too', async ({ page }) => {
    await page.goto(`/stacks/${name}`)
    await page.getByRole('button', { name: `Actions for ${name}` }).click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByRole('dialog', { name: `Delete ${name}?` }).getByRole('button', { name: 'Delete the stack' }).click()
    await expect(page).toHaveURL(/\/stacks$/)
    await expect(async () => {
      const images = await docker<{ RepoTags: string[] | null }[]>('GET', '/images/json')
      expect(images.body.flatMap(({ RepoTags }) => RepoTags ?? []).filter((tag) => tag.startsWith(`opendeploy/${name}/`))).toEqual([])
    }).toPass({ timeout: 20_000 })
    await deleteAccount(page, account)
  })
})
