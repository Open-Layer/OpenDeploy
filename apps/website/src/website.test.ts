import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { after, test } from 'node:test'
import { build, installScript } from './build.ts'
import { base, command, site } from './page.ts'
import { texts } from './texts.ts'

const root = path.join(import.meta.dirname, '..', '..', '..')
const folder = mkdtempSync(path.join(tmpdir(), 'opendeploy-website-'))
build(folder)
after(() => rmSync(folder, { recursive: true, force: true }))

const files = readdirSync(folder, { recursive: true, encoding: 'utf8' })
const pages = files.filter((name) => name.endsWith('.html')).map((name) => ({ name, html: readFileSync(path.join(folder, name), 'utf8') }))

test('the website has a page for each language, and one for what does not exist', () => {
  assert.deepEqual(pages.map(({ name }) => name).sort(), ['404.html', 'es/index.html', 'index.html'])
})

test('no text is empty, and none is the same in the two languages by mistake', () => {
  const leaves = (value: unknown, at: string): [string, string][] =>
    typeof value === 'string' ? [[at, value]] : Object.entries(value as object).flatMap(([key, part]) => leaves(part, `${at}.${key}`))
  const spanish = new Map(leaves(texts.es, ''))
  // Names that are the same word, and the first word of each feature, which is its icon.
  const same = new Set(['Docker Compose', 'API'])
  for (const [at, text] of leaves(texts.en, '')) {
    assert.ok(text.trim(), at)
    const isName = /\.items\.\d+\.0$/.test(at)
    assert.ok(isName || same.has(text) || spanish.get(at) !== text, `${at}: ${text}`)
  }
  assert.equal(spanish.size, leaves(texts.en, '').length)
})

test('every address of the website and of the repository exists', () => {
  for (const { name, html } of pages) {
    const found = [...html.matchAll(/(?:href|src|srcset|content)="([^"]+)"/g)].map((match) => match[1] ?? '')
    assert.ok(found.length > 10, name)
    for (const address of found) {
      const local = address.startsWith(`${site}${base}`) ? address.slice(site.length) : address
      const [target = '', id] = local.split('#')
      if (target.startsWith(base)) {
        const file = path.join(folder, target.slice(base.length), target.endsWith('/') ? 'index.html' : '')
        assert.ok(existsSync(file), `${name}: ${address}`)
        assert.ok(!id || readFileSync(file, 'utf8').includes(`id="${id}"`), `${name}: ${address}`)
      } else if (target.startsWith('https://github.com/Open-Layer/OpenDeploy/blob/main/')) {
        assert.ok(existsSync(path.join(root, target.split('/blob/main/')[1] ?? '')), `${name}: ${address}`)
      } else {
        // An address without the folder of GitHub Pages works here and not there.
        assert.ok(!target.startsWith('/'), `${name}: ${address}`)
      }
    }
  }
})

test('the pages only use what the website has', () => {
  for (const { name, html } of pages) {
    assert.doesNotMatch(html, /<(?:script|link rel="stylesheet"|img|source)[^>]*https?:/, name)
    assert.doesNotMatch(html, / style="| on[a-z]+="|<style/, `${name}: the policy of the page blocks it`)
  }
})

test('each language gives its command, and the installer that it downloads speaks it', () => {
  assert.equal(command('en'), 'curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh')
  assert.equal(command('es'), 'curl -fsSL https://open-layer.github.io/OpenDeploy/es/install.sh | sudo sh')
  const original = readFileSync(installScript, 'utf8')
  assert.equal(readFileSync(path.join(folder, 'install.sh'), 'utf8'), original)
  const spanish = readFileSync(path.join(folder, 'es/install.sh'), 'utf8')
  assert.equal(spanish, original.replace('\nlanguage=en\n', '\nlanguage=es\n'))
  assert.notEqual(spanish, original)
})

test('the logo is the same file everywhere', () => {
  const [brand, panel, website] = ['docs/brand/icon.svg', 'apps/web/public/favicon.svg', 'apps/website/public/favicon.svg'].map((name) => readFileSync(path.join(root, name), 'utf8'))
  assert.equal(panel, brand)
  assert.equal(website, brand)
})

/** The lines that mean something, without the comments. */
const lines = (text: string) => text.split('\n').filter((line) => line.trim() && !line.trim().startsWith('#'))
const heredoc = (name: string) => new RegExp(`<<'?${name}'?\\n([\\s\\S]*?)\\n${name}\\n`).exec(readFileSync(installScript, 'utf8'))?.[1] ?? ''

test('the installer runs the panel as deploy/compose.yaml does, without the build', () => {
  const inFolder = readFileSync(path.join(root, 'deploy/compose.yaml'), 'utf8')
  const withoutBuild = inFolder.replace(/ {4}build:\n(?: {6,}.*\n)+/, '').replace(/image: .*/, 'image: ${OPENDEPLOY_IMAGE}:${OPENDEPLOY_VERSION}')
  assert.notEqual(withoutBuild, inFolder)
  assert.deepEqual(lines(heredoc('COMPOSE')), lines(withoutBuild))
})

test('the installer runs the panel in Podman as deploy/opendeploy.container does', () => {
  const inFolder = readFileSync(path.join(root, 'deploy/opendeploy.container'), 'utf8')
    .replace(/^Image=.*$/m, 'Image=$image:$version')
    .replace(/^PublishPort=.*$/m, 'PublishPort=$bind:$port:9700')
    .replace(/^(Environment=OPENDEPLOY_TLS_HOSTS=).*$/m, '$1$hosts')
  assert.deepEqual(lines(heredoc('UNIT')), lines(inFolder))
})
