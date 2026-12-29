import type { Backup, BackupRun } from '../api/schema.ts'

/** What a container has that can be copied. */
export interface Owned {
  /** The names of its volumes. */
  volumes: readonly string[]
  /** Its stack, or nothing. */
  stack: string
}

/** Whether a plan copies something of a container. */
export function planCovers(plan: Pick<Backup, 'kind' | 'stack' | 'volumes'>, own: Owned): boolean {
  switch (plan.kind) {
    case 'server':
      return own.volumes.length > 0 || own.stack !== ''
    case 'stack':
      return own.stack !== '' && plan.stack === own.stack
    case 'volumes':
      return (plan.volumes ?? []).some((name) => own.volumes.includes(name))
    case 'panel':
      return false
  }
}

/** Whether a copy, or a restoration, has something of a container. */
export function runCovers(run: Pick<BackupRun, 'action' | 'kind' | 'stack' | 'stacks' | 'fromGit' | 'volumes' | 'targets'>, own: Owned): boolean {
  if (run.kind === 'panel') {
    return false
  }
  if (run.action === 'restore') {
    return (own.stack !== '' && run.stack === own.stack) || run.targets.some(({ volume, as }) => own.volumes.includes(as || volume))
  }
  return (own.stack !== '' && [...run.stacks, ...run.fromGit].includes(own.stack)) || run.volumes.some(({ name }) => own.volumes.includes(name))
}
