import assert from 'node:assert/strict'
import { test } from 'node:test'
import { auditActions, auditAreas, auditFacts, permissions, roles } from '../api/schema.ts'
import {
  detectLocale,
  fieldProblemMessage,
  keysOf,
  loadTexts,
  locales,
  lookup,
  permissionName,
  placeholdersOf,
  problemMessage,
  reasonMessage,
  translate,
} from './messages.ts'

const all = { en: await loadTexts('en'), es: await loadTexts('es') }
const { en, es } = all

test('every language has the same texts as English', () => {
  const expected = keysOf(en.messages).sort()
  assert.ok(expected.length > 0)
  for (const locale of locales) {
    assert.deepEqual(keysOf(all[locale].messages).sort(), expected, `the texts of "${locale}" are not the ones of English`)
  }
})

test('every language has the same values in each text', () => {
  for (const key of keysOf(en.messages)) {
    const expected = placeholdersOf(lookup(en.messages, key) ?? '')
    for (const locale of locales) {
      const found = lookup(all[locale].messages, key)
      assert.ok(found !== undefined, `"${locale}" has no text for ${key}`)
      assert.deepEqual(placeholdersOf(found), expected, `the values of ${key} in "${locale}" are not the ones of English`)
    }
  }
})

test('no text is empty', () => {
  for (const locale of locales) {
    for (const key of keysOf(all[locale].messages)) {
      const found = lookup(all[locale].messages, key)
      const texts = typeof found === 'string' ? [found] : [found?.one, found?.other]
      for (const text of texts) {
        assert.ok(text && text.trim() !== '', `${key} is empty in "${locale}"`)
      }
    }
  }
})

test('every language has the same messages for the errors of the API', () => {
  const expected = Object.keys(en.problems).sort()
  for (const locale of locales) {
    assert.deepEqual(Object.keys(all[locale].problems).sort(), expected, `the errors of "${locale}" are not the ones of English`)
  }
})

test('every language has the same messages for the fields that the API refuses', () => {
  const expected = Object.keys(en.fieldProblems).sort()
  for (const locale of locales) {
    assert.deepEqual(Object.keys(all[locale].fieldProblems).sort(), expected, `the fields of "${locale}" are not the ones of English`)
  }
})

test('every language names every permission and every role of the API', () => {
  for (const locale of locales) {
    assert.deepEqual(Object.keys(all[locale].permissions).sort(), [...permissions].sort(), `the permissions of "${locale}" are not the ones of the API`)
    for (const role of roles) {
      assert.ok(lookup(all[locale].messages, `roles.${role}`), `"${locale}" has no name for the role ${role}`)
    }
  }
})

test('every language names everything that the audit log can say', () => {
  for (const locale of locales) {
    const { actions, areas, facts } = all[locale].audit
    assert.deepEqual(Object.keys(actions).sort(), [...auditActions].sort(), `the actions of "${locale}" are not the ones of the API`)
    assert.deepEqual(Object.keys(areas).sort(), [...auditAreas].sort(), `the areas of "${locale}" are not the ones of the API`)
    assert.deepEqual(Object.keys(facts).sort(), [...auditFacts].sort(), `the facts of "${locale}" are not the ones of the API`)
    for (const [name, text] of [actions, areas, facts].flatMap((group) => Object.entries(group))) {
      assert.ok(text.trim() !== '', `${name} is empty in "${locale}"`)
    }
  }
})

test('the audit log says why with the code of an error or the one of a field', () => {
  assert.equal(reasonMessage('es', 'auth.forbidden'), es.problems['auth.forbidden'])
  assert.equal(reasonMessage('es', 'days.too_large'), es.fieldProblems.too_large)
  assert.equal(reasonMessage('es', 'server.tags[2].too_long'), es.fieldProblems['tags.too_long'])
  assert.equal(reasonMessage('es', 'code.wrong'), es.fieldProblems['code.wrong'])
  assert.equal(reasonMessage('es', 'a_code_that_nobody_knows'), 'a_code_that_nobody_knows')
})

test('fieldProblemMessage prefers the message of the field', () => {
  assert.equal(fieldProblemMessage('en', 'password', 'too_short'), en.fieldProblems['password.too_short'])
  assert.equal(fieldProblemMessage('en', 'newPassword', 'too_short'), en.fieldProblems['password.too_short'])
  assert.equal(fieldProblemMessage('en', 'currentPassword', 'wrong'), en.fieldProblems['currentPassword.wrong'])
  assert.equal(fieldProblemMessage('es', 'username', 'invalid_format'), es.fieldProblems['username.invalid_format'])
  assert.equal(fieldProblemMessage('es', 'role', 'not_allowed'), es.fieldProblems.not_allowed)
  assert.equal(fieldProblemMessage('es', 'owner.email', 'required'), es.fieldProblems.required)
  assert.equal(fieldProblemMessage('es', 'anything', 'a_code_that_nobody_knows'), es.fieldProblems.unknown)
})

test('permissionName translates a permission and falls back to its name', () => {
  assert.equal(permissionName('es', 'users.manage'), es.permissions['users.manage'])
  assert.equal(permissionName('es', 'a.permission.of.the.future'), 'a.permission.of.the.future')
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
  assert.equal(problemMessage('es', 'internal'), es.problems.internal)
  assert.equal(problemMessage('es', 'code.that.nobody.knows'), es.problems.unknown)
})

test('detectLocale prefers the choice of the user, then the browser, then English', () => {
  assert.equal(detectLocale('es', ['en-US']), 'es')
  assert.equal(detectLocale(null, ['fr-FR', 'es-HN', 'en']), 'es')
  assert.equal(detectLocale(null, ['es']), 'es')
  assert.equal(detectLocale('ES-hn', []), 'es')
  assert.equal(detectLocale('klingon', ['de']), 'en')
  assert.equal(detectLocale(null, []), 'en')
})
