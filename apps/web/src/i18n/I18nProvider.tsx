import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { readStored, removeStored, writeStored } from '../lib/storage.ts'
import {
  auditName,
  detectLocale,
  fieldProblemMessage,
  loadTexts,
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

/** The language of this browser: the one that somebody chose here, or its own. */
export function browserLocale(): Locale {
  return detectLocale(readStored(localeKey), navigator.languages)
}

/** Gives the texts to the panel. The ones of the first language have to be loaded. */
export function I18nProvider({ first, children }: { first: Locale; children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(first)
  const wanted = useRef<Locale>(first)

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  // The panel stays in the language that it has until the other one is here.
  const change = useCallback(async (next: Locale) => {
    wanted.current = next
    try {
      await loadTexts(next)
    } catch {
      return
    }
    if (wanted.current === next) {
      setLocaleState(next)
    }
  }, [])

  const setLocale = useCallback(
    (next: Locale) => {
      writeStored(localeKey, next)
      void change(next)
    },
    [change],
  )

  const followBrowser = useCallback(() => {
    removeStored(localeKey)
    void change(browserLocale())
  }, [change])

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
