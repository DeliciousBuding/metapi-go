// metapi-go/features/observability — Zod schema for the workspace URL state.
//
// The Observability workspace is a single route (`/observability`) whose
// active section lives in the `section` search param (mirrors the proxy-logs
// / models search-schema contract). `section` is validated against the
// registered sections and falls back to `overview` when absent/unknown —
// including stale `?section=proxy-logs` links, since proxy logs moved to
// the dedicated `/proxy-logs` workspace.
//
// Flow-section exploration params (`period`, `metric`, `failedOnly`) are also
// persisted in the URL so refreshing or sharing a flow view keeps its exact
// filter state. Non-flow sections keep URLs clean by omitting them when
// undefined / default.

import { z } from 'zod'

const flowBooleanParam = z.preprocess((value) => {
  if (typeof value === 'boolean') return value
  if (typeof value === 'string') {
    if (value === 'true' || value === '1') return true
    if (value === 'false' || value === '0' || value === '') return false
  }
  if (typeof value === 'number') {
    if (value === 1) return true
    if (value === 0) return false
  }
  return undefined
}, z.boolean().optional().catch(undefined))

export const observabilitySearchSchema = z.object({
  section: z
    .enum(['overview', 'health', 'flow'])
    .catch('overview')
    .default('overview'),
  period: z.enum(['24h', '7d', '30d', 'all']).optional().catch(undefined),
  metric: z.enum(['requests', 'cost', 'tokens']).optional().catch(undefined),
  failedOnly: flowBooleanParam,
})
