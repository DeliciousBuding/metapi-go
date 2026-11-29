// metapi-go/features/downstream-keys — downstream-key form core:
// zod form schemas and the value mappers shared by the key sheet form, the
// table cells, and the section. Pure helpers only — no React.
//
// The wire contract (item/response types and the query keys) is the sibling
// `../types`, re-exported by the feature barrel: the dashboard onboarding
// checklist and the token-routes next-step strip read the same key list
// through `@/features/downstream-keys`.
import { z } from 'zod'

import {
  credentialRefSchema,
  parseCredentialRefs,
  parseIdArray,
} from '../lib/credential-refs'
import type { DownstreamAccessPolicy, DownstreamApiKeyItem } from '../types'

export const CREATE_FORM_ID = 'downstream-keys-create-form'

/** First focusable control inside the form section tagged with
 *  `data-key-scope="<field>"`, or null when the anchor does not exist
 *  (dimension without a form surface, or the sheet is not open). */
export function resolveKeyScopeControl(field: string): HTMLElement | null {
  const section = document
    .querySelector(`#${CREATE_FORM_ID}`)
    ?.querySelector<HTMLElement>(`[data-key-scope="${field}"]`)
  return (
    section?.querySelector<HTMLElement>('input, button, [tabindex="0"]') ?? null
  )
}

/** Scroll + focus the control inside the form section tagged with
 *  `data-key-scope="<field>"`. Shared by the in-form restriction summary and
 *  the list-row badge click-through (#1430): both mean "take me to where this
 *  dimension is managed". */
export function locateKeyScopeField(field: string): void {
  const control = resolveKeyScopeControl(field)
  control?.scrollIntoView?.({ block: 'center' })
  control?.focus({ preventScroll: true })
}

// Extract the backend error message from an axios rejection. Admin API
// errors serialize as { error: "..." } (handler/shared/errors.go APIError);
// .message is checked too, mirroring the http-client resolveResponseMessage
// order. Returns undefined for shapes without a usable string.
export function resolveApiErrorMessage(error: unknown): string | undefined {
  const data = (error as { response?: { data?: unknown } } | null)?.response
    ?.data
  if (data && typeof data === 'object') {
    const message = (data as { message?: unknown }).message
    if (typeof message === 'string' && message.trim()) return message
    const errorField = (data as { error?: unknown }).error
    if (typeof errorField === 'string' && errorField.trim()) return errorField
  }
  return undefined
}

export function generateDownstreamSkSuffix(): string {
  const bytes = new Uint8Array(48)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join(
    ''
  )
}

const quotaLimit = z.number().finite().min(0).optional()
const accessPolicySchema = z.object({
  allowedUpstreamChannelIds: z.array(z.number().int().positive()).optional(),
  modelIds: z.array(z.string().trim().min(1)).optional(),
  modelMappings: z
    .array(
      z.object({ from: z.string().trim().min(1), to: z.string().trim().min(1) })
    )
    .optional(),
  blockReason: z.string().optional(),
  routingStrategy: z
    .enum([
      'default',
      'system_default',
      'weighted',
      'round_robin',
      'stable_first',
      'least_busy',
      'lowest_latency',
      'lowest_cost',
    ])
    .optional(),
  traceStickyMode: z
    .enum(['default', 'system_default', 'disabled', 'prefer_previous_channel'])
    .optional(),
  quota: z
    .object({
      requests: z.number().int().min(0).optional(),
      totalTokens: z.number().int().min(0).optional(),
      cost: quotaLimit,
      timezone: z
        .string()
        .optional()
        .refine((value) => {
          if (!value) return true
          try {
            new Intl.DateTimeFormat('en', { timeZone: value })
            return true
          } catch {
            return false
          }
        }),
      historyMissingBefore: z.number().finite().optional(),
      period: z.discriminatedUnion('type', [
        z.object({ type: z.literal('all_time') }),
        z.object({
          type: z.literal('past_duration'),
          pastDuration: z.object({
            value: z.number().int().positive(),
            unit: z.enum(['minute', 'hour', 'day']),
          }),
        }),
        z.object({
          type: z.literal('calendar_duration'),
          calendarDuration: z.object({ unit: z.enum(['day', 'month']) }),
        }),
      ]),
    })
    .refine(
      (quota) =>
        quota.requests !== undefined ||
        quota.totalTokens !== undefined ||
        quota.cost !== undefined
    )
    .optional(),
})

// Undefined means an unreadable saved policy. Omit it from writes rather than
// clearing restrictions a newer or damaged payload cannot render safely.
export function parseAccessPolicy(
  value: DownstreamApiKeyItem['accessPolicy']
): DownstreamAccessPolicy | null | undefined {
  if (value == null || value === '') return null
  try {
    const parsed: unknown =
      typeof value === 'string' ? JSON.parse(value) : value
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return undefined
    }
    if (!accessPolicySchema.safeParse(parsed).success) return undefined
    return parsed as DownstreamAccessPolicy
  } catch {
    return undefined
  }
}

export const createKeySchema = z.object({
  accessPolicy: z.custom<DownstreamAccessPolicy | null | undefined>(
    (value) => value == null || accessPolicySchema.safeParse(value).success,
    'settings.downstream.keys.schema.accessPolicyInvalid'
  ),
  name: z.string().min(1, 'settings.downstream.keys.schema.nameRequired'),
  key: z.string().min(8, 'settings.downstream.keys.schema.keyMinLength'),
  groupName: z.string().optional(),
  maxRequests: z.coerce.number().int().min(0).optional(),
  maxCost: z.coerce.number().min(0).optional(),
  enabled: z.boolean().optional(),
  expiresAt: z.string().optional(),
  description: z.string().optional(),
  supportedModels: z.array(z.string().trim().min(1)).default([]),
  allowedSiteIds: z.array(z.number().int().positive()).default([]),
  allowedCredentialRefs: z.array(credentialRefSchema).default([]),
  excludedCredentialRefs: z.array(credentialRefSchema).default([]),
})

export type CreateKeyFormValues = z.infer<typeof createKeySchema>

// Edit mode reuses the create schema but drops the secret `key` field — the
// key value is never editable here (rotation is a separate action). The
// backend applies a PATCH-style partial update (only fields present in the
// request body are changed; the toggle path already relies on this), so the
// edit payload omits `key` and `description` to preserve both as-is.
export const editKeySchema = createKeySchema.omit({ key: true })

// datetime-local input format: "YYYY-MM-DDTHH:MM" in the browser's local
// timezone. The backend stores the value as-is when it cannot parse it as
// RFC3339, so create/edit round-trip the same local string.
function isoToLocalDatetimeInput(iso?: string | null): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/**
 * datetime-local input value ("YYYY-MM-DDTHH:MM", browser local time) to the
 * wire format the backend actually enforces.
 *
 * Why this exists: `expires_at` is only enforced when the server can parse it.
 * handler/admin/downstream_keys_normalize.go `normalizeExpiresAt` stores an
 * unparseable value verbatim, and auth/downstream.go `parseISO8601` skips the
 * expiry check entirely on a parse error (TS parity, locked by
 * auth/downstream_test.go TestExpiration_InvalidDateFormat). A bare
 * minute-precision local value parses nowhere in that chain — verified against
 * a live server: a key expiring in 2020 still served /v1/models with HTTP 200.
 * Both parsers accept RFC3339, which needs seconds + an offset, so that is
 * what we send.
 *
 * Empty stays empty on purpose: create stores ""/NULL and update normalizes
 * "" to NULL, both meaning "never expires" — and the update path relies on the
 * key being present in the body to clear an existing expiry.
 */
export function localDatetimeInputToIso(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  // Unparseable input is passed through unchanged rather than dropped, so a
  // value this helper does not understand never silently becomes "no expiry".
  if (Number.isNaN(date.getTime())) return value
  return date.toISOString()
}

export function normalizeModelRules(value: unknown): string[] {
  let rawRules: unknown[] = []
  if (Array.isArray(value)) {
    rawRules = value
  } else if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value) as unknown
      rawRules = Array.isArray(parsed) ? parsed : [value]
    } catch {
      rawRules = [value]
    }
  }

  const rules: string[] = []
  const seen = new Set<string>()
  for (const rawRule of rawRules) {
    if (typeof rawRule !== 'string') continue
    const rule = rawRule.trim()
    if (!rule || seen.has(rule)) continue
    if (rule === '*') return ['*']
    seen.add(rule)
    rules.push(rule)
  }
  return rules
}

export function extractMarketplaceModelNames(result: unknown): string[] {
  let rows: unknown = []
  if (Array.isArray(result)) {
    rows = result
  } else if (
    typeof result === 'object' &&
    result !== null &&
    'models' in result
  ) {
    rows = (result as { models?: unknown }).models
  }
  if (!Array.isArray(rows)) return []

  return normalizeModelRules(
    rows.map((row) =>
      typeof row === 'object' && row !== null && 'name' in row
        ? (row as { name?: unknown }).name
        : undefined
    )
  )
}

export function blankKeyFormValues(): CreateKeyFormValues {
  return {
    accessPolicy: null,
    name: '',
    key: '',
    groupName: '',
    maxRequests: undefined,
    maxCost: undefined,
    enabled: true,
    expiresAt: '',
    description: '',
    supportedModels: [],
    allowedSiteIds: [],
    allowedCredentialRefs: [],
    excludedCredentialRefs: [],
  }
}

export function keyEnabledValue(
  enabled: DownstreamApiKeyItem['enabled']
): boolean {
  if (enabled === 0) return false
  if (enabled === 1) return true
  return enabled
}

export function keyFormValuesFromItem(
  item: DownstreamApiKeyItem
): CreateKeyFormValues {
  return {
    ...blankKeyFormValues(),
    accessPolicy: parseAccessPolicy(item.accessPolicy),
    name: item.name,
    groupName: item.groupName ?? '',
    maxRequests: item.maxRequests ?? undefined,
    maxCost: item.maxCost ?? undefined,
    enabled: keyEnabledValue(item.enabled),
    expiresAt: isoToLocalDatetimeInput(item.expiresAt),
    supportedModels: normalizeModelRules(item.supportedModels),
    allowedSiteIds: parseIdArray(item.allowedSiteIds),
    // GET returns the stored ref columns as raw JSON strings — parse them
    // back into typed refs for the tree pickers (round-trip contract).
    allowedCredentialRefs: parseCredentialRefs(item.allowedCredentialRefs),
    excludedCredentialRefs: parseCredentialRefs(item.excludedCredentialRefs),
  }
}
