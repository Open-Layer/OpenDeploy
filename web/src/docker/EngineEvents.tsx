import { createContext, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import type { EngineEvent } from '../api/schema.ts'
import { useStream, type Stream } from '../api/useStream.ts'
import { useServer, useServers } from '../servers/ServersProvider.tsx'
import { troubleOf } from '../servers/Trouble.tsx'

export interface EventRow extends EngineEvent {
  /** The order of arrival, to tell apart two events that are the same. */
  key: number
}

interface Feed {
  /** The last events, from the newest one. The list is another one after each change. */
  rows: () => readonly EventRow[]
  /** Calls a function after each event, until the function that it returns is called. */
  subscribe: (listener: (event: EngineEvent) => void) => () => void
}

const FeedContext = createContext<Feed | null>(null)
const StreamContext = createContext<Stream | null>(null)

/** How many events the panel remembers. */
const kept = 1000

/**
 * Follows what happens in the Docker of a server, once for all its pages. The
 * lists use it to load again when something changes, whoever changed it. Each
 * server has its own: give this the identifier of the server as its key.
 */
export function EngineEventsProvider({ server, children }: { server: number; children: ReactNode }) {
  const rows = useRef<readonly EventRow[]>([])
  const listeners = useRef(new Set<(event: EngineEvent) => void>())
  const nextKey = useRef(1)
  // Docker remembers its last events: start with the ones of the last hour.
  const [since] = useState(() => new Date(Date.now() - 3_600_000).toISOString())

  const stream = useStream('systemEvents', {
    server,
    // A stream that connects again asks for what came after its last event.
    input: () => ({ query: { since: rows.current[0]?.time ?? since } }),
    onEvent: (event) => {
      rows.current = [{ ...event, key: nextKey.current++ }, ...rows.current].slice(0, kept)
      for (const listener of listeners.current) {
        listener(event)
      }
    },
  })

  // The end of the events is the first sign of a server that is not there.
  const { reload } = useServers()
  const { state, error } = stream
  useEffect(() => {
    if (state === 'waiting' && error) {
      reload()
    }
  }, [state, error, reload])

  const feed = useMemo<Feed>(
    () => ({
      rows: () => rows.current,
      subscribe: (listener) => {
        listeners.current.add(listener)
        return () => listeners.current.delete(listener)
      },
    }),
    [],
  )
  return (
    <FeedContext value={feed}>
      <StreamContext value={stream}>{children}</StreamContext>
    </FeedContext>
  )
}

function useFeed(): Feed {
  const feed = useContext(FeedContext)
  if (!feed) {
    throw new Error('the events of Docker need an EngineEventsProvider')
  }
  return feed
}

/** The last events of Docker, from the newest one, and the state of their stream. */
export function useEngineEvents(): { rows: readonly EventRow[]; stream: Stream } {
  const feed = useFeed()
  const stream = useContext(StreamContext) ?? { state: 'paused', error: undefined }
  return { rows: useSyncExternalStore(feed.subscribe, feed.rows), stream }
}

/**
 * Says whether an event is a command that ran inside a container. Docker
 * runs one for each health check, so they are many, and they change nothing.
 */
export function isCommand(event: EngineEvent): boolean {
  return event.action.startsWith('exec_')
}

/** How long to wait for more events before loading again. One action makes several. */
const quiet = 250

/** Loads something again when Docker says that a kind of resource changed, and when its server is back. */
export function useRefreshOn(types: string, reload: () => void): void {
  const feed = useFeed()
  const { server } = useServer()
  const usable = server.state === 'connected' && troubleOf(server) === undefined
  const before = useRef(usable)
  useEffect(() => {
    if (usable && !before.current) {
      reload()
    }
    before.current = usable
  }, [usable, reload])
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const wanted = types.split(' ')
    const stop = feed.subscribe((event) => {
      if (timer === undefined && wanted.includes(event.type) && !isCommand(event)) {
        timer = setTimeout(() => {
          timer = undefined
          reload()
        }, quiet)
      }
    })
    return () => {
      stop()
      clearTimeout(timer)
    }
  }, [feed, types, reload])
}
