import type { ReactNode } from 'react'
import { ApiError } from '../../api/client.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { AlertIcon } from '../icons.tsx'
import { Button } from './Button.tsx'
import { Card } from './Card.tsx'

interface NoticeProps {
  icon: ReactNode
  title: string
  body?: string
  children?: ReactNode
}

/** A message that takes the place of a page or of a list: empty, forbidden, failed. */
export function Notice({ icon, title, body, children }: NoticeProps) {
  return (
    <Card className="flex flex-col items-center gap-3 px-6 py-12 text-center">
      <span className="flex size-11 items-center justify-center rounded-full bg-raised text-muted">{icon}</span>
      <h2 className="text-base font-medium text-ink">{title}</h2>
      {body && <p className="max-w-sm text-sm text-muted">{body}</p>}
      {children}
    </Card>
  )
}

/** Says that something could not be loaded, and offers to try again. */
export function LoadError({ error, onRetry }: { error: ApiError; onRetry: () => void }) {
  const { t, problem } = useI18n()
  return (
    <Notice icon={<AlertIcon />} title={problem(error.code)}>
      <Button onClick={onRetry} className="mt-1">
        {t('common.retry')}
      </Button>
    </Notice>
  )
}

/**
 * Takes the place of what needs Docker, when Docker did not give it. It
 * explains the most common reason: Docker does not answer.
 */
export function DockerUnavailable({ code }: { code: string }) {
  const { t, problem } = useI18n()
  if (code !== 'docker.unavailable') {
    return <Notice icon={<AlertIcon />} title={problem(code)} />
  }
  return <Notice icon={<AlertIcon />} title={t('docker.unavailable.title')} body={t('docker.unavailable.body')} />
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
