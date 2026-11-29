import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { toBcp47 } from '@/i18n/languages'
import { EM_DASH, formatLatency } from '@/lib/format'

import { makeChartCurrencyAxisFormatter } from './charts-currency'

/**
 * Compact count formatter for chart Y-axes (`0`, `420`, `1.2K`, `3.4M`, `1.1B`)
 * so high-volume request/token axes never clip against a fixed YAxis width.
 */
export function formatCompactCount(value: number): string {
  if (!Number.isFinite(value)) return EM_DASH
  const sign = value < 0 ? '-' : ''
  const abs = Math.abs(value)
  if (abs === 0) return '0'
  if (abs >= 1_000_000_000) {
    return `${sign}${(abs / 1_000_000_000).toFixed(1)}B`
  }
  if (abs >= 1_000_000) {
    return `${sign}${(abs / 1_000_000).toFixed(1)}M`
  }
  if (abs >= 1_000) {
    return `${sign}${(abs / 1_000).toFixed(1)}K`
  }
  return `${sign}${Math.round(abs)}`
}

/**
 * Adaptive latency formatter for chart Y-axes and tooltips:
 * `< 1000ms` → `450ms`, `>= 1000ms` → `1.2s` (or `12s` above 10s).
 */
export function formatLatencyAxis(value: number): string {
  return formatLatency(value, {
    autoSeconds: true,
    secondsDigits: 1,
    wholeSecondsThreshold: 10,
  })
}

/**
 * Uniform currency tick formatter for one axis: the band is chosen once from
 * the largest numeric value in the pivoted rows so every tick on the axis
 * shares a precision (mixed precision on one axis reads as a rounding bug).
 */
export function useCurrencyAxisTicks(
  rows: ReadonlyArray<object>
): (value: number) => string {
  return useMemo(() => {
    let max = 0
    for (const row of rows) {
      for (const value of Object.values(row)) {
        if (typeof value === 'number' && Math.abs(value) > max) {
          max = Math.abs(value)
        }
      }
    }
    return makeChartCurrencyAxisFormatter(max)
  }, [rows])
}

// ---------------------------------------------------------------------------
// Locale-aware date axis/tooltip helpers. The stats endpoints emit plain
// `YYYY-MM-DD` day strings; parse the calendar parts directly so the tick
// never shifts a day across timezones (a bare `new Date('2026-08-21')` is
// UTC midnight and renders as the previous evening in negative offsets).
// ---------------------------------------------------------------------------

function parseDayLabel(value: string | number): Date | null {
  const text = String(value)
  const calendarMatch = /^(\d{4})-(\d{2})-(\d{2})/.exec(text)
  if (calendarMatch) {
    const date = new Date(
      Number(calendarMatch[1]),
      Number(calendarMatch[2]) - 1,
      Number(calendarMatch[3])
    )
    return Number.isNaN(date.getTime()) ? null : date
  }
  const parsed = new Date(text)
  return Number.isNaN(parsed.getTime()) ? null : parsed
}

/** Hook returning a locale-aware "Aug 21" tick formatter for date axes. */
export function useDateTickFormatter(): (value: string | number) => string {
  const { i18n } = useTranslation()
  const locale = toBcp47(i18n.language || 'en')
  // Intl.DateTimeFormat construction is expensive; memoize per locale so the
  // axis re-render only reuses the formatter instead of re-parsing options.
  return useMemo(() => {
    const formatter = new Intl.DateTimeFormat(locale, {
      month: 'short',
      day: 'numeric',
    })
    return (value: string | number): string => {
      const date = parseDayLabel(value)
      if (!date) return String(value)
      return formatter.format(date)
    }
  }, [locale])
}

/** Hook returning a locale-aware "Aug 21, 2026" formatter for tooltip headers. */
export function useDateTooltipFormatter(): (value: string | number) => string {
  const { i18n } = useTranslation()
  const locale = toBcp47(i18n.language || 'en')
  return useMemo(() => {
    const formatter = new Intl.DateTimeFormat(locale, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
    })
    return (value: string | number): string => {
      const date = parseDayLabel(value)
      if (!date) return String(value)
      return formatter.format(date)
    }
  }, [locale])
}
