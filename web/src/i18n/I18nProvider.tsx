import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { readPreference, writePreference } from '../lib/storage.ts'
import {
  detectLocale,
  localeKey,
  problemMessage,
  translate,
  type Locale,
  type MessageKey,
  type Params,
} from './messages.ts'

interface I18nState {
  locale: Locale
  setLocale: (locale: Locale) => void
  /** Returns a text in the language of the panel. */
  t: (key: MessageKey, params?: Params) => string
  /** Returns the message of an error of the API, by its code. */
  problem: (code: string) => string
}

const I18nContext = createContext<I18nState | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => detectLocale(readPreference(localeKey), navigator.languages))

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    writePreference(localeKey, next)
    setLocaleState(next)
  }, [])

  const state = useMemo<I18nState>(
    () => ({
      locale,
      setLocale,
      t: (key, params) => translate(locale, key, params),
      problem: (code) => problemMessage(locale, code),
    }),
    [locale, setLocale],
  )
  return <I18nContext value={state}>{children}</I18nContext>
}

export function useI18n(): I18nState {
  const state = useContext(I18nContext)
  if (!state) {
    throw new Error('useI18n needs an I18nProvider')
  }
  return state
}
