import { useCallback, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerDetail, EnvVar } from '../api/schema.ts'
import {
  AlertIcon,
  ArrowLeftIcon,
  EyeIcon,
  EyeOffIcon,
  MoreIcon,
  PauseIcon,
  PencilIcon,
  PlayIcon,
  RestartIcon,
  ShieldIcon,
  StopIcon,
  TrashIcon,
} from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { Code, Fact, FactLine, Facts } from '../components/ui/Facts.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { hiddenValue, Pairs } from '../components/ui/Resource.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { ContainerBackups } from '../containers/ContainerBackups.tsx'
import { containerPath } from '../containers/ContainerCard.tsx'
import { ContainerForm } from '../containers/ContainerForm.tsx'
import { ContainerDomains } from '../domains/AppDomains.tsx'
import { controlsFor, DeleteContainer, portText, StateBadges, useControls, type Control } from '../containers/controls.tsx'
import { LogView } from '../containers/LogView.tsx'
import { StatsView } from '../containers/StatsView.tsx'
import { TerminalView } from '../containers/TerminalView.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { joinCommand } from '../lib/command.ts'
import { formatBytes, formatDateTime, formatDecimal } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { UsageHistory } from '../monitoring/UsageHistory.tsx'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { UpdateBadge, useUpdating } from '../updates/state.tsx'

const icons: Partial<Record<Control, ReactNode>> = {
  start: <PlayIcon className="size-4" />,
  stop: <StopIcon className="size-4" />,
  restart: <RestartIcon className="size-4" />,
  pause: <PauseIcon className="size-4" />,
  unpause: <PlayIcon className="size-4" />,
  kill: <AlertIcon className="size-4" />,
}

function Section({ title, aside, children }: { title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <Card role="group" aria-label={title}>
      <CardHeader title={title} aside={aside} />
      <CardBody>{children}</CardBody>
    </Card>
  )
}

function Nothing({ children }: { children: ReactNode }) {
  return <p className="text-sm text-muted">{children}</p>
}

/** The environment of a container. Its values are hidden until somebody asks for them. */
function Environment({ own, image }: { own: readonly EnvVar[]; image: readonly EnvVar[] }) {
  const { t } = useI18n()
  const { can } = useServer()
  const [visible, setVisible] = useState(false)
  const overridden = new Set(own.map((item) => item.name))
  const inherited = image.filter((item) => !overridden.has(item.name))

  const list = (items: readonly EnvVar[]) => (
    <ul className="divide-y divide-line">
      {items.map((item) => (
        <li key={item.name} className="grid gap-x-6 gap-y-0.5 py-2 sm:grid-cols-[minmax(0,16rem)_minmax(0,1fr)]">
          <Code>{item.name}</Code>
          <span className="min-w-0 font-mono text-xs break-all text-muted">{visible && item.value !== null ? item.value : hiddenValue}</span>
        </li>
      ))}
    </ul>
  )
  return (
    <Section
      title={t('containers.detail.env')}
      aside={
        can('secrets.read') &&
        own.length + inherited.length > 0 && (
          <Button variant="ghost" size="sm" onClick={() => setVisible((value) => !value)} aria-pressed={visible}>
            {visible ? <EyeOffIcon className="size-4" /> : <EyeIcon className="size-4" />}
            {t(visible ? 'containers.detail.hideValues' : 'containers.detail.showValues')}
          </Button>
        )
      }
    >
      {own.length === 0 ? <Nothing>{t('containers.detail.noEnv')}</Nothing> : list(own)}
      {inherited.length > 0 && (
        <details className="mt-3">
          <summary className="cursor-pointer text-sm text-muted hover:text-ink">{t('containers.detail.imageEnv', { count: inherited.length })}</summary>
          <div className="mt-2">{list(inherited)}</div>
        </details>
      )}
      {!can('secrets.read') && <p className="mt-3 text-sm text-faint">{t('containers.detail.secretEnv')}</p>}
    </Section>
  )
}

function Overview({ container }: { container: ContainerDetail }) {
  const { t, locale } = useI18n()
  const { can, to } = useServer()
  const { config } = container
  const labels = config.labels ?? {}
  const words = (command: readonly string[] = []) =>
    !can('secrets.read') ? (
      <span className="text-muted">{hiddenValue}</span>
    ) : command.length > 0 ? (
      <Code>{joinCommand(command)}</Code>
    ) : (
      <span className="text-muted">{t('containers.detail.fromImage')}</span>
    )
  return (
    <div className="flex flex-col gap-4">
      {container.error !== '' && (
        <div role="alert" className="flex items-start gap-2.5 rounded-xl bg-danger-soft px-4 py-3 text-sm text-danger">
          <AlertIcon className="mt-0.5 size-4 shrink-0" />
          <div className="min-w-0">
            <p className="font-medium">{t('containers.detail.startError')}</p>
            <p className="mt-1 font-mono text-xs break-words">{container.error}</p>
          </div>
        </div>
      )}
      {container.hostAccess.length > 0 && (
        <div className="flex items-start gap-2.5 rounded-xl bg-warn-soft px-4 py-3 text-sm text-warn">
          <ShieldIcon className="mt-0.5 size-4 shrink-0" />
          <p>
            {t('containers.detail.hostAccess')}{' '}
            {container.hostAccess.map((reason) => t(`containers.hostAccess.${reason}` as 'containers.hostAccess.privileged')).join(', ')}.
            {!can('host.access') && can('resources.write') && ` ${t('containers.hostOnlyShort')}`}
          </p>
        </div>
      )}
      {/* A container of a stack has the domains of its service, in the page of the stack. */}
      {container.stack === '' && !container.self && <ContainerDomains name={container.name} />}
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-4">
          <Section title={t('containers.detail.state')}>
            <Facts>
              <Fact label={t('containers.detail.started')}>{container.startedAt ? formatDateTime(locale, container.startedAt) : '—'}</Fact>
              {container.finishedAt && container.state !== 'running' && (
                <Fact label={t('containers.detail.finished')}>{formatDateTime(locale, container.finishedAt)}</Fact>
              )}
              {(container.state === 'exited' || container.state === 'dead') && (
                <Fact label={t('containers.detail.exitCode')}>
                  <FactLine>
                    {String(container.exitCode)}
                    {container.outOfMemory && <span className="text-danger">{t('containers.detail.outOfMemory')}</span>}
                  </FactLine>
                </Fact>
              )}
              <Fact label={t('containers.detail.restarts')}>{container.restartCount}</Fact>
              <Fact label={t('containers.detail.created')}>{formatDateTime(locale, container.createdAt)}</Fact>
              <Fact label={t('containers.detail.id')}>
                <span className="flex items-center gap-1">
                  <Code>{container.id.slice(0, 12)}</Code>
                  <CopyButton text={container.id} label={t('containers.detail.copyId')} />
                </span>
              </Fact>
              {container.stack !== '' && (
                <Fact label="Docker Compose">
                  <Link to={to(stackPath(container.stack))} className="rounded font-medium text-ink hover:text-accent">
                    {container.stack}
                  </Link>{' '}
                  / {container.service}
                </Fact>
              )}
            </Facts>
          </Section>
          <Section title={t('containers.form.sections.ports')}>
            {(config.ports ?? []).length === 0 ? (
              <Nothing>{t('containers.detail.noPorts')}</Nothing>
            ) : (
              <ul className="flex flex-col gap-1.5">
                {/* While it runs, Docker says the ports that it chose. */}
                {(container.ports.length > 0
                  ? container.ports
                  : (config.ports ?? []).map((port) => ({ hostIp: '', hostPort: 0, protocol: 'tcp' as string, ...port }))
                ).map((port) => (
                  <li key={portText(port)}>
                    <Code>{portText(port)}</Code>
                  </li>
                ))}
              </ul>
            )}
          </Section>
          <Section title={t('containers.form.sections.networks')}>
            {container.networks.length === 0 ? (
              <Nothing>{t('containers.detail.noNetworks')}</Nothing>
            ) : (
              <ul className="divide-y divide-line">
                {container.networks.map((network) => (
                  <li key={network.name} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 py-2 first:pt-0 last:pb-0">
                    <span className="text-sm font-medium text-ink">{network.name}</span>
                    <span className="font-mono text-xs text-muted">{network.ipAddress || network.ipv6Address || '—'}</span>
                    {network.aliases.length > 0 && <span className="w-full truncate font-mono text-xs text-faint">{network.aliases.join(', ')}</span>}
                  </li>
                ))}
              </ul>
            )}
          </Section>
        </div>
        <Section title={t('containers.detail.config')}>
          <Facts>
            <Fact label={t('containers.form.image')}>
              <Code>{config.image}</Code>
            </Fact>
            <Fact label={t('containers.form.command')}>{words(config.command)}</Fact>
            <Fact label={t('containers.form.entrypoint')}>{words(config.entrypoint)}</Fact>
            {config.workingDir && (
              <Fact label={t('containers.form.workingDir')}>
                <Code>{config.workingDir}</Code>
              </Fact>
            )}
            {config.user && <Fact label={t('containers.form.user')}>{config.user}</Fact>}
            <Fact label={t('containers.form.restart')}>
              {t(`containers.restart.${config.restartPolicy ?? 'no'}`)}
              {config.maxRetries ? ` (${config.maxRetries})` : ''}
            </Fact>
            <Fact label={t('containers.form.limits.memoryLimit')}>
              {config.memoryBytes ? formatBytes(locale, config.memoryBytes) : t('containers.detail.noLimit')}
            </Fact>
            <Fact label={t('containers.form.limits.cpus')}>{config.cpus ? formatDecimal(locale, config.cpus) : t('containers.detail.noLimit')}</Fact>
          </Facts>
        </Section>
      </div>
      <Section title={t('containers.form.sections.mounts')}>
        {container.mounts.length === 0 ? (
          <Nothing>{t('containers.detail.noMounts')}</Nothing>
        ) : (
          <ul className="divide-y divide-line">
            {container.mounts.map((mount) => (
              <li key={mount.target} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0">
                <Badge>{mount.type === 'volume' || mount.type === 'bind' || mount.type === 'tmpfs' ? t(`containers.mounts.${mount.type}`) : mount.type}</Badge>
                <span className="min-w-0 font-mono text-xs break-all text-ink">
                  {mount.name || mount.source || 'tmpfs'} → {mount.target}
                </span>
                {mount.readOnly && <span className="text-xs text-muted">{t('containers.form.mounts.readOnly')}</span>}
              </li>
            ))}
          </ul>
        )}
      </Section>
      <Environment own={config.env ?? []} image={container.imageEnv} />
      {Object.keys(labels).length > 0 && (
        <Section title={t('containers.form.labels.title')}>
          <Pairs values={labels} empty="" />
        </Section>
      )}
    </div>
  )
}

/** The description of a container as Docker writes it. */
function Inspect({ id }: { id: string }) {
  const { t } = useI18n()
  const { call } = useServer()
  const raw = useQuery(useCallback(() => call('containersInspect', { path: { id } }), [call, id]))
  if (raw.error) {
    return <DockerUnavailable code={raw.error.code} onRetry={raw.reload} />
  }
  const text = JSON.stringify(raw.data ?? {}, null, 2)
  return (
    <div className="relative">
      <div className="absolute top-2 right-4">
        <CopyButton text={text} label={t('containers.detail.copyInspect')} />
      </div>
      <pre
        tabIndex={0}
        aria-label={t('containers.tabs.inspect')}
        className="max-h-[70dvh] min-h-40 overflow-auto rounded-xl border border-line bg-surface p-4 font-mono text-xs leading-5 text-ink"
      >
        {raw.loading ? t('common.loading') : text}
      </pre>
    </div>
  )
}

const tabs = ['overview', 'logs', 'stats', 'terminal', 'backup', 'inspect'] as const
type Tab = (typeof tabs)[number]

/** A container, with its log, its statistics and a terminal. */
export function ContainerPage({ name, tab = 'overview' }: { name: string; tab?: string }) {
  const { t } = useI18n()
  const { can, call, to, go } = useServer()
  const toast = useToast()
  usePageTitle(name)
  const query = useQuery(
    useCallback(() => call('containersGet', { path: { id: name } }), [call, name]),
    { refreshMs: 10_000 },
  )
  useRefreshOn('container network', query.reload)
  const { busy, run } = useControls(query.reload)
  const [dialog, setDialog] = useState<'edit' | 'delete'>()
  const updating = useUpdating(query.reload)
  const container = query.data
  // While the panel puts a new container in the place of this one, its name is
  // of nobody for a moment. What the person is doing stays.
  const gone = query.error?.code === 'container.not_found' && dialog !== 'edit' && !updating.asking

  const back = (
    <Link to={to('/containers')} className="mb-3 inline-flex items-center gap-1.5 rounded text-sm text-muted hover:text-ink">
      <ArrowLeftIcon className="size-4" />
      {t('containers.title')}
    </Link>
  )
  if (!container || gone) {
    return (
      <>
        {back}
        {query.loading ? (
          <CardSkeleton />
        ) : query.error?.code === 'container.not_found' ? (
          <Notice icon={<AlertIcon />} title={t('containers.gone.title')} body={t('containers.gone.body', { name })} />
        ) : (
          <DockerUnavailable code={query.error?.code ?? 'unknown'} />
        )}
      </>
    )
  }

  const own = container.self
  const hostOnly = container.hostAccess.length > 0 && !can('host.access')
  const running = container.state === 'running'
  const visible = tabs.filter(
    (item) =>
      (item !== 'terminal' || (can('containers.exec') && !own)) &&
      (item !== 'inspect' || can('secrets.read')) &&
      // The panel copies itself from the section of the copies.
      (item !== 'backup' || !own) &&
      // The log of the panel says who logs in.
      (item !== 'logs' || !own || can('users.manage')),
  )
  const current: Tab = visible.find((item) => item === tab) ?? 'overview'
  const controls = (can('containers.run') && !own ? controlsFor(container.state) : []).filter(
    // Docker deletes some containers when they stop.
    (control) => !(hostOnly && container.autoRemove && (control === 'stop' || control === 'kill')),
  )
  const waiting = busy.has(container.id)
  const main: Control[] = controls.filter((control) => control !== 'pause' && control !== 'kill')
  const actions: Action[] = controls
    .filter((control) => !main.includes(control))
    .map((control) => ({ label: t(`containers.controls.${control}`), icon: icons[control], danger: control === 'kill', onSelect: () => void run(container, control) }))
  if (can('resources.write') && !own && !hostOnly) {
    actions.push({ label: t('containers.delete.action'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog('delete') })
  }
  // A new value each time that the container starts, so its streams go on.
  const life = `${container.id}/${container.startedAt ?? ''}/${running || container.state === 'paused'}`

  return (
    <>
      {back}
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="flex min-h-9 flex-wrap items-center gap-2 text-xl font-semibold tracking-tight text-ink">
            <span className="min-w-0 break-all">{container.name}</span>
            <span className="flex flex-wrap items-center gap-1.5 font-normal tracking-normal">
              <StateBadges state={container.state} health={container.health} exitCode={container.exitCode} complete />
              {own && <Badge>{t('containers.self')}</Badge>}
              {updating.isOld(container.id) && <UpdateBadge />}
            </span>
          </h1>
          <p className="font-mono text-xs break-all text-muted">{container.config.image}</p>
          {updating.check({ container: container.id }, 'mt-1')}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {main.map((control) => (
            <Button key={control} disabled={waiting} onClick={() => void run(container, control)}>
              {icons[control]}
              {t(`containers.controls.${control}`)}
            </Button>
          ))}
          {!hostOnly &&
            updating.ofContainer(container.id).map((action) => (
              <Button key={action.label} onClick={action.onSelect}>
                {action.icon}
                {action.label}
              </Button>
            ))}
          {container.inStack && can('resources.write') && can('secrets.read') && (
            <Button onClick={() => go(stackPath(container.stack, 'file'))}>
              <PencilIcon className="size-4" />
              {t('stacks.editInStack')}
            </Button>
          )}
          {can('resources.write') && !own && !container.inStack && (
            <Button onClick={() => setDialog('edit')} disabled={hostOnly} title={hostOnly ? t('containers.hostOnly') : undefined}>
              <PencilIcon className="size-4" />
              {t('containers.edit')}
            </Button>
          )}
          {actions.length > 0 && (
            <ActionMenu label={t('containers.actionsFor', { name: container.name })} actions={actions}>
              <MoreIcon />
            </ActionMenu>
          )}
        </div>
      </div>

      {own && <p className="mb-5 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">{t('containers.selfHelp')}</p>}
      {container.inStack && !own && can('resources.write') && (
        <p className="mb-5 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">{t('stacks.inStack', { name: container.stack })}</p>
      )}

      {container.pod !== '' && !own && <p className="mb-5 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">{t('pods.inPod', { name: container.pod })}</p>}

      <Tabs
        label={t('containers.tabs.label', { name: container.name })}
        tabs={visible.map((item) => ({
          to: containerPath(name, item === 'overview' ? undefined : item),
          label: t(`containers.tabs.${item}`),
          current: item === current,
        }))}
      />
      {current === 'overview' && <Overview container={container} />}
      {current === 'logs' && <LogView key={container.id} id={container.id} name={container.name} run={life} />}
      {current === 'stats' &&
        (running || container.state === 'paused' ? (
          <StatsView key={container.id} id={container.id} run={life} />
        ) : (
          <Notice icon={<StopIcon />} title={t('containers.stopped.title')} body={t('containers.stopped.stats')} />
        ))}
      {current === 'stats' && (
        <div className="mt-8">
          <UsageHistory container={container.name} />
        </div>
      )}
      {current === 'terminal' &&
        (hostOnly ? (
          <Notice icon={<ShieldIcon />} title={t('containers.hostOnlyTitle')} body={t('containers.hostOnly')} />
        ) : running ? (
          <TerminalView key={container.id} id={container.id} name={container.name} />
        ) : (
          <Notice icon={<StopIcon />} title={t('containers.stopped.title')} body={t('containers.stopped.terminal')} />
        ))}
      {current === 'backup' && <ContainerBackups container={container} />}
      {current === 'inspect' && <Inspect id={container.id} />}

      {updating.dialog}
      <Modal open={dialog === 'edit'} onClose={() => setDialog(undefined)} title={t('containers.editTitle', { name: container.name })} size="xl">
        <ContainerForm
          target={{ name: container.name, config: container.config }}
          onClose={() => setDialog(undefined)}
          onDone={(newName, change) => {
            setDialog(undefined)
            toast.success(t(change.recreated ? 'containers.recreated' : 'containers.updated', { name: newName }))
            if (newName !== name) {
              go(containerPath(newName, current === 'overview' ? undefined : current), { replace: true })
            }
            query.reload()
          }}
        />
      </Modal>
      <Modal open={dialog === 'delete'} onClose={() => setDialog(undefined)} title={t('containers.delete.title', { name: container.name })}>
        <DeleteContainer container={container} onClose={() => setDialog(undefined)} onDone={() => go('/containers')} />
      </Modal>
    </>
  )
}
