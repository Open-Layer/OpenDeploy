import type { Server } from '../api/schema.ts'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { engineName } from './engine.ts'

export type ServerState = 'connected' | 'connecting' | 'disconnected' | 'missing' | 'dockerProblem'

/** How a server is, in one word. */
export function stateOf({ state, engineState }: Pick<Server, 'state' | 'engineState'>): ServerState {
  if (state !== 'connected' || engineState === 'ready') {
    return state
  }
  return engineState === 'missing' ? 'missing' : 'dockerProblem'
}

const tones: Record<ServerState, Tone> = { connected: 'ok', connecting: 'info', disconnected: 'danger', missing: 'neutral', dockerProblem: 'warn' }
const dots: Record<ServerState, string> = { connected: 'bg-ok', connecting: 'animate-pulse bg-info', disconnected: 'bg-danger', missing: 'bg-faint', dockerProblem: 'bg-warn' }

/** The state of a server as a word. */
export function StateBadge({ server }: { server: Server }) {
  const { t } = useI18n()
  const state = stateOf(server)
  return (
    <Badge tone={tones[state]} dot={state === 'connecting' ? 'pulse' : true}>
      {t(`servers.states.${state}`, { engine: engineName(server.engine) })}
    </Badge>
  )
}

/** The state of a server as a dot, next to its name. */
export function StateDot({ server }: { server: Server }) {
  const { t } = useI18n()
  const state = stateOf(server)
  return (
    <span className="flex size-4 shrink-0 items-center justify-center">
      <span className={cx('size-2 rounded-full', dots[state])} />
      {/* A server that works has nothing to say. */}
      {state !== 'connected' && <span className="sr-only">{t(`servers.states.${state}`, { engine: engineName(server.engine) })}</span>}
    </span>
  )
}
