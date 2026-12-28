import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { ApiError, call, onSessionEnded } from '../api/client.ts'
import type { NewSession, Permission, Session } from '../api/schema.ts'
import { forgetSessionKey, keepSessionKey } from '../api/sessionKey.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { locales } from '../i18n/messages.ts'
import { useTheme } from '../theme/ThemeProvider.tsx'

/**
 * What the panel shows:
 * - loading: it is asking the server.
 * - unreachable: the server does not answer.
 * - setup: the panel has no users, and needs its first administrator.
 * - setupClosed: it has no users, and the time to create the first one is over.
 * - anonymous: nobody is logged in.
 * - signedIn: a user is logged in.
 */
export type Phase = 'loading' | 'unreachable' | 'setup' | 'setupClosed' | 'anonymous' | 'signedIn'

interface SessionState {
  phase: Phase
  /** The user that is logged in, and what it can do. */
  session: Session | undefined
  /** True when the session ended by itself, and not with a logout. */
  expired: boolean
  /** The error that made the panel unreachable. */
  error: ApiError | undefined
  /**
   * Says whether the user has a permission. It only decides what the
   * interface shows: the server checks every request.
   */
  can: (permission: Permission) => boolean
  /** Uses the session that a login, the setup or a new password started. */
  start: (started: NewSession) => void
  /** Updates the session after the user changed its account. */
  update: (session: Session) => void
  logout: () => Promise<void>
  /** Asks the server again, after it did not answer. */
  retry: () => void
}

const SessionContext = createContext<SessionState | null>(null)

export function SessionProvider({ children }: { children: ReactNode }) {
  const { setLocale } = useI18n()
  const { setChoice } = useTheme()
  const [phase, setPhase] = useState<Phase>('loading')
  const [session, setSession] = useState<Session>()
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState<ApiError>()
  const [attempt, setAttempt] = useState(0)

  // The language and the theme of a user follow it to every browser.
  const applyPreferences = useCallback(
    (next: Session) => {
      const locale = locales.find((value) => value === next.locale)
      if (locale) {
        setLocale(locale)
      }
      setChoice(next.theme)
    },
    [setLocale, setChoice],
  )

  const enter = useCallback(
    (next: Session) => {
      applyPreferences(next)
      setSession(next)
      setExpired(false)
      setPhase('signedIn')
    },
    [applyPreferences],
  )

  const start = useCallback(
    (started: NewSession) => {
      keepSessionKey(started.key)
      enter(started.session)
    },
    [enter],
  )

  useEffect(() => {
    let active = true
    const load = async () => {
      try {
        const status = await call('metaStatus')
        if (!active) {
          return
        }
        if (status.setupRequired) {
          setPhase(status.setupClosed ? 'setupClosed' : 'setup')
          return
        }
        const current = await call('authSession')
        if (active) {
          enter(current)
        }
      } catch (cause) {
        if (!active) {
          return
        }
        if (cause instanceof ApiError && cause.status === 401) {
          setPhase('anonymous')
          return
        }
        setError(cause instanceof ApiError ? cause : new ApiError(0, 'unknown', String(cause)))
        setPhase('unreachable')
      }
    }
    void load()
    return () => {
      active = false
    }
  }, [attempt, enter])

  // While a user is logged in, any request can find that the session is
  // over: it ended by itself, or an administrator changed the user.
  useEffect(() => {
    if (phase !== 'signedIn') {
      return
    }
    onSessionEnded(() => {
      setSession(undefined)
      setExpired(true)
      setPhase('anonymous')
    })
    return () => onSessionEnded(undefined)
  }, [phase])

  const logout = useCallback(async () => {
    try {
      await call('authLogout')
    } catch {
      // The session is over on this side in any case.
    }
    forgetSessionKey()
    setSession(undefined)
    setExpired(false)
    setPhase('anonymous')
  }, [])

  const retry = useCallback(() => {
    setPhase('loading')
    setAttempt((value) => value + 1)
  }, [])

  const state = useMemo<SessionState>(
    () => ({
      phase,
      session,
      expired,
      error,
      can: (permission) => session?.permissions.includes(permission) ?? false,
      start,
      update: setSession,
      logout,
      retry,
    }),
    [phase, session, expired, error, start, logout, retry],
  )
  return <SessionContext value={state}>{children}</SessionContext>
}

export function useSession(): SessionState {
  const state = useContext(SessionContext)
  if (!state) {
    throw new Error('useSession needs a SessionProvider')
  }
  return state
}
