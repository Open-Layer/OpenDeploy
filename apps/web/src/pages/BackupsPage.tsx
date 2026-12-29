import { useState } from 'react'
import { backupsPath, historyPath, placesPath, type BackupTab } from '../backups/state.tsx'
import { useBackups } from '../backups/useBackups.tsx'
import { AlertIcon, BackupsIcon, LogsIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

/** How many copies the history shows at first. */
const page = 30

/** The copies of the data of a server: their plans, the ones that there are, and where they go. */
export function BackupsPage({ tab = 'plans' }: { tab?: BackupTab }) {
  const { t } = useI18n()
  const { to, go, name: serverName, several } = useServer()
  usePageTitle(t('backups.title'))
  const backups = useBackups({ onMore: () => go(historyPath) })
  const { data, error, manages, places, newPlan, newPlace, confirmMoved } = backups
  const [shown, setShown] = useState(page)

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
  const add = tab === 'places' ? all.length > 0 && newPlace : tab === 'plans' && plans.length > 0 && newPlan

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
            {!confirmMoved && ` ${t('backups.moved.ask')}`}
          </p>
          {confirmMoved && <Button onClick={confirmMoved}>{t('backups.moved.action')}</Button>}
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
                {backups.planCard(plan)}
              </li>
            ))}
          </ul>
        ) : manages && names.length === 0 ? (
          backups.first
        ) : (
          <Notice icon={<BackupsIcon />} title={t('backups.empty.title')} body={t('backups.empty.body')}>
            {newPlan && <div className="mt-1">{newPlan}</div>}
          </Notice>
        ))}

      {tab === 'history' &&
        (runs.length === 0 ? (
          <Notice icon={<LogsIcon />} title={t('backups.history.empty.title')} body={t('backups.history.empty.body')} />
        ) : (
          <>
            <Card>
              <ul className="divide-y divide-line">
                {runs.slice(0, shown).map(backups.runRow)}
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
          backups.first
        ) : (
          <ul className={grid}>
            {all.map((place) => (
              <li key={place.id}>
                {backups.placeCard(place, several ? serverName : '')}
              </li>
            ))}
          </ul>
        ))}

      {backups.dialogs}
    </>
  )
}
