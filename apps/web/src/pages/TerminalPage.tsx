import { useEffect, useRef } from 'react'
import { urlOf } from '../api/client.ts'
import { ArrowLeftIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button } from '../components/ui/Button.tsx'
import { TerminalScreen, TerminalStatus, useTerminal } from '../containers/Terminal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

/** A terminal of a server itself, and not of one of its containers. Who comes here already chose to open it. */
export function TerminalPage() {
  const { t } = useI18n()
  const { id, server, name, several, to } = useServer()
  usePageTitle(t('servers.terminal.title'))
  const terminal = useTerminal(t('servers.terminal.label', { name }))
  const { state, running } = terminal
  const connected = server.state === 'connected'
  const open = () => void terminal.open((size) => urlOf('serversTerminal', { server: id }, size))

  // Only the first time: after that, the person decides.
  const first = useRef(connected ? open : undefined)
  useEffect(() => first.current?.(), [])

  return (
    <>
      <Link to={to('/')} className="mb-3 inline-flex items-center gap-1.5 rounded text-[13px] text-muted hover:text-ink">
        <ArrowLeftIcon className="size-4" />
        {several ? name : t('dashboard.title')}
      </Link>
      <PageHeader title={t('servers.terminal.title')} subtitle={t('servers.terminal.help', { user: server.connection?.username ?? 'root' })} />
      {state.name === 'closed' && !connected ? (
        <DockerUnavailable code="server.not_connected" />
      ) : (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-3">
            {running ? (
              <Button onClick={terminal.close}>{t('containers.terminal.disconnect')}</Button>
            ) : (
              <Button variant="primary" onClick={open}>
                {t(state.name === 'closed' ? 'containers.terminal.connect' : 'containers.terminal.again')}
              </Button>
            )}
            <TerminalStatus state={state} />
          </div>
          <TerminalScreen terminal={terminal} />
        </>
      )}
    </>
  )
}
