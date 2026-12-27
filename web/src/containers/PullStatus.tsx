import { Meter } from '../components/ui/Chart.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatPercent } from '../lib/format.ts'
import type { PullState } from './pull.ts'

/** The progress of the download of an image. */
export function PullStatus({ image, state }: { image: string; state: PullState }) {
  const { t, locale } = useI18n()
  const percent = formatPercent(locale, state.percent)
  return (
    <div role="status" className="rounded-lg bg-raised px-4 py-3">
      <p className="flex items-baseline justify-between gap-3 text-[13px] text-ink">
        <span className="min-w-0 truncate">{t('images.pulling', { image })}</span>
        <span className="tabular-nums">{percent}</span>
      </p>
      <Meter className="mt-2" percent={state.percent} label={t('images.pulling', { image })} valueText={percent} />
      <p className="mt-1.5 text-xs text-muted">
        {state.layers === 0 ? t('images.pullStarting') : t('images.pullLayers', { done: state.done, total: state.layers })}
      </p>
    </div>
  )
}
