import type { Backup, BackupPlaceName, BackupRun } from '../api/schema.ts'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatPercent } from '../lib/format.ts'
import { scheduleText } from './schedule.ts'

/** The pages of the backups of a server. */
export const backupsPath = '/backups'
export const historyPath = '/backups/history'
export const placesPath = '/backups/destinations'

export type BackupTab = 'plans' | 'history' | 'places'

/** Whether a copy or a restoration did not end yet. */
export function isActive(run: BackupRun): boolean {
  return run.state === 'waiting' || run.state === 'running'
}

/** Whether the panel reaches the files of a copy: they are there, and their place too. */
export function isThere(run: BackupRun): boolean {
  return run.action === 'copy' && run.kept && run.place !== 0
}

/** Whether a copy can come back. The one of the panel only by hand. */
export function isUseful(run: BackupRun): boolean {
  return isThere(run) && run.state === 'done'
}

/** How much a copy uses in its place. */
export function spaceOf(run: BackupRun): number {
  return run.action === 'copy' && run.sent > 0 ? run.sent : run.size
}

/** Why a complete copy cannot come back, or nothing. */
export function GoneBadge({ run }: { run: BackupRun }) {
  const { t } = useI18n()
  return run.action === 'copy' && run.state === 'done' && !isThere(run) ? <Badge>{t(run.kept ? 'backups.placeGone' : 'backups.gone')}</Badge> : null
}

/** How often to ask again. */
export function refreshOf(runs: readonly BackupRun[] | undefined): number {
  return runs?.some(isActive) ? 1_500 : 15_000
}

const tones: Record<BackupRun['state'], Tone> = { waiting: 'neutral', running: 'info', done: 'ok', failed: 'danger', canceled: 'neutral' }

/** How a copy or a restoration ended, or how it goes. */
export function RunBadge({ run }: { run: BackupRun }) {
  const { t } = useI18n()
  const warned = run.state === 'done' && run.problem !== ''
  return (
    <Badge tone={warned ? 'warn' : tones[run.state]} dot={run.state === 'running' ? 'pulse' : true}>
      {t(warned ? 'backups.states.warned' : `backups.states.${run.state}`)}
    </Badge>
  )
}

/** How a copy that runs goes. */
export function RunProgress({ run }: { run: BackupRun }) {
  const { t, locale } = useI18n()
  const { progress } = run
  if (run.state !== 'running') {
    return null
  }
  const known = progress !== null && progress.percent >= 0
  return (
    <div className="flex flex-col gap-1.5 text-sm text-muted">
      <p>
        <FactLine>
          {t(`backups.phases.${progress?.phase ?? 'preparing'}`)}
          {progress && progress.done > 0 && formatBytes(locale, progress.done)}
          {known && formatPercent(locale, progress.percent)}
        </FactLine>
      </p>
      <div role="progressbar" aria-label={t('backups.progress')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={known ? progress.percent : undefined} className="h-1.5 overflow-hidden rounded-full bg-raised">
        <div className={known ? 'h-full rounded-full bg-accent transition-[width]' : 'h-full w-1/3 animate-pulse rounded-full bg-accent'} style={known ? { width: `${progress.percent}%` } : undefined} />
      </div>
    </div>
  )
}

/** What went wrong with a copy or a restoration. */
export function RunProblem({ run }: { run: BackupRun }) {
  const { t, problem } = useI18n()
  if (run.problem === '') {
    return null
  }
  return (
    <div className={run.state === 'done' ? 'text-warn' : 'text-danger'}>
      <p>{problem(`backup.${run.problem}`)}</p>
      {run.detail !== '' && <p className="mt-1 font-mono text-xs break-words whitespace-pre-wrap">{run.detail}</p>}
      {run.incomplete && <p className="mt-1">{t('backups.incomplete')}</p>}
    </div>
  )
}

/** What a plan copies, in one line. */
export function WhatOf({ plan }: { plan: Backup }) {
  const { t } = useI18n()
  const { kind, stack = '', volumes = [] } = plan
  if (kind === 'volumes') {
    return <>{volumes.length > 3 ? t('backups.what.manyVolumes', { names: volumes.slice(0, 2).join(', '), count: volumes.length - 2 }) : t('backups.what.volumes', { names: volumes.join(', '), count: volumes.length })}</>
  }
  return <>{kind === 'stack' ? t('backups.what.stack', { name: stack }) : t(`backups.what.${kind}`)}</>
}

/** When a plan runs, in one line. */
export function WhenOf({ plan }: { plan: Backup }) {
  const { t, locale } = useI18n()
  const text = scheduleText(locale, plan.enabled ? (plan.schedule ?? '') : '')
  return <>{'params' in text ? t(`backups.schedule.${text.key}`, text.params) : t('backups.schedule.manual')}</>
}

/** The names of the places of a plan. One that the person cannot see stays without a name. */
export function namesOf(ids: readonly number[], places: readonly BackupPlaceName[]): string {
  return ids.flatMap((id) => places.find((place) => place.id === id)?.name ?? []).join(', ')
}
