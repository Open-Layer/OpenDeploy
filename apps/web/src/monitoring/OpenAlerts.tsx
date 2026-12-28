import { createContext, useCallback, useContext, useMemo, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Alert } from '../api/schema.ts'

export const alertsPath = '/alerts'

interface OpenAlerts {
  /** The problems of now, on every server of the user. */
  open: readonly Alert[]
  reload: () => void
}

const OpenAlertsContext = createContext<OpenAlerts>({ open: [], reload: () => undefined })

/** Knows the problems of now, for the menu and the pages. */
export function OpenAlertsProvider({ children }: { children: ReactNode }) {
  const { data, reload } = useQuery(
    useCallback(() => call('alertsList', { query: { open: true } }), []),
    { refreshMs: 30_000 },
  )
  const state = useMemo(() => ({ open: data?.open ?? [], reload }), [data, reload])
  return <OpenAlertsContext value={state}>{children}</OpenAlertsContext>
}

export function useOpenAlerts(): OpenAlerts {
  return useContext(OpenAlertsContext)
}
