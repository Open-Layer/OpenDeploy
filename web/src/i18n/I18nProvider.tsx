import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { readStored, removeStored, writeStored } from '../lib/storage.ts'
import {
  auditName,
  detectLocale,
  fieldProblemMessage,
  localeKey,
  nameMessage,
  permissionName,
  problemMessage,
  reasonMessage,
  translate,
  type AuditGroup,
  type Locale,
  type MessageKey,
  type NameGroup,
  type Params,
} from './messages.ts'

interface I18nState {
  locale: Locale
  setLocale: (locale: Locale) => void
  /** Forgets the choice of this browser and uses its language again. */
  followBrowser: () => void
  /** Returns a text in the language of the panel. */
  t: (key: MessageKey, params?: Params) => string
  /** Returns the message of an error of the API, by its code. */
  problem: (code: string) => string
  /** Returns the message of a field that the API refused. */
  fieldProblem: (field: string, code: string) => string
  /** Returns what a permission of the roles allows. */
  permission: (name: string) => string
  /** Returns the text for a name of the audit log. */
  audit: (group: AuditGroup, name: string) => string
  /** Returns why the panel refused something, for the audit log. */
  reason: (code: string) => string
  /** Returns the text for a name that comes from Docker, or the name itself. */
  name: (group: NameGroup, name: string) => string
}

const I18nContext = createContext<I18nState | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => detectLocale(readStored(localeKey), navigator.languages))

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    writeStored(localeKey, next)
    setLocaleState(next)
  }, [])

  const followBrowser = useCallback(() => {
    removeStored(localeKey)
    setLocaleState(detectLocale(null, navigator.languages))
  }, [])

  const state = useMemo<I18nState>(
    () => ({
      locale,
      setLocale,
      followBrowser,
      t: (key, params) => translate(locale, key, params),
      problem: (code) => problemMessage(locale, code),
      fieldProblem: (field, code) => fieldProblemMessage(locale, field, code),
      permission: (name) => permissionName(locale, name),
      audit: (group, name) => auditName(locale, group, name),
      reason: (code) => reasonMessage(locale, code),
      name: (group, name) => nameMessage(locale, group, name),
    }),
    [locale, setLocale, followBrowser],
  )
  return <I18nContext value={state}>{children}</I18nContext>
}

/** Says what runs the containers that the texts inside are about, as "Podman". */
export function EngineWords({ engine, children }: { engine: string; children: ReactNode }) {
  const outside = useI18n()
  const state = useMemo<I18nState>(
    () => ({
      ...outside,
      t: (key, params) => outside.t(key, { engine, ...params }),
      problem: (code) => problemMessage(outside.locale, code, { engine }),
      fieldProblem: (field, code) => fieldProblemMessage(outside.locale, field, code, { engine }),
    }),
    [outside, engine],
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
