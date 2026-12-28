import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { ApiError } from './client.ts'
import { follow } from './stream.ts'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

/** An answer that sends pieces of text, and then closes or stays open. */
function streamOf(pieces: string[], { open = false, status = 200, contentType = 'text/event-stream; charset=utf-8' } = {}) {
  const encoder = new TextEncoder()
  const requests: { url: string; init: RequestInit | undefined }[] = []
  globalThis.fetch = async (url, init) => {
    requests.push({ url: String(url), init })
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const piece of pieces) {
          controller.enqueue(encoder.encode(piece))
        }
        if (!open) {
          controller.close()
        }
        init?.signal?.addEventListener('abort', () => controller.error(new DOMException('aborted', 'AbortError')))
      },
    })
    return new Response(body, { status, headers: { 'Content-Type': contentType } })
  }
  return requests
}

async function failure(run: Promise<unknown>): Promise<ApiError> {
  try {
    await run
  } catch (error) {
    assert.ok(error instanceof ApiError, `unexpected error: ${String(error)}`)
    return error
  }
  throw new Error('it did not fail')
}

test('follow gives each event and returns when the stream says that it is over', async () => {
  const requests = streamOf(['data: {"time":"a"}\n\ndata: {"ti', 'me":"b"}\n\n', ': ping\n\n', 'event: end\ndata: {}\n\n'])
  const events: unknown[] = []
  let opened = 0
  await follow('systemMetrics', { path: { server: 1 } }, {
    signal: new AbortController().signal,
    onOpen: () => opened++,
    onEvent: (event) => events.push(event),
  })
  assert.deepEqual(events, [{ time: 'a' }, { time: 'b' }])
  assert.equal(opened, 1)
  assert.equal(requests[0]?.url, '/api/v1/servers/1/system/metrics')
  assert.equal(new Headers(requests[0]?.init?.headers).get('Accept'), 'text/event-stream')
  assert.equal(requests[0]?.init?.credentials, 'same-origin')
})

test('follow sends the parameters of the stream', async () => {
  const requests = streamOf(['event: end\ndata: {}\n\n'])
  await follow('systemEvents', { path: { server: 1 }, query: { since: '2026-12-26T12:00:00.5Z' } }, { signal: new AbortController().signal, onEvent: () => {} })
  assert.equal(requests[0]?.url, '/api/v1/servers/1/system/events?since=2026-12-26T12%3A00%3A00.5Z')
})

test('a problem of the stream is an error of the API, and no event comes after it', async () => {
  streamOf([
    'data: {"time":"a"}\n\n',
    'event: problem\ndata: {"type":"about:blank","title":"Service Unavailable","status":503,"code":"engine.unavailable","detail":"Docker does not answer"}\n\n',
    'data: {"time":"late"}\n\n',
  ])
  const events: unknown[] = []
  const error = await failure(follow('systemMetrics', { path: { server: 1 } }, { signal: new AbortController().signal, onEvent: (event) => events.push(event) }))
  assert.equal(error.code, 'engine.unavailable')
  assert.equal(error.status, 503)
  assert.deepEqual(events, [{ time: 'a' }])
})

test('a stream that the API refuses fails with its error', async () => {
  globalThis.fetch = async () =>
    new Response(JSON.stringify({ type: 'about:blank', title: 'Too Many Requests', status: 429, code: 'stream.limit' }), {
      status: 429,
      headers: { 'Content-Type': 'application/problem+json' },
    })
  let opened = false
  const error = await failure(follow('systemMetrics', { path: { server: 1 } }, { signal: new AbortController().signal, onOpen: () => (opened = true), onEvent: () => {} }))
  assert.equal(error.code, 'stream.limit')
  assert.equal(opened, false)
})

test('a connection that closes without an end is a network error', async () => {
  streamOf(['data: {"time":"a"}\n\n'])
  const error = await failure(follow('systemMetrics', { path: { server: 1 } }, { signal: new AbortController().signal, onEvent: () => {} }))
  assert.equal(error.code, 'network')
})

test('a server that does not answer is a network error', async () => {
  globalThis.fetch = async () => {
    throw new TypeError('fetch failed')
  }
  const error = await failure(follow('systemMetrics', { path: { server: 1 } }, { signal: new AbortController().signal, onEvent: () => {} }))
  assert.equal(error.code, 'network')
})

test('an answer that is not a stream is refused', async () => {
  streamOf(['<html>the page of a proxy</html>'], { contentType: 'text/html' })
  const error = await failure(follow('systemMetrics', { path: { server: 1 } }, { signal: new AbortController().signal, onEvent: () => {} }))
  assert.equal(error.code, 'unknown')
})

test('the signal ends a stream that is open', async () => {
  streamOf(['data: {"time":"a"}\n\n'], { open: true })
  const controller = new AbortController()
  const events: unknown[] = []
  const running = follow('systemMetrics', { path: { server: 1 } }, {
    signal: controller.signal,
    onEvent: (event) => {
      events.push(event)
      controller.abort()
    },
  })
  await failure(running)
  assert.deepEqual(events, [{ time: 'a' }])
})
