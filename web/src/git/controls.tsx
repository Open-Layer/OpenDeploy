import { useCallback, useMemo } from 'react'
import { useQuery } from '../api/query.ts'
import type { ContainerSummary, StackSummary } from '../api/schema.ts'
import { portsInUse } from '../catalog/install.ts'
import type { ServerScope } from '../servers/ServersProvider.tsx'

/** The page with the accounts of Git. */
export const gitPath = '/git'

/** The address of the form that deploys a repository. No stack can have this name. */
export const newFromGitPath = '/stacks/_git'

/** What a server has, to give a new application a name and a port that are free. */
export function useTaken({ call, server }: Pick<ServerScope, 'call' | 'server'>) {
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [stacks, containers] = await Promise.all([call('stacksList'), call('containersList')])
      return { stacks, containers }
    }, [call]),
  )
  const taken = useMemo(() => data && takenIn(data.stacks, data.containers, server.local ? Number(location.port) : 0), [data, server.local])
  return { taken, error, reload }
}

export interface Taken {
  names: ReadonlySet<string>
  /** The container that uses each port. */
  ports: ReadonlyMap<number, string>
}

function takenIn(stacks: readonly StackSummary[], containers: readonly ContainerSummary[], panel: number): Taken {
  const ports = new Map(portsInUse(containers))
  // The panel can run without a container, and only on its own server.
  if (panel > 0 && !ports.has(panel)) {
    ports.set(panel, 'OpenDeploy')
  }
  return { names: new Set(stacks.map(({ name }) => name)), ports }
}
