import assert from 'node:assert/strict'
import { test } from 'node:test'
import { commitPage, inRepository, repositoryPage, serverName, short, tokenPage, tokensPage, uploadName, webhookPage, wideTokenPage } from './providers.ts'

test('the pages of each provider', () => {
  const github = { kind: 'github', address: 'https://github.com', path: 'acme/shop' } as const
  const gitlab = { kind: 'gitlab', address: 'https://git.example.com', path: 'acme/web/shop' } as const
  const gitea = { kind: 'gitea', address: 'https://codeberg.org', path: 'acme/shop' } as const
  assert.equal(repositoryPage(github), 'https://github.com/acme/shop')
  assert.equal(commitPage(github, 'abc'), 'https://github.com/acme/shop/commit/abc')
  assert.equal(commitPage(gitlab, 'abc'), 'https://git.example.com/acme/web/shop/-/commit/abc')
  assert.equal(commitPage(gitea, 'abc'), 'https://codeberg.org/acme/shop/commit/abc')
  assert.equal(webhookPage(github), 'https://github.com/acme/shop/settings/hooks/new')
  assert.equal(webhookPage(gitlab), 'https://git.example.com/acme/web/shop/-/hooks')
  assert.equal(webhookPage(gitea), 'https://codeberg.org/acme/shop/settings/hooks/gitea/new')
  assert.equal(wideTokenPage('github', github.address), 'https://github.com/settings/tokens/new?scopes=repo&description=OpenDeploy')
  assert.equal(wideTokenPage('gitea', gitea.address), undefined)
  assert.equal(tokenPage('github', github.address), 'https://github.com/settings/personal-access-tokens/new?name=OpenDeploy&contents=read&repository_hooks=write')
  assert.equal(tokensPage('github', github.address), 'https://github.com/settings/personal-access-tokens')
  assert.equal(tokensPage('gitlab', gitlab.address), undefined)
  assert.equal(tokenPage('gitlab', gitlab.address), 'https://git.example.com/-/user_settings/personal_access_tokens')
})

test('serverName says the name that people know', () => {
  assert.equal(serverName({ address: 'https://codeberg.org' }), 'Codeberg')
  assert.equal(serverName({ address: 'http://git.example.com:3000' }), 'git.example.com:3000')
  assert.equal(short('0123456789abcdef'), '0123456')
})

test('the code that somebody uploaded has no pages', () => {
  const upload = { account: 0, address: '', automatic: false, branch: '', builder: '', file: '', folder: '', path: '' }
  assert.equal(inRepository({ ...upload, kind: 'upload' }), false)
  assert.equal(inRepository({ ...upload, kind: 'gitea' }), true)
  assert.equal(uploadName('shop.tar.gz'), 'shop')
  assert.equal(uploadName('My.Shop.ZIP'), 'My.Shop')
  assert.equal(uploadName('shop'), 'shop')
})
