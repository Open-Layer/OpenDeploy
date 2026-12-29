import { AlertIcon, Logo, ServerIcon, ShieldIcon } from '../components/icons.tsx'
import { AuthLayout } from '../components/layout/AuthLayout.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Line } from '../servers/Trouble.tsx'
import { useSession } from '../session/SessionProvider.tsx'

/** The page while the panel asks the server who is logged in. */
export function LoadingPage() {
  const { t } = useI18n()
  return (
    <div role="status" className="flex min-h-dvh flex-col items-center justify-center gap-4">
      <Logo className="size-11 animate-pulse" />
      <p className="text-sm text-muted">{t('common.loading')}</p>
    </div>
  )
}

/** The page when the server does not answer. */
export function UnreachablePage() {
  const { t, problem } = useI18n()
  const { error, retry } = useSession()
  return (
    <AuthLayout title={t('unreachable.title')}>
      <div className="flex flex-col items-center gap-4 text-center">
        <span className="flex size-11 items-center justify-center rounded-full bg-danger-soft text-danger">
          <AlertIcon />
        </span>
        <p className="text-sm text-muted">{error && error.code !== 'network' ? problem(error.code) : t('unreachable.body')}</p>
        <Button variant="primary" onClick={retry}>
          {t('common.retry')}
        </Button>
      </div>
    </AuthLayout>
  )
}

/** The page of a panel whose first administrator nobody created in time. */
export function SetupClosedPage() {
  const { t } = useI18n()
  const { retry } = useSession()
  return (
    <AuthLayout title={t('setup.closed.title')}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-muted">{t('setup.closed.body')}</p>
        <div className="flex flex-col gap-1.5">
          <p className="text-[13px] text-muted">{t('setup.closed.how')}</p>
          <Line text="sudo docker compose -p opendeploy restart" label={t('servers.copyCommand')} />
          <p className="mt-1 text-[13px] text-muted">{t('setup.closed.podman')}</p>
          <Line text="sudo systemctl restart opendeploy" label={t('servers.copyCommand')} />
        </div>
        <Button variant="primary" onClick={retry}>
          {t('common.retry')}
        </Button>
      </div>
    </AuthLayout>
  )
}

/** The page of a section that the role of the user does not include. */
export function NoAccessPage({ title }: { title: MessageKey }) {
  const { t } = useI18n()
  usePageTitle(t(title))
  return (
    <>
      <PageHeader title={t(title)} />
      <Notice icon={<ShieldIcon />} title={t('noAccess.title')} body={t('noAccess.body')} />
    </>
  )
}

/** The page of a server that the user does not have, or when it has none. */
export function NoServerPage({ asked }: { asked: boolean }) {
  const { t } = useI18n()
  const title = t(asked ? 'servers.gone.title' : 'servers.none.title')
  usePageTitle(title)
  return <Notice icon={<ServerIcon />} title={title} body={t(asked ? 'servers.gone.body' : 'servers.none.body')} />
}
