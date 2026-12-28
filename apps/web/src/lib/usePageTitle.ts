import { useEffect } from 'react'
import { useServerIfAny } from '../servers/ServersProvider.tsx'

/** Names the tab of the browser after the page, and after its server when there are several. */
export function usePageTitle(title: string): void {
  const server = useServerIfAny()
  const place = server?.several ? `${title} · ${server.name}` : title
  useEffect(() => {
    document.title = `${place} · OpenDeploy`
  }, [place])
}
