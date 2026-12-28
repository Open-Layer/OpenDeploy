import { Card } from '../components/ui/Card.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'

export function NotFoundPage() {
  const { t } = useI18n()
  usePageTitle(t('notFound.title'))
  return (
    <Card className="mx-auto mt-10 flex max-w-md flex-col items-center gap-3 px-6 py-12 text-center">
      <p className="font-mono text-sm text-faint">404</p>
      <h1 className="text-lg font-semibold tracking-tight text-ink">{t('notFound.title')}</h1>
      <p className="text-sm text-muted">{t('notFound.body')}</p>
      <Link
        to="/"
        className="mt-2 inline-flex h-9 items-center rounded-lg bg-accent px-3.5 text-sm font-medium text-on-accent transition-colors hover:bg-accent-strong"
      >
        {t('notFound.back')}
      </Link>
    </Card>
  )
}
