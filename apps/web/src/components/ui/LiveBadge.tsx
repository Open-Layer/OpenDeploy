import type { Stream } from '../../api/useStream.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { Badge } from './Badge.tsx'

/** Says whether a part of a page receives its values as they change. */
export function LiveBadge({ stream }: { stream: Stream }) {
  const { t } = useI18n()
  switch (stream.state) {
    case 'live':
      return (
        <Badge tone="ok" dot="pulse">
          {t('dashboard.stream.live')}
        </Badge>
      )
    case 'connecting':
      return <Badge dot="pulse">{t('dashboard.stream.connecting')}</Badge>
    case 'waiting':
      return (
        <Badge tone="warn" dot="pulse">
          {t('dashboard.stream.waiting')}
        </Badge>
      )
    default:
      return null
  }
}
