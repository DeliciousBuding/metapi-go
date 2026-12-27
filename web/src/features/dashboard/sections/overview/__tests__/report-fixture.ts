import type { OverviewReport } from '@/lib/api'

export function gatewayFixture(
  overrides: Partial<NonNullable<OverviewReport['gatewayRequestSummary']>> = {}
) {
  return reportFixture({
    gatewayRequestSummary: {
      totalCount: 0,
      completedCount: 0,
      failedCount: 0,
      cancelledCount: 0,
      rejectedCount: 0,
      coverageStartedAt: null,
      ...overrides,
    },
    gatewayRequestPoints: [],
  })
}

export function reportFixture(
  overrides: Partial<OverviewReport> = {}
): OverviewReport {
  return {
    period: '7d',
    window: { from: '2026-09-29T04:00:00Z', to: '2026-10-06T04:00:00Z' },
    summary: {
      totalCount: 0,
      successCount: 0,
      failedCount: 0,
      totalTokensAll: 0,
      totalCost: 0,
      averageLatencyMs: null,
    },
    requestSummary: {
      totalCount: 0,
      successCount: 0,
      failedCount: 0,
      legacyAttemptCount: 0,
      partial: false,
      partialReasons: [],
    },
    points: [],
    requestPoints: [],
    siteAvailability: [],
    models: [],
    ...overrides,
  }
}
