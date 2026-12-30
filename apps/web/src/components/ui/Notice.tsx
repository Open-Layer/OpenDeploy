import type { ReactNode } from 'react'
import { ApiError } from '../../api/client.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { AlertIcon } from '../icons.tsx'
import { Button } from './Button.tsx'
import { Card } from './Card.tsx'

interface NoticeProps {
  icon: ReactNode
  title: string
  body?: string
  children?: ReactNode
  /** Without the box of a card, for a dialog. */
  plain?: boolean
}

/** A message that takes the place of a page or of a list: empty, forbidden, failed. */
export function Notice({ icon, title, body, children, plain = false }: NoticeProps) {
  const Box = plain ? 'div' : Card
  return (
    <Box className={cx('flex flex-col items-center gap-3 px-6 text-center', plain ? 'py-6' : 'py-12')}>
      <span className="flex size-11 items-center justify-center rounded-full bg-raised text-muted">{icon}</span>
      <h2 className="text-base font-medium text-ink">{title}</h2>
      {body && <p className="max-w-sm text-sm text-muted">{body}</p>}
      {children}
    </Box>
  )
}

/** Says that something could not be loaded, and offers to try again. */
export function LoadError({ error, onRetry, plain }: { error: ApiError; onRetry: () => void; plain?: boolean }) {
  const { t, problem } = useI18n()
  return (
    <Notice icon={<AlertIcon />} title={problem(error.code)} plain={plain}>
      <Button onClick={onRetry} className="mt-1">
        {t('common.retry')}
      </Button>
    </Notice>
  )
}

/** A placeholder with the shape of a card, while its content loads. */
export function CardSkeleton() {
  return (
    <div aria-hidden="true" className="h-32 animate-pulse rounded-xl border border-line bg-surface">
      <div className="m-5 h-4 w-1/3 rounded bg-raised" />
      <div className="mx-5 h-3 w-2/3 rounded bg-raised" />
    </div>
  )
}

/** A placeholder for the lines of a dialog or of a card, while they load. */
export function LinesSkeleton() {
  const { t } = useI18n()
  return (
    <div role="status" className="flex animate-pulse flex-col gap-3 py-1">
      <span className="sr-only">{t('common.loading')}</span>
      <span className="h-4 w-2/3 rounded bg-raised" />
      <span className="h-4 w-1/2 rounded bg-raised" />
      <span className="h-4 w-3/5 rounded bg-raised" />
    </div>
  )
}
