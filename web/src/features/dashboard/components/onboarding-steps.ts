import type { OverviewReport } from '@/lib/api'

// The coverage boundary is the earliest retained model call across all periods.
// A successful upstream attempt alone says nothing about the gateway outcome.
export function firstCallEvidence(report: OverviewReport) {
  const summary = report.gatewayRequestSummary
  if (!summary) return 'unknown'
  if (
    summary.completedCount > 0 &&
    summary.completedCount <= summary.totalCount
  )
    return 'completed'
  if (summary.completedCount !== 0) return 'unknown'
  if (report.period === 'all' || summary.coverageStartedAt === null)
    return 'pending'
  const start = Date.parse(report.window.from ?? '')
  const earliest = Date.parse(summary.coverageStartedAt)
  if (!Number.isFinite(start) || !Number.isFinite(earliest)) return 'unknown'
  return earliest < start ? 'check-history' : 'pending'
}

type OnboardingCounts = Record<
  'accounts' | 'upstreamChannels' | 'routes' | 'keys',
  number | undefined | null
>

function validCount(count: number | null | undefined): count is number {
  return typeof count === 'number' && Number.isSafeInteger(count) && count >= 0
}

export function deriveOnboardingSteps(
  { accounts, upstreamChannels, routes, keys }: OnboardingCounts,
  verification: 'pending' | 'unknown'
) {
  if (
    !validCount(accounts) ||
    !validCount(upstreamChannels) ||
    !validCount(routes) ||
    !validCount(keys)
  )
    return null

  const upstreams = accounts + upstreamChannels
  return [
    {
      id: 'upstreams',
      count: upstreams,
      action: 'connectUpstream',
      to: '/channels',
    },
    { id: 'routes', count: routes, action: 'createRoute', to: '/token-routes' },
    { id: 'keys', count: keys, action: 'createKey', to: '/downstream-keys' },
    {
      id: 'verify',
      count: null,
      action: 'verifyCall',
      to: '/downstream-keys',
      verification,
    },
  ] as const
}
