// The streams of the API: operations that answer with one event after
// another, as the metrics of the server, until the page stops listening.

import { ApiError, problemOf, urlOf, type Input, type StreamName } from './client.ts'
import { operations, type Operations, type Problem } from './schema.ts'
import { eventParser } from './sse.ts'

interface Listener<Name extends StreamName> {
  /** Ends the stream. After it, follow neither calls back nor fails. */
  signal: AbortSignal
  /** Called when the server accepted the stream. */
  onOpen?: () => void
  onEvent: (event: Operations[Name]['result']) => void
}

function lost(): ApiError {
  return new ApiError(0, 'network', 'the panel does not answer')
}

/**
 * Follows a stream of the API.
 *
 * It returns when the server says that the stream is over, and that asking
 * again brings nothing. It fails with the error of the API when the server
 * refuses the stream or ends it with a problem, and with a network error when
 * the connection is lost: then the caller can connect again.
 */
export async function follow<Name extends StreamName>(
  name: Name,
  input: Input<Name> | undefined,
  { signal, onOpen, onEvent }: Listener<Name>,
): Promise<void> {
  const parts = (input ?? {}) as { path?: Record<string, unknown>; query?: Record<string, unknown>; body?: unknown }
  const init: RequestInit = {
    method: operations[name].method,
    credentials: 'same-origin',
    headers: { Accept: 'text/event-stream' },
    // A stream is never an answer that the browser kept.
    cache: 'no-store',
    signal,
  }
  if (parts.body !== undefined) {
    init.body = JSON.stringify(parts.body)
    init.headers = { ...init.headers, 'Content-Type': 'application/json' }
  }

  let response: Response
  try {
    response = await fetch(urlOf(name, parts.path, parts.query), init)
  } catch {
    throw lost()
  }
  if (!response.ok) {
    throw await problemOf(response)
  }
  if (!response.body || !(response.headers.get('Content-Type') ?? '').startsWith('text/event-stream')) {
    // Something between the browser and the panel answered in its place.
    throw new ApiError(response.status, 'unknown', 'the answer is not a stream')
  }
  onOpen?.()

  let ended = false
  let problem: ApiError | undefined
  const parse = eventParser((event) => {
    if (ended || problem) {
      return
    }
    if (event.name === 'end') {
      ended = true
    } else if (event.name === 'problem') {
      const value = JSON.parse(event.data) as Problem
      problem = new ApiError(value.status, value.code, value.detail ?? value.title, value)
    } else if (event.name === '') {
      onEvent(JSON.parse(event.data) as Operations[Name]['result'])
    }
  })

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  try {
    while (!ended && !problem) {
      const { done, value } = await reader.read()
      if (done) {
        break
      }
      parse(decoder.decode(value, { stream: true }))
    }
  } catch {
    throw lost()
  } finally {
    void reader.cancel().catch(() => undefined)
  }
  if (problem) {
    throw problem
  }
  if (!ended) {
    // The connection closed, and the server did not say that it was over.
    throw lost()
  }
}
