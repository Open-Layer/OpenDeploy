import { Component, lazy, Suspense, type ComponentType, type ReactNode } from 'react'
import { AlertIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePathname } from './router.tsx'

const loads: (() => Promise<unknown>)[] = []

/** A page that has its own file. The browser downloads it the first time that it shows it. */
export function page<Props extends object>(load: () => Promise<ComponentType<Props>>) {
  loads.push(load)
  return lazy(async () => ({ default: await load() }))
}

/**
 * Downloads the rest of the pages when the browser has nothing else to do. So
 * they open at once, also after the panel has a new version, whose files have
 * other names. Returns how to give it up.
 */
export function loadPages(): () => void {
  const download = () => {
    for (const load of loads) {
      // A page that does not come says it when somebody opens it.
      load().catch(() => undefined)
    }
  }
  // Safari has no idle callbacks.
  if (typeof requestIdleCallback === 'function') {
    const id = requestIdleCallback(download, { timeout: 5000 })
    return () => cancelIdleCallback(id)
  }
  const id = setTimeout(download, 2000)
  return () => clearTimeout(id)
}

/** The page when its file does not come, or when it breaks. */
function BrokenPage() {
  const { t } = useI18n()
  return (
    <Notice icon={<AlertIcon />} title={t('brokenPage.title')} body={t('brokenPage.body')}>
      <Button onClick={() => location.reload()} className="mt-1">
        {t('brokenPage.reload')}
      </Button>
    </Notice>
  )
}

interface BoundaryState {
  path: string
  broken: boolean
}

/** Keeps the menu when a page breaks, and forgets it when somebody goes to another one. */
class PageBoundary extends Component<{ path: string; children: ReactNode }, BoundaryState> {
  override state: BoundaryState = { path: this.props.path, broken: false }

  static getDerivedStateFromError(): Partial<BoundaryState> {
    return { broken: true }
  }

  static getDerivedStateFromProps({ path }: { path: string }, state: BoundaryState): BoundaryState | null {
    return path === state.path ? null : { path, broken: false }
  }

  override render() {
    return this.state.broken ? <BrokenPage /> : this.props.children
  }
}

/** The place of the pages: what is there while one loads, and when it cannot. */
export function PageFrame({ children }: { children: ReactNode }) {
  return (
    <PageBoundary path={usePathname()}>
      <Suspense fallback={<CardSkeleton />}>{children}</Suspense>
    </PageBoundary>
  )
}
