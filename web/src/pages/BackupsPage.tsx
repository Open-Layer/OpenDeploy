import { useCallback, useState } from 'react'
import { call as callPanel } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Backup, BackupPlace, BackupPlaceName, BackupRun } from '../api/schema.ts'
import { backupsPath, GoneBadge, isActive, isThere, isUseful, historyPath, namesOf, placesPath, refreshOf, RunBadge, RunProblem, RunProgress, WhatOf, WhenOf, type BackupTab } from '../backups/state.tsx'
import { PlaceForm } from '../backups/PlaceForm.tsx'
import { PlanForm } from '../backups/PlanForm.tsx'
import { RestoreForm } from '../backups/RestoreForm.tsx'
import { AlertIcon, BackupsIcon, DiskIcon, LogsIcon, MoreIcon, PencilIcon, PlayIcon, PlusIcon, RestartIcon, SearchIcon, StopIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Code, Fact, Facts } from '../components/ui/Facts.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors } from '../lib/formErrors.ts'
import { formatBytes, formatDateTime, formatDuration } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

type Dialog =
  | { kind: 'plan' | 'place' | 'moved' }
  | { kind: 'edit-plan' | 'delete-plan'; plan: Backup }
  | { kind: 'edit-place' | 'delete-place' | 'search'; place: BackupPlace }
  | { kind: 'show' | 'restore' | 'delete-run'; run: BackupRun }

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

/** How many copies the history shows at first. */
const page = 30

function PlanCard({ plan, places, active, actions }: { plan: Backup; places: readonly BackupPlaceName[]; active: BackupRun | undefined; actions: readonly Action[] }) {
  const { t, locale } = useI18n()
  const last = active ?? plan.last
  const where = namesOf(plan.places, places)
  return (
    <Card role="group" aria-label={plan.name} className="flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-[15px] font-semibold tracking-tight break-words text-ink">{plan.name}</h2>
          <p className="mt-0.5 text-[13px] break-words text-muted">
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
      <div className="mt-auto flex flex-col gap-1.5 pr-2 text-[13px] break-words text-muted">
        {!active && plan.last?.finishedAt && <p>{t('backups.lastAt', { when: formatDateTime(locale, plan.last.finishedAt) })}</p>}
        {!active && plan.last && plan.last.state !== 'canceled' && <RunProblem run={{ ...plan.last, detail: '' }} />}
        <p>
          <WhenOf plan={plan} />
        </p>
        {plan.nextAt && <p>{t('backups.nextAt', { when: formatDateTime(locale, plan.nextAt) })}</p>}
        {where !== '' && <p>{t('backups.goesTo', { names: where })}</p>}
      </div>
    </Card>
  )
}

function RunRow({ run, actions, onOpen }: { run: BackupRun; actions: readonly Action[]; onOpen: () => void }) {
  const { t, locale } = useI18n()
  const title = run.action === 'restore' ? t('backups.restoring', { name: run.backupName }) : run.backupName
  return (
    <li className="flex flex-col gap-2 py-3 pr-3 pl-5">
      <div className="flex items-center gap-3">
        <div className="grid min-w-0 flex-1 items-center gap-x-4 gap-y-1 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_auto]">
          <div className="min-w-0">
            <button type="button" onClick={onOpen} className="max-w-full cursor-pointer truncate rounded text-left text-sm font-medium text-ink hover:text-accent">
              {title}
            </button>
            <p className="truncate text-xs text-muted">
              {run.placeName}
              {run.state === 'done' && run.size > 0 && ` · ${formatBytes(locale, run.size)}`}
            </p>
          </div>
          <p className="text-[13px] text-muted">{formatDateTime(locale, run.createdAt)}</p>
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
        <div className="text-[13px]">
          <RunProblem run={{ ...run, detail: '' }} />
        </div>
      )}
    </li>
  )
}

/** Everything that the panel knows of a copy or of a restoration. */
function RunDetail({ run, onClose, onRestore }: { run: BackupRun; onClose: () => void; onRestore: (() => void) | undefined }) {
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
        <div className="text-[13px]">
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
          <Fact label={t('backups.detail.by')}>{run.origin === 'person' ? run.username || t('backups.origins.person') : t(`backups.origins.${run.origin}`)}</Fact>
          {run.size > 0 && <Fact label={t('backups.detail.size')}>{formatBytes(locale, run.size)}</Fact>}
          {run.sent > 0 && run.origin !== 'search' && <Fact label={t('backups.detail.sent')}>{formatBytes(locale, run.sent)}</Fact>}
          {stacks.length > 0 && <Fact label={t('backups.detail.stacks')}>{stacks.join(', ')}</Fact>}
          {names.length > 0 && <Fact label={t('backups.detail.volumes')}>{names.join(', ')}</Fact>}
        </Facts>
        {run.kind === 'panel' && isUseful(run) && <p className="text-[13px] text-muted">{t('backups.panelByHand')}</p>}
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

function PlaceCard({ place, onServer, actions, onOpen }: { place: BackupPlace; onServer: string; actions: readonly Action[]; onOpen: () => void }) {
  const { t } = useI18n()
  const where = [place.kind === 's3' ? place.address.replace(/^https:\/\//, '') : place.address, place.area].filter(Boolean).join(' · ')
  return (
    <ResourceCard
      name={place.name}
      detail={where || place.path}
      onOpen={onOpen}
      actions={actions}
      badges={
        <>
          <Badge>{t(`backups.places.kindShort.${place.kind}`)}</Badge>
          {place.owners === 'lost' && <Badge tone="warn">{t('backups.places.lost')}</Badge>}
        </>
      }
    >
      {where !== '' && place.path !== '' && <p className="break-all">{place.path}</p>}
      {place.owners === 'lost' && <p>{t('backups.places.owners.lost')}</p>}
      {place.server !== 0 && onServer !== '' && <p>{t('backups.places.onlyFor', { name: onServer })}</p>}
    </ResourceCard>
  )
}

/** The copies of the data of a server: their plans, the ones that there are, and where they go. */
export function BackupsPage({ tab = 'plans' }: { tab?: BackupTab }) {
  const { t } = useI18n()
  const { can, call, to, go, id: server, name: serverName, several } = useServer()
  const toast = useToast()
  usePageTitle(t('backups.title'))
  const manages = can('backups.manage')
  const places = can('destinations.manage')
  const access = can('host.access')
  const [refreshMs, setRefreshMs] = useState(refreshOf(undefined))
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [plans, runs, names, all, moved] = await Promise.all([
        call('backupsList'),
        call('backupRunsList'),
        manages ? call('backupsPlaces') : [],
        places ? callPanel('backupPlacesList') : [],
        // Without Docker nobody knows it, and the rest of the page works the same.
        call('backupsState').then((state) => state.moved, () => false),
      ])
      setRefreshMs(refreshOf(runs))
      return { plans, runs, names, moved, all: all.filter((place) => place.server === 0 || place.server === server) }
    }, [call, manages, places, server]),
    { refreshMs },
  )
  const [dialog, setDialog] = useState<Dialog>()
  const [shown, setShown] = useState(page)
  const close = () => setDialog(undefined)

  if (!data) {
    return (
      <>
        <PageHeader title={t('backups.title')} subtitle={t('backups.subtitle')} />
        {error ? (
          <DockerUnavailable code={error.code} />
        ) : (
          <div className={grid}>
            <CardSkeleton />
          </div>
        )}
      </>
    )
  }

  const { plans, runs, names, all, moved } = data
  const act = async (action: () => Promise<unknown>, done: string) => {
    try {
      await action()
      toast.success(done)
    } catch (failure) {
      toast.failure(failure)
    }
    reload()
  }
  const activeOf = (plan: Backup) => runs.find((run) => run.backup === plan.id && run.action === 'copy' && isActive(run))
  const planActions = (plan: Backup): Action[] => {
    if (!manages || (plan.protected && !access)) {
      return []
    }
    const active = activeOf(plan)
    return [
      active
        ? { label: t('backups.stop'), icon: <StopIcon className="size-4" />, onSelect: () => void act(() => call('backupRunsCancel', { path: { id: active.id } }), t('backups.stopping')) }
        : { label: t('backups.run'), icon: <PlayIcon className="size-4" />, onSelect: () => void act(() => call('backupsRun', { path: { id: plan.id } }), t('backups.started', { name: plan.name })) },
      { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit-plan', plan }) },
      { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete-plan', plan }) },
    ]
  }
  const restores = (run: BackupRun) => manages && isUseful(run) && run.kind !== 'panel' && (run.origin !== 'search' || access)
  const runActions = (run: BackupRun): Action[] => {
    if (!manages) {
      return []
    }
    const allowed = !run.protected || access
    return [
      ...(restores(run) ? [{ label: t('backups.restore.action'), icon: <RestartIcon className="size-4" />, onSelect: () => setDialog({ kind: 'restore', run }) }] : []),
      ...(isActive(run) && allowed ? [{ label: t('backups.stop'), icon: <StopIcon className="size-4" />, onSelect: () => void act(() => call('backupRunsCancel', { path: { id: run.id } }), t('backups.stopping')) }] : []),
      ...(!isActive(run) && allowed ? [{ label: t(isThere(run) ? 'backups.deleteRun.action' : 'backups.deleteRun.forget'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete-run', run }) }] : []),
    ]
  }
  const placeActions = (place: BackupPlace): Action[] => [
    { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit-place', place }) },
    { label: t('backups.search.action'), icon: <SearchIcon className="size-4" />, onSelect: () => setDialog({ kind: 'search', place }) },
    { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete-place', place }) },
  ]

  const newPlan = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'plan' })}>
      <PlusIcon className="size-[18px]" />
      {t('backups.add')}
    </Button>
  )
  const newPlace = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'place' })}>
      <PlusIcon className="size-[18px]" />
      {t('backups.places.add')}
    </Button>
  )
  const add = tab === 'places' ? places && all.length > 0 && newPlace : tab === 'plans' && manages && names.length > 0 && plans.length > 0 && newPlan

  // Without a place there is only one thing to do.
  const first = manages && (
    <Notice icon={<DiskIcon />} title={t('backups.places.empty.title')} body={t(places ? 'backups.places.empty.body' : 'backups.places.empty.ask')}>
      {places && <div className="mt-1">{newPlace}</div>}
    </Notice>
  )
  const titleOf = (it: Dialog): string => {
    switch (it.kind) {
      case 'plan':
        return t('backups.add')
      case 'place':
        return t('backups.places.add')
      case 'moved':
        return t('backups.moved.title')
      case 'edit-plan':
        return t('backups.editTitle', { name: it.plan.name })
      case 'delete-plan':
        return t('backups.delete.title', { name: it.plan.name })
      case 'edit-place':
        return t('backups.editTitle', { name: it.place.name })
      case 'delete-place':
        return t('backups.delete.title', { name: it.place.name })
      case 'search':
        return t('backups.search.title')
      case 'show':
        return it.run.action === 'restore' ? t('backups.restoring', { name: it.run.backupName }) : it.run.backupName
      case 'restore':
        return t('backups.restore.title', { name: it.run.backupName })
      case 'delete-run':
        return t(isThere(it.run) ? 'backups.deleteRun.title' : 'backups.deleteRun.forgetTitle')
    }
  }
  const fresh = dialog?.kind === 'show' ? (runs.find((run) => run.id === dialog.run.id) ?? dialog.run) : undefined

  return (
    <>
      <PageHeader title={t('backups.title')} subtitle={t('backups.subtitle')} actions={add} />
      {error && (
        <p role="status" className="mb-6 flex items-center gap-2 rounded-xl bg-warn-soft px-4 py-3 text-[13px] text-warn">
          <AlertIcon className="size-4 shrink-0" />
          {t('servers.stale')}
        </p>
      )}
      {moved && plans.length > 0 && (
        <div role="status" className="mb-6 flex flex-wrap items-center gap-x-4 gap-y-3 rounded-xl bg-warn-soft px-4 py-3 text-[13px] text-warn">
          <AlertIcon className="size-4 shrink-0" />
          <p className="min-w-0 flex-1 basis-64">
            {t('backups.moved.body')}
            {!access && ` ${t('backups.moved.ask')}`}
          </p>
          {access && <Button onClick={() => setDialog({ kind: 'moved' })}>{t('backups.moved.action')}</Button>}
        </div>
      )}
      <Tabs
        label={t('backups.tabs.label')}
        tabs={[
          { to: to(backupsPath), label: t('backups.tabs.plans'), current: tab === 'plans' },
          { to: to(historyPath), label: t('backups.tabs.history'), current: tab === 'history' },
          ...(places ? [{ to: to(placesPath), label: t('backups.tabs.places'), current: tab === 'places' }] : []),
        ]}
      />

      {tab === 'plans' &&
        (plans.length > 0 ? (
          <ul className={grid}>
            {plans.map((plan) => (
              <li key={plan.id}>
                <PlanCard plan={plan} places={names} active={activeOf(plan)} actions={planActions(plan)} />
              </li>
            ))}
          </ul>
        ) : manages && names.length === 0 ? (
          first
        ) : (
          <Notice icon={<BackupsIcon />} title={t('backups.empty.title')} body={t('backups.empty.body')}>
            {manages && <div className="mt-1">{newPlan}</div>}
          </Notice>
        ))}

      {tab === 'history' &&
        (runs.length === 0 ? (
          <Notice icon={<LogsIcon />} title={t('backups.history.empty.title')} body={t('backups.history.empty.body')} />
        ) : (
          <>
            <Card>
              <ul className="divide-y divide-line">
                {runs.slice(0, shown).map((run) => (
                  <RunRow key={run.id} run={run} actions={runActions(run)} onOpen={() => setDialog({ kind: 'show', run })} />
                ))}
              </ul>
            </Card>
            {runs.length > shown && (
              <div className="mt-4 flex justify-center">
                <Button onClick={() => setShown(shown + page)}>{t('backups.history.more')}</Button>
              </div>
            )}
          </>
        ))}

      {tab === 'places' &&
        places &&
        (all.length === 0 ? (
          first
        ) : (
          <ul className={grid}>
            {all.map((place) => (
              <li key={place.id}>
                <PlaceCard place={place} onServer={several ? serverName : ''} actions={placeActions(place)} onOpen={() => setDialog({ kind: 'edit-place', place })} />
              </li>
            ))}
          </ul>
        ))}

      <Modal open={dialog !== undefined} onClose={close} title={dialog ? titleOf(dialog) : ''} size={dialog && ['plan', 'edit-plan', 'place', 'edit-place', 'show'].includes(dialog.kind) ? 'lg' : 'md'}>
        {dialog?.kind === 'plan' && <PlanForm onClose={close} onDone={reload} />}
        {dialog?.kind === 'edit-plan' && <PlanForm plan={dialog.plan} onClose={close} onDone={reload} />}
        {dialog?.kind === 'place' && <PlaceForm onClose={close} onDone={reload} />}
        {dialog?.kind === 'edit-place' && <PlaceForm place={dialog.place} onClose={close} onDone={reload} />}
        {fresh && <RunDetail run={fresh} onClose={close} onRestore={restores(fresh) ? () => setDialog({ kind: 'restore', run: fresh }) : undefined} />}
        {dialog?.kind === 'restore' && <RestoreForm run={dialog.run} onClose={close} onDone={() => (go(historyPath), reload())} />}
        {dialog?.kind === 'moved' && (
          <Confirm
            body={t('backups.moved.confirm')}
            submit={t('backups.moved.submit')}
            submitting={t('common.saving')}
            onClose={close}
            onConfirm={async () => {
              await call('backupsConfirmServer')
              toast.success(t('backups.moved.done'))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'delete-plan' && (
          <Confirm
            body={t('backups.delete.body')}
            submit={t('backups.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('backupsDelete', { path: { id: dialog.plan.id } })
              toast.success(t('backups.delete.done', { name: dialog.plan.name }))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'delete-place' && (
          <Confirm
            body={t('backups.places.delete.body')}
            submit={t('backups.places.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await callPanel('backupPlacesDelete', { path: { id: dialog.place.id } })
              toast.success(t('backups.places.delete.done', { name: dialog.place.name }))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'delete-run' && (
          <Confirm
            body={isThere(dialog.run) ? t('backups.deleteRun.body', { place: dialog.run.placeName }) : t(dialog.run.incomplete ? 'backups.deleteRun.incompleteBody' : 'backups.deleteRun.forgetBody')}
            submit={t(isThere(dialog.run) ? 'backups.deleteRun.submit' : 'backups.deleteRun.forget')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('backupRunsDelete', { path: { id: dialog.run.id } })
              toast.success(t('backups.deleteRun.done'))
              reload()
            }}
          />
        )}
        {dialog?.kind === 'search' && <Search place={dialog.place} onClose={close} onDone={() => (go(historyPath), reload())} />}
      </Modal>
    </>
  )
}

/** Looks in a place for copies that this panel does not know. */
function Search({ place, onClose, onDone }: { place: BackupPlace; onClose: () => void; onDone: () => void }) {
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
          <div role="alert" className="text-[13px] text-danger">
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
