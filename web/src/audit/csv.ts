import type { AuditEntry } from '../api/schema.ts'

const columns = ['at', 'last_at', 'times', 'user', 'known', 'token', 'address', 'server', 'action', 'outcome', 'code', 'details'] as const

/**
 * A value of a CSV file, as RFC 4180 says. Somebody can write a formula as the
 * name of a container, and a spreadsheet would run it: a quote before it makes
 * it a text.
 */
export function cellOf(value: string | number | boolean): string {
  const text = String(value)
  const safe = /^[=+\-@\t\r\n]/.test(text) ? `'${text}` : text
  return /[",\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe
}

/** Writes entries of the audit log as a CSV file. It has the names of the API, so it is the same in every language. */
export function csvOf(entries: readonly AuditEntry[], serverOf: (entry: AuditEntry) => string): string {
  const rows = entries.map((entry) => [
    entry.at,
    entry.lastAt,
    entry.times,
    entry.username,
    entry.known,
    entry.token,
    entry.remote,
    serverOf(entry),
    entry.action,
    entry.outcome,
    entry.code,
    entry.facts.map(({ name, value }) => `${name}: ${value}`).join('; '),
  ])
  return [columns, ...rows].map((row) => `${row.map(cellOf).join(',')}\r\n`).join('')
}
