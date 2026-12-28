import type { StackDeployment, StackStep, StackSummary } from '../api/schema.ts'

export type StackControl = 'start' | 'stop' | 'restart'

/** The controls that make sense for a stack. */
export function stackControls({ containers, running }: Pick<StackSummary, 'containers' | 'running'>): StackControl[] {
  if (containers === 0) {
    return []
  }
  return running === 0 ? ['start'] : running < containers ? ['start', 'stop', 'restart'] : ['stop', 'restart']
}

const finished: ReadonlySet<StackStep['step']> = new Set(['unchanged', 'created', 'replaced', 'removed'])

/** Whether nothing more happens to a service in a deployment. */
export function isDone(step: StackStep['step']): boolean {
  return finished.has(step)
}

/**
 * Chooses between two descriptions of the last deployment of a stack: the one
 * that came when the page asked, and the one of the stream. The newer one
 * wins, and the end of a deployment wins over its progress.
 */
export function newest(asked: StackDeployment | null | undefined, live: StackDeployment | undefined): StackDeployment | undefined {
  if (!asked || !live) {
    return asked ?? live
  }
  if (asked.startedAt !== live.startedAt) {
    return Date.parse(asked.startedAt) > Date.parse(live.startedAt) ? asked : live
  }
  return asked.finishedAt !== null && live.finishedAt === null ? asked : live
}
