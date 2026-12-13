// metapi-go/features/observability/context — auto-refresh interval state
// shared across the Overview / Health sections. The observability header owns
// a 15s / 30s / Off toggle that drives the `refetchInterval` every query hook
// in `../api.ts` reads, so a single control refreshes all health/heatmap/
// slow-request data instead of each section fetching once on mount.
//
// The provider persists the choice to localStorage so a bookmarked operator
// view survives reloads. The default is 15s (the cadence the audit asks for);
// `false` disables auto-refresh entirely (the queries still honour
// refetchOnWindowFocus=false globally).

import { createContext, useContext, useMemo, type ReactNode } from 'react'

import {
  useStoredRefreshInterval,
  type RefreshInterval,
} from '@/hooks/use-stored-refresh-interval'

export type ObservabilityAutoRefreshInterval = RefreshInterval

const STORAGE_KEY = 'metapi-go:observability:auto-refresh'
const DEFAULT_INTERVAL_MS = 15_000

type ObservabilityAutoRefreshContextValue = {
  intervalMs: ObservabilityAutoRefreshInterval
  setIntervalMs: (value: ObservabilityAutoRefreshInterval) => void
}

const ObservabilityAutoRefreshContext =
  createContext<ObservabilityAutoRefreshContextValue | null>(null)

export function ObservabilityAutoRefreshProvider({
  children,
}: {
  children: ReactNode
}) {
  const { intervalMs, setIntervalMs } = useStoredRefreshInterval(
    STORAGE_KEY,
    DEFAULT_INTERVAL_MS
  )

  const value = useMemo(
    () => ({ intervalMs, setIntervalMs }),
    [intervalMs, setIntervalMs]
  )

  return (
    <ObservabilityAutoRefreshContext.Provider value={value}>
      {children}
    </ObservabilityAutoRefreshContext.Provider>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export function useObservabilityAutoRefresh(): ObservabilityAutoRefreshContextValue {
  const ctx = useContext(ObservabilityAutoRefreshContext)
  if (!ctx) {
    throw new Error(
      'useObservabilityAutoRefresh must be used within an ObservabilityAutoRefreshProvider'
    )
  }
  return ctx
}
