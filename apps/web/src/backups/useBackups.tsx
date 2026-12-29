import { useCallback, useState } from 'react'
import { call as callPanel } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Backup, BackupFields, BackupPlace, BackupPlaceName, BackupRun } from '../api/schema.ts'
import { DiskIcon, PencilIcon, PlayIcon, PlusIcon, RestartIcon, SearchIcon, StopIcon, TrashIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { PlaceCard, PlanCard, RunDetail, RunRow, Search } from './cards.tsx'
import { PlaceForm } from './PlaceForm.tsx'
import { PlanForm } from './PlanForm.tsx'
import { RestoreForm } from './RestoreForm.tsx'
import { isActive, isThere, isUseful, refreshOf } from './state.tsx'

type Dialog =
  | { kind: 'plan' | 'place' | 'moved' }
  | { kind: 'edit-plan' | 'delete-plan'; plan: Backup }
  | { kind: 'edit-place' | 'delete-place' | 'search'; place: BackupPlace }
  | { kind: 'show' | 'restore' | 'delete-run'; run: BackupRun }

const nothing = { runs: [] as BackupRun[], names: [] as BackupPlaceName[] }

interface Options {
  /** What a new plan copies at first. */
  start?: Pick<BackupFields, 'kind' | 'stack' | 'volumes'>
  /** Called when there is something new in the history, as a restoration. */
  onMore?: () => void
}

/** The copies of a server, what a person can do with them, and the dialogs that it needs. */
export function useBackups({ start, onMore }: Options = {}) {
  const { t } = useI18n()
  const { can, call, id: server } = useServer()
  const toast = useToast()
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
  const close = () => setDialog(undefined)

  const { runs, names } = data ?? nothing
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

  const newPlan = manages && names.length > 0 && (
    <Button variant="primary" onClick={() => setDialog({ kind: 'plan' })}>
      <PlusIcon className="size-[18px]" />
      {t('backups.add')}
    </Button>
  )
  const newPlace = places && (
    <Button variant="primary" onClick={() => setDialog({ kind: 'place' })}>
      <PlusIcon className="size-[18px]" />
      {t('backups.places.add')}
    </Button>
  )

  // Without a place there is only one thing to do.
  const first = manages && (
    <Notice icon={<DiskIcon />} title={t('backups.places.empty.title')} body={t(places ? 'backups.places.empty.body' : 'backups.places.empty.ask')}>
      {newPlace && <div className="mt-1">{newPlace}</div>}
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

  const planCard = (plan: Backup) => <PlanCard plan={plan} places={names} active={activeOf(plan)} actions={planActions(plan)} />
  const runRow = (run: BackupRun) => <RunRow key={run.id} run={run} actions={runActions(run)} onOpen={() => setDialog({ kind: 'show', run })} />
  const placeCard = (place: BackupPlace, onServer: string) => <PlaceCard place={place} onServer={onServer} actions={placeActions(place)} onOpen={() => setDialog({ kind: 'edit-place', place })} />
  const dialogs = (
    <Modal open={dialog !== undefined} onClose={close} title={dialog ? titleOf(dialog) : ''} size={dialog && ['plan', 'edit-plan', 'place', 'edit-place', 'show'].includes(dialog.kind) ? 'lg' : 'md'}>
      {dialog?.kind === 'plan' && <PlanForm start={start} onClose={close} onDone={reload} />}
      {dialog?.kind === 'edit-plan' && <PlanForm plan={dialog.plan} onClose={close} onDone={reload} />}
      {dialog?.kind === 'place' && <PlaceForm onClose={close} onDone={reload} />}
      {dialog?.kind === 'edit-place' && <PlaceForm place={dialog.place} onClose={close} onDone={reload} />}
      {fresh && <RunDetail run={fresh} onClose={close} onRestore={restores(fresh) ? () => setDialog({ kind: 'restore', run: fresh }) : undefined} />}
      {dialog?.kind === 'restore' && <RestoreForm run={dialog.run} onClose={close} onDone={() => (onMore?.(), reload())} />}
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
      {dialog?.kind === 'search' && <Search place={dialog.place} onClose={close} onDone={() => (onMore?.(), reload())} />}
    </Modal>
  )
  return { data, error, reload, manages, places, newPlan, newPlace, first, planCard, runRow, placeCard, dialogs, confirmMoved: access && (() => setDialog({ kind: 'moved' })) }
}
