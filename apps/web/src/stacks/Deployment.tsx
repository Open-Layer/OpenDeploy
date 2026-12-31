import { useEffect, useState, type ReactNode } from 'react'
import type { StackDeployment, StackDetail, StackStep } from '../api/schema.ts'
import { useStream, type Stream } from '../api/useStream.ts'
import { AlertIcon, CheckIcon } from '../components/icons.tsx'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Meter } from '../components/ui/Chart.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { isExplained, withExitCode } from '../lib/dockerWords.ts'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { subjectOf } from './problems.ts'
import { isDone, newest } from './status.ts'

/** Follows the last deployment of a stack while it runs. */
export function useDeployment(stack: StackDetail | undefined, reload: () => void): { deployment: StackDeployment | undefined; stream: Stream } {
  const { id } = useServer()
  const [live, setLive] = useState<StackDeployment>()
  const asked = stack?.deployment
  const stream = useStream('stacksProgress', {
    server: id,
    input: () => ({ path: { name: stack?.name ?? '' } }),
    onEvent: setLive,
    enabled: asked?.state === 'deploying',
    // Another deployment starts another stream.
    restart: asked?.startedAt ?? '',
  })
  // The containers changed with the end of the deployment.
  const ended = live !== undefined && live.state !== 'deploying' ? live.startedAt : ''
  useEffect(() => {
    if (ended !== '') {
      reload()
    }
  }, [ended, reload])
  return { deployment: newest(asked, live), stream }
}

export const stateTones: Record<StackDeployment['state'], Tone> = { deploying: 'info', deployed: 'ok', failed: 'danger', interrupted: 'warn' }

function Step({ step }: { step: StackStep }) {
  const { t, locale } = useI18n()
  const failed = step.step === 'failed'
  const done = isDone(step.step)
  const active = !done && !failed && step.step !== 'waiting'
  const pulling = step.step === 'pulling' && step.total > 0
  const label = t(`stacks.deployment.steps.${step.step}`)
  const size = pulling ? `${formatBytes(locale, step.current)} / ${formatBytes(locale, step.total)}` : ''
  return (
    <li className="py-2.5 first:pt-0 last:pb-0">
      <div className="flex items-center gap-3">
        <span className={cx('flex size-5 shrink-0 items-center justify-center', failed ? 'text-danger' : done ? 'text-ok' : active ? 'text-info' : 'text-faint')}>
          {failed ? <AlertIcon className="size-[18px]" /> : done ? <CheckIcon className="size-[18px]" /> : <span className={cx('size-2 rounded-full bg-current', active && 'animate-pulse')} />}
        </span>
        <span className="min-w-0 flex-1 truncate text-sm font-medium text-ink">{step.service}</span>
        <span className={cx('shrink-0 text-sm', failed ? 'text-danger' : 'text-muted')}>{label}</span>
      </div>
      {pulling && (
        <div className="mt-2 ml-8">
          <Meter percent={(step.current / step.total) * 100} label={`${step.service}: ${label}`} valueText={size} />
          <p className="mt-1 text-xs text-muted tabular-nums">{size}</p>
        </div>
      )}
    </li>
  )
}

interface DeploymentCardProps {
  deployment: StackDeployment
  /** What the person can do when it failed, as a link to the file. */
  action?: ReactNode
  /** What the person can do while it runs, as stopping it. */
  running?: ReactNode
}

/** How the last deployment of a stack goes, or how it ended. */
export function DeploymentCard({ deployment, action, running }: DeploymentCardProps) {
  const i18n = useI18n()
  const { can } = useServer()
  const { t, locale, problem: messageOf } = i18n
  const { state, services, problem } = deployment
  const done = services.filter((step) => isDone(step.step)).length
  const subject = problem && subjectOf(problem, i18n)
  const deploying = state === 'deploying'

  return (
    <Card role="group" aria-label={t('stacks.deployment.title')}>
      <CardHeader
        title={t('stacks.deployment.title')}
        aside={
          state !== 'deployed' && (
            <Badge tone={stateTones[state]} dot={deploying ? 'pulse' : false}>
              {t(`stacks.states.${state}`)}
            </Badge>
          )
        }
      />
      <CardBody className="flex flex-col gap-4">
        <p role="status" className="text-sm text-muted">
          {/* The badge says it to who sees it. */}
          {!deploying && <span className="sr-only">{t(`stacks.states.${state}`)}. </span>}
          {deploying && services.length > 0
            ? t('stacks.deployment.progress', { done, total: services.length })
            : deployment.finishedAt
              ? t('stacks.deployment.finished', { when: formatDateTime(locale, deployment.finishedAt) })
              : t('stacks.deployment.started', { when: formatDateTime(locale, deployment.startedAt) })}
        </p>
        {problem && state !== 'interrupted' && (
          <div role="alert" className="rounded-lg bg-danger-soft px-4 py-3 text-sm text-danger">
            {subject && <p className="text-sm">{subject}</p>}
            <p className="font-medium">{messageOf(problem.code)}</p>
            {isExplained(problem.code) &&
              (problem.detail !== '' ? (
                <pre tabIndex={0} aria-label={t('stacks.deployment.title')} className="mt-2 max-h-60 overflow-auto font-mono text-xs break-words whitespace-pre-wrap">
                  {withExitCode(problem.detail, t)}
                </pre>
              ) : (
                !can('secrets.read') && <p className="mt-1 text-sm">{t('stacks.deployment.hidden')}</p>
              ))}
            {problem.restored && <p className="mt-2">{t('stacks.deployment.restored')}</p>}
          </div>
        )}
        {state === 'interrupted' && <p className="rounded-lg bg-warn-soft px-4 py-3 text-sm text-warn">{t(problem ? 'stacks.deployment.lost' : 'stacks.deployment.interrupted')}</p>}
        {services.length > 0 && (
          <ul className="divide-y divide-line">
            {services.map((step) => (
              <Step key={step.service} step={step} />
            ))}
          </ul>
        )}
        {deploying && running}
        {(state === 'failed' || state === 'interrupted') && action}
      </CardBody>
    </Card>
  )
}
