import { useEffect } from 'react'
import { AlertIcon, ServerIcon } from '../components/icons.tsx'
import { Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { TroubleHelp, TryAgain, troubleOf } from './Trouble.tsx'
import { useServer, useServers } from './ServersProvider.tsx'

/**
 * Takes the place of what needs the Docker of a server, when it did not give
 * it. It says why, and what to do.
 */
export function DockerUnavailable({ code }: { code: string }) {
  const { t, problem } = useI18n()
  const { reload } = useServers()
  const { server, name } = useServer()
  const known = code === 'docker.unavailable' || code === 'server.not_connected' || code === 'server.no_docker'
  // What the page knows about the server can be from before the problem.
  useEffect(() => {
    if (known) {
      reload()
    }
  }, [known, reload])

  if (!known) {
    return <Notice icon={<AlertIcon />} title={problem(code)} />
  }
  const trouble = troubleOf(server)
  if (!trouble) {
    return server.state === 'connecting' ? (
      <Notice icon={<ServerIcon />} title={t('servers.connectingTo', { name })} />
    ) : (
      <Notice icon={<AlertIcon />} title={t('docker.unavailable.title')} body={t('docker.unavailable.body')} />
    )
  }
  return (
    <Notice icon={<AlertIcon />} title={t(`${trouble}.title`)} body={t(`${trouble}.body`)}>
      <TroubleHelp server={server} />
      <TryAgain server={server} />
    </Notice>
  )
}
