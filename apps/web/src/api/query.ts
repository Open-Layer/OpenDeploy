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
  const [attempt, setAttempt] = useState(0)
  const latest = useRef(0)

  useEffect(() => {
    let active = true
    let timer: ReturnType<typeof setTimeout> | undefined

    const run = async () => {
      const id = ++latest.current
      try {
        const data = await load()
        if (active && id === latest.current) {
          setState({ data, error: undefined, loading: false })
        }
      } catch (error) {
        if (active && id === latest.current) {
          setState((previous) => ({ data: previous.data, error: asApiError(error), loading: false }))
        }
      }
      if (active && refreshMs !== undefined) {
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

    void run()
    return () => {
      active = false
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [load, refreshMs, attempt])

  const reload = useCallback(() => setAttempt((value) => value + 1), [])
  return { ...state, reload }
}
