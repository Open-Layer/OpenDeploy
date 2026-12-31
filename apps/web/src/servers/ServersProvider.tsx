import { createContext, useContext, useEffect, useMemo, useRef, type ReactNode } from 'react'
import { call as callPanel, type CallName, type ServerArguments, type ServerInput } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Operations, Permission, Server } from '../api/schema.ts'
import { EngineWords, useI18n } from '../i18n/I18nProvider.tsx'
import { readStored, writeStored } from '../lib/storage.ts'
import { navigate, usePathname } from '../router/router.tsx'
import { addressOf, placeOf } from './address.ts'
import { engineName, engineOf } from './engine.ts'

const chosenKey = 'opendeploy.server'

interface ServersState {
  /** The servers of the user. The one of the panel goes first, if the user has it. */
  list: readonly Server[]
  /** With more than one, the pages say which server they are about. */
  several: boolean
  /** The server of the address, or the last one that the user looked at. */
  current: Server | undefined
  /** How the panel calls a server. The one of the panel has no name until somebody gives it one. */
  nameOf: (server: Pick<Server, 'name'>) => string
  reload: () => void
}

const ServersContext = createContext<ServersState | null>(null)

const load = () => callPanel('serversList')

/** Knows the servers of the user, and which one is on the screen. Until it has the list, it shows what pending returns. */
export function ServersProvider({ pending, children }: { pending: (failed: boolean) => ReactNode; children: ReactNode }) {
  const { t } = useI18n()
  const { data, error, reload } = useQuery(load, { refreshMs: 10_000 })
  const { server: asked } = placeOf(usePathname())
  const chosen = useRef(Number(readStored(chosenKey)))

  const current = data?.find((server) => server.id === asked) ?? data?.find((server) => server.id === chosen.current) ?? data?.[0]
  const id = current?.id
  useEffect(() => {
    if (id !== undefined && id === asked) {
      chosen.current = id
      writeStored(chosenKey, String(id))
    }
  }, [id, asked])

  const state = useMemo<ServersState>(
    () => ({ list: data ?? [], several: (data?.length ?? 0) > 1, current, nameOf: (server) => server.name || t('servers.local'), reload }),
    [data, current, reload, t],
  )
  if (!data) {
    return pending(error !== undefined)
  }
  return <ServersContext value={state}>{children}</ServersContext>
}

export function useServers(): ServersState {
  const state = useContext(ServersContext)
  if (!state) {
    throw new Error('useServers needs a ServersProvider')
  }
  return state
}

/** The server that a page is about, and what the page does with it. */
export interface ServerScope {
  id: number
  server: Server
  /** How the panel calls it. */
  name: string
  /** With more than one server, the page says which one it is about. */
  several: boolean
  /** Says whether the user has a permission on this server. */
  can: (permission: Permission) => boolean
  /**
   * Calls an operation. The ones about a server are about this one, also when
   * the person looks at another one before they end.
   */
  call: <Name extends CallName>(name: Name, ...input: ServerArguments<Name>) => Promise<Operations[Name]['result']>
  /** The address of a page of this server. */
  to: (path: string) => string
  /** Goes to a page of this server. */
  go: (path: string, options?: { replace?: boolean }) => void
}

const ScopeContext = createContext<ServerScope | null>(null)

/**
 * Gives a server to the pages inside. Give it the identifier of the server as
 * its key: a page never goes from one server to another one.
 */
export function ServerProvider({ server, children }: { server: Server; children: ReactNode }) {
  const { several, nameOf } = useServers()
  const { id } = server
  const name = nameOf(server)
  // These stay the same while the list loads again, so nothing else does.
  const actions = useMemo<Pick<ServerScope, 'call' | 'to' | 'go'>>(() => {
    const to = (path: string) => addressOf(id, path, several)
    return {
      to,
      go: (path, options) => navigate(to(path), options),
      call: (operation, ...[input]) => {
        const parts = (input ?? {}) as ServerInput<typeof operation> & { path?: Record<string, unknown> }
        return (callPanel as (name: CallName, input: object) => Promise<never>)(operation, { ...parts, path: { ...parts.path, server: id } })
      },
    }
  }, [id, several])
  const scope = useMemo<ServerScope>(
    () => ({ id, server, name, several, can: (permission) => server.permissions.includes(permission), ...actions }),
    [id, server, name, several, actions],
  )
  return (
    <ScopeContext value={scope}>
      <EngineWords engine={engineName(engineOf(server))}>{children}</EngineWords>
    </ScopeContext>
  )
}

/** The server of the page. */
export function useServer(): ServerScope {
  const scope = useContext(ScopeContext)
  if (!scope) {
    throw new Error('this part of the page needs a ServerProvider')
  }
  return scope
}

/** The server of the page, or null in the ones of the whole panel. */
export function useServerIfAny(): ServerScope | null {
  return useContext(ScopeContext)
}
