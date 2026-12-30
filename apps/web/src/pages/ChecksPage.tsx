import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { HealthCheck } from '../api/schema.ts'
import { ChartIcon, PauseIcon, PencilIcon, PlayIcon, PlusIcon, PulseIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatClock, formatDate, formatTook, formatWorked } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { visitProblem } from '../monitoring/alertText.ts'
import { CheckDetail } from '../monitoring/CheckDetail.tsx'
import { CheckForm } from '../monitoring/CheckForm.tsx'
import { fieldsOf, stateOf, stateTones } from '../monitoring/checks.ts'
import { useServer } from '../servers/ServersProvider.tsx'

type Dialog = { kind: 'add' } | { kind: 'detail' | 'edit' | 'delete'; check: HealthCheck }

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

/** What the panel visits again and again, and how it went. */
export function ChecksPage() {
  const { t, locale } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  usePageTitle(t('checks.title'))
  const list = useQuery(
    useCallback(() => call('checksList'), [call]),
    { refreshMs: 30_000 },
  )
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const all = list.data ?? []
  const manages = can('checks.manage')
  const add = manages && (
    <Button variant="primary" onClick={() => setDialog({ kind: 'add' })}>
      <PlusIcon className="size-[18px]" />
      {t('checks.add')}
    </Button>
  )

  const turn = async (check: HealthCheck) => {
    try {
      await call('checksUpdate', { path: { id: check.id }, body: { ...fieldsOf(check), enabled: !check.enabled } })
      toast.seen(t(check.enabled ? 'checks.paused' : 'checks.resumed', { name: check.name }))
      list.reload()
    } catch (error) {
      toast.failure(error)
    }
  }

  const titles = { detail: 'checks.detail.title', edit: 'checks.editTitle', delete: 'checks.delete.title' } as const
  // The window shows what the last answer says, and not what it said when somebody opened it.
  const shown = dialog && dialog.kind !== 'add' ? (all.find(({ id }) => id === dialog.check.id) ?? dialog.check) : undefined

  return (
    <>
      <PageHeader title={t('checks.title')} subtitle={t('checks.subtitle')} actions={all.length > 0 && add} />
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className={grid}>
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<PulseIcon />} title={t('checks.empty.title')} body={t('checks.empty.body')}>
          {add && <div className="mt-1">{add}</div>}
        </Notice>
      ) : (
        <ul className={grid}>
          {all.map((check) => {
            const state = stateOf(check)
            return (
              <li key={check.id}>
                <ResourceCard
                  name={check.name}
                  detail={check.target}
                  onOpen={() => setDialog({ kind: 'detail', check })}
                  actions={[
                    { label: t('checks.see'), icon: <ChartIcon className="size-4" />, onSelect: () => setDialog({ kind: 'detail', check }) },
                    ...(manages
                      ? [
                          { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', check }) },
                          { label: t(check.enabled ? 'checks.pause' : 'checks.resume'), icon: check.enabled ? <PauseIcon className="size-4" /> : <PlayIcon className="size-4" />, onSelect: () => void turn(check) },
                          { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', check }) },
                        ]
                      : []),
                  ]}
                  badges={
                    <Badge tone={stateTones[state]} dot>
                      {t(`checks.states.${state}`)}
                    </Badge>
                  }
                >
                  {check.enabled && check.problem !== '' && <p className="text-ink">{visitProblem(t, check.problem, check.answered)}</p>}
                  {check.day !== null && (
                    <p>
                      <FactLine>
                        {t('checks.day', { percent: formatWorked(locale, check.day) })}
                        {check.month !== null && t('checks.month', { percent: formatWorked(locale, check.month) })}
                      </FactLine>
                    </p>
                  )}
                  {check.checkedAt && (
                    <p>
                      <FactLine>
                        {t('checks.last', { when: formatClock(locale, check.checkedAt) })}
                        {check.problem === '' && formatTook(locale, check.took)}
                      </FactLine>
                    </p>
                  )}
                  {check.certificateAt && <p>{t('checks.certificate', { when: formatDate(locale, check.certificateAt) })}</p>}
                </ResourceCard>
              </li>
            )
          })}
        </ul>
      )}
      <Modal open={dialog !== undefined} onClose={close} size={dialog?.kind === 'detail' ? 'lg' : 'md'} title={dialog === undefined ? '' : dialog.kind === 'add' ? t('checks.add') : t(titles[dialog.kind], { name: dialog.check.name })}>
        {dialog?.kind === 'add' && <CheckForm onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'detail' && shown && <CheckDetail check={shown} />}
        {dialog?.kind === 'edit' && <CheckForm check={dialog.check} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={t('checks.delete.body')}
            submit={t('common.delete')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('checksDelete', { path: { id: dialog.check.id } })
              toast.success(t('checks.delete.done', { name: dialog.check.name }))
              list.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
