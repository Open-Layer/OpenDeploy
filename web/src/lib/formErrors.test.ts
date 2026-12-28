import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ApiError } from '../api/client.ts'
import type { Problem } from '../api/schema.ts'
import { formErrors } from './formErrors.ts'

const texts = {
  problem: (code: string) => `problem:${code}`,
  fieldProblem: (field: string, code: string) => `${field}:${code}`,
}

function invalid(...errors: { field: string; code: string }[]): ApiError {
  const problem: Problem = { type: 'about:blank', title: 'Unprocessable Entity', status: 422, code: 'request.invalid', errors }
  return new ApiError(422, 'request.invalid', 'the request is not valid', problem)
}

test('an error about a field of the form goes next to that field', () => {
  const result = formErrors(invalid({ field: 'username', code: 'invalid_format' }, { field: 'password', code: 'too_short' }), ['username', 'password'], texts)
  assert.deepEqual(result, { form: undefined, fields: { username: 'username:invalid_format', password: 'password:too_short' } })
})

test('an error about a field that the form does not show is not hidden', () => {
  const result = formErrors(invalid({ field: 'username', code: 'required' }, { field: 'role', code: 'not_allowed' }), ['username'], texts)
  assert.deepEqual(result, { form: 'problem:request.invalid', fields: { username: 'username:required' } })
})

test('a field that has the code of another error says that one', () => {
  const result = formErrors(invalid({ field: 'place', code: 'backup.denied' }), ['name'], texts)
  assert.deepEqual(result, { form: 'problem:backup.denied', fields: {} })
})

test('the first error of a field wins', () => {
  const result = formErrors(invalid({ field: 'password', code: 'too_short' }, { field: 'password', code: 'too_simple' }), ['password'], texts)
  assert.equal(result.fields.password, 'password:too_short')
})

test('the name of a field is the last part of its path', () => {
  const result = formErrors(invalid({ field: 'owner.email', code: 'required' }), ['email'], texts)
  assert.deepEqual(result, { form: undefined, fields: { email: 'owner.email:required' } })
})

test('an error without fields goes above the form', () => {
  const result = formErrors(new ApiError(401, 'auth.invalid_credentials', 'wrong'), ['username', 'password'], texts)
  assert.deepEqual(result, { form: 'problem:auth.invalid_credentials', fields: {} })
})

test('an error that is not of the API gets the generic message', () => {
  assert.deepEqual(formErrors(new TypeError('boom'), [], texts), { form: 'problem:unknown', fields: {} })
})

test('what Docker said goes with the message that it explains', () => {
  const problem = (code: string) => new ApiError(409, code, '', { type: 'about:blank', title: 'Conflict', status: 409, code, detail: 'port is already allocated' })
  assert.deepEqual(formErrors(problem('container.port_taken'), [], texts), {
    form: 'problem:container.port_taken',
    fields: {},
    detail: 'port is already allocated',
  })
  // The other errors have a text of the panel, and nothing in English.
  assert.deepEqual(formErrors(problem('user.last_admin'), [], texts), { form: 'problem:user.last_admin', fields: {} })
})
