import { credentialRefKey, type CredentialRef } from './credential-refs'

type KeyPolicyPresetId = 'claude-code' | 'codex-cli' | 'gemini-cli' | 'sandbox'

export type KeyPolicyPreset = {
  id: KeyPolicyPresetId
  labelKey: string
  supportedModels: string[]
  maxRequests?: number
  maxCost?: number
}

export const KEY_POLICY_PRESETS: readonly KeyPolicyPreset[] = [
  {
    id: 'claude-code',
    labelKey: 'settings.downstream.keys.presets.claudeCode',
    supportedModels: ['claude-*'],
  },
  {
    id: 'codex-cli',
    labelKey: 'settings.downstream.keys.presets.codexCli',
    supportedModels: ['gpt-*', 'o3*', 'o4*', 'codex-*'],
  },
  {
    id: 'gemini-cli',
    labelKey: 'settings.downstream.keys.presets.geminiCli',
    supportedModels: ['gemini-*'],
  },
  {
    id: 'sandbox',
    labelKey: 'settings.downstream.keys.presets.sandbox',
    supportedModels: ['gpt-4o-mini', 'claude-3-5-haiku-*', 'gemini-2.5-flash'],
    maxRequests: 100,
    maxCost: 1,
  },
] as const

export type PolicyWarningCode =
  | 'emptyModels'
  | 'emptyDirectChannels'
  | 'credentialConflict'
  | 'modelIntersectionEmpty'
  | 'zeroQuota'

function globToRegex(pattern: string): RegExp | null {
  const escaped = pattern
    .replace(/[.+?^${}()|[\]\\]/g, '\\$&')
    .replace(/\*/g, '.*')
  try {
    return new RegExp(`^${escaped}$`, 'i')
  } catch {
    return null
  }
}

function matchesModelRule(modelName: string, rule: string): boolean {
  const trimmedRule = rule.trim()
  const trimmedModel = modelName.trim()
  if (!trimmedRule || !trimmedModel) return false
  if (trimmedRule === '*') return true
  if (trimmedRule.startsWith('re:')) {
    try {
      return new RegExp(trimmedRule.slice(3)).test(trimmedModel)
    } catch {
      return false
    }
  }
  if (trimmedRule.includes('*')) {
    const regex = globToRegex(trimmedRule)
    return regex ? regex.test(trimmedModel) : false
  }
  return trimmedModel.toLowerCase() === trimmedRule.toLowerCase()
}

type RefLike = CredentialRef | { kind?: string; id?: number }
type AccessPolicyLike = {
  allowedUpstreamChannelIds?: readonly (number | undefined)[]
  modelIds?: readonly (string | undefined)[]
  quota?: {
    requests?: number
    totalTokens?: number
    cost?: number
  } | null
} | null

function refConflictKey(ref: RefLike | undefined): string | null {
  if (!ref || typeof ref.kind !== 'string' || !ref.kind.trim()) return null
  if ('id' in ref && typeof ref.id === 'number') {
    return `${ref.kind}:${ref.id}`
  }
  return credentialRefKey(ref as CredentialRef)
}

export function detectPolicyIntersectionWarnings(input: {
  supportedModels?: readonly (string | undefined)[]
  routeGrantCount?: number
  allowedCredentialRefs?: readonly (RefLike | undefined)[]
  excludedCredentialRefs?: readonly (RefLike | undefined)[]
  accessPolicy?: AccessPolicyLike
  /** Accepted for caller compatibility; backend normalizes 0 to NULL (unlimited), so never triggers zeroQuota. */
  maxRequests?: number
  /** Accepted for caller compatibility; backend normalizes 0 to NULL (unlimited), so never triggers zeroQuota. */
  maxCost?: number
}): PolicyWarningCode[] {
  const warnings: PolicyWarningCode[] = []
  const models = (input.supportedModels ?? []).filter(
    (m): m is string => typeof m === 'string' && m.trim().length > 0
  )
  const routeGrants = input.routeGrantCount ?? 0

  if (models.length === 0 && routeGrants === 0) {
    warnings.push('emptyModels')
  }

  const policy = input.accessPolicy
  if (
    policy?.allowedUpstreamChannelIds !== undefined &&
    policy.allowedUpstreamChannelIds.length === 0
  ) {
    warnings.push('emptyDirectChannels')
  }

  const allowedKeys = (input.allowedCredentialRefs ?? [])
    .map(refConflictKey)
    .filter((key): key is string => key !== null)
  const excludedKeys = (input.excludedCredentialRefs ?? [])
    .map(refConflictKey)
    .filter((key): key is string => key !== null)
  if (allowedKeys.length > 0 && excludedKeys.length > 0) {
    const excludedSet = new Set(excludedKeys)
    if (allowedKeys.every((key) => excludedSet.has(key))) {
      warnings.push('credentialConflict')
    }
  }

  const policyModels = (policy?.modelIds ?? []).filter(
    (m): m is string => typeof m === 'string' && m.trim().length > 0
  )
  if (
    models.length > 0 &&
    policyModels.length > 0 &&
    !policyModels.some((modelId) =>
      models.some((rule) => matchesModelRule(modelId, rule))
    )
  ) {
    warnings.push('modelIntersectionEmpty')
  }

  // Legacy top-level maxRequests=0 / maxCost=0 normalize to NULL (unlimited)
  // on the backend; only accessPolicy.quota.* === 0 actively denies requests.
  if (
    policy?.quota?.requests === 0 ||
    policy?.quota?.totalTokens === 0 ||
    policy?.quota?.cost === 0
  ) {
    warnings.push('zeroQuota')
  }

  return warnings
}
