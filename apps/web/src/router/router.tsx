import { useCallback, useEffect, useState, useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent, type ReactNode } from 'react'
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

/**
 * What a list shows, as its filter, kept in the address of the page: it is
 * still there after loading the page again, and in a link. A value that is not
 * one of the known ones is the first one.
 */
export function useAddressed<Value extends string>(name: string, first: Value, known?: readonly Value[]): [Value, (value: Value) => void] {
  const value = useSyncExternalStore(subscribe, () => {
    const found = new URLSearchParams(location.search).get(name) as Value | null
    return found === null || (known && !known.includes(found)) ? first : found
  })
  const change = useCallback(
    (next: Value) => {
      const search = new URLSearchParams(location.search)
      if (next === first) {
        search.delete(name)
      } else {
        search.set(name, next)
      }
      navigate(location.pathname + (search.size > 0 ? `?${search}` : ''), { replace: true })
    },
    [name, first],
  )
  return [value, change]
}

/** What a person looks for in a list, kept in the address of the page. */
export function useSearch(): [string, (text: string) => void] {
  const [kept, keep] = useAddressed<string>('search', '')
  const [text, setText] = useState(kept)
  // A browser does not let an address change with each key of who writes fast.
  useEffect(() => {
    if (text !== kept) {
      const timer = setTimeout(() => keep(text), 300)
      return () => clearTimeout(timer)
    }
    return undefined
  }, [text, kept, keep])
  // The address can change by itself, as with the button to go back.
  useEffect(() => setText(kept), [kept])
  return [text, setText]
}

export interface Route {
  path: string
  render: (params: RouteParams) => ReactNode
}

/** Shows the first route that matches a path, or the fallback. */
export function Routes({ path, routes, fallback }: { path: string; routes: readonly Route[]; fallback: ReactNode }) {
  for (const route of routes) {
    const params = matchPath(route.path, path)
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
