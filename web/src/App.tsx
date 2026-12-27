import { AppShell } from './components/layout/AppShell.tsx'
import { navigation } from './components/layout/navigation.ts'
import { DashboardPage } from './pages/DashboardPage.tsx'
import { NotFoundPage } from './pages/NotFoundPage.tsx'
import { PendingPage } from './pages/PendingPage.tsx'
import { Routes, type Route } from './router/router.tsx'

// The sections that are built. The rest of the menu shows that it is in
// development, until its page exists.
const built: readonly Route[] = [{ path: '/', render: () => <DashboardPage /> }]

const routes: readonly Route[] = [
  ...built,
  ...navigation
    .flatMap((group) => group.sections)
    .filter((section) => !built.some((route) => route.path === section.path))
    .map((section) => ({ path: section.path, render: () => <PendingPage title={section.label} /> })),
]

export function App() {
  return (
    <AppShell>
      <Routes routes={routes} fallback={<NotFoundPage />} />
    </AppShell>
  )
}
