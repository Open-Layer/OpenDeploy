import { useEffect, type ReactNode } from 'react'
import type { Permission } from './api/schema.ts'
import { newTemplatePath } from './catalog/controls.tsx'
import { ServerIcon } from './components/icons.tsx'
import { AppShell } from './components/layout/AppShell.tsx'
import { panelSections, serverSections, type Section } from './components/layout/navigation.ts'
import { EngineEventsProvider } from './docker/EngineEvents.tsx'
import { gitPath, newFromGitPath } from './git/controls.tsx'
import { rulesPath } from './monitoring/channels.ts'
import { OpenAlertsProvider } from './monitoring/OpenAlerts.tsx'
import { LoginPage } from './pages/LoginPage.tsx'
import { NotFoundPage } from './pages/NotFoundPage.tsx'
import { SetupPage } from './pages/SetupPage.tsx'
import { LoadingPage, NoAccessPage, NoServerPage, SetupClosedPage, UnreachablePage } from './pages/StatusPages.tsx'
import { loadPages, page, PageFrame } from './router/pages.tsx'
import { navigate, Routes, usePathname, type Route } from './router/router.tsx'
import { addressOf, placeOf, sectionOf, serversPath } from './servers/address.ts'
import { ServerTrouble } from './servers/DockerUnavailable.tsx'
import { ServerProvider, ServersProvider, useServer, useServers } from './servers/ServersProvider.tsx'
import { useSession } from './session/SessionProvider.tsx'
import { newStackPath } from './stacks/controls.tsx'
import { DraftsProvider } from './stacks/drafts.tsx'

// A browser downloads each page the first time that it needs it.
const AgentsPage = page(() => import('./pages/AgentsPage.tsx').then((file) => file.AgentsPage))
const AlertsPage = page(() => import('./pages/AlertsPage.tsx').then((file) => file.AlertsPage))
const ApiPage = page(() => import('./pages/ApiPage.tsx').then((file) => file.ApiPage))
const AuditPage = page(() => import('./pages/AuditPage.tsx').then((file) => file.AuditPage))
const BackupsPage = page(() => import('./pages/BackupsPage.tsx').then((file) => file.BackupsPage))
const CatalogPage = page(() => import('./pages/CatalogPage.tsx').then((file) => file.CatalogPage))
const ChecksPage = page(() => import('./pages/ChecksPage.tsx').then((file) => file.ChecksPage))
const ContainerPage = page(() => import('./pages/ContainerPage.tsx').then((file) => file.ContainerPage))
const ContainersPage = page(() => import('./pages/ContainersPage.tsx').then((file) => file.ContainersPage))
const DashboardPage = page(() => import('./pages/DashboardPage.tsx').then((file) => file.DashboardPage))
const DomainsPage = page(() => import('./pages/DomainsPage.tsx').then((file) => file.DomainsPage))
const GitPage = page(() => import('./pages/GitPage.tsx').then((file) => file.GitPage))
const ImagesPage = page(() => import('./pages/ImagesPage.tsx').then((file) => file.ImagesPage))
const NetworksPage = page(() => import('./pages/NetworksPage.tsx').then((file) => file.NetworksPage))
const NotificationsPage = page(() => import('./pages/NotificationsPage.tsx').then((file) => file.NotificationsPage))
const PodsPage = page(() => import('./pages/PodsPage.tsx').then((file) => file.PodsPage))
const ProjectPage = page(() => import('./pages/ProjectPage.tsx').then((file) => file.ProjectPage))
const ProjectsPage = page(() => import('./pages/ProjectsPage.tsx').then((file) => file.ProjectsPage))
const RegistriesPage = page(() => import('./pages/RegistriesPage.tsx').then((file) => file.RegistriesPage))
const SettingsPage = page(() => import('./pages/SettingsPage.tsx').then((file) => file.SettingsPage))
const SandboxesPage = page(() => import('./pages/SandboxesPage.tsx').then((file) => file.SandboxesPage))
const ServersPage = page(() => import('./pages/ServersPage.tsx').then((file) => file.ServersPage))
const NewFromGitPage = page(() => import('./pages/StackPage.tsx').then((file) => file.NewFromGitPage))
const NewStackPage = page(() => import('./pages/StackPage.tsx').then((file) => file.NewStackPage))
const StackPage = page(() => import('./pages/StackPage.tsx').then((file) => file.StackPage))
const StacksPage = page(() => import('./pages/StacksPage.tsx').then((file) => file.StacksPage))
const SystemPage = page(() => import('./pages/SystemPage.tsx').then((file) => file.SystemPage))
const TerminalPage = page(() => import('./pages/TerminalPage.tsx').then((file) => file.TerminalPage))
const EditTemplatePage = page(() => import('./pages/TemplatePage.tsx').then((file) => file.EditTemplatePage))
const InstallPage = page(() => import('./pages/TemplatePage.tsx').then((file) => file.InstallPage))
const NewTemplatePage = page(() => import('./pages/TemplatePage.tsx').then((file) => file.NewTemplatePage))
const UsersPage = page(() => import('./pages/UsersPage.tsx').then((file) => file.UsersPage))
const VolumesPage = page(() => import('./pages/VolumesPage.tsx').then((file) => file.VolumesPage))

/** The pages of the sections of a server, by their path without the server. */
const serverPages: Record<string, () => ReactNode> = {
  '/': () => <DashboardPage />,
  '/checks': () => <ChecksPage />,
  '/projects': () => <ProjectsPage />,
  '/catalog': () => <CatalogPage />,
  '/stacks': () => <StacksPage />,
  '/domains': () => <DomainsPage />,
  '/backups': () => <BackupsPage />,
  '/containers': () => <ContainersPage />,
  '/images': () => <ImagesPage />,
  '/pods': () => <PodsPage />,
  '/volumes': () => <VolumesPage />,
  '/networks': () => <NetworksPage />,
  '/sandboxes': () => <SandboxesPage />,
  '/terminal': () => <TerminalPage />,
  '/system': () => <SystemPage />,
}

/** The pages of the sections of the whole panel. */
const panelPages: Record<string, () => ReactNode> = {
  '/servers': () => <ServersPage />,
  '/alerts': () => <AlertsPage />,
  '/registries': () => <RegistriesPage />,
  [gitPath]: () => <GitPage />,
  '/notifications': () => <NotificationsPage />,
  '/users': () => <UsersPage />,
  '/audit': () => <AuditPage />,
  '/settings': () => <SettingsPage />,
  '/agents': () => <AgentsPage />,
  '/api-docs': () => <ApiPage />,
}

/** The pages inside a section. The server lists what each role can see. */
const innerRoutes: readonly Route[] = [
  { path: newTemplatePath, render: () => <NewTemplatePage /> },
  { path: `${newTemplatePath}/:from/:id`, render: ({ from, id }) => <NewTemplatePage key={`${from}/${id}`} from={from} id={id} /> },
  { path: '/catalog/:id', render: ({ id = '' }) => <InstallPage key={id} id={id} /> },
  { path: '/catalog/:id/edit', render: ({ id = '' }) => <EditTemplatePage key={id} id={id} /> },
  { path: newStackPath, render: () => <NewStackPage /> },
  { path: newFromGitPath, render: () => <NewFromGitPage /> },
  { path: '/stacks/:name', render: ({ name = '' }) => <StackPage key={name} name={name} /> },
  { path: '/stacks/:name/:tab', render: ({ name = '', tab }) => <StackPage key={name} name={name} tab={tab} /> },
  { path: '/projects/:id', render: ({ id = '' }) => <ProjectPage key={id} id={Number(id)} /> },
  { path: '/images/updates', render: () => <ImagesPage tab="updates" /> },
  { path: '/networks/ports', render: () => <NetworksPage tab="ports" /> },
  { path: '/domains/certificates', render: () => <DomainsPage tab="certificates" /> },
  { path: '/backups/history', render: () => <BackupsPage tab="history" /> },
  { path: '/backups/destinations', render: () => <BackupsPage tab="places" /> },
  { path: '/containers/:name', render: ({ name = '' }) => <ContainerPage key={name} name={name} /> },
  { path: '/containers/:name/:tab', render: ({ name = '', tab }) => <ContainerPage key={name} name={name} tab={tab} /> },
]

/**
 * The routes of some sections. The server refuses what the role of a user does
 * not include. This only explains it instead of showing a page that cannot
 * load anything.
 */
function routesOf(sections: readonly Section[], pages: Record<string, () => ReactNode>, can: (permission: Permission) => boolean): Route[] {
  return sections.map(({ path, label, permission }) => ({
    path,
    render: () => (permission && !can(permission) ? <NoAccessPage title={label} /> : pages[path]?.()),
  }))
}

/** A page about the server of the ServerProvider. */
function ServerPages({ path }: { path: string }) {
  const { can, several, name } = useServer()
  return (
    <>
      {/* On a wide screen the menu says it, and the dashboard has it as its title. */}
      {several && path !== '/' && (
        <p className="mb-3 flex items-center gap-1.5 text-[13px] text-muted lg:hidden">
          <ServerIcon className="size-4 shrink-0" />
          <span className="min-w-0 truncate">{name}</span>
        </p>
      )}
      <ServerTrouble needsEngine={path !== '/terminal'}>
        <Routes path={path} routes={[...routesOf(serverSections, serverPages, can), ...innerRoutes]} fallback={<NotFoundPage />} />
      </ServerTrouble>
    </>
  )
}

function Pages() {
  const { can } = useSession()
  const { list, several, current } = useServers()
  const pathname = usePathname()
  const { server: asked, path } = placeOf(pathname)
  const ofServer = asked !== undefined || sectionOf(path) !== undefined

  // With several servers, the address of a page says which one it is about.
  const complete = several && asked === undefined && ofServer && current ? (path === '/' ? serversPath : addressOf(current.id, path, true)) : undefined
  useEffect(() => {
    if (complete !== undefined) {
      navigate(complete, { replace: true })
    }
  }, [complete])

  if (!ofServer) {
    const rules: Route = { path: rulesPath, render: () => (can('notifications.manage') ? <NotificationsPage tab="rules" /> : <NoAccessPage title="nav.notifications" />) }
    return <Routes path={pathname} routes={[...routesOf(panelSections, panelPages, can), rules]} fallback={<NotFoundPage />} />
  }
  if (complete === serversPath) {
    return null
  }
  const server = asked === undefined ? current : list.find(({ id }) => id === asked)
  if (!server) {
    return <NoServerPage asked={asked !== undefined} />
  }
  return (
    <ServerProvider key={server.id} server={server}>
      <EngineEventsProvider server={server.id}>
        <ServerPages path={path} />
      </EngineEventsProvider>
    </ServerProvider>
  )
}

/** The panel of a user that is logged in. */
function Panel() {
  useEffect(loadPages, [])
  return (
    <ServersProvider pending={(failed) => (failed ? <UnreachablePage /> : <LoadingPage />)}>
      <DraftsProvider>
        <OpenAlertsProvider>
          <AppShell>
            <PageFrame>
              <Pages />
            </PageFrame>
          </AppShell>
        </OpenAlertsProvider>
      </DraftsProvider>
    </ServersProvider>
  )
}

export function App() {
  const { phase } = useSession()
  switch (phase) {
    case 'loading':
      return <LoadingPage />
    case 'unreachable':
      return <UnreachablePage />
    case 'setup':
      return <SetupPage />
    case 'setupClosed':
      return <SetupClosedPage />
    case 'anonymous':
      return <LoginPage />
    case 'signedIn':
      return <Panel />
  }
}
