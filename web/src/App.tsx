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
import { AlertsPage } from './pages/AlertsPage.tsx'
import { ApiPage } from './pages/ApiPage.tsx'
import { AuditPage } from './pages/AuditPage.tsx'
import { BackupsPage } from './pages/BackupsPage.tsx'
import { CatalogPage } from './pages/CatalogPage.tsx'
import { ChecksPage } from './pages/ChecksPage.tsx'
import { ContainerPage } from './pages/ContainerPage.tsx'
import { ContainersPage } from './pages/ContainersPage.tsx'
import { DashboardPage } from './pages/DashboardPage.tsx'
import { DomainsPage } from './pages/DomainsPage.tsx'
import { GitPage } from './pages/GitPage.tsx'
import { ImagesPage } from './pages/ImagesPage.tsx'
import { LoginPage } from './pages/LoginPage.tsx'
import { NetworksPage } from './pages/NetworksPage.tsx'
import { NotFoundPage } from './pages/NotFoundPage.tsx'
import { NotificationsPage } from './pages/NotificationsPage.tsx'
import { PodsPage } from './pages/PodsPage.tsx'
import { RegistriesPage } from './pages/RegistriesPage.tsx'
import { SettingsPage } from './pages/SettingsPage.tsx'
import { SetupPage } from './pages/SetupPage.tsx'
import { ServersPage } from './pages/ServersPage.tsx'
import { NewFromGitPage, NewStackPage, StackPage } from './pages/StackPage.tsx'
import { StacksPage } from './pages/StacksPage.tsx'
import { LoadingPage, NoAccessPage, NoServerPage, UnreachablePage } from './pages/StatusPages.tsx'
import { SystemPage } from './pages/SystemPage.tsx'
import { EditTemplatePage, InstallPage, NewTemplatePage } from './pages/TemplatePage.tsx'
import { UsersPage } from './pages/UsersPage.tsx'
import { VolumesPage } from './pages/VolumesPage.tsx'
import { navigate, Routes, usePathname, type Route } from './router/router.tsx'
import { addressOf, placeOf, sectionOf, serversPath } from './servers/address.ts'
import { ServerTrouble } from './servers/DockerUnavailable.tsx'
import { ServerProvider, ServersProvider, useServer, useServers } from './servers/ServersProvider.tsx'
import { useSession } from './session/SessionProvider.tsx'
import { newStackPath } from './stacks/controls.tsx'
import { DraftsProvider } from './stacks/drafts.tsx'

/** The pages of the sections of a server, by their path without the server. */
const serverPages: Record<string, () => ReactNode> = {
  '/': () => <DashboardPage />,
  '/checks': () => <ChecksPage />,
  '/catalog': () => <CatalogPage />,
  '/stacks': () => <StacksPage />,
  '/domains': () => <DomainsPage />,
  '/backups': () => <BackupsPage />,
  '/containers': () => <ContainersPage />,
  '/images': () => <ImagesPage />,
  '/pods': () => <PodsPage />,
  '/volumes': () => <VolumesPage />,
  '/networks': () => <NetworksPage />,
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
      <ServerTrouble>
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
  return (
    <ServersProvider pending={(failed) => (failed ? <UnreachablePage /> : <LoadingPage />)}>
      <DraftsProvider>
        <OpenAlertsProvider>
          <AppShell>
            <Pages />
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
    case 'anonymous':
      return <LoginPage />
    case 'signedIn':
      return <Panel />
  }
}
