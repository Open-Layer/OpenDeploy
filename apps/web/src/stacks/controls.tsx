import { useCallback, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackSummary } from '../api/schema.ts'
import { PlayIcon, RestartIcon, StopIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CheckField } from '../components/ui/Field.tsx'
import { ModalBody } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { buildPath } from '../router/match.ts'
import type { StackControl } from './status.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** The address of a stack, or of one of its parts. */
export function stackPath(name: string, tab?: 'file' | 'import' | 'deployments'): string {
  return tab ? buildPath('/stacks/:name/:tab', { name, tab }) : buildPath('/stacks/:name', { name })
}

/** The address of the form for a new stack. No stack can have this name. */
export const newStackPath = '/stacks/_new'

export const controlIcons: Record<StackControl, ReactNode> = {
  start: <PlayIcon className="size-4" />,
  stop: <StopIcon className="size-4" />,
  restart: <RestartIcon className="size-4" />,
}

const operations = { start: 'stacksStart', stop: 'stacksStop', restart: 'stacksRestart' } as const

/** Runs the controls of the stacks, and says which ones are waiting for one. */
export function useStackControls(reload: () => void) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())

  const run = async (name: string, control: StackControl) => {
    setBusy((current) => new Set(current).add(name))
    try {
      await call(operations[control], { path: { name } })
      toast.success(t(`stacks.done.${control}`, { name }))
    } catch (error) {
      toast.failure(error)
    }
    setBusy((current) => new Set([...current].filter((other) => other !== name)))
    reload()
  }
  return { busy, run }
}

/** Stops the deployment that is running. */
export function StopDeployment({ name }: { name: string }) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const stop = async () => {
    setBusy(true)
    try {
      await call('stacksCancel', { path: { name } })
    } catch (error) {
      toast.failure(error)
      setBusy(false)
    }
  }
  return (
    <Button disabled={busy} onClick={() => void stop()}>
      <StopIcon className="size-4" />
      {t(busy ? 'stacks.deployment.stopping' : 'stacks.deployment.stop')}
    </Button>
  )
}

/** The state of a stack: its containers, and its last deployment when it did not work. */
export function StackBadges({ stack }: { stack: StackSummary }) {
  const { t } = useI18n()
  const { containers, running, unhealthy, state } = stack
  return (
    <>
      {containers === 0 ? (
        state !== 'deploying' && <Badge>{t('stacks.status.empty')}</Badge>
      ) : (
        <Badge tone={running === 0 ? 'neutral' : 'ok'} dot={running > 0}>
          {running === 0 ? t('stacks.status.stopped') : running === containers ? t('stacks.status.running') : t('stacks.status.partial', { running, total: containers })}
        </Badge>
      )}
      {unhealthy > 0 && <Badge tone="danger">{t('stacks.status.unhealthy', { count: unhealthy })}</Badge>}
      {state === 'deploying' && (
        <Badge tone="info" dot="pulse">
          {t('stacks.states.deploying')}
        </Badge>
      )}
      {state === 'failed' && <Badge tone="danger">{t('stacks.states.failed')}</Badge>}
      {state === 'interrupted' && <Badge tone="warn">{t('stacks.states.interrupted')}</Badge>}
      {stack.self ? <Badge tone="info">{t('stacks.self')}</Badge> : !stack.managed && <Badge>{t('stacks.outside')}</Badge>}
    </>
  )
}

interface DeleteStackProps {
  name: string
  onClose: () => void
  onDone: () => void
}

/** The content of the dialog that asks before deleting a stack. */
export function DeleteStack({ name, onClose, onDone }: DeleteStackProps) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [volumes, setVolumes] = useState(false)
  // The person has to know which data are in the stack before choosing.
  const query = useQuery(useCallback(() => call('stacksGet', { path: { name } }), [call, name]))
  if (query.loading) {
    return (
      <ModalBody>
        <p className="py-6 text-sm text-muted">{t('common.loading')}</p>
      </ModalBody>
    )
  }
  const names = query.data?.volumes ?? []
  return (
    <Confirm
      body={
        <>
          <p>{t('stacks.delete.body')}</p>
          {query.data?.managed && <p className="mt-2">{t('stacks.delete.file')}</p>}
          {names.length > 0 && !volumes && <p className="mt-2 break-words">{t('stacks.delete.keeps', { count: names.length, names: names.join(', ') })}</p>}
          {(query.data?.running ?? 0) > 0 && <p className="mt-2 font-medium text-warn">{t('stacks.delete.running')}</p>}
        </>
      }
      submit={t('stacks.delete.submit')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async () => {
        await call('stacksDelete', { path: { name }, query: { volumes } })
        toast.success(t('stacks.delete.done', { name }))
        onDone()
      }}
    >
      {names.length > 0 && (
        <CheckField
          label={t('stacks.delete.volumes')}
          help={t('stacks.delete.volumesHelp', { names: names.join(', ') })}
          checked={volumes}
          onChange={(event) => setVolumes(event.target.checked)}
        />
      )}
    </Confirm>
  )
}
