import { useState } from 'react'
import type { Backup, BackupPlace, BackupPlaceName, BackupRun } from '../api/schema.ts'
import { MoreIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Code, Fact, FactLine, Facts } from '../components/ui/Facts.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors } from '../lib/formErrors.ts'
import { formatBytes, formatDateTime, formatDuration } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { formatUtc } from './schedule.ts'
import { GoneBadge, isUseful, namesOf, RunBadge, RunProblem, RunProgress, spaceOf, WhatOf, WhenOf } from './state.tsx'

/** A plan of copies, and how its last one went. */
export function PlanCard({ plan, places, active, actions }: { plan: Backup; places: readonly BackupPlaceName[]; active: BackupRun | undefined; actions: readonly Action[] }) {
  const { t, locale } = useI18n()
  const last = active ?? plan.last
  const where = namesOf(plan.places, places)
  return (
    <Card role="group" aria-label={plan.name} className="flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-sm font-semibold break-words text-ink">{plan.name}</h2>
          <p className="mt-0.5 text-sm break-words text-muted">
            <WhatOf plan={plan} />
          </p>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name: plan.name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 pr-2">
        {last ? <RunBadge run={last} /> : <Badge>{t('backups.never')}</Badge>}
        {plan.mode === 'mirror' && <Badge>{t('backups.mirror')}</Badge>}
      </div>
      {active && (
        <div className="pr-2">
          <RunProgress run={active} />
        </div>
      )}
      <div className="mt-auto flex flex-col gap-1.5 pr-2 text-sm break-words text-muted">
        {!active && plan.last?.finishedAt && <p>{t('backups.lastAt', { when: formatDateTime(locale, plan.last.finishedAt) })}</p>}
        {!active && plan.last && plan.last.state !== 'canceled' && <RunProblem run={{ ...plan.last, detail: '' }} />}
        <p>
          <WhenOf plan={plan} />
        </p>
        {plan.nextAt && <p>{t('backups.nextAt', { when: formatUtc(locale, new Date(plan.nextAt)) })}</p>}
        {where !== '' && <p>{t('backups.goesTo', { names: where })}</p>}
      </div>
    </Card>
  )
}

/** A copy or a restoration, in a list. */
export function RunRow({ run, actions, onOpen }: { run: BackupRun; actions: readonly Action[]; onOpen: () => void }) {
  const { t, locale } = useI18n()
  const title = run.action === 'restore' ? t('backups.restoring', { name: run.backupName }) : run.backupName
  return (
    <li className="opens flex flex-col gap-2 py-3 pr-3 pl-5 hover:bg-raised">
      <div className="flex items-center gap-3">
        <div className="grid min-w-0 flex-1 items-center gap-x-4 gap-y-1 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_auto]">
          <div className="min-w-0">
            <button data-opens type="button" onClick={onOpen} className="max-w-full cursor-pointer truncate rounded text-left text-sm font-medium text-ink hover:text-accent">
              {title}
            </button>
            <p className="text-xs text-muted">
              <FactLine>
                {run.placeName}
                {run.state === 'done' && spaceOf(run) > 0 && formatBytes(locale, spaceOf(run))}
              </FactLine>
            </p>
          </div>
          <p className="text-sm text-muted">{formatDateTime(locale, run.createdAt)}</p>
          <div className="flex flex-wrap items-center gap-1.5 sm:justify-end">
            <GoneBadge run={run} />
            <RunBadge run={run} />
          </div>
        </div>
        <div className="size-9 shrink-0">
          {actions.length > 0 && (
            <ActionMenu label={t('common.actionsFor', { name: `${title}, ${formatDateTime(locale, run.createdAt)}` })} actions={actions}>
              <MoreIcon />
            </ActionMenu>
          )}
        </div>
      </div>
      <RunProgress run={run} />
      {run.state === 'failed' && (
        <div className="text-sm">
          <RunProblem run={{ ...run, detail: '' }} />
        </div>
      )}
    </li>
  )
}

/** Everything that the panel knows of a copy or of a restoration. */
export function RunDetail({ run, onClose, onRestore }: { run: BackupRun; onClose: () => void; onRestore: (() => void) | undefined }) {
  const { t, locale } = useI18n()
  const names = run.action === 'restore' ? run.targets.map(({ volume, as }) => (as ? `${volume} → ${as}` : volume)) : run.volumes.map((volume) => volume.name)
  const stacks = run.action === 'restore' ? (run.stack === '' ? [] : [run.stack]) : [...run.stacks, ...run.fromGit]
  return (
    <>
      <ModalBody>
        <div className="flex flex-wrap items-center gap-1.5">
          <RunBadge run={run} />
          <GoneBadge run={run} />
        </div>
        <RunProgress run={run} />
        <div className="text-sm">
          <RunProblem run={run} />
        </div>
        <Facts>
          <Fact label={t('backups.detail.place')}>{run.placeName}</Fact>
          {run.kept && (
            <Fact label={t('backups.detail.folder')}>
              <Code>{run.folder}</Code>
            </Fact>
          )}
          <Fact label={t('backups.detail.started')}>{formatDateTime(locale, run.startedAt ?? run.createdAt)}</Fact>
          {run.startedAt && run.finishedAt && <Fact label={t('backups.detail.took')}>{formatDuration(locale, (Date.parse(run.finishedAt) - Date.parse(run.startedAt)) / 1000)}</Fact>}
          <Fact label={t('backups.detail.by')}>{run.origin === 'person' ? run.user || t('backups.origins.person') : t(`backups.origins.${run.origin}`)}</Fact>
          {run.size > 0 && <Fact label={t('backups.detail.size')}>{formatBytes(locale, run.size)}</Fact>}
          {run.sent > 0 && run.action === 'copy' && <Fact label={t('backups.detail.sent')}>{formatBytes(locale, run.sent)}</Fact>}
          {stacks.length > 0 && <Fact label={t('backups.detail.stacks')}>{stacks.join(', ')}</Fact>}
          {names.length > 0 && <Fact label={t('backups.detail.volumes')}>{names.join(', ')}</Fact>}
        </Facts>
        {run.kind === 'panel' && isUseful(run) && <p className="text-sm text-muted">{t('backups.panelByHand')}</p>}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.close')}</Button>
        {onRestore && (
          <Button variant="primary" onClick={onRestore}>
            {t('backups.restore.action')}
          </Button>
        )}
      </ModalFooter>
    </>
  )
}

/** A place for the copies. */
export function PlaceCard({ place, onServer, actions, onOpen }: { place: BackupPlace; onServer: string; actions: readonly Action[]; onOpen: () => void }) {
  const { t } = useI18n()
  const where = [place.kind === 's3' ? place.address.replace(/^https:\/\//, '') : place.address, place.area].filter(Boolean).join(', ')
  return (
    <ResourceCard
      name={place.name}
      detail={where || place.path}
      onOpen={onOpen}
      actions={actions}
      badges={<Badge>{t(`backups.places.kindShort.${place.kind}`)}</Badge>}
    >
      {where !== '' && place.path !== '' && <p className="break-all">{place.path}</p>}
      {place.server !== 0 && onServer !== '' && <p>{t('backups.places.onlyFor', { name: onServer })}</p>}
    </ResourceCard>
  )
}

/** Looks in a place for copies that this panel does not know. */
export function Search({ place, onClose, onDone }: { place: BackupPlace; onClose: () => void; onDone: () => void }) {
  const { t, problem, fieldProblem } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<{ form: string | undefined; detail?: string }>()
  const search = async () => {
    setBusy(true)
    setFailed(undefined)
    try {
      const { found } = await call('backupsSearch', { path: { id: place.id } })
      if (found > 0) {
        toast.success(t('backups.search.found', { count: found }))
        onDone()
      } else {
        toast.success(t('backups.search.nothing'))
      }
      onClose()
    } catch (error) {
      setFailed(formErrors(error, [], { problem, fieldProblem }))
      setBusy(false)
    }
  }
  return (
    <>
      <ModalBody>
        <p className="text-sm text-muted">{t('backups.search.body', { name: place.name })}</p>
        {failed?.form && (
          <div role="alert" className="text-sm text-danger">
            <p>{failed.form}</p>
            {failed.detail && <p className="mt-1 font-mono text-xs break-words whitespace-pre-wrap">{failed.detail}</p>}
          </div>
        )}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" onClick={() => void search()} disabled={busy} data-autofocus>
          {t(busy ? 'backups.search.searching' : 'backups.search.submit')}
        </Button>
      </ModalFooter>
    </>
  )
}
