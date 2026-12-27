import { z } from 'zod'

import { asStringParam, stringSearchParam } from '@/lib/helpers/searchParams'

import type { CheckinLogsQuery } from '../types'
import { localDatetimeInputToUtcRfc3339 } from './checkin-time'

export const DEFAULT_CHECKIN_PAGE_SIZE = 20

// ---------------------------------------------------------------------------
// URL search schema
// ---------------------------------------------------------------------------

// Router validation can serialize defaults on a bare URL. Keep pagination
// optional so visiting /checkin cannot turn it into a legacy log bookmark.
export const checkinRouteSearchSchema = z.object({
  view: z.enum(['accounts', 'logs']).optional().catch(undefined),
  focus: z.enum(['attention', 'confirmed', 'due']).optional().catch(undefined),
  page: z.coerce.number().int().min(1).optional().catch(undefined),
  pageSize: z.coerce.number().int().min(1).max(200).optional().catch(undefined),
  accountId: z.coerce.number().int().positive().optional().catch(undefined),
  // Comma-separated multi-select filter values (status / reason category /
  // site name). Tolerant of router-parsed primitives (null literals,
  // duplicate-param arrays, numbers/booleans) via `stringSearchParam`.
  status: stringSearchParam,
  reason: stringSearchParam,
  site: stringSearchParam,
  // datetime-local input values (YYYY-MM-DDTHH:mm, local tz). Router JSON
  // parsing may hand over numeric/boolean primitives for these too, so they
  // use the tolerant string param (normalized via `asStringParam`).
  from: stringSearchParam,
  to: stringSearchParam,
  q: stringSearchParam,
})
export const checkinSearchSchema = checkinRouteSearchSchema.extend({
  page: checkinRouteSearchSchema.shape.page.transform((value) => value ?? 1),
  pageSize: checkinRouteSearchSchema.shape.pageSize.transform(
    (value) => value ?? DEFAULT_CHECKIN_PAGE_SIZE
  ),
})
export type CheckinSearch = z.infer<typeof checkinSearchSchema>

export function getCheckinSearchDefaultValues(): CheckinSearch {
  return checkinSearchSchema.parse({})
}

/**
 * Parse a raw search string (with or without the leading `?`) into a
 * validated CheckinSearch. Pure — no `window` access — so both the page
 * (client, `window.location.search`) and the route loader (router
 * `location.searchStr`) share the same parser. Returns defaults on any
 * validation failure so callers always boot into a known state.
 */
export function parseCheckinSearch(searchStr: string): CheckinSearch {
  const params = new URLSearchParams(searchStr)
  const entries = Object.fromEntries(params)
  const parsed = checkinSearchSchema.safeParse(entries)
  const search = parsed.success ? parsed.data : getCheckinSearchDefaultValues()
  // Legacy log bookmarks can even specify page=1 or pageSize=20. Check
  // presence before defaults erase the difference from a bare /checkin.
  if (
    !search.view &&
    [
      'accountId',
      'page',
      'pageSize',
      'status',
      'reason',
      'site',
      'from',
      'to',
      'q',
    ].some((key) => params.has(key))
  ) {
    search.view = 'logs'
  }
  return search
}

/**
 * Split a comma-separated filter string into a trimmed string array.
 */
export function parseFilterValues(value: string | undefined): string[] {
  if (!value) return []
  return value
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)
}

/**
 * Build the server-side `CheckinLogsQuery` from an already-parsed
 * `CheckinSearch`. Pure (no `window` access) so the route loader can pass the
 * result of `parseCheckinSearch(location.searchStr)` — the prefetch cache key
 * then exactly matches the hook's first fetch (no double-fetch on mount).
 * `from`/`to` are converted to UTC RFC3339 (no milliseconds) so the
 * lexicographic `created_at` bound is correct.
 */
export function buildInitialCheckinLogsQuery(
  search: CheckinSearch
): CheckinLogsQuery {
  const statusValues = parseFilterValues(asStringParam(search.status))
  const reasonValues = parseFilterValues(asStringParam(search.reason))
  const siteValues = parseFilterValues(asStringParam(search.site))
  return {
    limit: search.pageSize,
    offset: (search.page - 1) * search.pageSize,
    accountId: search.accountId,
    status: statusValues[0],
    reason: reasonValues,
    site: siteValues,
    from: localDatetimeInputToUtcRfc3339(asStringParam(search.from), false),
    to: localDatetimeInputToUtcRfc3339(asStringParam(search.to), true),
    search: asStringParam(search.q)?.trim() || undefined,
  }
}
