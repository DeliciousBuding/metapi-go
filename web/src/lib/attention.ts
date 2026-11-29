import { queryOptions, type QueryClient } from '@tanstack/react-query'

import { api } from './api'
import { eventTitleSlug } from './event-titles'

/** One attention item from GET /api/stats/attention. */
export type AttentionItem = {
  severity: 'critical' | 'warning' | 'info'
  category: string
  label: string
  target: string
  createdAt: string
  /**
   * Structured label params from the backend (username / site name /
   * numeric balance) so the label can be rendered through i18n. Absent on
   * items from old backends → raw `label` is rendered instead.
   */
  params?: Record<string, string | number>
}

/** Attention response envelope. */
type AttentionResponse = {
  items: AttentionItem[]
  total: number
}

export const attentionQueryKey = ['dashboard-attention'] as const

export function attentionQuery(limit = 20) {
  return queryOptions({
    queryKey: [...attentionQueryKey, limit] as const,
    queryFn: () => api.getAttention(limit) as Promise<AttentionResponse>,
  })
}

export const attentionTone = {
  critical: { variant: 'destructive', dot: 'bg-destructive' },
  warning: { variant: 'warning', dot: 'bg-warning' },
  info: { variant: 'info', dot: 'bg-info' },
} as const

/**
 * Merge consecutive duplicate items (same category / label / severity /
 * target — e.g. a persistent "All proxies failed" storm pushing one row per
 * scan window) into a single row carrying a ×N count. The row keeps the
 * newest createdAt; distinct events stay separate.
 */
export function mergeAttentionItems(items: AttentionItem[]) {
  const merged: Array<{ key: string; item: AttentionItem; count: number }> = []
  for (const { key, item } of keyedAttentionItems(items)) {
    const previous = merged.at(-1)
    if (
      previous &&
      previous.item.category === item.category &&
      previous.item.label === item.label &&
      previous.item.severity === item.severity &&
      previous.item.target === item.target
    ) {
      previous.count += 1
      if (item.createdAt > previous.item.createdAt) previous.item = item
    } else {
      merged.push({ key, item, count: 1 })
    }
  }
  return merged
}

/**
 * Optimistically acknowledge an event or site announcement attention item in
 * the shared `['dashboard-attention', 20]` cache and trigger the backing read
 * mutation. Computed account/site conditions stay until their underlying state
 * resolves.
 */
export function acknowledgeAttentionItem(
  queryClient: QueryClient,
  item: AttentionItem
): boolean {
  let idKey: 'announcementId' | 'eventId' | null = null
  if (item.category === 'site_announcement') idKey = 'announcementId'
  else if (item.category === 'event') idKey = 'eventId'
  const rawID = idKey ? item.params?.[idKey] : undefined
  const itemID = typeof rawID === 'number' ? rawID : Number(rawID)
  const hasValidID = Number.isInteger(itemID) && itemID > 0
  let acknowledge: (() => Promise<unknown>) | null = null
  if (idKey === 'announcementId' && hasValidID) {
    acknowledge = () => api.markSiteAnnouncementRead(itemID)
  } else if (idKey === 'eventId' && hasValidID) {
    acknowledge = () => api.markEventRead(itemID)
  }
  if (!acknowledge) return false

  queryClient.setQueryData(attentionQuery().queryKey, (current) =>
    current
      ? {
          ...current,
          items: current.items.filter((candidate) => candidate !== item),
          total: Math.max(0, current.total - 1),
        }
      : current
  )
  void acknowledge().finally(() => {
    void queryClient.invalidateQueries({
      queryKey: attentionQueryKey,
    })
  })
  return true
}

/** Account/site targets identify the affected entity. Legacy events and
 * announcements without a row ID are distinguishable only by their payload. */
export function keyedAttentionItems(items: AttentionItem[]) {
  const occurrences = new Map<string, number>()
  return items.map((item) => {
    let identity: unknown[] = [item.category, item.target]
    if (item.category === 'event' || item.category === 'site_announcement') {
      const id =
        item.params?.[item.category === 'event' ? 'eventId' : 'announcementId']
      identity =
        id == null
          ? [...identity, item.createdAt, item.label, item.severity]
          : [item.category, String(id)]
    }
    const base = JSON.stringify(identity)
    const occurrence = occurrences.get(base) ?? 0
    occurrences.set(base, occurrence + 1)
    return { key: `${base}:${occurrence}`, item }
  })
}

type TranslateFn = (key: string, options?: Record<string, unknown>) => string

/**
 * Localized label for an attention item, keyed off `category` + `params`.
 * The raw English `label` is the explicit fallback for unknown categories
 * and missing params.
 */
export function attentionLabel(item: AttentionItem, t: TranslateFn): string {
  switch (item.category) {
    case 'expired_account': {
      const name = item.params?.username
      return typeof name === 'string' && name !== ''
        ? t('dashboard.availability.monitors.expiredAccount', { name })
        : item.label
    }
    case 'low_balance': {
      const name = item.params?.username
      const rawBalance = item.params?.balance
      const numericBalance =
        rawBalance === undefined || rawBalance === ''
          ? Number.NaN
          : Number(rawBalance)
      if (
        typeof name !== 'string' ||
        name === '' ||
        !Number.isFinite(numericBalance)
      ) {
        return item.label
      }
      const normalized = Object.is(numericBalance, -0) ? 0 : numericBalance
      const formatted = normalized.toFixed(2)
      return t('dashboard.availability.monitors.lowBalance', {
        name,
        amount: /^-0(?:\.0+)?$/.test(formatted)
          ? formatted.slice(1)
          : formatted,
      })
    }
    case 'balance_unknown': {
      const name = item.params?.username
      return typeof name === 'string' && name !== ''
        ? t('dashboard.availability.monitors.balanceUnknown', { name })
        : item.label
    }
    case 'disabled_site': {
      const name = item.params?.name
      return typeof name === 'string' && name !== ''
        ? t('dashboard.availability.monitors.disabledSite', { name })
        : item.label
    }
    case 'site_announcement': {
      const title = item.params?.title
      return typeof title === 'string' && title !== ''
        ? t('dashboard.availability.monitors.siteAnnouncement', { title })
        : item.label
    }
    case 'event': {
      // Persisted event titles map through the shared slug → `events.titles.*`
      // namespace (same source as the program-logs page). Unknown/dynamic
      // titles fall through to the raw label.
      const slug = eventTitleSlug(item.label)
      return slug ? t(`events.titles.${slug}`) : item.label
    }
    default:
      return item.label
  }
}
