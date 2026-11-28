// metapi-go/i18n — Intl / locale formatting contract gate.
// Locks in two invariants across product source:
//   1. Number & date formatting goes through `@/lib/format` (`formatInt`,
//      `formatNumber`, `formatDateTime`, etc.), never ad-hoc `.toLocaleString()`
//      calls that silently ignore the active i18next language.
//   2. Any direct `Intl.*` constructor or `.toLocaleString(...)` call never
//      passes raw `i18n.language` / `i18n.resolvedLanguage` without `toBcp47()`
//      (`zhCN` throws RangeError in Intl APIs).

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const WEB_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../../..')
const SRC = join(WEB_ROOT, 'src')

const RAW_TO_LOCALE_STRING_RE = /\.toLocaleString\s*\(/
const RAW_I18N_LANGUAGE_IN_INTL_RE =
  /(?:new\s+Intl\.(?:NumberFormat|DateTimeFormat|RelativeTimeFormat)\s*\(\s*i18n\.(?:resolvedLanguage|language)\b|\.toLocaleString\s*\(\s*i18n\.(?:resolvedLanguage|language)\b)/

/**
 * Files allowed to call `.toLocaleString()` directly:
 * - `lib/format.ts` is the single formatting owner.
 * - The two `dashboard/` files below are owned by parallel UI Mission 2 and
 *   should be removed from this list once migrated.
 */
const TO_LOCALE_STRING_ALLOWLIST = new Set([
  'lib/format.ts',
  'features/dashboard/components/distribution-charts.tsx',
  'features/dashboard/sections/models/models-section.tsx',
])

function walkSources(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) {
      if (entry === 'node_modules' || entry === '__tests__') continue
      out.push(...walkSources(full))
    } else if (/\.(ts|tsx)$/.test(entry) && !/\.(test|spec)\./.test(entry)) {
      out.push(full)
    }
  }
  return out
}

function scanIntlViolations(files: Array<{ rel: string; text: string }>): {
  rawToLocaleString: string[]
  rawI18nLanguageInIntl: string[]
} {
  const rawToLocaleString: string[] = []
  const rawI18nLanguageInIntl: string[] = []

  for (const { rel, text } of files) {
    if (
      !TO_LOCALE_STRING_ALLOWLIST.has(rel) &&
      RAW_TO_LOCALE_STRING_RE.test(text)
    ) {
      rawToLocaleString.push(rel)
    }
    if (RAW_I18N_LANGUAGE_IN_INTL_RE.test(text)) {
      rawI18nLanguageInIntl.push(rel)
    }
  }

  return { rawToLocaleString, rawI18nLanguageInIntl }
}

const allProductSources = walkSources(SRC).map((file) => ({
  rel: file.slice(SRC.length + 1).replaceAll('\\', '/'),
  text: readFileSync(file, 'utf8'),
}))

describe('intl format contract', () => {
  it('scans a non-empty product source tree and enforces @/lib/format usage', () => {
    expect(allProductSources.length).toBeGreaterThan(50)
    const { rawToLocaleString, rawI18nLanguageInIntl } =
      scanIntlViolations(allProductSources)
    expect(rawToLocaleString).toEqual([])
    expect(rawI18nLanguageInIntl).toEqual([])
  })

  it('rejects raw toLocaleString() and raw i18n.language passed to Intl APIs (negative fixture)', () => {
    const badSamples = [
      {
        rel: 'features/example/raw-number.tsx',
        text: 'export const x = (n: number) => n.toLocaleString()',
      },
      {
        rel: 'features/example/raw-date.tsx',
        text: 'export const d = (iso: string) => new Date(iso).toLocaleString()',
      },
      {
        rel: 'features/example/raw-intl-number.tsx',
        text: 'export const f = (i18n: { language: string }) => new Intl.NumberFormat(i18n.language).format(1)',
      },
      {
        rel: 'features/example/raw-intl-locale-string.tsx',
        text: 'export const g = (n: number, i18n: { language: string }) => n.toLocaleString(i18n.language)',
      },
      {
        rel: 'features/example/good-file.tsx',
        text: "import { formatInt } from '@/lib/format'\nexport const ok = (n: number, locale: string) => formatInt(n, locale)",
      },
    ]

    const result = scanIntlViolations(badSamples)
    expect(result.rawToLocaleString).toEqual([
      'features/example/raw-number.tsx',
      'features/example/raw-date.tsx',
      'features/example/raw-intl-locale-string.tsx',
    ])
    expect(result.rawI18nLanguageInIntl).toEqual([
      'features/example/raw-intl-number.tsx',
      'features/example/raw-intl-locale-string.tsx',
    ])
  })
})
