import assert from 'node:assert/strict'
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { after, test } from 'node:test'
import { build, installScript, starsOf } from './build.ts'
import { base, command, site } from './html.ts'
import { documents } from './legal.ts'
import { homePage } from './page.ts'
import { requirements } from './requirements.ts'
import { support } from './support.ts'
import { texts, type Locale } from './texts.ts'

const root = path.join(import.meta.dirname, '..', '..', '..')
const folder = mkdtempSync(path.join(tmpdir(), 'opendeploy-website-'))
build(folder)
after(() => rmSync(folder, { recursive: true, force: true }))

const files = readdirSync(folder, { recursive: true, encoding: 'utf8' })
const pages = files.filter((name) => name.endsWith('.html')).map((name) => ({ name, html: readFileSync(path.join(folder, name), 'utf8') }))

test('the website has the same pages in each language, and one for what does not exist', () => {
  const each = ['index.html', 'privacy/index.html', 'support/index.html', 'terms/index.html']
  assert.deepEqual(pages.map(({ name }) => name).sort(), ['404.html', ...each.map((name) => `es/${name}`), ...each].sort())
})

test('each page has its own address and title, and goes to the same page in the other language', () => {
  const titles = new Set<string>()
  for (const { name, html } of pages.filter((page) => page.name !== '404.html')) {
    const at = name.replace(/^es\//, '').replace('index.html', '')
    const locale = name.startsWith('es/') ? 'es' : 'en'
    const [here, there] = locale === 'es' ? [`es/${at}`, at] : [at, `es/${at}`]
    assert.ok(html.includes(`<link rel="canonical" href="${site}${base}${here}">`), name)
    assert.ok(html.includes(`<a class="language" href="${base}${there}"`), name)
    assert.match(html, new RegExp(`<html lang="${locale}">`), name)
    assert.equal(html.match(/<h1>/g)?.length, 1, name)
    const ids = [...html.matchAll(/ id="([^"]+)"/g)].map((match) => match[1])
    assert.equal(new Set(ids).size, ids.length, `${name}: two parts with the same name`)
    titles.add(/<title>(.*)<\/title>/.exec(html)?.[1] ?? '')
  }
  assert.equal(titles.size, pages.length - 1)
})

test('the button of GitHub has the stars, when the build knows them', () => {
  const button = (locale: Locale, stars?: number) => /<a class="stars".*<\/a>/.exec(homePage(locale, { stars }))?.[0] ?? ''
  assert.match(button('en', 1), /aria-label="OpenDeploy in GitHub: 1 star".*<span class="count">1<\/span>/)
  assert.match(button('es', 0), /aria-label="OpenDeploy en GitHub: 0 estrellas".*<span class="count">0<\/span>/)
  assert.match(button('en', 1234), /: 1,234 stars".*<span class="count">1\.2K<\/span>/)
  assert.match(button('es'), /aria-label="OpenDeploy en GitHub"/)
  assert.doesNotMatch(button('es'), /count/)
  // What is not a number, as the answer of a GitHub that fails, is no number at all.
  assert.deepEqual(['12', '0', '', undefined, 'null', '-1', '<b>'].map(starsOf), [12, 0, undefined, undefined, undefined, undefined, undefined])
})

test('no text is empty, and none is the same in the two languages by mistake', () => {
  const leaves = (value: unknown, at: string): [string, string][] =>
    typeof value === 'string' ? [[at, value]] : Object.entries(value as object).flatMap(([key, part]) => leaves(part, `${at}.${key}`))
  const all = (locale: Locale) => leaves({ home: texts[locale], legal: documents[locale], support: support[locale], requirements: requirements[locale] }, '')
  const spanish = new Map(all('es'))
  // What the code uses, as the name of an image or an address, has to be the same one.
  const isCode = /^\.home\.(?:features|inside|inside\.phone|docs)\.(?:items|gallery)\.\d+\.0$|^\.(?:legal|support)\..*\.(?:id|icon|to|command)$/
  // Names that are the same word.
  const same = new Set(['Docker Compose', 'API', 'admin@grupoefe.net', 'Docker'])
  for (const [at, text] of all('en')) {
    assert.ok(text.trim(), at)
    assert.ok(isCode.test(at) ? spanish.get(at) === text : same.has(text) || spanish.get(at) !== text, `${at}: ${text}`)
  }
  assert.equal(spanish.size, all('en').length)
})

/** The names that GitHub gives to the titles of a guide. */
const titlesOf = (file: string) =>
  [...readFileSync(file, 'utf8').matchAll(/^#+ (.+)$/gm)].map((match) => (match[1] ?? '').toLowerCase().replace(/[^\w\- ]/g, '').replaceAll(' ', '-'))

test('every image is in the two themes, and none is there for nothing', () => {
  const used = new Set(pages.flatMap(({ html }) => [...html.matchAll(/shots\/([\w-]+\.\w+)/g)].map((match) => match[1])))
  assert.deepEqual(readdirSync(path.join(folder, 'shots')).filter((name) => !used.has(name)), [])
  for (const name of used) {
    assert.ok(!name?.endsWith('-light.webp') || used.has(name.replace('-light.', '-dark.')), name)
  }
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
        const file = path.join(root, target.split('/blob/main/')[1] ?? '')
        assert.ok(existsSync(file), `${name}: ${address}`)
        assert.ok(!id || titlesOf(file).includes(id), `${name}: ${address}`)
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

test('the requirements are the ones that the installer checks and the guide says', () => {
  const script = readFileSync(installScript, 'utf8')
  const guide = readFileSync(path.join(root, 'deploy/README.md'), 'utf8')
  // What the script stops for, or warns about.
  assert.match(script, /"\$\{api#1\.\}" -ge 40 .*needs 19\.03 or later/)
  assert.match(script, /OpenDeploy needs 4\.4 or later/)
  assert.match(script, /"\$memory" -lt 256/)
  assert.match(script, /port=\$\{port:-9700\}/)
  for (const fact of ['19.03', '4.4', '256 MB', '50 MB', '20 MB', '1 GB', 'amd64', 'arm64', 'Chrome or Edge 114, Safari 17, Firefox 128']) {
    assert.ok(guide.includes(fact), `deploy/README.md does not say ${fact}`)
    for (const locale of ['en', 'es'] as const) {
      assert.ok(JSON.stringify(requirements[locale].needs).includes(locale === 'es' ? fact.replace(' or ', ' o ') : fact), `${locale}: ${fact}`)
    }
  }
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
