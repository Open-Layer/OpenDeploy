import { useCallback, useEffect, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { Sandbox } from '../api/schema.ts'
import { GlobeIcon, PlusIcon, SandboxesIcon, TerminalIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatDuration } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { RunCommand } from '../sandboxes/RunCommand.tsx'
import { SandboxForm } from '../sandboxes/SandboxForm.tsx'
import { secondsLeft } from '../sandboxes/sandboxes.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

/** The time of now, which moves while somebody looks. */
function useNow(everyMs: number): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), everyMs)
    return () => clearInterval(timer)
  }, [everyMs])
  return now
}

interface SandboxCardProps {
  sandbox: Sandbox
  now: number
  onRun: () => void
  onClose: () => void
}

function SandboxCard({ sandbox, now, onRun, onClose }: SandboxCardProps) {
  const { t, locale } = useI18n()
  const left = secondsLeft(sandbox.endsAt, now)
  return (
    <ResourceCard
      name={sandbox.name}
      detail={<span className="font-mono">{sandbox.image}</span>}
      onOpen={onRun}
      actions={[
        { label: t('sandboxes.run.action'), icon: <TerminalIcon className="size-4" />, onSelect: onRun },
        { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onClose },
      ]}
      badges={
        <>
          <Badge tone={left < 120 ? 'warn' : 'neutral'}>{t('sandboxes.left', { time: formatDuration(locale, left) })}</Badge>
          <Badge>{t(sandbox.internet ? 'sandboxes.internet' : 'sandboxes.isolated')}</Badge>
          {!sandbox.mine && <Badge>{t('sandboxes.ofAnother')}</Badge>}
        </>
      }
    >
      <p>
        <FactLine>
          {t('sandboxes.limits', { cpus: new Intl.NumberFormat(locale).format(sandbox.cpus), memory: formatBytes(locale, sandbox.memory) })}
          {sandbox.runtime}
        </FactLine>
      </p>
      {sandbox.hostPort !== 0 && (
        <p className="flex items-center gap-1.5">
          <GlobeIcon className="size-4 shrink-0" />
          {t(sandbox.public ? 'sandboxes.publicPort' : 'sandboxes.localPort', { port: sandbox.port, host: sandbox.hostPort })}
        </p>
      )}
    </ResourceCard>
  )
}

type Dialog = { kind: 'create' } | { kind: 'run' | 'close'; sandbox: Sandbox }

/** The sandboxes of the server: places to try code, which end by themselves. */
export function SandboxesPage() {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  usePageTitle(t('sandboxes.title'))
  const options = useQuery(useCallback(() => call('sandboxesOptions'), [call]))
  const sandboxes = useQuery(
    useCallback(() => call('sandboxesList'), [call]),
    { refreshMs: 15_000 },
  )
  useRefreshOn('container', sandboxes.reload)
  const now = useNow(1000)
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const create = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'create' })} disabled={!options.data}>
      <PlusIcon className="size-[18px]" />
      {t('sandboxes.create')}
    </Button>
  )
  const error = sandboxes.error ?? options.error

  return (
    <>
      <PageHeader title={t('sandboxes.title')} subtitle={t('sandboxes.subtitle')} actions={sandboxes.data && sandboxes.data.length > 0 && create} />
      {!sandboxes.data && error ? (
        <DockerUnavailable
          code={error.code}
          onRetry={() => {
            sandboxes.reload()
            options.reload()
          }}
        />
      ) : !sandboxes.data ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : sandboxes.data.length === 0 ? (
        <Notice icon={<SandboxesIcon />} title={t('sandboxes.empty')} body={t('sandboxes.emptyBody')}>
          <div className="mt-1">{create}</div>
        </Notice>
      ) : (
        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {sandboxes.data.map((sandbox) => (
            <li key={sandbox.name}>
              <SandboxCard
                sandbox={sandbox}
                now={now}
                onRun={() => setDialog({ kind: 'run', sandbox })}
                onClose={() => setDialog({ kind: 'close', sandbox })}
              />
            </li>
          ))}
        </ul>
      )}
      <Modal
        open={dialog !== undefined}
        onClose={close}
        size={dialog?.kind === 'close' ? 'md' : 'lg'}
        title={
          dialog === undefined ? '' : dialog.kind === 'create' ? t('sandboxes.create') : t(dialog.kind === 'run' ? 'sandboxes.run.title' : 'sandboxes.closeTitle', { name: dialog.sandbox.name })
        }
      >
        {dialog?.kind === 'create' && options.data && (
          <SandboxForm
            options={options.data}
            onClose={close}
            onDone={(sandbox) => {
              toast.success(t('sandboxes.opened', { name: sandbox.name }))
              sandboxes.reload()
              setDialog({ kind: 'run', sandbox })
            }}
          />
        )}
        {dialog?.kind === 'run' && <RunCommand key={dialog.sandbox.name} sandbox={dialog.sandbox} onClose={close} />}
        {dialog?.kind === 'close' && (
          <Confirm
            body={t('sandboxes.closeBody')}
            submit={t('common.delete')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('sandboxesClose', { path: { name: dialog.sandbox.name } })
              toast.success(t('sandboxes.closed', { name: dialog.sandbox.name }))
              sandboxes.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
