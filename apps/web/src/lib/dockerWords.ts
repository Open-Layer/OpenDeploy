import { ApiError } from '../api/client.ts'
import type { MessageKey, Params } from '../i18n/messages.ts'
import { stripAnsi } from './ansi.ts'

// The interface has a text for each error. These are the ones where what
// Docker said, or what the container wrote, explains the reason better: the
// panel shows it too, as it came.
const explained = new Set([
  'engine.conflict',
  'engine.invalid',
  'engine.failed',
  'container.port_taken',
  'container.port_needs_root',
  'backup.place_failed',
  'container.start_failed',
  'container.rollback_failed',
  'image.not_found',
  'proxy.refused',
  'proxy.port_taken',
  'proxy.port_needs_root',
  'proxy.needs_authority',
  'registry.denied',
  'registry.refused',
  'registry.private',
  'registry.unreachable',
  'stack.start_failed',
  'stack.unhealthy',
  'stack.resource_used',
  'notification.login',
  'notification.encryption',
  'notification.sender',
  'notification.receiver',
  'notification.limit',
  'notification.status',
  'notification.other',
  'notification.certificate',
  'notification.connection',
])

/** Says whether what came with an error is worth reading. */
export function isExplained(code: string): boolean {
  return explained.has(code)
}

/** Returns what Docker said about an error, when it is worth reading. */
export function dockerWords(error: unknown): string | undefined {
  if (!(error instanceof ApiError) || !isExplained(error.code)) {
    return undefined
  }
  return error.problem?.detail || undefined
}

/**
 * Says in the language of the person the exit code that the detail of a
 * container that ended starts with. What follows is what the container wrote,
 * and it only loses its colors.
 */
export function withExitCode(detail: string, t: (key: MessageKey, params?: Params) => string): string {
  return stripAnsi(detail).replace(/^exit code (\d+)(?=\n|$)/, (_, code: string) => t('system.events.exitCode', { code }))
}
