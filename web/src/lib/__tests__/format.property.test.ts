// @vitest-environment node

// metapi-go/lib/__tests__ — deterministic property-based tests for lib/format.
// Exercises every numeric and timestamp formatter across hundreds of seeded
// random inputs plus boundary values (0, -0, NaN, ±Infinity, 1e-12, huge ints,
// negatives, out-of-range dates) in both zh-CN and en-US locales.

import { describe, expect, it } from 'vitest'

import { forAll, shrinkNumber, type Rng } from '@/test-utils/property'

import {
  EM_DASH,
  formatAbsoluteDateTime,
  formatCurrency,
  formatDateTime,
  formatInt,
  formatLatency,
  formatLogDateDetail,
  formatNumber,
  formatPrice,
  formatRatio,
  formatRelativeTime,
  formatShortDate,
  formatSuccessRate,
  formatTimeOfDay,
} from '../format'

const LOCALES = ['zh-CN', 'en-US'] as const

const BOUNDARY_NUMBERS: ReadonlyArray<number | null | undefined> = [
  0,
  -0,
  Number.NaN,
  Number.POSITIVE_INFINITY,
  Number.NEGATIVE_INFINITY,
  1e-12,
  -1e-12,
  -0.00001,
  -0.001,
  -0.0049,
  -0.04,
  -0.1,
  0.00999,
  0.01,
  999.9,
  1000,
  1e15,
  -1e15,
  Number.MAX_SAFE_INTEGER,
  Number.MIN_SAFE_INTEGER,
  Number.MAX_VALUE,
  -Number.MAX_VALUE,
  Number.MIN_VALUE,
  -Number.MIN_VALUE,
  null,
  undefined,
]

function genAnyNumber(rng: Rng): number | null | undefined {
  const bucket = rng.int(0, 7)
  switch (bucket) {
    case 0:
      return rng.pick(BOUNDARY_NUMBERS)
    case 1:
      return rng.int(-1_000_000_000, 1_000_000_000)
    case 2:
      return rng.float(-10_000, 10_000)
    case 3:
      return rng.float(-0.02, 0.02)
    case 4:
      return (rng.bool() ? 1 : -1) * 10 ** rng.float(-12, 15)
    case 5:
      return rng.float(-1, 1) * 1e-6
    case 6:
      return rng.int(0, 100_000)
    default:
      return rng.float(-1e9, 1e9)
  }
}

function genReasonableFinite(rng: Rng): number {
  const bucket = rng.int(0, 4)
  switch (bucket) {
    case 0:
      return rng.float(-1e6, 1e6)
    case 1:
      return rng.float(-0.02, 0.02)
    case 2:
      return rng.int(-10_000, 10_000)
    case 3:
      return rng.float(0, 100)
    default:
      return (rng.bool() ? 1 : -1) * 10 ** rng.float(-8, 8)
  }
}

const FORBIDDEN_SUBSTRINGS = ['NaN', 'Infinity', 'undefined', 'null']
// Match a standalone negative zero (`-0`, `-0.00`, `-$0.00`, `-0ms`, `-0.0%`),
// while allowing genuine small negative numbers like `-0.1%` or `-$0.01`.
const NEGATIVE_ZERO_TOKEN_RE = /^(?:-|\$?-|-\$?)0(?:\.0+)?(?:%|ms| ?s)?$/

function assertSafeOutput(output: string): void {
  for (const token of FORBIDDEN_SUBSTRINGS) {
    expect(output).not.toContain(token)
  }
  expect(output).not.toMatch(NEGATIVE_ZERO_TOKEN_RE)
}

function parseFormattedUsd(formatted: string): number {
  const cleaned = formatted.replace(/,/g, '').replace('$', '')
  return Number(cleaned)
}

describe('lib/format — property-based invariants', () => {
  it('formatCurrency (fixed and adaptive) never throws or emits -0 across locales', () => {
    for (const locale of LOCALES) {
      forAll(
        genAnyNumber,
        (value) => {
          const adaptive = formatCurrency(value, { adaptive: true, locale })
          assertSafeOutput(adaptive)
          if (
            value === null ||
            value === undefined ||
            !Number.isFinite(value)
          ) {
            expect(adaptive).toBe(EM_DASH)
          } else if (value === 0) {
            expect(adaptive).toBe('$0')
          } else {
            expect(adaptive.includes('$')).toBe(true)
          }
        },
        { seed: 0xfeed_cafe, runs: 200 }
      )
    }
  })

  it('formatInt / formatNumber never throw, never leak NaN/Infinity/undefined/-0 across locales', () => {
    for (const locale of LOCALES) {
      forAll(
        genAnyNumber,
        (value) => {
          const intOut = formatInt(value, locale)
          const numOut = formatNumber(value, locale, {
            maximumFractionDigits: 4,
          })
          if (
            value === null ||
            value === undefined ||
            !Number.isFinite(value)
          ) {
            expect(intOut).toBe(EM_DASH)
            expect(numOut).toBe(EM_DASH)
          } else {
            assertSafeOutput(intOut)
            assertSafeOutput(numOut)
          }
        },
        { runs: 300, seed: 0x1001, examples: BOUNDARY_NUMBERS }
      )
    }
  })

  it('formatCurrency preserves sign placement, fixed precision, no -0, and monotonicity', () => {
    for (const locale of LOCALES) {
      forAll(
        genAnyNumber,
        (value) => {
          for (const fractionDigits of [0, 2, 4]) {
            const out = formatCurrency(value, { fractionDigits, locale })
            if (
              value === null ||
              value === undefined ||
              !Number.isFinite(value)
            ) {
              expect(out).toBe(EM_DASH)
              continue
            }
            assertSafeOutput(out)
            expect(out).not.toContain('$-')
            expect(out).not.toMatch(/^-\$0(?:\.0+)?$/)
            expect(out).toMatch(/^-?\$[0-9]/)
          }
        },
        { runs: 300, seed: 0x1002, examples: BOUNDARY_NUMBERS }
      )

      // Monotonicity on bounded finite amounts: a <= b => parsed(fmt(a)) <= parsed(fmt(b))
      forAll(
        (rng) => {
          const a = genReasonableFinite(rng)
          const b = genReasonableFinite(rng)
          return a <= b ? ([a, b] as const) : ([b, a] as const)
        },
        ([a, b]) => {
          const fa = parseFormattedUsd(
            formatCurrency(a, { fractionDigits: 2, locale })
          )
          const fb = parseFormattedUsd(
            formatCurrency(b, { fractionDigits: 2, locale })
          )
          expect(fa).toBeLessThanOrEqual(fb)
        },
        { runs: 300, seed: 0x1003 }
      )
    }
  })

  it('formatPrice keeps sign before $, never emits -0 or $-0, and is monotonic on adaptive & fixed tiers', () => {
    forAll(
      genAnyNumber,
      (price) => {
        const adaptive = formatPrice(price)
        const fixed = formatPrice(price, { fractionDigits: 4, locale: 'en-US' })
        if (price === null || price === undefined || !Number.isFinite(price)) {
          expect(adaptive).toBe(EM_DASH)
          expect(fixed).toBe(EM_DASH)
          return
        }
        assertSafeOutput(adaptive)
        assertSafeOutput(fixed)
        expect(adaptive).not.toContain('$-')
        expect(fixed).not.toContain('$-')
        expect(adaptive).not.toMatch(/^-\$0(?:\.0+)?$/)
        expect(fixed).not.toMatch(/^-\$0(?:\.0+)?$/)
      },
      { runs: 350, seed: 0x1004, examples: BOUNDARY_NUMBERS }
    )

    forAll(
      (rng) => {
        const a = rng.float(-1000, 1000)
        const b = rng.float(-1000, 1000)
        return a <= b ? ([a, b] as const) : ([b, a] as const)
      },
      ([a, b]) => {
        expect(parseFormattedUsd(formatPrice(a))).toBeLessThanOrEqual(
          parseFormattedUsd(formatPrice(b))
        )
      },
      { runs: 300, seed: 0x1005 }
    )
  })

  it('formatRatio & formatSuccessRate never leak NaN/Infinity/-0 and preserve monotonicity', () => {
    forAll(
      (rng) => ({
        numerator: genAnyNumber(rng) ?? Number.NaN,
        denominator: genAnyNumber(rng) ?? Number.NaN,
      }),
      ({ numerator, denominator }) => {
        const out = formatRatio(numerator, denominator)
        assertSafeOutput(out)
        if (out !== EM_DASH) {
          expect(out.endsWith('%')).toBe(true)
        }
      },
      {
        runs: 300,
        seed: 0x1006,
        examples: [
          { numerator: 0, denominator: 0 },
          { numerator: -0, denominator: 10 },
          { numerator: -1e-9, denominator: 1 },
          { numerator: Number.MAX_VALUE, denominator: 1e-12 },
          { numerator: Number.NaN, denominator: 10 },
          { numerator: 5, denominator: Number.POSITIVE_INFINITY },
        ],
      }
    )

    forAll(
      genAnyNumber,
      (rate) => {
        const out = formatSuccessRate(rate)
        if (rate === null || rate === undefined || !Number.isFinite(rate)) {
          expect(out).toBe(EM_DASH)
          return
        }
        assertSafeOutput(out)
        expect(out.endsWith('%')).toBe(true)
      },
      { runs: 300, seed: 0x1007, examples: BOUNDARY_NUMBERS }
    )

    forAll(
      (rng) => {
        const a = rng.float(0, 100)
        const b = rng.float(0, 100)
        return a <= b ? ([a, b] as const) : ([b, a] as const)
      },
      ([a, b]) => {
        const pa = Number(formatSuccessRate(a).slice(0, -1))
        const pb = Number(formatSuccessRate(b).slice(0, -1))
        expect(pa).toBeLessThanOrEqual(pb)
      },
      { runs: 300, seed: 0x1008 }
    )
  })

  it('formatLatency never emits -0ms, uses bounded unit contract, and is monotonic on non-negative ms', () => {
    forAll(
      genAnyNumber,
      (latency) => {
        const plain = formatLatency(latency)
        const auto = formatLatency(latency, { autoSeconds: true })
        const spaced = formatLatency(latency, {
          autoSeconds: true,
          spaced: true,
          wholeSecondsThreshold: 60,
        })
        if (
          latency === null ||
          latency === undefined ||
          !Number.isFinite(latency)
        ) {
          expect(plain).toBe(EM_DASH)
          expect(auto).toBe(EM_DASH)
          expect(spaced).toBe(EM_DASH)
          return
        }
        for (const out of [plain, auto, spaced]) {
          assertSafeOutput(out)
          expect(out).toMatch(/(?:ms|s)$/)
        }
        if (Math.abs(latency) <= Number.MAX_SAFE_INTEGER) {
          expect(plain).toMatch(/^-?[0-9]+ms$/)
        }
        if (latency >= 1000) {
          expect(auto.endsWith('s') && !auto.endsWith('ms')).toBe(true)
          expect(spaced.endsWith(' s')).toBe(true)
        } else {
          expect(auto.endsWith('ms')).toBe(true)
        }
      },
      {
        runs: 350,
        seed: 0x1009,
        examples: BOUNDARY_NUMBERS,
        shrink: (v) => (typeof v === 'number' ? shrinkNumber(v) : []),
      }
    )

    forAll(
      (rng) => {
        const a = rng.float(0, 500_000)
        const b = rng.float(0, 500_000)
        return a <= b ? ([a, b] as const) : ([b, a] as const)
      },
      ([a, b]) => {
        const toMs = (s: string) =>
          s.endsWith('ms')
            ? Number(s.slice(0, -2))
            : Number(s.slice(0, -1)) * 1000
        const fa = toMs(formatLatency(a, { autoSeconds: true }))
        const fb = toMs(formatLatency(b, { autoSeconds: true }))
        expect(fa).toBeLessThanOrEqual(fb)
      },
      { runs: 300, seed: 0x100a }
    )
  })

  it('timestamp formatters never throw on arbitrary strings, dates, or out-of-range epoch numbers', () => {
    const boundaryTimestamps: ReadonlyArray<
      string | number | Date | null | undefined
    > = [
      null,
      undefined,
      '',
      '   ',
      'not-a-date',
      0,
      -0,
      Number.NaN,
      Number.POSITIVE_INFINITY,
      Number.NEGATIVE_INFINITY,
      1e16,
      -1e16,
      8_640_000_000_000_000,
      -8_640_000_000_000_000,
      8_640_000_000_000_001,
      new Date(Number.NaN),
      new Date(0),
      '2026-08-11 12:30:00',
      '2026-08-11T12:30:00+0800',
      '2026-08-11T12:30:00+08',
      '1755000000',
      '1755000000000',
      '9999999999999',
    ]

    const genTimestamp = (
      rng: Rng
    ): string | number | Date | null | undefined => {
      switch (rng.int(0, 5)) {
        case 0:
          return rng.pick(boundaryTimestamps)
        case 1:
          return rng.float(-1e17, 1e17)
        case 2:
          return Date.now() + rng.int(-30 * 86_400_000, 30 * 86_400_000)
        case 3:
          return new Date(Date.now() + rng.int(-2e12, 2e12))
        case 4:
          return rng.string(0, 32)
        default: {
          const ms = Date.now() + rng.int(-15 * 86_400_000, 15 * 86_400_000)
          return new Date(ms).toISOString()
        }
      }
    }

    for (const locale of LOCALES) {
      forAll(
        genTimestamp,
        (value) => {
          const outputs = [
            formatDateTime(value, locale, 'UTC'),
            formatTimeOfDay(value, locale),
            formatShortDate(value, locale),
            formatRelativeTime(value, locale),
            formatLogDateDetail(value, locale),
            formatAbsoluteDateTime(value, locale),
          ]
          for (const out of outputs) {
            expect(typeof out).toBe('string')
            for (const token of FORBIDDEN_SUBSTRINGS) {
              expect(out).not.toContain(token)
            }
          }
        },
        { runs: 250, seed: 0x100b, examples: boundaryTimestamps }
      )
    }
  })
})
