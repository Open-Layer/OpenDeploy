import type { HealthCheck, HealthCheckFields, HealthHistory } from '../api/schema.ts'

export type CheckState = 'up' | 'down' | 'waiting' | 'paused'

/** How a health check is now. */
export function stateOf({ enabled, state }: Pick<HealthCheck, 'enabled' | 'state'>): CheckState {
  if (!enabled) {
    return 'paused'
  }
  return state === '' ? 'waiting' : state
}

export const stateTones: Record<CheckState, 'ok' | 'danger' | 'neutral'> = { up: 'ok', down: 'danger', waiting: 'neutral', paused: 'neutral' }

/** What somebody wrote in a health check, to send it again with a change. */
export function fieldsOf({ name, kind, target, every, timeout, status, text, anyCertificate, tries, enabled }: HealthCheck): HealthCheckFields {
  return { name, kind, target, every, timeout, tries, enabled, ...(status !== undefined && { status }), ...(text !== undefined && { text }), ...(anyCertificate !== undefined && { anyCertificate }) }
}

/** The name of a server in an address, for the health check that visits it. */
export function targetName(target: string): string {
  return target
    .trim()
    .replace(/^https?:\/\//i, '')
    .replace(/[/?#].*$/, '')
    .replace(/:(80|443)$/, '')
    .slice(0, 64)
}

/** A while of a history: how many visits there were, and how many went well. */
export interface While {
  at: number
  total: number
  good: number
}

/** Every while of a history, from the oldest, also the ones without visits. */
export function whilesOf({ from, to, step, points }: HealthHistory): While[] {
  const visits = new Map(points.map((point) => [Date.parse(point.at), point]))
  const all: While[] = []
  for (let at = Date.parse(from); at < Date.parse(to); at += step * 1000) {
    const { total = 0, good = 0 } = visits.get(at) ?? {}
    all.push({ at, total, good })
  }
  return all
}
