import { describe, expect, it } from 'vitest'

import { EM_DASH } from '@/lib/format'

import { formatCompactCount, formatLatencyAxis } from '../chart-axis-formatters'

describe('formatCompactCount', () => {
  it('formats small, thousand, million, and billion counts compactly', () => {
    expect(formatCompactCount(0)).toBe('0')
    expect(formatCompactCount(420)).toBe('420')
    expect(formatCompactCount(1_250)).toBe('1.3K')
    expect(formatCompactCount(12_000)).toBe('12.0K')
    expect(formatCompactCount(3_400_000)).toBe('3.4M')
    expect(formatCompactCount(1_500_000_000)).toBe('1.5B')
  })

  it('handles negative values and non-finite inputs safely', () => {
    expect(formatCompactCount(-2_500)).toBe('-2.5K')
    expect(formatCompactCount(Number.NaN)).toBe(EM_DASH)
    expect(formatCompactCount(Number.POSITIVE_INFINITY)).toBe(EM_DASH)
  })
})

describe('formatLatencyAxis', () => {
  it('uses ms below 1000ms and switches to seconds at and above 1000ms', () => {
    expect(formatLatencyAxis(0)).toBe('0ms')
    expect(formatLatencyAxis(450)).toBe('450ms')
    expect(formatLatencyAxis(999)).toBe('999ms')
    expect(formatLatencyAxis(1_000)).toBe('1.0s')
    expect(formatLatencyAxis(2_340)).toBe('2.3s')
    expect(formatLatencyAxis(12_400)).toBe('12s')
  })

  it('returns em dash for non-finite values', () => {
    expect(formatLatencyAxis(Number.NaN)).toBe(EM_DASH)
  })
})
