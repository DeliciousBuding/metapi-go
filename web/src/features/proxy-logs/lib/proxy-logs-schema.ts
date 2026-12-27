// metapi-go/features/proxy-logs — Zod schemas for the URL search state.
// i18n: status filter option labels are i18n keys.

import { z } from 'zod'

import {
  encodeSortingParam,
  stringSearchParam,
  tableSortingItemSchema,
} from '@/lib/helpers/searchParams'

/**
 * Tolerant URL search contract: the router JSON-parses search values, so
 * `?q=123` arrives as a number, `?status=true` as a boolean, and a
 * hand-written `?sort=123` or malformed JSON array as a non-string sort.
 * Invalid values fall back to sane defaults instead of throwing a route
 * error; valid values still validate exactly as before.
 */
export const proxyLogsSearchSchema = z.object({
  view: z.enum(['requests', 'attempts']).catch('requests').default('requests'),
  requestStatus: z
    .enum([
      'all',
      'completed',
      'upstream_failed',
      'output_interrupted',
      'client_cancelled',
      'rejected_no_route',
      'rejected_policy',
      'gateway_failed',
    ])
    .catch('all')
    .default('all'),
  requestId: stringSearchParam,
  attemptId: z.coerce.number().int().positive().optional().catch(undefined),
  q: stringSearchParam,
  page: z.coerce.number().int().min(0).catch(0).default(0),
  pageSize: z.coerce.number().int().min(1).max(200).catch(20).default(20),
  sort: z
    .union([z.string(), z.array(tableSortingItemSchema)])
    .optional()
    .transform((value) => encodeSortingParam(value))
    .catch(undefined),
  status: z.enum(['all', 'success', 'failed']).catch('all').default('all'),
  siteId: z.coerce.number().int().optional().catch(undefined),
  // channelId scopes the list to the channel that served each request, so an
  // operator debugging "why is this channel failing" can drill straight in
  // instead of eyeballing a global search. Positive-only: the backend treats
  // 0 as "no channel filter", so a bogus `?channelId=0` degrades to unset.
  channelId: z.coerce.number().int().positive().optional().catch(undefined),
  // downstreamKeyId scopes the list to one downstream key's traffic — the
  // drill-down target linked from the keys page and the connect dialog.
  // Positive-only like channelId: 0/invalid degrades to unset.
  downstreamKeyId: z.coerce
    .number()
    .int()
    .positive()
    .optional()
    .catch(undefined),
  // Client name and datetime-local bounds. Tolerant of router-parsed
  // primitives (null literals, duplicate-param arrays, numeric epochs) via
  // `stringSearchParam`; read sites normalize with `asStringParam`.
  client: stringSearchParam,
  from: stringSearchParam,
  to: stringSearchParam,
  latencyMin: z.coerce.number().int().min(0).optional().catch(undefined),
  latencyMax: z.coerce.number().int().min(0).optional().catch(undefined),
})

export type ProxyLogsSearch = z.infer<typeof proxyLogsSearchSchema>

// Old bookmarks have attempt-only filters and no view. An explicit request
// identity takes precedence over those filters unless the attempts tab is selected.
export function isAttemptView(search: string) {
  const params = new URLSearchParams(search)
  if (params.get('view') === 'attempts') return true
  if (params.get('requestId')) return false
  return (
    ['siteId', 'channelId', 'client', 'latencyMin', 'latencyMax'].some((key) =>
      params.has(key)
    ) ||
    (params.has('status') && !params.has('requestStatus'))
  )
}

export function sharedLogFilters(search: unknown) {
  const { downstreamKeyId, from, to, pageSize } =
    proxyLogsSearchSchema.parse(search)
  return {
    ...(downstreamKeyId ? { downstreamKeyId } : {}),
    ...(from ? { from } : {}),
    ...(to ? { to } : {}),
    ...(pageSize !== 20 ? { pageSize } : {}),
  }
}

export const PROXY_LOG_STATUS_FILTER_OPTIONS = [
  { labelKey: 'proxyLogs.filter.all', value: 'all' },
  { labelKey: 'proxyLogs.filter.success', value: 'success' },
  { labelKey: 'proxyLogs.filter.failed', value: 'failed' },
] as const
