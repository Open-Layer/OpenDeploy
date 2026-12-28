// The translations of the interface, without a library: a tree of texts for
// each language, values between braces, and the plural rules of the browser.

import { en, enAudit, enFieldProblems, enPermissions, enProblems } from '../locales/en.ts'
import { es, esAudit, esFieldProblems, esPermissions, esProblems } from '../locales/es.ts'

/** A text with a form for one and a form for the other numbers. */
export interface Plural {
  one: string
  other: string
}

/** The shape of the texts of every language: the one of English. */
export type Messages = typeof en

type Leaves<T, Prefix extends string = ''> = {
  [K in keyof T & string]: T[K] extends string | Plural ? `${Prefix}${K}` : Leaves<T[K], `${Prefix}${K}.`>
}[keyof T & string]

/** The key of a text, as "nav.containers". */
export type MessageKey = Leaves<Messages>

/** The values of a text. A plural needs "count". */
export type Params = Record<string, string | number>

export const locales = ['en', 'es'] as const
export type Locale = (typeof locales)[number]

/** The name of each language, in that language. */
export const localeNames: Record<Locale, string> = { en: 'English', es: 'Español' }

export const catalog: Record<Locale, Messages> = { en, es }
export const problems: Record<Locale, Record<string, string>> = { en: enProblems, es: esProblems }
export const fieldProblems: Record<Locale, Record<string, string>> = { en: enFieldProblems, es: esFieldProblems }
export const permissionNames: Record<Locale, Record<string, string>> = { en: enPermissions, es: esPermissions }

/** The groups of names of the audit log: what somebody did, its kind, and what it was about. */
export type AuditGroup = 'actions' | 'areas' | 'facts'
export const auditNames: Record<Locale, Record<AuditGroup, Record<string, string>>> = { en: enAudit, es: esAudit }

export const localeKey = 'opendeploy.locale'

/**
 * The language of the panel: the one that the user chose, or the first one
 * of the browser that the panel has, or English.
 */
export function detectLocale(stored: string | null, preferred: readonly string[]): Locale {
  const known = (value: string | null | undefined): Locale | undefined =>
    locales.find((locale) => locale === value?.toLowerCase().split('-')[0])
  return known(stored) ?? preferred.map(known).find((locale) => locale !== undefined) ?? 'en'
}

function isPlural(value: unknown): value is Plural {
  return typeof value === 'object' && value !== null && typeof (value as Plural).other === 'string'
}

/** Finds a text in a tree by its key. */
export function lookup(messages: unknown, key: string): string | Plural | undefined {
  let current: unknown = messages
  for (const part of key.split('.')) {
    if (typeof current !== 'object' || current === null || isPlural(current)) {
      return undefined
    }
    current = (current as Record<string, unknown>)[part]
  }
  return typeof current === 'string' || isPlural(current) ? current : undefined
}

const pluralRules = new Map<string, Intl.PluralRules>()

/** What runs the containers, for a text that says {engine} and does not know which one it is. */
export const defaultEngine = 'Docker'

function fill(text: string, params: Params | undefined): string {
  return text.replace(/\{(\w+)\}/g, (placeholder, name: string) => {
    const value = params?.[name]
    return value === undefined ? (name === 'engine' ? defaultEngine : placeholder) : String(value)
  })
}

/** Returns a text in a language, with its values. */
export function translate(locale: Locale, key: MessageKey, params?: Params): string {
  const found = lookup(catalog[locale], key) ?? lookup(catalog.en, key)
  if (found === undefined) {
    return key
  }
  if (typeof found === 'string') {
    return fill(found, params)
  }
  let rules = pluralRules.get(locale)
  if (!rules) {
    rules = new Intl.PluralRules(locale)
    pluralRules.set(locale, rules)
  }
  const count = Number(params?.count ?? 0)
  return fill(rules.select(count) === 'one' ? found.one : found.other, params)
}

/** Returns the message of an error of the API, by its code. */
export function problemMessage(locale: Locale, code: string, params?: Params): string {
  const own = problems[locale]
  return fill(own[code] ?? problems.en[code] ?? own.unknown ?? code, params)
}

/**
 * Returns the message of a field that the API refused. A message for that
 * field wins over the one for any field, and every field that holds a
 * password shares the messages of "password".
 */
export function fieldProblemMessage(locale: Locale, field: string, code: string, params?: Params): string {
  const name = (field.split('.').at(-1) ?? field).replace(/\[\d+\]$/, '')
  const keys = [`${name}.${code}`, ...(/password$/i.test(name) ? [`password.${code}`] : []), code, 'unknown']
  for (const key of keys) {
    const found = fieldProblems[locale][key] ?? fieldProblems.en[key]
    if (found !== undefined) {
      return fill(found, params)
    }
  }
  return code
}

/** Returns what a permission of the roles allows. */
export function permissionName(locale: Locale, permission: string): string {
  return permissionNames[locale][permission] ?? permissionNames.en[permission] ?? permission
}

/** Returns the text for a name of the audit log, as the operation that somebody did. */
export function auditName(locale: Locale, group: AuditGroup, name: string): string {
  return auditNames[locale][group][name] ?? auditNames.en[group][name] ?? name
}

/**
 * Returns why the panel refused something, for the audit log. The code can be
 * the one of an error, or the one of a field after its name, as "days.too_large".
 */
export function reasonMessage(locale: Locale, code: string): string {
  const found = problems[locale][code] ?? problems.en[code]
  if (found !== undefined) {
    return fill(found, undefined)
  }
  const dot = code.lastIndexOf('.')
  return dot < 0 ? code : fieldProblemMessage(locale, code.slice(0, dot), code.slice(dot + 1))
}

/** The groups of texts for names that come from Docker. */
export type NameGroup = 'system.events.types' | 'system.events.actions'

/**
 * Returns the text for a name that comes from Docker, as the action of an
 * event. Docker has more names than the panel has texts: a name without a
 * text is shown as it is.
 */
export function nameMessage(locale: Locale, group: NameGroup, name: string): string {
  if (name.includes('.')) {
    return name
  }
  const found = lookup(catalog[locale], `${group}.${name}`) ?? lookup(catalog.en, `${group}.${name}`)
  return typeof found === 'string' ? found : name
}

/** Lists the keys of the texts of a tree. */
export function keysOf(messages: unknown, prefix = ''): string[] {
  if (typeof messages !== 'object' || messages === null) {
    return []
  }
  return Object.entries(messages).flatMap(([name, value]) =>
    typeof value === 'string' || isPlural(value) ? [prefix + name] : keysOf(value, `${prefix}${name}.`),
  )
}

/** Lists the names of the values of a text, as ["count", "name"]. */
export function placeholdersOf(text: string | Plural): string[] {
  const all = typeof text === 'string' ? text : `${text.one} ${text.other}`
  return [...new Set([...all.matchAll(/\{(\w+)\}/g)].map((match) => match[1] ?? ''))].sort()
}
