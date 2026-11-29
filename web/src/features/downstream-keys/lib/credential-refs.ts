// metapi-go/features/downstream-keys/lib — credential-ref
// policy helpers for downstream API keys (#1026 UI follow-up).
//
// Contract SSOT: docs/api.md → Downstream API Keys → Credential & site scope.
//   - a ref is one of:
//       - { kind: 'account_token', siteId, accountId, tokenId }
//       - { kind: 'default_api_key', siteId, accountId }
//       - { kind: 'direct_grant', grantId }
//       - or an unrecognized future ref object with a non-empty `kind`
//         (preserved verbatim so editing unrelated fields never fails open).
//   - GET responses return the stored columns as raw JSON strings (or null)
//     → parseCredentialRefs
//   - create/update request bodies use real arrays → serializeCredentialRefs
//   - empty/omitted means "unrestricted" for that dimension

import { z } from 'zod'

const accountTokenRefSchema = z.object({
  kind: z.literal('account_token'),
  siteId: z.number().int().positive(),
  accountId: z.number().int().positive(),
  tokenId: z.number().int().positive(),
})

const defaultApiKeyRefSchema = z.object({
  kind: z.literal('default_api_key'),
  siteId: z.number().int().positive(),
  accountId: z.number().int().positive(),
})

const directGrantRefSchema = z.object({
  kind: z.literal('direct_grant'),
  grantId: z.number().int().positive(),
})

const unknownCredentialRefSchema = z
  .object({
    kind: z.string().trim().min(1),
  })
  .passthrough()
  .refine(
    (entry) =>
      entry.kind !== 'account_token' &&
      entry.kind !== 'default_api_key' &&
      entry.kind !== 'direct_grant'
  )

/**
 * Form-level schema (create/edit sheet). Encodes the three backend-validated
 * shapes (`account_token`, `default_api_key`, `direct_grant`) plus a
 * passthrough branch for unrecognized future `kind`s so editing a key's name
 * never strips credential restrictions this UI version cannot edit.
 */
export const credentialRefSchema = z.union([
  accountTokenRefSchema,
  defaultApiKeyRefSchema,
  directGrantRefSchema,
  unknownCredentialRefSchema,
])

type AccountTokenCredentialRef = z.infer<typeof accountTokenRefSchema>
type DefaultApiKeyCredentialRef = z.infer<typeof defaultApiKeyRefSchema>
type DirectGrantCredentialRef = z.infer<typeof directGrantRefSchema>
type UnknownCredentialRef = {
  kind: string
  [key: string]: unknown
}

/** Single source of truth for stored/editable credential refs. */
export type CredentialRef =
  | AccountTokenCredentialRef
  | DefaultApiKeyCredentialRef
  | DirectGrantCredentialRef
  | UnknownCredentialRef

export function isAccountTokenCredentialRef(
  ref: CredentialRef
): ref is AccountTokenCredentialRef {
  return (
    ref.kind === 'account_token' &&
    typeof ref.siteId === 'number' &&
    typeof ref.accountId === 'number' &&
    typeof ref.tokenId === 'number'
  )
}

export function isAccountCredentialRef(
  ref: CredentialRef
): ref is AccountTokenCredentialRef | DefaultApiKeyCredentialRef {
  if (isAccountTokenCredentialRef(ref)) return true
  return (
    ref.kind === 'default_api_key' &&
    typeof ref.siteId === 'number' &&
    typeof ref.accountId === 'number'
  )
}

export function isDirectGrantCredentialRef(
  ref: CredentialRef
): ref is DirectGrantCredentialRef {
  return ref.kind === 'direct_grant' && typeof ref.grantId === 'number'
}

function stableStringify(value: unknown): string {
  if (value === null || typeof value !== 'object') {
    return JSON.stringify(value)
  }
  if (Array.isArray(value)) {
    return `[${value.map(stableStringify).join(',')}]`
  }
  const entries = Object.entries(value as Record<string, unknown>).sort(
    ([left], [right]) => left.localeCompare(right)
  )
  return `{${entries
    .map(([key, item]) => `${JSON.stringify(key)}:${stableStringify(item)}`)
    .join(',')}}`
}

/** Stable identity used for dedupe and selection bookkeeping. */
export function credentialRefKey(ref: CredentialRef): string {
  if (isAccountTokenCredentialRef(ref)) {
    return `account_token:${ref.siteId}:${ref.accountId}:${ref.tokenId}`
  }
  if (isAccountCredentialRef(ref)) {
    return `default_api_key:${ref.siteId}:${ref.accountId}`
  }
  if (isDirectGrantCredentialRef(ref)) {
    return `direct_grant:${ref.grantId}`
  }
  return `unknown:${ref.kind}:${stableStringify(ref)}`
}

function toPositiveInt(value: unknown): number | null {
  return typeof value === 'number' && Number.isInteger(value) && value > 0
    ? value
    : null
}

/**
 * Normalize one stored entry. Known kinds (`account_token`, `default_api_key`,
 * `direct_grant`) are validated strictly; entries persisted by the legacy TS
 * version without a kind are treated with `default_api_key` semantics.
 * Unrecognized object entries with a non-empty string `kind` are preserved
 * verbatim so a newer backend kind is never silently dropped on edit (which
 * would send `[]` and fail open).
 */
function normalizeEntry(raw: unknown): CredentialRef | null {
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) {
    return null
  }
  const entry = raw as Record<string, unknown>
  const rawKind =
    entry.kind === undefined || entry.kind === null
      ? 'default_api_key'
      : entry.kind
  if (typeof rawKind !== 'string') return null
  const kind = rawKind.trim()
  if (!kind) return null

  if (kind === 'direct_grant') {
    const grantId = toPositiveInt(entry.grantId)
    if (grantId === null) return null
    return { kind, grantId }
  }

  if (kind === 'account_token' || kind === 'default_api_key') {
    const siteId = toPositiveInt(entry.siteId)
    const accountId = toPositiveInt(entry.accountId)
    if (siteId === null || accountId === null) return null
    if (kind === 'account_token') {
      const tokenId = toPositiveInt(entry.tokenId)
      if (tokenId === null) return null
      return { kind, siteId, accountId, tokenId }
    }
    return { kind, siteId, accountId }
  }

  // Unknown future kind: preserve every field verbatim so edits never widen
  // access by dropping an unfamiliar restriction entry.
  return { ...entry, kind }
}

/**
 * Parse the stored column value into refs. Accepts null/undefined/empty
 * (→ unrestricted → []), a parsed array, or the raw JSON string the GET
 * endpoints return. Malformed entries of known kinds are dropped; unknown
 * kinds are preserved verbatim; duplicates collapse.
 */
export function parseCredentialRefs(value: unknown): CredentialRef[] {
  let rows: unknown[] = []
  if (Array.isArray(value)) {
    rows = value
  } else if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value) as unknown
      rows = Array.isArray(parsed) ? parsed : []
    } catch {
      rows = []
    }
  }

  const seen = new Set<string>()
  const refs: CredentialRef[] = []
  for (const row of rows) {
    const ref = normalizeEntry(row)
    if (!ref) continue
    const key = credentialRefKey(ref)
    if (seen.has(key)) continue
    seen.add(key)
    refs.push(ref)
  }
  return refs
}

function credentialRefSortRank(ref: CredentialRef): number {
  if (ref.kind === 'account_token' || ref.kind === 'default_api_key') return 0
  if (ref.kind === 'direct_grant') return 1
  return 2
}

/**
 * Canonicalize refs for the wire: dedupe, stable order, and exact shapes
 * (no extra tokenId on default_api_key; exact `{ kind, grantId }` on
 * direct_grant; verbatim passthrough for unknown kinds).
 * An empty result means "unrestricted" — callers send it as [] and the
 * backend stores NULL.
 */
export function serializeCredentialRefs(
  refs: readonly CredentialRef[]
): CredentialRef[] {
  const seen = new Set<string>()
  const unique: CredentialRef[] = []
  for (const ref of refs) {
    const key = credentialRefKey(ref)
    if (seen.has(key)) continue
    seen.add(key)
    if (isAccountTokenCredentialRef(ref)) {
      unique.push({
        kind: ref.kind,
        siteId: ref.siteId,
        accountId: ref.accountId,
        tokenId: ref.tokenId,
      })
    } else if (isAccountCredentialRef(ref)) {
      unique.push({
        kind: ref.kind,
        siteId: ref.siteId,
        accountId: ref.accountId,
      })
    } else if (isDirectGrantCredentialRef(ref)) {
      unique.push({
        kind: ref.kind,
        grantId: ref.grantId,
      })
    } else {
      unique.push({ ...ref })
    }
  }
  return unique.sort((left, right) => {
    const rankDiff = credentialRefSortRank(left) - credentialRefSortRank(right)
    if (rankDiff !== 0) return rankDiff
    if (isAccountCredentialRef(left) && isAccountCredentialRef(right)) {
      if (left.siteId !== right.siteId) return left.siteId - right.siteId
      if (left.accountId !== right.accountId) {
        return left.accountId - right.accountId
      }
      if (left.kind !== right.kind) return left.kind.localeCompare(right.kind)
      return credentialRefTokenId(left) - credentialRefTokenId(right)
    }
    if (isDirectGrantCredentialRef(left) && isDirectGrantCredentialRef(right)) {
      return left.grantId - right.grantId
    }
    return credentialRefKey(left).localeCompare(credentialRefKey(right))
  })
}

function credentialRefTokenId(ref: CredentialRef): number {
  return isAccountTokenCredentialRef(ref) ? ref.tokenId : 0
}

/**
 * Parse a stored ID-array column (allowedSiteIds / excludedSiteIds /
 * allowedRouteIds). GET responses return these as raw JSON strings (or
 * null); legacy rows may already be arrays. Invalid / non-positive entries
 * are dropped; duplicates collapse. Mirrors the previous keys-section
 * normalizeSiteIds/normalizeRouteIds behavior.
 */
export function parseIdArray(value: unknown): number[] {
  let rows: unknown[] = []
  if (Array.isArray(value)) {
    rows = value
  } else if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value) as unknown
      rows = Array.isArray(parsed) ? parsed : []
    } catch {
      rows = []
    }
  }

  const seen = new Set<number>()
  const ids: number[] = []
  for (const row of rows) {
    if (typeof row !== 'number' || !Number.isInteger(row) || row <= 0) {
      continue
    }
    if (seen.has(row)) continue
    seen.add(row)
    ids.push(row)
  }
  return ids
}
