import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Token } from './tokens.ts'
import { lineOfField, yamlTokens } from './yaml.ts'

const file = `# A shop
name: shop
services:
  web:
    image: "nginx:\${TAG:-1}" # the page
    command: |
      echo key: value
        # not a comment

    ports:
      - "80:80"
      - target: 90
        published: '91'
    environment: {A: 1, B: "two, three", C: \${D}}
  my.app:
    image: busybox
    volumes:
    - data:/data
    - type: bind
      source: ./x
volumes:
  data:
`

function tokensOf(text: string): string[] {
  return (yamlTokens(text)[0] ?? []).filter((token) => token.kind !== 'plain').map((token) => `${token.kind} ${token.text}`)
}

test('the parts of a line are the line', () => {
  const texts = [file, 'a: "open\nb: \'c\' "d" }]\n\t- : #', 'key: {a: [b, {c: d}\n', "'\\", '- - a: b\n---\n... x', ' \r\na:\r\n', '${', 'x: ${A:-${B}}', '|', ': :', '\u{1f600}: á']
  for (const text of texts) {
    const lines = yamlTokens(text).map((line: Token[]) => line.map((token) => token.text).join(''))
    assert.equal(lines.join('\n'), text)
  }
})

test('yamlTokens tells the parts apart', () => {
  assert.deepEqual(tokensOf('image: nginx:1.29 # a comment'), ['key image', 'mark :', 'comment # a comment'])
  assert.deepEqual(tokensOf('- "80:80"'), ['mark -', 'string "80:80"'])
  assert.deepEqual(tokensOf('url: http://a/#b'), ['key url', 'mark :'])
  assert.deepEqual(tokensOf('replicas: 3'), ['key replicas', 'mark :', 'literal 3'])
  assert.deepEqual(tokensOf('init: true'), ['key init', 'mark :', 'literal true'])
  assert.deepEqual(tokensOf('image: ${NAME}:$TAG$$'), ['key image', 'mark :', 'variable ${NAME}', 'variable $TAG'])
  assert.deepEqual(tokensOf('<<: *common'), ['key <<', 'mark :', 'mark *common'])
  assert.deepEqual(tokensOf('env: {A: 1, "B": x}'), ['key env', 'mark :', 'mark {', 'key A', 'mark :', 'literal 1', 'mark ,', 'key "B"', 'mark :', 'mark }'])
  assert.deepEqual(tokensOf("say: 'it''s'"), ['key say', 'mark :', "string 'it''s'"])
})

test('a text of several lines is a text until it ends', () => {
  const kinds = yamlTokens(file).map((line) => line.map((token) => token.kind))
  assert.deepEqual(kinds[6], ['string'])
  assert.deepEqual(kinds[7], ['string'])
  assert.deepEqual(kinds[9], ['plain', 'key', 'mark'])
  const quoted = yamlTokens('a: "one\n  b: two"\nc: 1').map((line) => line.map((token) => token.kind))
  assert.deepEqual(quoted, [['key', 'mark', 'plain', 'string'], ['string'], ['key', 'mark', 'plain', 'literal']])
})

test('lineOfField finds a field', () => {
  const cases: Record<string, number | undefined> = {
    name: 2,
    services: 3,
    'services.web': 4,
    'services.web.image': 5,
    'services.web.ports': 10,
    'services.web.ports[0]': 11,
    'services.web.ports[1]': 12,
    'services.web.ports[1].published': 13,
    'services.web.environment.B': 14,
    // A name can have dots.
    'services.my.app': 15,
    'services.my.app.image': 16,
    // The items can be in the same column as the name of the list.
    'services.my.app.volumes[1].source': 20,
    'volumes.data': 22,
    // What the file does not have is where it would be.
    'services.web.depends_on': 4,
    'services.other': 3,
    'services.web.ports[7]': 10,
    // The text of a field is not a field.
    'services.web.command.echo key': 6,
    networks: undefined,
    '': undefined,
  }
  for (const [field, line] of Object.entries(cases)) {
    assert.equal(lineOfField(file, field), line, field)
  }
  assert.equal(lineOfField('services: {web: {build: .}}', 'services.web.build'), 1)
  assert.equal(lineOfField('', 'services'), undefined)
})

test('a large file does not take long', () => {
  const large = file.repeat(600)
  const start = performance.now()
  yamlTokens(large)
  lineOfField(large, 'services.web.image')
  assert.ok(performance.now() - start < 2000)
  for (const hard of ['a'.repeat(200_000), ' '.repeat(200_000), '$'.repeat(100_000), '#'.repeat(100_000), 'a:'.repeat(50_000), '"'.repeat(100_000), '{'.repeat(50_000), '- '.repeat(50_000), 'a '.repeat(100_000), 'a' + ' '.repeat(200_000) + 'b', ': '.repeat(50_000), '1'.repeat(100_000) + 'x', '{' + '${'.repeat(50_000), '{' + '"a" '.repeat(50_000), '{' + 'a '.repeat(50_000), '\\'.repeat(100_000), '"a" '.repeat(50_000)]) {
    const before = performance.now()
    yamlTokens(hard)
    assert.ok(performance.now() - before < 2000, `${hard.slice(0, 4)} took ${performance.now() - before} ms`)
  }
})
