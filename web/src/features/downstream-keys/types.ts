// metapi-go/features/downstream-keys — the downstream API-key wire contract.
//
// This lives in the feature that owns the domain: the dashboard onboarding
// checklist and the token-routes "next step" strip read the same key list
// through the barrel, so the contract cannot sit inside one consumer's UI.
//
// Types and query keys only — no React and no fetching; the calls themselves go
// through `@/lib/api`.

type DownstreamKeyUsage24h = {
  requests?: number
  tokens?: number
  cost?: number
}

export type DownstreamAccessPolicy = {
  allowedUpstreamChannelIds?: number[]
  modelIds?: string[]
  modelMappings?: { from: string; to: string }[]
  blockReason?: string
  routingStrategy?:
    | 'default'
    | 'system_default'
    | 'weighted'
    | 'round_robin'
    | 'stable_first'
    | 'least_busy'
    | 'lowest_latency'
    | 'lowest_cost'
  traceStickyMode?:
    | 'default'
    | 'system_default'
    | 'disabled'
    | 'prefer_previous_channel'
  quota?: {
    requests?: number
    totalTokens?: number
    cost?: number
    period: {
      type: 'all_time' | 'past_duration' | 'calendar_duration'
      pastDuration?: { value: number; unit: 'minute' | 'hour' | 'day' }
      calendarDuration?: { unit: 'day' | 'month' }
    }
    timezone?: string
    historyMissingBefore?: number
  }
}

export type DownstreamApiKeyItem = {
  accessPolicy?: DownstreamAccessPolicy | string | null
  id: number
  name: string
  keyMasked?: string
  groupName?: string
  // SQLite returns 0/1; PostgreSQL returns JSON booleans.
  enabled: boolean | 0 | 1
  expiresAt?: string | null
  maxCost?: number | null
  usedCost?: number | null
  maxRequests?: number | null
  usedRequests?: number | null
  supportedModels?: string[] | string | null
  allowedRouteIds?: number[] | string | null
  maxRpm?: number | null
  maxTpm?: number | null
  ipAllowlist?: string | null
  ipBlocklist?: string | null
  allowedSiteIds?: number[] | string | null
  excludedSiteIds?: number[] | string | null
  // Credential-ref columns: GET returns the stored columns verbatim — a raw
  // JSON string (or null); parsed with parseCredentialRefs before use.
  allowedCredentialRefs?: string | unknown[] | null
  excludedCredentialRefs?: string | unknown[] | null
  usage24h?: DownstreamKeyUsage24h
}

export type DownstreamKeysResponse = {
  items: DownstreamApiKeyItem[]
  migratedKeyId?: number
}

// POST /api/downstream-keys responds with the created row under `item` (the
// handler re-reads the inserted row and adds a camelCase `keyMasked`). Only
// the fields the connect dialog target needs are typed here; the dialog
// fetches the full export payload (endpoint + plaintext key) on its own.
export type CreateDownstreamKeyResponse = {
  success?: boolean
  item?: Pick<DownstreamApiKeyItem, 'id' | 'name' | 'keyMasked'>
  staleRouteIds?: number[]
  prunedRouteIds?: number[]
  staleRouteGrantNotice?: string
}

export type UpdateDownstreamKeyResponse = {
  success?: boolean
  item?: DownstreamApiKeyItem
  staleRouteIds?: number[]
  prunedRouteIds?: number[]
  staleRouteGrantNotice?: string
}

export const downstreamKeysQueryKeys = {
  all: ['downstream-keys'] as const,
  list: () => [...downstreamKeysQueryKeys.all, 'list'] as const,
}
