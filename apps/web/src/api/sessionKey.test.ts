import assert from 'node:assert/strict'
import { afterEach, beforeEach, test } from 'node:test'
import { call } from './client.ts'
import { forgetSessionKey, keepSessionKey, sessionKey, socketProtocols } from './sessionKey.ts'
import { follow } from './stream.ts'

const realFetch = globalThis.fetch
const realStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')

/** The storage of a browser, or one that a person forbade. */
function useStorage(storage: Partial<Storage> | undefined): void {
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    get() {
      if (!storage) {
        throw new Error('the browser forbids it')
      }
      return storage
    },
  })
}

function memory(): Partial<Storage> {
  const values = new Map<string, string>()
  return {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => void values.set(key, value),
    removeItem: (key) => void values.delete(key),
  }
}

beforeEach(() => useStorage(memory()))

afterEach(() => {
  forgetSessionKey()
  globalThis.fetch = realFetch
  if (realStorage) {
    Object.defineProperty(globalThis, 'localStorage', realStorage)
  } else {
    Reflect.deleteProperty(globalThis, 'localStorage')
  }
})

/** Records the headers of the requests, and answers with an empty stream. */
function recordHeaders(): Headers[] {
  const seen: Headers[] = []
  globalThis.fetch = async (_url, init) => {
    seen.push(new Headers(init?.headers))
    return new Headers(init?.headers).get('Accept') === 'text/event-stream'
      ? new Response('event: end\ndata: {}\n\n', { headers: { 'Content-Type': 'text/event-stream' } })
      : new Response('{}')
  }
  return seen
}

test('every request has the key of the session', async () => {
  const seen = recordHeaders()
  await call('metaHealth')
  keepSessionKey('abc')
  await call('metaHealth')
  await follow('systemEvents', { path: { server: 1 } }, { signal: new AbortController().signal, onEvent: () => undefined })
  forgetSessionKey()
  await call('metaHealth')
  assert.deepEqual(
    seen.map((headers) => headers.get('OpenDeploy-Session-Key')),
    [null, 'abc', 'abc', null],
  )
})

test('a WebSocket offers the key as a protocol', () => {
  assert.deepEqual(socketProtocols(), ['opendeploy.terminal'])
  keepSessionKey('abc')
  assert.deepEqual(socketProtocols(), ['opendeploy.terminal', 'opendeploy.key.abc'])
})

test('the session of another tab replaces the one of this page', () => {
  keepSessionKey('mine')
  localStorage.setItem('opendeploy.session-key', 'theirs')
  assert.equal(sessionKey(), 'theirs')
})

test('a browser that forbids storage keeps the key while the page is open', () => {
  useStorage(undefined)
  assert.equal(sessionKey(), undefined)
  keepSessionKey('abc')
  assert.equal(sessionKey(), 'abc')
  forgetSessionKey()
  assert.equal(sessionKey(), undefined)
})
