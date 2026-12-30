import { useState } from 'react'
import type { ContainerSummary, PublishedPort } from '../api/schema.ts'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { CheckField } from '../components/ui/Field.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

export type ContainerState = ContainerSummary['state']

/** What a person can do to a container without changing its configuration. */
export type Control = 'start' | 'stop' | 'restart' | 'pause' | 'unpause' | 'kill'

const operations = {
  start: 'containersStart',
  stop: 'containersStop',
  restart: 'containersRestart',
  pause: 'containersPause',
  unpause: 'containersUnpause',
  kill: 'containersKill',
} as const

/** The controls that make sense in each state. */
export function controlsFor(state: ContainerState): Control[] {
  switch (state) {
    case 'running':
      return ['stop', 'restart', 'pause', 'kill']
    case 'paused':
      return ['unpause', 'stop', 'kill']
    case 'restarting':
      return ['stop', 'kill']
    case 'created':
    case 'exited':
    case 'dead':
      return ['start']
    case 'removing':
      return []
  }
}

interface Named {
  id: string
  name: string
}

/** Runs the controls, and says which containers are waiting for one. */
export function useControls(reload: () => void) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set())

  const run = async ({ id, name }: Named, control: Control) => {
    setBusy((current) => new Set(current).add(id))
    try {
      await call(operations[control], { path: { id } })
      toast.seen(t(`containers.done.${control}`, { name }))
    } catch (error) {
      toast.failure(error)
    }
    setBusy((current) => new Set([...current].filter((other) => other !== id)))
    reload()
  }
  return { busy, run }
}

const tones: Record<ContainerState, Tone> = {
  created: 'neutral',
  running: 'ok',
  paused: 'warn',
  restarting: 'warn',
  removing: 'neutral',
  exited: 'neutral',
  dead: 'danger',
}

interface StateBadgesProps {
  state: ContainerState
  health: string
  /** The code of a container that ended, if it is known. */
  exitCode?: number
  /** Says too that the check of the container is fine, which a list leaves out. */
  complete?: boolean
}

/** The state of a container, and its health if it has a check. */
export function StateBadges({ state, health, exitCode, complete = false }: StateBadgesProps) {
  const { t } = useI18n()
  const failed = state === 'exited' && exitCode !== undefined && exitCode !== 0
  return (
    <>
      <Badge tone={failed ? 'danger' : tones[state]} dot={state === 'restarting' ? 'pulse' : state === 'running'}>
        {failed ? t('containers.states.exitedWith', { code: exitCode }) : t(`containers.states.${state}`)}
      </Badge>
      {((complete && health === 'healthy') || health === 'unhealthy' || health === 'starting') && state === 'running' && (
        <Badge tone={health === 'healthy' ? 'ok' : health === 'unhealthy' ? 'danger' : 'neutral'}>{t(`containers.health.${health}`)}</Badge>
      )}
    </>
  )
}

/** Writes where the server publishes a port, as "127.0.0.1:8080 → 80/tcp". */
export function portText(port: PublishedPort): string {
  const inside = `${port.containerPort}/${port.protocol}`
  if (port.hostPort === 0) {
    return inside
  }
  const address = port.hostIp === '' ? '' : `${port.hostIp.includes(':') ? `[${port.hostIp}]` : port.hostIp}:`
  return `${address}${port.hostPort} → ${inside}`
}

interface DeleteContainerProps {
  container: Named & { state: ContainerState }
  onClose: () => void
  onDone: () => void
}

/** The content of the dialog that asks before deleting a container. */
export function DeleteContainer({ container, onClose, onDone }: DeleteContainerProps) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  const [volumes, setVolumes] = useState(false)
  const active = container.state === 'running' || container.state === 'paused' || container.state === 'restarting'
  return (
    <Confirm
      body={
        <>
          <p>{t('containers.delete.body')}</p>
          {active && <p className="mt-2 font-medium text-warn">{t('containers.delete.running')}</p>}
        </>
      }
      submit={t('containers.delete.submit')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async () => {
        await call('containersDelete', { path: { id: container.id }, query: { force: active, volumes } })
        toast.success(t('containers.delete.done', { name: container.name }))
        onDone()
      }}
    >
      <CheckField
        label={t('containers.delete.volumes')}
        help={t('containers.delete.volumesHelp')}
        checked={volumes}
        onChange={(event) => setVolumes(event.target.checked)}
      />
    </Confirm>
  )
}
