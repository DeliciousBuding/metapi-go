// metapi-go/features/observability/context — URL-backed Flow exploration state.
//
// Lets the route layer (`routes/_authenticated/observability.tsx`) pass the
// URL-owned `period`, `metric`, and `failedOnly` params down to the lazy-loaded
// `FlowSection` without forcing `FlowSection` to read router search directly
// (keeps unit tests router-independent).

import { createContext, useContext, type ReactNode } from 'react'

import type { FlowUrlState } from '../sections/flow'

type FlowUrlContextValue = {
  urlState: FlowUrlState
  onUrlStateChange: (patch: FlowUrlState) => void
}

const FlowUrlContext = createContext<FlowUrlContextValue | null>(null)

export function FlowUrlStateProvider({
  urlState,
  onUrlStateChange,
  children,
}: {
  urlState?: FlowUrlState
  onUrlStateChange?: (patch: FlowUrlState) => void
  children: ReactNode
}) {
  if (!onUrlStateChange) {
    return children
  }
  return (
    <FlowUrlContext.Provider
      value={{ urlState: urlState ?? {}, onUrlStateChange }}
    >
      {children}
    </FlowUrlContext.Provider>
  )
}

export function useFlowUrlState(): FlowUrlContextValue | null {
  return useContext(FlowUrlContext)
}
