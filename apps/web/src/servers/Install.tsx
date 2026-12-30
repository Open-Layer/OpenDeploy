import { useEffect, useRef, useState } from 'react'
import { call } from '../api/client.ts'
import type { Server, ServerCheck } from '../api/schema.ts'
import { DownloadIcon, LinkIcon } from '../components/icons.tsx'
import { Button, LinkButton } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { engineName, installCommand } from './engine.ts'
import { useServers } from './ServersProvider.tsx'
import { Line } from './Line.tsx'

export type Installable = 'docker' | 'podman'

/** The engines that the panel can install on a server. */
export function installableOf({ installable }: Pick<ServerCheck, 'installable'>): Installable[] {
  return (['docker', 'podman'] as const).filter((engine) => installable.includes(engine))
}

/** What the installation of an engine does, for who decides it. */
export function InstallNotes({ engine, username }: { engine: Installable; username: string }) {
  const { t } = useI18n()
  return (
    <>
      {t(`servers.install.${engine}`)} {username !== 'root' && t(`servers.install.${engine}User`, { user: username })} {t('servers.install.time')}
    </>
  )
}

/** The guides of the two engines, for a system where the panel installs none. */
export function EngineGuides() {
  const { t } = useI18n()
  return (
    <div className="flex flex-wrap justify-center gap-2">
      <LinkButton size="sm" href="https://docs.docker.com/engine/install/">
        <LinkIcon className="size-4" />
        {t('servers.guide')}
      </LinkButton>
      <LinkButton size="sm" href="https://podman.io/docs/installation">
        <LinkIcon className="size-4" />
        {t('servers.podmanGuide')}
      </LinkButton>
    </div>
  )
}

/** What the script says, from its end. */
function Said({ text }: { text: string }) {
  const { t } = useI18n()
  const box = useRef<HTMLPreElement>(null)
  useEffect(() => {
    if (box.current) {
      box.current.scrollTop = box.current.scrollHeight
    }
  }, [text])
  return (
    text.trim() !== '' && (
      <pre
        ref={box}
        tabIndex={0}
        aria-label={t('servers.install.said')}
        className="max-h-60 w-full max-w-xl overflow-y-auto rounded-lg border border-line bg-raised px-3 py-2 text-left font-mono text-xs break-words whitespace-pre-wrap text-ink"
      >
        {text.trim()}
      </pre>
    )
  )
}

/** Installs Docker or Podman on a server that has none, and says how it goes. */
export function InstallEngine({ server, username }: { server: Server; username: string }) {
  const { t, locale } = useI18n()
  const { reload } = useServers()
  const [asking, setAsking] = useState<Installable>()
  const { installation } = server.connection ?? {}
  const running = installation?.running ?? false
  const engines = installableOf({ installable: server.connection?.installable ?? [] })
  useEffect(() => {
    if (running) {
      const timer = setInterval(reload, 2000)
      return () => clearInterval(timer)
    }
  }, [running, reload])

  if (running) {
    return <Said text={installation?.detail ?? ''} />
  }
  return (
    <>
      {installation?.problem && (
        <div role="alert" className="flex w-full max-w-xl flex-col gap-2 text-left">
          <p className="text-sm text-danger">{t(`servers.install.problems.${installation.problem}`, { engine: engineName(installation.engine), user: username })}</p>
          {installation.problem === 'needs_root' ? (
            <Line text={installCommand(installation.engine, locale)} label={t('servers.copyCommand')} />
          ) : (
            <Said text={installation.detail} />
          )}
        </div>
      )}
      {engines.length === 0 ? (
        <EngineGuides />
      ) : (
        <div className="flex flex-wrap justify-center gap-2">
          {engines.map((engine) => (
            <Button key={engine} size="sm" onClick={() => setAsking(engine)}>
              <DownloadIcon className="size-4" />
              {t('servers.install.action', { engine: engineName(engine) })}
            </Button>
          ))}
        </div>
      )}
      <Modal
        open={asking !== undefined}
        onClose={() => setAsking(undefined)}
        title={t('servers.install.title', { engine: engineName(asking ?? 'docker') })}
      >
        {asking && (
          <Confirm
            body={<InstallNotes engine={asking} username={username} />}
            safe
            submit={t('servers.install.action', { engine: engineName(asking) })}
            submitting={t('common.saving')}
            onClose={() => setAsking(undefined)}
            onConfirm={async () => {
              await call('serversInstallEngine', { path: { server: server.id }, body: { engine: asking, language: locale } })
              reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
