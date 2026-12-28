import type { ReactNode } from 'react'
import { newTemplatePath } from './catalog/controls.tsx'
import { AppShell } from './components/layout/AppShell.tsx'
import { navigation, type Section } from './components/layout/navigation.ts'
import { EngineEventsProvider } from './docker/EngineEvents.tsx'
import { ApiPage } from './pages/ApiPage.tsx'
import { CatalogPage } from './pages/CatalogPage.tsx'
import { ContainerPage } from './pages/ContainerPage.tsx'
import { ContainersPage } from './pages/ContainersPage.tsx'
import { DashboardPage } from './pages/DashboardPage.tsx'
import { ImagesPage } from './pages/ImagesPage.tsx'
import { LoginPage } from './pages/LoginPage.tsx'
import { NetworksPage } from './pages/NetworksPage.tsx'
import { NotFoundPage } from './pages/NotFoundPage.tsx'
import { PendingPage } from './pages/PendingPage.tsx'
import { RegistriesPage } from './pages/RegistriesPage.tsx'
import { SettingsPage } from './pages/SettingsPage.tsx'
import { SetupPage } from './pages/SetupPage.tsx'
import { NewStackPage, StackPage } from './pages/StackPage.tsx'
import { StacksPage } from './pages/StacksPage.tsx'
import { LoadingPage, NoAccessPage, UnreachablePage } from './pages/StatusPages.tsx'
import { SystemPage } from './pages/SystemPage.tsx'
import { EditTemplatePage, InstallPage, NewTemplatePage } from './pages/TemplatePage.tsx'
import { UsersPage } from './pages/UsersPage.tsx'
import { VolumesPage } from './pages/VolumesPage.tsx'
import { Routes, type Route } from './router/router.tsx'
import { useSession } from './session/SessionProvider.tsx'
import { newStackPath } from './stacks/controls.tsx'
import { DraftsProvider } from './stacks/drafts.tsx'

// The pages of the sections that are built. A section without a page here
// says that it is in development.
const pages: Record<string, () => ReactNode> = {
  '/': () => <DashboardPage />,
  '/catalog': () => <CatalogPage />,
  '/stacks': () => <StacksPage />,
  '/containers': () => <ContainersPage />,
  '/images': () => <ImagesPage />,
  '/volumes': () => <VolumesPage />,
  '/networks': () => <NetworksPage />,
  '/registries': () => <RegistriesPage />,
  '/system': () => <SystemPage />,
  '/users': () => <UsersPage />,
  '/settings': () => <SettingsPage />,
  '/api-docs': () => <ApiPage />,
}

const sections: readonly Section[] = navigation.flatMap((group) => group.sections)

/** The panel of a user that is logged in. */
function Panel() {
  const { can } = useSession()
  // The server refuses what the role of a user does not include. This only
  // explains it instead of showing a page that cannot load anything.
  const routes: Route[] = sections.map((section) => ({
    path: section.path,
    render: () => {
      if (section.permission && !can(section.permission)) {
        return <NoAccessPage title={section.label} />
      }
      return pages[section.path]?.() ?? <PendingPage title={section.label} />
    },
  }))
  // The pages inside a section. The server lists what each role can see.
  routes.push(
    { path: newTemplatePath, render: () => <NewTemplatePage /> },
    { path: `${newTemplatePath}/:from/:id`, render: ({ from, id }) => <NewTemplatePage key={`${from}/${id}`} from={from} id={id} /> },
    { path: '/catalog/:id', render: ({ id = '' }) => <InstallPage key={id} id={id} /> },
    { path: '/catalog/:id/edit', render: ({ id = '' }) => <EditTemplatePage key={id} id={id} /> },
    { path: newStackPath, render: () => <NewStackPage /> },
    { path: '/stacks/:name', render: ({ name = '' }) => <StackPage key={name} name={name} /> },
    { path: '/stacks/:name/:tab', render: ({ name = '', tab }) => <StackPage key={name} name={name} tab={tab} /> },
    { path: '/containers/:name', render: ({ name = '' }) => <ContainerPage key={name} name={name} /> },
    { path: '/containers/:name/:tab', render: ({ name = '', tab }) => <ContainerPage key={name} name={name} tab={tab} /> },
  )
  return (
    <EngineEventsProvider>
      <DraftsProvider>
        <AppShell>
          <Routes routes={routes} fallback={<NotFoundPage />} />
        </AppShell>
      </DraftsProvider>
    </EngineEventsProvider>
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
