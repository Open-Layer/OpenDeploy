import { ApiError } from '../api/client.ts'

// The interface has a text for each error. These are the ones where what
// Docker said, or what the container wrote, explains the reason better: the
// panel shows it too, as it came.
const explained = new Set([
  'docker.conflict',
  'docker.invalid',
  'docker.failed',
  'container.port_taken',
  'container.start_failed',
  'container.rollback_failed',
  'image.not_found',
  'registry.denied',
  'registry.refused',
  'registry.private',
  'registry.unreachable',
])

/** Returns what Docker said about an error, when it is worth reading. */
export function dockerWords(error: unknown): string | undefined {
  if (!(error instanceof ApiError) || !explained.has(error.code)) {
    return undefined
  }
  return error.problem?.detail || undefined
}
