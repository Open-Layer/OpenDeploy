import { useState } from 'react'
import { call } from '../api/client.ts'
import type { Server, ServerCheck } from '../api/schema.ts'
import { RefreshIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { startCommand } from './engine.ts'
import { EngineGuides, InstallEngine } from './Install.tsx'
import { Line } from './Line.tsx'
import { useServers } from './ServersProvider.tsx'

type EngineState = ServerCheck['engineState']
type Trouble = `servers.problems.${Exclude<Server['problem'], ''>}` | `servers.docker.${Exclude<EngineState, 'ready'> | 'installing'}`

/**
 * What is wrong with a server, as the start of its texts. The one of the
 * panel has no connection of its own: its Docker answers or not.
 */
export function troubleOf({ local, state, problem, engineState, connection }: Server): Trouble | undefined {
  if (local) {
    return undefined
  }
  if (problem !== '') {
    return `servers.problems.${problem}`
  }
  if (state === 'connected' && connection?.installation?.running) {
    return 'servers.docker.installing'
  }
  return state === 'connected' && engineState !== 'ready' ? `servers.docker.${engineState}` : undefined
}

/** What to do on a server so that the panel can use its engine. */
export function DockerHelp({ state, engine, username }: { state: EngineState; engine: Server['engine']; username: string }) {
  const { t } = useI18n()
  if (state === 'missing') {
    return <EngineGuides />
  }
  // OpenSSH also closes the way to a socket when TCP is not allowed.
  const lines = {
    denied: { text: t('servers.command'), line: `sudo usermod -aG docker ${username}` },
    stopped: { text: t('servers.command'), line: startCommand(engine, username) },
    blocked: { text: t('servers.option'), line: 'AllowStreamLocalForwarding local\nAllowTcpForwarding local' },
    ready: undefined,
    unknown: undefined,
  }[state]
  return (
    lines && (
      <div className="flex w-full max-w-md flex-col gap-1.5 text-left">
        <p className="text-sm text-muted">{lines.text}</p>
        <Line text={lines.line} label={t('servers.copyCommand')} />
      </div>
    )
  )
}

/** What the page says under the problem of a server: since when, and what to do. */
export function TroubleHelp({ server }: { server: Server }) {
  const { t, locale } = useI18n()
  if (server.problem !== '') {
    return <p className="text-sm text-muted">{t('servers.lostSince', { when: formatDateTime(locale, server.since) })}</p>
  }
  // Only who can change the server needs to know how.
  if (server.connection && server.engineState === 'missing') {
    return <InstallEngine server={server} username={server.connection.username} />
  }
  return server.connection && <DockerHelp state={server.engineState} engine={server.engine} username={server.connection.username} />
}

/** Connects again, and looks again for Docker. For who manages the servers. */
export function TryAgain({ server }: { server: Server }) {
  const { t } = useI18n()
  const { reload } = useServers()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  if (!server.connection || server.connection.installation?.running) {
    return null
  }
  const run = async () => {
    setBusy(true)
    try {
      await call('serversConnect', { path: { server: server.id } })
    } catch (error) {
      toast.failure(error)
    }
    reload()
    setBusy(false)
  }
  return (
    <Button size="sm" onClick={() => void run()} disabled={busy}>
      <RefreshIcon className="size-4" />
      {t(busy ? 'servers.trying' : server.state === 'connected' ? 'servers.look' : 'servers.tryAgain')}
    </Button>
  )
}
