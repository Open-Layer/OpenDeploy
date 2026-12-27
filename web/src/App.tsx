import type { ReactNode } from 'react'
import { AppShell } from './components/layout/AppShell.tsx'
import { navigation, type Section } from './components/layout/navigation.ts'
import { DashboardPage } from './pages/DashboardPage.tsx'
import { LoginPage } from './pages/LoginPage.tsx'
import { NotFoundPage } from './pages/NotFoundPage.tsx'
import { PendingPage } from './pages/PendingPage.tsx'
import { SettingsPage } from './pages/SettingsPage.tsx'
import { SetupPage } from './pages/SetupPage.tsx'
import { LoadingPage, NoAccessPage, UnreachablePage } from './pages/StatusPages.tsx'
import { SystemPage } from './pages/SystemPage.tsx'
import { UsersPage } from './pages/UsersPage.tsx'
import { Routes, type Route } from './router/router.tsx'
import { useSession } from './session/SessionProvider.tsx'

// The pages of the sections that are built. A section without a page here
// says that it is in development.
const pages: Record<string, () => ReactNode> = {
  '/': () => <DashboardPage />,
  '/system': () => <SystemPage />,
  '/users': () => <UsersPage />,
  '/settings': () => <SettingsPage />,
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
  return (
    <AppShell>
      <Routes routes={routes} fallback={<NotFoundPage />} />
    </AppShell>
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
