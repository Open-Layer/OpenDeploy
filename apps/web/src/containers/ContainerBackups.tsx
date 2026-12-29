import { useState } from 'react'
import type { ContainerDetail } from '../api/schema.ts'
import { planCovers, runCovers, type Owned } from '../backups/covers.ts'
import { useBackups } from '../backups/useBackups.tsx'
import { BackupsIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'

/** How many copies it shows at first. */
const page = 10

/** The copies of what a container has, and a new one for it. */
export function ContainerBackups({ container }: { container: ContainerDetail }) {
  const { t } = useI18n()
  const volumes = [...new Set(container.mounts.flatMap((mount) => (mount.type === 'volume' && mount.name ? [mount.name] : [])))]
  const own: Owned = { volumes, stack: container.inStack ? container.stack : '' }
  if (volumes.length === 0 && own.stack === '') {
    return <Notice icon={<BackupsIcon />} title={t('containers.backups.nothing.title')} body={t('containers.backups.nothing.body')} />
  }
  return <Copies own={own} />
}

function Copies({ own }: { own: Owned }) {
  const { t } = useI18n()
  const { volumes } = own
  const { data, error, reload, manages, newPlan, first, planCard, runRow, dialogs } = useBackups({
    start: { kind: volumes.length > 0 ? 'volumes' : 'stack', volumes: [...volumes], stack: own.stack },
  })
  const [shown, setShown] = useState(page)
  if (!data) {
    return error ? <LoadError error={error} onRetry={reload} /> : <CardSkeleton />
  }
  const plans = data.plans.filter((plan) => planCovers(plan, own))
  const runs = data.runs.filter((run) => runCovers(run, own))
  return (
    <>
      {plans.length > 0 ? (
        <section className="mb-8">
          <div className="mb-3 flex min-h-9 flex-wrap items-center justify-between gap-3">
            <h2 className="text-sm font-medium text-muted">{t('backups.tabs.plans')}</h2>
            {newPlan}
          </div>
          <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {plans.map((plan) => (
              <li key={plan.id}>{planCard(plan)}</li>
            ))}
          </ul>
        </section>
      ) : manages && data.names.length === 0 ? (
        first
      ) : (
        <Notice icon={<BackupsIcon />} title={t('containers.backups.empty.title')} body={t(volumes.length > 0 ? 'containers.backups.empty.body' : 'containers.backups.empty.ofStack', { count: volumes.length, names: volumes.join(', '), stack: own.stack })}>
          {newPlan && <div className="mt-1">{newPlan}</div>}
        </Notice>
      )}
      {runs.length > 0 && (
        <section>
          <h2 className="mt-8 mb-3 text-sm font-medium text-muted">{t('backups.tabs.history')}</h2>
          <Card>
            <ul className="divide-y divide-line">{runs.slice(0, shown).map(runRow)}</ul>
          </Card>
          {runs.length > shown && (
            <div className="mt-4 flex justify-center">
              <Button onClick={() => setShown(shown + page)}>{t('backups.history.more')}</Button>
            </div>
          )}
        </section>
      )}
      {dialogs}
    </>
  )
}
