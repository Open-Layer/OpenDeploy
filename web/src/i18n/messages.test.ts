import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  catalog,
  detectLocale,
  keysOf,
  locales,
  lookup,
  placeholdersOf,
  problemMessage,
  problems,
  translate,
} from './messages.ts'

test('every language has the same texts as English', () => {
  const expected = keysOf(catalog.en).sort()
  assert.ok(expected.length > 0)
  for (const locale of locales) {
    assert.deepEqual(keysOf(catalog[locale]).sort(), expected, `the texts of "${locale}" are not the ones of English`)
  }
})

test('every language has the same values in each text', () => {
  for (const key of keysOf(catalog.en)) {
    const expected = placeholdersOf(lookup(catalog.en, key) ?? '')
    for (const locale of locales) {
      const found = lookup(catalog[locale], key)
      assert.ok(found !== undefined, `"${locale}" has no text for ${key}`)
      assert.deepEqual(placeholdersOf(found), expected, `the values of ${key} in "${locale}" are not the ones of English`)
    }
  }
})

test('no text is empty', () => {
  for (const locale of locales) {
    for (const key of keysOf(catalog[locale])) {
      const found = lookup(catalog[locale], key)
      const texts = typeof found === 'string' ? [found] : [found?.one, found?.other]
      for (const text of texts) {
        assert.ok(text && text.trim() !== '', `${key} is empty in "${locale}"`)
      }
    }
  }
})

test('every language has the same messages for the errors of the API', () => {
  const expected = Object.keys(problems.en).sort()
  for (const locale of locales) {
    assert.deepEqual(Object.keys(problems[locale]).sort(), expected, `the errors of "${locale}" are not the ones of English`)
  }
})

test('translate returns the text of the language', () => {
  assert.equal(translate('en', 'nav.containers'), 'Containers')
  assert.equal(translate('es', 'nav.containers'), 'Contenedores')
})

test('lookup fills values and chooses the plural form', () => {
  const messages = {
    greeting: 'Hello, {name}. You have {count} tasks.',
    items: { one: '{count} item', other: '{count} items' },
    group: { inner: 'deep' },
  }
  assert.equal(lookup(messages, 'group.inner'), 'deep')
  assert.equal(lookup(messages, 'group'), undefined)
  assert.equal(lookup(messages, 'group.inner.more'), undefined)
  assert.equal(lookup(messages, 'missing'), undefined)
  assert.deepEqual(lookup(messages, 'items'), { one: '{count} item', other: '{count} items' })
  assert.deepEqual(placeholdersOf('Hello, {name}. You have {count} tasks.'), ['count', 'name'])
  assert.deepEqual(placeholdersOf({ one: '{count} item', other: '{count} items' }), ['count'])
})

test('problemMessage translates a code and falls back', () => {
  assert.equal(problemMessage('es', 'internal'), problems.es.internal)
  assert.equal(problemMessage('es', 'code.that.nobody.knows'), problems.es.unknown)
})

test('detectLocale prefers the choice of the user, then the browser, then English', () => {
  assert.equal(detectLocale('es', ['en-US']), 'es')
  assert.equal(detectLocale(null, ['fr-FR', 'es-HN', 'en']), 'es')
  assert.equal(detectLocale(null, ['es']), 'es')
  assert.equal(detectLocale('ES-hn', []), 'es')
  assert.equal(detectLocale('klingon', ['de']), 'en')
  assert.equal(detectLocale(null, []), 'en')
})
