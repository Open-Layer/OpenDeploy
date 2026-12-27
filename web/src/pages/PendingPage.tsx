import { ToolsIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Card } from '../components/ui/Card.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'

/** A section of this version that is not built yet. */
export function PendingPage({ title }: { title: MessageKey }) {
  const { t } = useI18n()
  usePageTitle(t(title))
  return (
    <>
      <PageHeader title={t(title)} />
      <Card className="flex flex-col items-center gap-3 px-6 py-14 text-center">
        <span className="flex size-11 items-center justify-center rounded-full bg-raised text-muted">
          <ToolsIcon />
        </span>
        <h2 className="text-base font-medium text-ink">{t('pending.title')}</h2>
        <p className="max-w-sm text-sm text-muted">{t('pending.body')}</p>
      </Card>
    </>
  )
}
