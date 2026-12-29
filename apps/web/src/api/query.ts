import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from './client.ts'

export interface Query<T> {
  /** The last result. It stays while a new one loads. */
  data: T | undefined
  /** The error of the last attempt, if it failed. */
  error: ApiError | undefined
  /** True until the first attempt ends. */
  loading: boolean
  reload: () => void
}

interface Options {
  /** Asks again after this time, while the page is visible. */
  refreshMs?: number
}

function asApiError(error: unknown): ApiError {
  return error instanceof ApiError ? error : new ApiError(0, 'unknown', String(error))
}

/**
 * Loads something from the API and keeps it up to date. The function must
 * keep its identity between renders: wrap it in useCallback.
 */
export function useQuery<T>(load: () => Promise<T>, { refreshMs }: Options = {}): Query<T> {
  const [state, setState] = useState<{ data: T | undefined; error: ApiError | undefined; loading: boolean }>({
    data: undefined,
    error: undefined,
    loading: true,
  })
  const again = useRef<() => void>(undefined)

  useEffect(() => {
    let active = true
    let timer: ReturnType<typeof setTimeout> | undefined
    // The last question, and the one of the answer that is shown. An answer
    // counts although there is a newer question: on a server where something
    // happens all the time, there always is one.
    let asked = 0
    let shown = 0

    const run = async () => {
      const id = ++asked
      const answer = await load().then(
        (data) => ({ data }),
        (error: unknown) => ({ error: asApiError(error) }),
      )
      if (!active || id < shown) {
        return
      }
      shown = id
      setState((previous) => ({ data: 'data' in answer ? answer.data : previous.data, error: 'error' in answer ? answer.error : undefined, loading: false }))
      if (id === asked && refreshMs !== undefined) {
        timer = setTimeout(tick, refreshMs)
      }
    }
    // A hidden page does not ask. It asks as soon as it is visible again.
    const tick = () => {
      if (document.visibilityState === 'visible') {
        void run()
      } else {
        document.addEventListener('visibilitychange', tick, { once: true })
      }
    }
    const stop = () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }

    again.current = () => {
      stop()
      void run()
    }
    void run()
    return () => {
      active = false
      stop()
    }
  }, [load, refreshMs])

  const reload = useCallback(() => again.current?.(), [])
  return { ...state, reload }
}
