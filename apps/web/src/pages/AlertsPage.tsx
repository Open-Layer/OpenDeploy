import { useCallback, useId, useState, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Alert } from '../api/schema.ts'
import { AlertIcon, CheckIcon, SettingsIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatClock, formatDuration } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { alertBody, alertPage, alertTitle } from '../monitoring/alertText.ts'
import { rulesPath } from '../monitoring/channels.ts'
import { useOpenAlerts } from '../monitoring/OpenAlerts.tsx'
import { Link, navigate } from '../router/router.tsx'
import { addressOf } from '../servers/address.ts'
import { useServers } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'

/** One problem: what happened, where, and since when. */
function Row({ alert, action }: { alert: Alert; action?: ReactNode }) {
  const { t, locale } = useI18n()
  const { list, several, nameOf } = useServers()
  const server = list.find(({ id }) => id === alert.server)
  const end = alert.endedAt ? Date.parse(alert.endedAt) : Date.now()
  const seconds = (end - Date.parse(alert.startedAt)) / 1000
  // The panel looks each minute, so the seconds of a long one say nothing.
  const lasted = formatDuration(locale, seconds < 60 ? seconds : Math.floor(seconds / 60) * 60)
  const title = alertTitle(t, alert)
  return (
    <li className={cx('flex flex-wrap items-start gap-x-4 gap-y-3 px-5 py-4 sm:flex-nowrap', server && 'opens hover:bg-raised')}>
      {alert.endedAt ? <CheckIcon className="mt-0.5 size-[18px] shrink-0 text-faint" /> : <AlertIcon className="mt-0.5 size-[18px] shrink-0 text-danger" />}
      <div className="min-w-0 flex-1 basis-48">
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium break-words text-ink">
          {server ? (
            <Link data-opens to={addressOf(server.id, alertPage(alert), several)} className="min-w-0 rounded hover:text-accent">
              {title}
            </Link>
          ) : (
            title
          )}
          {alert.silencedBy !== '' && !alert.endedAt && <Badge>{t('alerts.silencedBy', { name: alert.silencedBy })}</Badge>}
        </p>
        <p className="mt-0.5 text-sm break-words text-muted">{alertBody(t, locale, alert)}</p>
        <p className="mt-1 text-sm text-muted">
          <FactLine>
            {several && server && nameOf(server)}
            <time dateTime={alert.startedAt}>{t(alert.endedAt ? 'alerts.over' : 'alerts.since', { when: formatClock(locale, alert.startedAt), time: lasted })}</time>
          </FactLine>
        </p>
      </div>
      {action}
    </li>
  )
}

function List({ title, children }: { title: string; children: ReactNode }) {
  const id = useId()
  return (
    <section>
      <h2 id={id} className="mb-3 text-sm font-semibold text-ink">
        {title}
      </h2>
      <Card>
        <ul aria-labelledby={id} className="divide-y divide-line">
          {children}
        </ul>
      </Card>
    </section>
  )
}

/** The problems that the panel found: the ones of now, and the ones that are gone. */
export function AlertsPage() {
  const { t } = useI18n()
  const { can } = useSession()
  const { list } = useServers()
  const { reload: reloadMenu } = useOpenAlerts()
  const toast = useToast()
  usePageTitle(t('alerts.title'))
  const first = useQuery(
    useCallback(() => call('alertsList'), []),
    { refreshMs: 30_000 },
  )
  // What the person asked for stays when the first part loads again.
  const [older, setOlder] = useState<{ alerts: readonly Alert[]; next: number }>()
  const [busy, setBusy] = useState(false)

  const open = first.data?.open ?? []
  const past = [...new Map([...(older?.alerts ?? []), ...(first.data?.past ?? [])].map((alert) => [alert.id, alert])).values()].sort((a, b) => b.id - a.id)
  const next = older?.next ?? first.data?.next ?? 0

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    try {
      await action()
    } catch (error) {
      toast.failure(error)
    }
    setBusy(false)
  }
  const silence = (alert: Alert) =>
    run(async () => {
      const silent = alert.silencedBy === ''
      await call('alertsSilence', { path: { server: alert.server, id: alert.id }, body: { silent } })
      toast.seen(t(silent ? 'alerts.silenced' : 'alerts.heard'))
      first.reload()
      reloadMenu()
    })
  const more = () =>
    run(async () => {
      const part = await call('alertsList', { query: { before: next } })
      setOlder({ alerts: [...past, ...part.past], next: part.next })
    })

  return (
    <>
      <PageHeader
        title={t('alerts.title')}
        actions={
          can('notifications.manage') && (
            <Button onClick={() => navigate(rulesPath)}>
              <SettingsIcon className="size-[18px]" />
              {t('alerts.choose')}
            </Button>
          )
        }
      />
      {first.error && !first.data ? (
        <LoadError error={first.error} onRetry={first.reload} />
      ) : first.loading ? (
        <CardSkeleton />
      ) : (
        <>
          {open.length === 0 ? (
            <Notice icon={<CheckIcon />} title={t('alerts.none.title')} body={t('alerts.none.body')} />
          ) : (
            <List title={t('alerts.open')}>
              {open.map((alert) => (
                <Row
                  key={alert.id}
                  alert={alert}
                  action={
                    list.find(({ id }) => id === alert.server)?.permissions.includes('resources.write') && (
                      <Button size="sm" disabled={busy} onClick={() => void silence(alert)} aria-label={`${t(alert.silencedBy === '' ? 'alerts.silence' : 'alerts.hear')}: ${alertTitle(t, alert)}`}>
                        {t(alert.silencedBy === '' ? 'alerts.silence' : 'alerts.hear')}
                      </Button>
                    )
                  }
                />
              ))}
            </List>
          )}
          {past.length > 0 && (
            <div className="mt-8">
              <List title={t('alerts.past')}>
                {past.map((alert) => (
                  <Row key={alert.id} alert={alert} />
                ))}
              </List>
            </div>
          )}
          {next !== 0 && (
            <div className="mt-4 flex justify-center">
              <Button onClick={() => void more()} disabled={busy}>
                {t('alerts.more')}
              </Button>
            </div>
          )}
        </>
      )}
    </>
  )
}
