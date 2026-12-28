import type { Pod } from '../api/schema.ts'

/** What a person can do to a pod. */
export type PodControl = 'start' | 'stop' | 'restart'

/** Whether some container of the pod runs, so deleting the pod stops it. */
export function podRuns(state: Pod['state']): boolean {
  return state === 'running' || state === 'degraded' || state === 'paused'
}

/** The controls that make sense in each state. Some containers of a degraded pod can start. */
export function podControls(state: Pod['state']): PodControl[] {
  switch (state) {
    case 'running':
      return ['stop', 'restart']
    case 'degraded':
      return ['start', 'stop', 'restart']
    case 'paused':
      return ['stop']
    default:
      return ['start']
  }
}
