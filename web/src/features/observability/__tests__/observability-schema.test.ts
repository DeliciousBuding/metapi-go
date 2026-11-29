import { describe, expect, it } from 'vitest'

import { observabilitySearchSchema } from '../lib/observability-schema'

// ---------------------------------------------------------------------------
// observabilitySearchSchema — tolerant section param
// ---------------------------------------------------------------------------

describe('observabilitySearchSchema', () => {
  it('accepts each registered section', () => {
    expect(
      observabilitySearchSchema.parse({ section: 'overview' }).section
    ).toBe('overview')
    expect(observabilitySearchSchema.parse({ section: 'health' }).section).toBe(
      'health'
    )
    expect(observabilitySearchSchema.parse({ section: 'flow' }).section).toBe(
      'flow'
    )
  })

  it('falls back to overview for an absent section', () => {
    expect(observabilitySearchSchema.parse({}).section).toBe('overview')
  })

  it('falls back instead of throwing for unknown / non-string sections', () => {
    expect(observabilitySearchSchema.parse({ section: 'bogus' }).section).toBe(
      'overview'
    )
    expect(observabilitySearchSchema.parse({ section: 123 }).section).toBe(
      'overview'
    )
    expect(observabilitySearchSchema.parse({ section: true }).section).toBe(
      'overview'
    )
  })

  it('treats the retired proxy-logs section as a stale link (overview)', () => {
    // Proxy logs moved to the dedicated /proxy-logs workspace; old
    // `?section=proxy-logs` bookmarks must land on overview, not an error.
    expect(
      observabilitySearchSchema.parse({ section: 'proxy-logs' }).section
    ).toBe('overview')
  })

  it('parses flow exploration params (period, metric, failedOnly) and tolerates malformed values', () => {
    const valid = observabilitySearchSchema.parse({
      section: 'flow',
      period: '30d',
      metric: 'cost',
      failedOnly: 'true',
    })
    expect(valid).toEqual({
      section: 'flow',
      period: '30d',
      metric: 'cost',
      failedOnly: true,
    })

    expect(
      observabilitySearchSchema.parse({
        section: 'flow',
        period: 'bogus',
        metric: 123,
        failedOnly: ['nope'],
      })
    ).toEqual({
      section: 'flow',
      period: undefined,
      metric: undefined,
      failedOnly: undefined,
    })
  })
})
