import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../api/client.ts'
import type { Problem } from '../api/schema.ts'
import { fieldProblemMessage, loadTexts, problemMessage, translate } from '../i18n/messages.ts'
import { accessIn, stackErrors, subjectOf, type Texts } from './problems.ts'

await loadTexts('en')

const texts: Texts = {
  t: (key, params) => translate('en', key, params),
  problem: (code) => problemMessage('en', code),
  fieldProblem: (field, code) => fieldProblemMessage('en', field, code),
}
const source = { file: 'services:\n  web:\n    image: a\n    build: .\n  db:\n    image: b\n', variables: "A=1\nB='x\n" }

function refused(status: number, code: string, detail: string, errors?: Problem['errors']): ApiError {
  return new ApiError(status, code, detail, { type: 'about:blank', title: '', status, code, detail, requestId: '', errors } as Problem)
}

test('the problem of a field is in its line, in the language of the person', () => {
  const found = stackErrors(
    refused(422, 'stack.invalid_file', 'the panel cannot use this file', [
      { field: 'services.web.build', code: 'unsupported', detail: 'the panel does not support this field' },
      { field: 'services.db.depends_on', code: 'undefined', detail: 'cache' },
    ]),
    source,
    texts,
  )
  assert.equal(found.form, undefined)
  assert.deepEqual(found.file, [
    { line: 4, field: 'services.web.build', message: 'The panel does not support this field.', detail: undefined },
    { line: 5, field: 'services.db.depends_on', message: 'The file does not describe what this field uses.', detail: 'cache' },
  ])
})

test('the access that somebody has to accept has the reasons of each part', () => {
  const error = refused(409, 'stack.needs_approval', '', [
    { field: 'services.web', code: 'privileged' },
    { field: 'services.db', code: 'host_paths' },
    { field: 'services.web', code: 'host_paths' },
  ])
  assert.deepEqual(accessIn(error), [
    { field: 'services.web', reasons: ['privileged', 'host_paths'] },
    { field: 'services.db', reasons: ['host_paths'] },
  ])
  assert.deepEqual(accessIn(refused(409, 'stack.busy', '', [{ field: 'services.web', code: 'privileged' }])), [])
  assert.deepEqual(accessIn(new Error('another')), [])
})

test('the problems are in the order of the file', () => {
  const at = (field: string) => ({ field, code: 'unsupported', detail: '' })
  const found = stackErrors(refused(422, 'stack.invalid_file', '', [at(''), at('services.db.image'), at(''), at('services.web.build')]), source, texts)
  assert.deepEqual(found.file.map((spot) => spot.line), [4, 6, undefined, undefined])
})

test('what the parser says has a line when it names one', () => {
  const lineOf = (detail: string) => stackErrors(refused(422, 'stack.invalid_file', detail), source, texts).file[0]?.line
  assert.equal(lineOf('yaml: line 3: did not find expected key'), 3)
  assert.equal(lineOf('yaml: line 7: did not find expected node content'), 6)
  assert.equal(lineOf('error while interpolating services.db.image: required variable A is missing a value'), 6)
  assert.equal(lineOf('service "db" has something'), 5)
  assert.equal(lineOf('empty compose file'), undefined)

  const variables = stackErrors(refused(422, 'stack.invalid_variables', "line 2: unterminated quoted value 'x"), source, texts)
  assert.deepEqual(variables.file, [])
  assert.deepEqual(variables.variables, [{ line: 2, field: '', message: 'The variables have a mistake.', detail: "line 2: unterminated quoted value 'x" }])
})

test('an option that gives access to the server says which one', () => {
  const found = stackErrors(
    refused(403, 'container.host_access', 'privileged, host_paths', [{ field: 'services.web', code: 'container.host_access', detail: 'privileged, host_paths' }]),
    source,
    texts,
  )
  assert.equal(found.file[0]?.line, 2)
  assert.equal(found.file[0]?.detail, 'privileged mode, paths of the server')
})

test('the rest goes to the name or to the form, and nothing is hidden', () => {
  assert.equal(stackErrors(refused(409, 'stack.name_taken', ''), source, texts).name, 'Another stack has this name.')
  const invalid = stackErrors(refused(422, 'request.invalid', '', [{ field: 'name', code: 'invalid_format', detail: '' }, { field: 'file', code: 'too_long', detail: '' }]), source, texts)
  assert.equal(invalid.name, 'Use lower case letters, digits, dashes and underscores.')
  assert.equal(invalid.file[0]?.message, 'It is too long.')
  assert.equal(invalid.form, undefined)
  assert.equal(stackErrors(refused(409, 'stack.busy', 'x'), source, texts).form, 'Another change of this stack is running. Wait for it to end.')
  assert.equal(stackErrors(new Error('x'), source, texts).form, problemMessage('en', 'unknown'))
  assert.ok(stackErrors(refused(422, 'request.invalid', '', [{ field: 'other', code: 'invalid', detail: '' }]), source, texts).form)
})

test('subjectOf says what a deployment failed with', () => {
  assert.equal(subjectOf({ field: 'services.web' }, texts), 'Service web')
  assert.equal(subjectOf({ field: 'volumes.data.x' }, texts), 'Volume data.x')
  assert.equal(subjectOf({ field: '' }, texts), undefined)
})
