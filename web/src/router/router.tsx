import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent, type ReactNode } from 'react'
import { matchPath, type RouteParams } from './match.ts'

// The address of the browser is the state. Changing it without loading a page
// sends no event, so navigate sends one.
const changed = 'opendeploy:navigate'

function subscribe(notify: () => void): () => void {
  addEventListener('popstate', notify)
  addEventListener(changed, notify)
  return () => {
    removeEventListener('popstate', notify)
    removeEventListener(changed, notify)
  }
}

/** Goes to a page of the panel without loading it from the server. */
export function navigate(to: string, options: { replace?: boolean } = {}): void {
  if (options.replace) {
    history.replaceState(null, '', to)
  } else if (to !== location.pathname + location.search) {
    history.pushState(null, '', to)
  }
  dispatchEvent(new Event(changed))
}

/** The path of the page on the screen. */
export function usePathname(): string {
  return useSyncExternalStore(subscribe, () => location.pathname)
}

export interface Route {
  path: string
  render: (params: RouteParams) => ReactNode
}

/** Shows the first route that matches the address, or the fallback. */
export function Routes({ routes, fallback }: { routes: readonly Route[]; fallback: ReactNode }) {
  const pathname = usePathname()
  for (const route of routes) {
    const params = matchPath(route.path, pathname)
    if (params) {
      return route.render(params)
    }
  }
  return fallback
}

interface LinkProps extends Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> {
  to: string
}

/** A link to a page of the panel. It is a real link: it can be opened in another tab. */
export function Link({ to, onClick, children, ...rest }: LinkProps) {
  const follow = (event: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(event)
    const plain = event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey
    if (event.defaultPrevented || !plain) {
      return
    }
    event.preventDefault()
    navigate(to)
  }
  return (
    <a href={to} onClick={follow} {...rest}>
      {children}
    </a>
  )
}
