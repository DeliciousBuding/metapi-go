import { describe, expect, it } from 'vitest'

import {
  gatewayFixture,
  reportFixture,
} from '../../sections/overview/__tests__/report-fixture'
import { deriveOnboardingSteps, firstCallEvidence } from '../onboarding-steps'

describe('configuration milestones', () => {
  it('keeps verification separate when all three inventories exist', () => {
    const steps = deriveOnboardingSteps(
      {
        upstreamChannels: 2,
        accounts: 1,
        routes: 5,
        keys: 2,
      },
      'pending'
    )
    expect(steps?.map(({ id, count }) => [id, count])).toEqual([
      ['upstreams', 3],
      ['routes', 5],
      ['keys', 2],
      ['verify', null],
    ])
  })

  it.each([
    { upstreamChannels: undefined },
    { keys: undefined },
    { routes: null },
    { accounts: Number.NaN },
    { accounts: -1 },
    { routes: 1.5 },
  ])('does not invent setup progress for invalid counts %o', (patch) => {
    expect(
      deriveOnboardingSteps(
        {
          upstreamChannels: 2,
          accounts: 2,
          routes: 2,
          keys: 2,
          ...patch,
        },
        'pending'
      )
    ).toBeNull()
  })
})

describe('first call evidence', () => {
  it('keeps successful attempts and legacy reports out of the completion decision', () => {
    const report = reportFixture()
    report.summary.totalCount = report.summary.successCount = 1
    report.requestSummary.totalCount = report.requestSummary.successCount = 1
    expect(firstCallEvidence(report)).toBe('unknown')
    expect(
      firstCallEvidence({
        ...report,
        gatewayRequestSummary: gatewayFixture({
          totalCount: 1,
          failedCount: 1,
          coverageStartedAt: report.window.from,
        }).gatewayRequestSummary,
      })
    ).toBe('pending')
  })

  it('needs history only if retained calls predate the window and none completed in it', () => {
    const atStart = gatewayFixture({
      coverageStartedAt: '2026-09-29T04:00:00Z',
      totalCount: 1,
      rejectedCount: 1,
    })
    const before = gatewayFixture({ coverageStartedAt: '2026-09-29T03:59:59Z' })
    expect(firstCallEvidence(atStart)).toBe('pending')
    expect(firstCallEvidence(before)).toBe('check-history')
    expect(firstCallEvidence({ ...before, period: 'all' })).toBe('pending')
    expect(
      firstCallEvidence(
        gatewayFixture({
          completedCount: 1,
          totalCount: 1,
          coverageStartedAt: '2026-01-01T00:00:00Z',
        })
      )
    ).toBe('completed')
    expect(
      firstCallEvidence(gatewayFixture({ completedCount: 1, totalCount: 0 }))
    ).toBe('unknown')
    expect(
      firstCallEvidence(gatewayFixture({ coverageStartedAt: 'invalid' }))
    ).toBe('unknown')
  })
})
