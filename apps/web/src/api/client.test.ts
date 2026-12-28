import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { ApiError, call, urlOf } from './client.ts'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

function answer(status: number, body: unknown, contentType = 'application/json'): typeof fetch {
  return async () =>
    new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': contentType } })
}

test('urlOf builds the address of an operation', () => {
  assert.equal(urlOf('metaHealth', undefined, undefined), '/api/v1/health')
  assert.equal(
    urlOf('metaHealth', undefined, { all: true, tag: ['a b', 'c'], skipped: undefined, empty: '' }),
    '/api/v1/health?all=true&tag=a+b&tag=c',
  )
})

test('call returns the result of the operation', async () => {
  let requested: { url: string; init: RequestInit | undefined } | undefined
  globalThis.fetch = async (url, init) => {
    requested = { url: String(url), init }
    return new Response(JSON.stringify({ status: 'ok' }), { status: 200 })
  }
  assert.deepEqual(await call('metaHealth'), { status: 'ok' })
  assert.equal(requested?.url, '/api/v1/health')
  assert.equal(requested?.init?.method, 'GET')
  assert.equal(requested?.init?.credentials, 'same-origin')
  assert.equal(requested?.init?.body, undefined)
})

test('call turns a problem of the API into an error with its code', async () => {
  globalThis.fetch = answer(
    503,
    { type: 'about:blank', title: 'Service Unavailable', status: 503, code: 'health.unavailable', detail: 'the database does not answer' },
    'application/problem+json',
  )
  await assert.rejects(call('metaHealth'), (error: unknown) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 503)
    assert.equal(error.code, 'health.unavailable')
    assert.equal(error.message, 'the database does not answer')
    assert.equal(error.problem?.title, 'Service Unavailable')
    return true
  })
})

test('call reports an answer that is not a problem of the API', async () => {
  globalThis.fetch = async () => new Response('<html>Bad Gateway</html>', { status: 502, statusText: 'Bad Gateway' })
  await assert.rejects(call('metaHealth'), (error: unknown) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 502)
    assert.equal(error.code, 'unknown')
    return true
  })
})

test('call reports a request that does not reach the panel', async () => {
  globalThis.fetch = async () => {
    throw new TypeError('fetch failed')
  }
  await assert.rejects(call('metaHealth'), (error: unknown) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 0)
    assert.equal(error.code, 'network')
    return true
  })
})
