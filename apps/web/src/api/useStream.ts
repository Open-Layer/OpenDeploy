import { useEffect, useRef, useState } from 'react'
import { ApiError, call, type Input, type ServerInput, type StreamName } from './client.ts'
import type { Operations } from './schema.ts'
import { follow } from './stream.ts'

/**
 * - connecting: it is asking the server.
 * - live: the events arrive.
 * - waiting: the connection failed, and it will try again by itself.
 * - paused: the page is hidden, or the stream is not enabled.
 * - ended: the server said that it is over, or refused it for good.
 */
export type StreamState = 'connecting' | 'live' | 'waiting' | 'paused' | 'ended'

export interface Stream {
  state: StreamState
  /** Why the last connection failed. It goes away when the stream is live again. */
  error: ApiError | undefined
}

interface Options<Name extends StreamName> {
  /** The server that the stream is about. Another one starts it again. */
  server: number
  /**
   * The parameters of a connection. The stream asks for them each time that
   * it connects, so it can ask for what came after the last event that it has.
   */
  input?: () => ServerInput<Name>
  onEvent: (event: Operations[Name]['result']) => void
  /** False keeps the stream closed. */
  enabled?: boolean
  /** Another value starts the stream again, also when it had ended. */
  restart?: string | number
}

/** The errors that another attempt does not change. */
const final = new Set(['auth.forbidden', 'request.invalid', 'container.not_found', 'container.not_running', 'stack.not_found', 'stack.not_managed', 'stack.no_release', 'server.not_found'])

/** The longest wait before trying again. */
const maxWait = 15_000
/** A connection that lasted this long was a good one: the next failure starts the waits again. */
const stable = 10_000

function asApiError(error: unknown): ApiError {
  return error instanceof ApiError ? error : new ApiError(0, 'unknown', String(error))
}

/**
 * Follows a stream of the API while the page is on the screen.
 *
 * It connects again by itself, each time after a longer wait, and it closes
 * the connection while the page is hidden. The functions of the options can
 * change between renders: the stream uses the last ones.
 */
export function useStream<Name extends StreamName>(
  name: Name,
  { server, input, onEvent, enabled = true, restart = '' }: Options<Name>,
): Stream {
  const [stream, setStream] = useState<Stream>({ state: enabled ? 'connecting' : 'paused', error: undefined })
  const latest = useRef({ input, onEvent })
  useEffect(() => {
    latest.current = { input, onEvent }
  })

  useEffect(() => {
    if (!enabled) {
      setStream({ state: 'paused', error: undefined })
      return
    }

    let connection: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let failures = 0
    let finished = false
    let unmounted = false

    const connect = () => {
      clearTimeout(timer)
      if (document.visibilityState !== 'visible') {
        setStream((previous) => ({ state: 'paused', error: previous.error }))
        return
      }
      const own = new AbortController()
      connection = own
      let openedAt = 0
      setStream((previous) => ({ state: 'connecting', error: previous.error }))

      const parts = (latest.current.input?.() ?? {}) as { path?: Record<string, unknown> }
      follow(name, { ...parts, path: { ...parts.path, server } } as unknown as Input<Name>, {
        signal: own.signal,
        onOpen: () => {
          openedAt = Date.now()
          setStream({ state: 'live', error: undefined })
        },
        onEvent: (event) => {
          if (!own.signal.aborted) {
            latest.current.onEvent(event)
          }
        },
      }).then(
        () => {
          if (!own.signal.aborted) {
            finished = true
            setStream({ state: 'ended', error: undefined })
          }
        },
        (reason: unknown) => {
          if (own.signal.aborted) {
            return
          }
          const error = asApiError(reason)
          if (final.has(error.code)) {
            // Trying again changes nothing.
            finished = true
            setStream({ state: 'ended', error })
            return
          }
          if (error.code === 'auth.required') {
            // Ask the session: if it is over, the panel shows the login.
            void call('authSession').catch(() => undefined)
          }
          failures = openedAt !== 0 && Date.now() - openedAt >= stable ? 1 : failures + 1
          setStream({ state: 'waiting', error })
          timer = setTimeout(connect, Math.min(1000 * 2 ** (failures - 1), maxWait))
        },
      )
    }

    const onVisibility = () => {
      if (finished || unmounted) {
        return
      }
      if (document.visibilityState === 'visible') {
        if (!connection || connection.signal.aborted) {
          connect()
        }
      } else {
        clearTimeout(timer)
        connection?.abort()
        setStream((previous) => ({ state: 'paused', error: previous.error }))
      }
    }

    document.addEventListener('visibilitychange', onVisibility)
    connect()
    return () => {
      unmounted = true
      document.removeEventListener('visibilitychange', onVisibility)
      clearTimeout(timer)
      connection?.abort()
    }
  }, [name, server, enabled, restart])

  return stream
}
