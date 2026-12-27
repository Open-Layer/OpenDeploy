import { useCallback } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import { SystemIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'

/** Says whether the panel itself works. */
function PanelCard() {
  const { t, problem } = useI18n()
  const health = useQuery(
    useCallback(() => call('metaHealth'), []),
    { refreshMs: 10_000 },
  )

  const state = health.loading ? 'checking' : health.error ? 'unhealthy' : 'healthy'
  const tones = { checking: 'neutral', healthy: 'ok', unhealthy: 'danger' } as const
  const detail = {
    checking: '',
    healthy: t('dashboard.panel.healthyDetail'),
    unhealthy: health.error ? problem(health.error.code) : t('dashboard.panel.unhealthyDetail'),
  }[state]

  return (
    <Card>
      <CardHeader title={t('dashboard.panel.title')} icon={<SystemIcon className="size-[18px]" />} />
      <CardBody>
        <div role="status" className="flex flex-col items-start gap-2">
          <Badge tone={tones[state]} dot={state === 'checking' ? 'pulse' : true}>
            {t(`dashboard.panel.${state}`)}
          </Badge>
          <p className="min-h-5 text-sm text-muted">{detail}</p>
        </div>
      </CardBody>
    </Card>
  )
}

export function DashboardPage() {
  const { t } = useI18n()
  usePageTitle(t('dashboard.title'))
  return (
    <>
      <PageHeader title={t('dashboard.title')} subtitle={t('dashboard.subtitle')} />
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        <PanelCard />
      </div>
    </>
  )
}
