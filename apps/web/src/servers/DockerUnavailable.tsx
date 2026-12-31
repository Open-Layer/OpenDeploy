import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { AlertIcon, DownloadIcon, ServerIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { TroubleHelp, TryAgain, troubleOf } from './Trouble.tsx'
import { useServer, useServers } from './ServersProvider.tsx'

/** Says that a part of the page explains what is wrong with its server, until the function that it returns is called. */
const ExplainContext = createContext<() => () => void>(() => () => undefined)

/** How long a page has to explain it by itself. */
const patience = 400

/**
 * Says over a page that its server is not there. What the page had stays,
 * because somebody can be writing in it. A page that has nothing to show
 * explains it by itself, in its place. Without needsEngine, the page works on a
 * server that has none.
 */
export function ServerTrouble({ needsEngine, children }: { needsEngine: boolean; children: ReactNode }) {
  const { t } = useI18n()
  const { server } = useServer()
  const [explained, setExplained] = useState(0)
  const [late, setLate] = useState(false)
  const explain = useCallback(() => {
    setExplained((count) => count + 1)
    return () => setExplained((count) => count - 1)
  }, [])
  const trouble = troubleOf(server)
  const silent = trouble !== undefined && explained === 0 && (needsEngine || server.problem !== '')
  useEffect(() => {
    if (silent) {
      const timer = setTimeout(() => setLate(true), patience)
      return () => clearTimeout(timer)
    }
    setLate(false)
  }, [silent])

  return (
    <ExplainContext value={explain}>
      {silent && late && (
        <div role="alert" className="mb-6 flex flex-wrap items-center gap-x-4 gap-y-3 rounded-xl bg-warn-soft px-4 py-3">
          <AlertIcon className="size-[18px] shrink-0 text-warn" />
          <div className="min-w-0 flex-1 basis-60 text-sm text-warn">
            <p className="font-medium">{t(`${trouble}.title`)}</p>
            <p className="mt-0.5">
              {t(`${trouble}.body`)} {t('servers.stale')}
            </p>
          </div>
          <TryAgain server={server} />
        </div>
      )}
      {children}
    </ExplainContext>
  )
}

/**
 * Takes the place of what needs the Docker of a server, when it did not give
 * it. It says why, and what to do. With onRetry, somebody can ask again for
 * what did not load by another reason.
 */
export function DockerUnavailable({ code, onRetry }: { code: string; onRetry?: () => void }) {
  const { t, problem } = useI18n()
  const { reload } = useServers()
  const { server, name } = useServer()
  useEffect(useContext(ExplainContext), [])
  const known = code === 'engine.unavailable' || code === 'server.not_connected' || code === 'server.no_docker'
  // What the page knows about the server can be from before the problem.
  useEffect(() => {
    if (known) {
      reload()
    }
  }, [known, reload])

  if (!known) {
    return (
      <Notice icon={<AlertIcon />} title={problem(code)}>
        {onRetry && (
          <Button onClick={onRetry} className="mt-1">
            {t('common.retry')}
          </Button>
        )}
      </Notice>
    )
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
    <Notice icon={trouble === 'servers.docker.installing' ? <DownloadIcon /> : <AlertIcon />} title={t(`${trouble}.title`)} body={t(`${trouble}.body`)}>
      <TroubleHelp server={server} />
      <TryAgain server={server} />
    </Notice>
  )
}
