import { useCallback, useState, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerSummary, StackCheck, StackDeploy, StackDetail } from '../api/schema.ts'
import { AlertIcon, ArrowLeftIcon, FileIcon, LinkIcon, LogsIcon, MoreIcon, RestartIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Button, IconButton, LinkButton } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Code, FactLine } from '../components/ui/Facts.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { containerPath } from '../containers/ContainerCard.tsx'
import { portText, StateBadges } from '../containers/controls.tsx'
import { exitCodeOf } from '../containers/status.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { AppDomains, domainsOf } from '../domains/AppDomains.tsx'
import { addressOfDomain } from '../domains/names.ts'
import { useDomains } from '../domains/state.tsx'
import { CodeIcon, useTaken } from '../git/controls.tsx'
import { DeployForm } from '../git/DeployForm.tsx'
import { acceptance, Approval, needsApproval } from '../git/Approval.tsx'
import { Deployments } from '../git/Deployments.tsx'
import { inRepository, short } from '../git/providers.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useProjects } from '../projects/state.tsx'
import { hostOf } from '../servers/address.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { controlIcons, DeleteStack, StackBadges, stackPath, StopDeployment, useStackControls } from '../stacks/controls.tsx'
import { DeploymentCard, useDeployment } from '../stacks/Deployment.tsx'
import { onlyServer, textIn } from '../stacks/install.ts'
import { StackForm } from '../stacks/StackForm.tsx'
import { stackControls } from '../stacks/status.ts'
import { NoAccessPage } from './StatusPages.tsx'
import { UpdateBadge, useUpdating } from '../updates/state.tsx'

function Back() {
  const { t } = useI18n()
  const { to } = useServer()
  return (
    <Link to={to('/stacks')} className="mb-3 inline-flex items-center gap-1.5 rounded text-sm text-muted hover:text-ink">
      <ArrowLeftIcon className="size-4" />
      {t('stacks.title')}
    </Link>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card role="group" aria-label={title}>
      <CardHeader title={title} />
      <CardBody>{children}</CardBody>
    </Card>
  )
}

function Member({ container }: { container: ContainerSummary }) {
  const { t } = useI18n()
  const { can, to, go } = useServer()
  const { name } = container
  const published = container.ports.filter((port) => port.hostPort !== 0)
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
      <div className="min-w-0 flex-1 basis-56">
        <Link to={to(containerPath(name))} className="block truncate rounded text-sm font-medium text-ink hover:text-accent">
          {name}
        </Link>
        <p className="truncate font-mono text-xs text-muted" title={container.image}>
          {container.image}
        </p>
        {published.length > 0 && <p className="mt-0.5 truncate font-mono text-xs text-muted">{published.map(portText).join(', ')}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <StateBadges state={container.state} health={container.health} exitCode={exitCodeOf(container.status)} />
      </div>
      {(!container.self || can('users.manage')) && (
        <IconButton label={t('containers.openLogs', { name })} onClick={() => go(containerPath(name, 'logs'))}>
          <LogsIcon className="size-[18px]" />
        </IconButton>
      )}
    </li>
  )
}

/** Whether only the server itself reaches an address. */
function isLocal(address: string): boolean {
  return address.startsWith('127.') || address === '::1' || address === 'localhost'
}

/** What the file of the stack says about its application, and how to open it: by its domains, or by a port without them. */
function About({ stack, domains }: { stack: StackDetail; domains: readonly { host: string; address: string }[] }) {
  const { t, locale } = useI18n()
  const { server } = useServer()
  if (stack.deployedAt === null) {
    return null
  }
  const published = stack.members.flatMap((container) => container.ports).filter((port) => port.protocol === 'tcp')
  // The panel wrote the file of an application of Git, and its only port is the one of the application.
  const [only, ...others] = new Set(published.map((port) => port.hostPort).filter((port) => port !== 0))
  const guess = stack.repository && only !== undefined && others.length === 0 ? [{ scheme: 'http' as const, port: only }] : []
  const { title, after, pages } = stack.about ?? { title: '', after: { en: '', es: '' }, pages: guess }
  const shown = (domains.length > 0 ? [] : pages).flatMap((page) => {
    const ports = published.filter((port) => port.hostPort === page.port)
    // A server that stopped its containers has nothing to open.
    return ports.length === 0 ? [] : [{ ...page, local: ports.every((port) => isLocal(port.hostIp)) }]
  })
  const text = textIn(locale, after)
  const named = stack.repository || stack.about ? domains : []
  if (text === '' && shown.length + named.length === 0) {
    return null
  }
  // The browser reaches the server of the panel, because it shows this page.
  // The others have an address of their own.
  const host = server.local ? location.hostname : hostOf(server.address)
  const here = server.local && isLocal(host.replace(/^\[|\]$/g, ''))
  return (
    <Section title={title || t('stacks.about.title')}>
      <div className="flex flex-col gap-3">
        {text !== '' && <p className="text-sm break-words text-ink">{text}</p>}
        {named.map(({ host: name, address }) => (
          <div key={name}>
            <LinkButton variant="primary" size="sm" href={address}>
              <LinkIcon className="size-4" />
              {named.length > 1 ? t('domains.open', { name }) : t('stacks.about.open')}
            </LinkButton>
          </div>
        ))}
        {shown.map(({ scheme, port, local }) =>
          local && !here ? (
            <p key={port} className="text-sm text-muted">
              {t('stacks.about.onlyServer', { port })}
            </p>
          ) : (
            <div key={port}>
              <LinkButton variant="primary" size="sm" href={`${scheme}://${local ? onlyServer : host}:${port}`}>
                <LinkIcon className="size-4" />
                {shown.length > 1 ? t('stacks.about.openPort', { port }) : t('stacks.about.open')}
              </LinkButton>
            </div>
          ),
        )}
      </div>
    </Section>
  )
}

function NameList({ names, empty }: { names: readonly string[]; empty: string }) {
  if (names.length === 0) {
    return <p className="text-sm text-muted">{empty}</p>
  }
  return (
    <ul className="flex flex-col gap-1.5">
      {names.map((name) => (
        <li key={name}>
          <Code>{name}</Code>
        </li>
      ))}
    </ul>
  )
}

function Overview({ stack, deployment, deploying }: { stack: StackDetail; deployment: ReactNode; deploying: boolean }) {
  const { t } = useI18n()
  const query = useDomains()
  const app = { stack: stack.name }
  // One that does not answer opens nothing.
  const open = domainsOf(app, query.data?.domains).flatMap((domain) => {
    const address = query.data?.proxy.on && domain.problem === '' ? addressOfDomain(domain, query.data.proxy) : undefined
    return address === undefined ? [] : [{ host: domain.host, address }]
  })
  const members = [...stack.members].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  return (
    <div className="flex flex-col gap-4">
      {deployment}
      <About stack={stack} domains={open} />
      {!stack.self && <AppDomains app={app} query={query} deploying={deploying} adds={stack.members.length > 0} />}
      <Section title={t('stacks.members')}>
        {members.length === 0 ? (
          <p className="text-sm text-muted">{t('stacks.noMembers')}</p>
        ) : (
          <ul className="divide-y divide-line">
            {members.map((container) => (
              <Member key={container.id} container={container} />
            ))}
          </ul>
        )}
      </Section>
      <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
        <Section title={t('stacks.networks')}>
          <NameList names={stack.networks} empty={t('stacks.noNetworks')} />
        </Section>
        <Section title={t('stacks.volumes')}>
          <NameList names={stack.volumes} empty={t('stacks.noVolumes')} />
        </Section>
      </div>
    </div>
  )
}

/** The file of a stack, to change it. */
function File({ stack }: { stack: StackDetail }) {
  const { call } = useServer()
  const source = useQuery(useCallback(() => call('stacksSource', { path: { name: stack.name } }), [call, stack.name]))
  if (!source.data) {
    return source.error ? <DockerUnavailable code={source.error.code} onRetry={source.reload} /> : <CardSkeleton />
  }
  return <StackForm mode="edit" name={stack.name} source={source.data} state={stack.state} repository={stack.repository} release={stack.release} />
}

/** A stack, with its containers and its file. */
export function StackPage({ name, tab }: { name: string; tab?: string }) {
  const { t } = useI18n()
  const { can, call, to, go } = useServer()
  usePageTitle(name)
  const query = useQuery(
    useCallback(() => call('stacksGet', { path: { name } }), [call, name]),
    { refreshMs: 10_000 },
  )
  useRefreshOn('container network volume', query.reload)
  const { busy, run } = useStackControls(query.reload)
  const [deleting, setDeleting] = useState(false)
  const [asking, setAsking] = useState(false)
  /** The access of the last commit, before the person accepts it. */
  const [approval, setApproval] = useState<{ check: StackCheck; fresh: boolean }>()
  const toast = useToast()
  const stack = query.data
  const { deployment } = useDeployment(stack, query.reload)
  const updating = useUpdating(query.reload)

  if (!stack || query.error?.code === 'stack.not_found') {
    return (
      <>
        <Back />
        {query.loading ? (
          <CardSkeleton />
        ) : query.error?.code === 'stack.not_found' ? (
          <Notice icon={<AlertIcon />} title={t('stacks.gone.title')} body={t('stacks.gone.body', { name })} />
        ) : (
          <DockerUnavailable code={query.error?.code ?? 'unknown'} />
        )}
      </>
    )
  }

  // The stream knows the state before the page asks for it again.
  const shown = { ...stack, state: deployment?.state ?? stack.state }
  const editable = can('resources.write') && can('secrets.read') && !stack.self
  const deploying = shown.state === 'deploying'
  const controls = can('containers.run') && !stack.self ? stackControls(stack) : []
  const waiting = busy.has(name) || deploying
  const { repository } = stack
  const start = async (body: StackDeploy) => {
    await call('stacksDeploy', { path: { name }, body })
    toast.success(t('stacks.form.started', { name }))
    go(stackPath(name, 'deployments'))
    query.reload()
  }
  /** Deploys the last commit of the repository. With fresh, nothing of a build of before is used again. */
  const deploy = async (fresh: boolean) => {
    setAsking(true)
    try {
      await start({ pull: fresh }).catch(async (error: unknown) => {
        if (!needsApproval(error)) {
          throw error
        }
        setApproval({ check: await call('stacksCheck', { body: { name, latest: true } }), fresh })
      })
    } catch (error) {
      toast.failure(error)
      query.reload()
    }
    setAsking(false)
  }
  const actions: Action[] = []
  if (editable && repository && !deploying) {
    actions.push({ label: t('git.deploy.fresh'), icon: <RestartIcon className="size-4" />, onSelect: () => void deploy(true) })
  }
  if (editable && stack.managed) {
    actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDeleting(true) })
  }
  const current = tab === 'file' && editable && stack.managed ? 'file' : tab === 'deployments' && repository ? 'deployments' : 'overview'
  const tabs = [
    { to: to(stackPath(name)), label: t('stacks.tabs.overview'), current: current === 'overview' },
    ...(repository ? [{ to: to(stackPath(name, 'deployments')), label: t('stacks.tabs.deployments'), current: current === 'deployments' }] : []),
    ...(editable && stack.managed ? [{ to: to(stackPath(name, 'file')), label: t('stacks.tabs.file'), current: current === 'file' }] : []),
  ]

  if (tab === 'import' && editable && !stack.managed) {
    return (
      <>
        <Link to={to(stackPath(name))} className="mb-3 inline-flex items-center gap-1.5 rounded text-sm text-muted hover:text-ink">
          <ArrowLeftIcon className="size-4" />
          {name}
        </Link>
        <PageHeader title={t('stacks.importTitle', { name })} subtitle={t('stacks.importSubtitle')} />
        <StackForm mode="import" name={name} />
      </>
    )
  }

  return (
    <>
      <Back />
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <h1 className="flex min-h-9 min-w-0 flex-wrap items-center gap-2 text-xl font-semibold tracking-tight text-ink">
          <span className="min-w-0 break-all">{name}</span>
          <span className="flex flex-wrap items-center gap-1.5 font-normal tracking-normal">
            <StackBadges stack={shown} />
            {updating.isOldStack(name) && <UpdateBadge />}
          </span>
        </h1>
        {repository && (
          <p className="order-last flex w-full min-w-0 items-center gap-1.5 text-sm text-muted">
            <CodeIcon repository={repository} className="size-4 shrink-0" />
            <FactLine className="min-w-0">
              {inRepository(repository) ? repository.path : t('git.upload.title')}
              {inRepository(repository) && repository.branch}
              {stack.release && (
                <>
                  <span className="font-mono text-xs">{short(stack.release.commit.hash)}</span> {stack.release.commit.message}
                </>
              )}
            </FactLine>
          </p>
        )}
        {updating.check({ stack: name }, 'order-last w-full')}
        <div className="flex flex-wrap items-center gap-2">
          {controls.map((control) => (
            <Button key={control} disabled={waiting} onClick={() => void run(name, control)}>
              {controlIcons[control]}
              {t(`stacks.controls.${control}`)}
            </Button>
          ))}
          {!waiting &&
            updating.ofStack(name).map((action) => (
              <Button key={action.label} onClick={action.onSelect}>
                {action.icon}
                {action.label}
              </Button>
            ))}
          {editable && repository && (
            <Button variant="primary" disabled={waiting || asking} onClick={() => void deploy(false)}>
              <CodeIcon repository={repository} className="size-4" />
              {t(asking ? 'stacks.form.deploying' : inRepository(repository) ? 'git.deploy.last' : 'git.upload.last')}
            </Button>
          )}
          {editable && !stack.managed && (
            <Button variant="primary" onClick={() => go(stackPath(name, 'import'))}>
              <FileIcon className="size-4" />
              {t('stacks.import')}
            </Button>
          )}
          {actions.length > 0 && (
            <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
              <MoreIcon />
            </ActionMenu>
          )}
        </div>
      </div>
      {(stack.self || !stack.managed) && (
        <p className="mb-5 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">{t(stack.self ? 'stacks.selfHelp' : 'stacks.outsideHelp')}</p>
      )}
      {tabs.length > 1 && <Tabs label={t('stacks.tabs.label', { name })} tabs={tabs} />}
      {current === 'file' ? (
        <File stack={shown} />
      ) : current === 'deployments' && repository ? (
        <Deployments stack={shown} repository={repository} deployment={deployment} reload={query.reload} />
      ) : (
        <Overview
          stack={stack}
          deploying={deploying}
          deployment={
            deployment && (
              <DeploymentCard
                deployment={deployment}
                running={
                  editable && (
                    <div className="flex flex-wrap gap-2">
                      {repository && (
                        <Button onClick={() => go(stackPath(name, 'deployments'))}>
                          <LogsIcon className="size-4" />
                          {t('git.log.see')}
                        </Button>
                      )}
                      <StopDeployment name={name} />
                    </div>
                  )
                }
                action={
                  editable && (
                    <div className="flex flex-wrap gap-2">
                      {repository && (
                        <Button onClick={() => go(stackPath(name, 'deployments'))}>
                          <LogsIcon className="size-4" />
                          {t('git.log.see')}
                        </Button>
                      )}
                      <Button onClick={() => go(stackPath(name, 'file'))}>
                        <FileIcon className="size-4" />
                        {t('stacks.deployment.fix')}
                      </Button>
                    </div>
                  )
                }
              />
            )
          }
        />
      )}
      {updating.dialog}
      <Modal open={approval !== undefined} onClose={() => setApproval(undefined)} title={t('stacks.confirm.title', { name })}>
        {approval && <Approval check={approval.check} onClose={() => setApproval(undefined)} onAccept={() => start({ pull: approval.fresh, ...acceptance(approval.check) })} />}
      </Modal>
      <Modal open={deleting} onClose={() => setDeleting(false)} title={t('stacks.delete.title', { name })}>
        <DeleteStack name={name} onClose={() => setDeleting(false)} onDone={() => go('/stacks')} />
      </Modal>
    </>
  )
}

/** The form for a stack that does not exist yet. */
export function NewStackPage() {
  const { t } = useI18n()
  const { can } = useServer()
  usePageTitle(t('stacks.createTitle'))
  if (!can('resources.write') || !can('secrets.read')) {
    return <NoAccessPage title="nav.stacks" />
  }
  return (
    <>
      <Back />
      <PageHeader title={t('stacks.createTitle')} subtitle={t('stacks.createSubtitle')} />
      <StackForm mode="new" />
    </>
  )
}

/** The form that deploys the code of a repository, or of a file, as a new stack. */
export function NewFromGitPage() {
  const { t } = useI18n()
  const scope = useServer()
  usePageTitle(t('git.deploy.title'))
  const { taken, error, reload } = useTaken(scope)
  const projects = useProjects()
  if (!scope.can('resources.write') || !scope.can('secrets.read')) {
    return <NoAccessPage title="nav.stacks" />
  }
  return (
    <>
      <Back />
      <PageHeader title={t('git.deploy.title')} subtitle={t('git.deploy.subtitle')} />
      {taken ? <DeployForm taken={taken} projects={projects} /> : error ? <DockerUnavailable code={error.code} onRetry={reload} /> : <CardSkeleton />}
    </>
  )
}
