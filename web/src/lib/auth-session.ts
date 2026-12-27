/**
 * Authentication session module for metapi-go (#1034 session model).
 *
 * The credential is an HttpOnly, SameSite=Strict cookie (`metapi_session`)
 * minted by POST /api/auth/login and managed entirely by the Go backend
 * (sliding TTL, logout revocation). JavaScript never sees the credential:
 * localStorage only carries NON-sensitive metadata — the session expiry —
 * so cold-load route guards and the "session expired" notice work without a
 * network round trip.
 *
 * Legacy plaintext keys (`auth_token` / `auth_token_expires_at` from the
 * token-in-localStorage era) are wiped on every session access, so existing
 * browsers drop the master token the first time this build loads.
 */

const LEGACY_TOKEN_STORAGE_KEY = 'auth_token'
const LEGACY_TOKEN_EXPIRES_AT_STORAGE_KEY = 'auth_token_expires_at'
const SESSION_META_STORAGE_KEY = 'metapi_session_meta'

export interface SessionMeta {
  /** Sliding session expiry, ms epoch (server is authoritative). */
  expiresAtMs: number
}

/** Server answer for GET /api/auth/session. */
export interface SessionStatus {
  authenticated: boolean
  /** "session" = cookie track, "token" = Bearer master token track. */
  source?: 'session' | 'token'
  /** RFC3339 UTC — present on the session track. */
  expiresAt?: string
}

export type AuthenticationOutcome =
  | { kind: 'authenticated'; expiresAtMs: number }
  | { kind: 'anonymous'; expired: boolean; unavailable?: true }

export type AuthBootstrapState = 'idle' | 'checking' | 'complete'

type StorageLike = {
  getItem: (key: string) => string | null
  setItem: (key: string, value: string) => void
  removeItem: (key: string) => void
}

function resolveStorage(storage?: StorageLike | null): StorageLike | null {
  if (storage) return storage
  try {
    return typeof globalThis.localStorage?.getItem === 'function'
      ? globalThis.localStorage
      : null
  } catch {
    // The storage getter itself can throw before getItem is reached.
    return null
  }
}

/** Result of the one-time startup probe (root route beforeLoad). */
let bootOutcome: AuthenticationOutcome | null = null

/**
 * Delete the legacy plaintext master-token keys. Any browser that used the
 * pre-#1034 frontend still carries the token here; the first session access
 * under this build removes it.
 */
function wipeLegacyPlaintextToken(target: StorageLike | null): void {
  if (!target) return
  try {
    target.removeItem(LEGACY_TOKEN_STORAGE_KEY)
    target.removeItem(LEGACY_TOKEN_EXPIRES_AT_STORAGE_KEY)
  } catch {
    // Storage access can throw in sandboxed contexts; the wipe is best-effort.
  }
}

export function persistSessionMeta(
  expiresAtMs: number,
  storage?: StorageLike | null
): void {
  const target = resolveStorage(storage)
  if (!target) return
  wipeLegacyPlaintextToken(target)
  try {
    target.setItem(
      SESSION_META_STORAGE_KEY,
      JSON.stringify({ expiresAtMs } satisfies SessionMeta)
    )
  } catch {
    // Full/blocked storage degrades to in-memory boot state only.
  }
}

export function readSessionMeta(
  storage?: StorageLike | null
): SessionMeta | null {
  const target = resolveStorage(storage)
  if (!target) return null
  wipeLegacyPlaintextToken(target)
  try {
    const raw = target.getItem(SESSION_META_STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as { expiresAtMs?: unknown }
    if (typeof parsed.expiresAtMs !== 'number') return null
    return { expiresAtMs: parsed.expiresAtMs }
  } catch {
    return null
  }
}

/** Clear all client-side session state (metadata + legacy plaintext keys). */
export function clearAuthSession(storage?: StorageLike | null): void {
  const target = resolveStorage(storage)
  if (!target) return
  wipeLegacyPlaintextToken(target)
  try {
    target.removeItem(SESSION_META_STORAGE_KEY)
  } catch {
    // best-effort
  }
}

/**
 * Record a server-confirmed session before protected-route navigation. Login
 * must replace an anonymous or expired bootstrap result, not only its storage
 * mirror; the synchronous guard reads this in-memory outcome first.
 */
export function establishAuthentication(
  expiresAtMs: number,
  storage?: StorageLike | null
): AuthenticationOutcome {
  persistSessionMeta(expiresAtMs, storage)
  bootOutcome = { kind: 'authenticated', expiresAtMs }
  return bootOutcome
}

export function clearAuthentication(): void {
  clearAuthSession()
  bootOutcome = { kind: 'anonymous', expired: false }
}

/**
 * Probe the server once at startup. The cookie travels automatically; on
 * success the (non-sensitive) expiry is mirrored to localStorage for
 * synchronous cold-load guards. On failure/unreachable the local state is
 * cleared so the sign-in page shows.
 */
export async function bootstrapAuthentication(): Promise<AuthenticationOutcome> {
  const started = bootOutcome
  const hadSession =
    started?.kind === 'authenticated' || readSessionMeta() !== null
  try {
    const res = await fetch('/api/auth/session', {
      method: 'GET',
      cache: 'no-store',
      headers: { Accept: 'application/json' },
    })
    if (res.ok) {
      const status: SessionStatus = await res.json()
      if (bootOutcome && bootOutcome !== started) return bootOutcome
      if (status.authenticated === false) {
        clearAuthSession()
        bootOutcome = { kind: 'anonymous', expired: hadSession }
        return bootOutcome
      }
      const expiresAtMs = confirmedSessionExpiry(status)
      if (expiresAtMs !== null) return establishAuthentication(expiresAtMs)
    }
  } catch {
    // Network and JSON failures say nothing about the session's validity.
  }
  if (bootOutcome && bootOutcome !== started) return bootOutcome
  clearAuthSession()
  bootOutcome = { kind: 'anonymous', expired: false, unavailable: true }
  return bootOutcome
}

// Active API calls slide the server cookie. Check once at the old deadline
// instead of redirecting a still-active session or polling while idle.
export async function ensureActiveSession(): Promise<boolean> {
  if (hasValidAuthSession()) return true
  if (bootOutcome?.kind !== 'authenticated') return false
  return (await bootstrapAuthentication()).kind === 'authenticated'
}

export function confirmedSessionExpiry(status: SessionStatus): number | null {
  if (status?.authenticated !== true || typeof status.expiresAt !== 'string')
    return null
  const expiresAtMs = Date.parse(status.expiresAt)
  return expiresAtMs > Date.now() ? expiresAtMs : null
}

export function wasSessionCheckUnavailable(): boolean {
  return bootOutcome?.kind === 'anonymous' && bootOutcome.unavailable === true
}

/**
 * Synchronous guard for route beforeLoad. Runs AFTER
 * {@link bootstrapAuthentication} (root route), so the boot outcome is the
 * source of truth; the stored meta covers the window before bootstrap
 * resolves (e.g. tests exercising the guard directly).
 */
export function hasValidAuthSession(
  storage?: StorageLike | null,
  nowMs: number = Date.now()
): boolean {
  if (bootOutcome) {
    return (
      bootOutcome.kind === 'authenticated' && bootOutcome.expiresAtMs > nowMs
    )
  }
  const meta = readSessionMeta(storage)
  return meta !== null && meta.expiresAtMs > nowMs
}

/**
 * Guarded variant of {@link hasValidAuthSession}: storage access can throw
 * (SecurityError) in sandboxed/blocked-storage contexts. Treat that as
 * unauthenticated so route guards never crash on a hostile localStorage.
 */
export function hasValidAuthSessionSafe(
  storage?: StorageLike | null,
  nowMs: number = Date.now()
): boolean {
  try {
    return hasValidAuthSession(storage, nowMs)
  } catch {
    return false
  }
}

/** True when stored session metadata exists but its expiry has passed. */
export function isAuthSessionExpired(
  storage?: StorageLike | null,
  nowMs: number = Date.now()
): boolean {
  try {
    const meta = readSessionMeta(storage)
    return meta !== null && meta.expiresAtMs <= nowMs
  } catch {
    return false
  }
}

/**
 * True when the startup bootstrap (or a post-401 re-read) ended anonymous
 * because a stored session had passed its TTL. Used by the authenticated
 * route guard to attach `reason=sessionExpired` to the sign-in redirect.
 */
export function wasAuthSessionExpiredOnLastBoot(): boolean {
  return (
    bootOutcome !== null &&
    bootOutcome.kind === 'anonymous' &&
    bootOutcome.expired
  )
}
