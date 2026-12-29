import { alertKinds, type Alert, type AlertKind } from '../api/schema.ts'
import type { MessageKey, Params } from '../i18n/messages.ts'
import { formatDate } from '../lib/format.ts'
import { buildPath } from '../router/match.ts'

type Translate = (key: MessageKey, params?: Params) => string

/** The reasons why a visit of a health check fails. */
const visitProblems = ['name', 'timeout', 'certificate', 'connection', 'status', 'text', 'redirect', 'forbidden_address', 'private_address'] as const

/** Says why a visit failed. */
export function visitProblem(t: Translate, problem: string, status: number | string): string {
  const known = visitProblems.find((one) => one === problem)
  return known ? t(`checks.problems.${known}`, { status }) : problem
}

function kindOf(kind: string): AlertKind | undefined {
  return alertKinds.find((one) => one === kind)
}

/** What happened, in one line. */
export function alertTitle(t: Translate, { kind, subject, facts }: Alert): string {
  const known = kindOf(kind)
  return known ? t(`alerts.titles.${known}`, { subject, limit: facts.limit ?? '' }) : kind
}

/** What an alert says about its problem. */
export function alertBody(t: Translate, locale: string, { kind, facts }: Alert): string {
  const { reason = '' } = facts
  switch (kindOf(kind)) {
    case undefined:
      return ''
    case 'server_offline':
      return t(reason === 'docker' ? 'alerts.bodies.no_docker' : 'alerts.bodies.server_offline')
    case 'container_stopped':
      return t(reason === 'memory' ? 'alerts.bodies.no_memory' : reason === 'loop' ? 'alerts.bodies.loop' : 'alerts.bodies.container_stopped', { code: facts.code ?? '' })
    case 'check_failed':
      return visitProblem(t, reason, facts.status ?? '')
    case 'certificate_ending':
      // The day has no hour, and noon is that day everywhere.
      return t('alerts.bodies.certificate_ending', { date: formatDate(locale, `${facts.date ?? ''}T12:00:00`) })
    case 'backup_failed':
      return reason === 'moved' ? t('alerts.bodies.moved') : t('alerts.bodies.backup_failed', { place: facts.place ?? '' })
    case 'server_disk':
      // The panel wrote the size as in English.
      return t('alerts.bodies.server_disk', { ...facts, free: (facts.free ?? '').replace('.', new Intl.NumberFormat(locale).formatToParts(0.5).find(({ type }) => type === 'decimal')?.value ?? '.') })
    default:
      return t(`alerts.bodies.${kindOf(kind) as Exclude<AlertKind, 'check_failed'>}`, facts)
  }
}

/** The page of the server where a person looks at the problem. */
export function alertPage({ kind, subject, facts }: Alert): string {
  switch (kindOf(kind)) {
    case 'container_stopped':
    case 'container_unhealthy':
      return buildPath('/containers/:name/logs', { name: subject })
    case 'check_failed':
    case 'certificate_ending':
      return '/checks'
    case 'backup_failed':
      return facts.reason === 'moved' ? '/backups' : '/backups/history'
    case 'deploy_failed':
      return buildPath('/stacks/:name', { name: subject })
    case 'image_outdated':
      return '/images/updates'
    default:
      return '/'
  }
}
