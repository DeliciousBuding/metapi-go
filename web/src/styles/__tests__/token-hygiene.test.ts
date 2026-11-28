// metapi-go design-token hygiene gate.
// Locks in the token-first contract: status colors must resolve through
// semantic tokens (--success/--warning/--destructive/--info), fallback
// avatars must reference tokens that actually exist, and theme.css must
// define the overlay/shadow tokens consumed by primitives.

import { readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const WEB_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../../..')
const SRC = join(WEB_ROOT, 'src')

function walk(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) {
      if (entry === 'node_modules' || entry === '__tests__') continue
      out.push(...walk(full))
    } else if (/\.(ts|tsx)$/.test(entry) && !/\.test\./.test(entry)) {
      out.push(full)
    }
  }
  return out
}

const allSource = walk(SRC).map((file) => ({
  file,
  text: readFileSync(file, 'utf8'),
}))

const read = (path: string) => readFileSync(join(WEB_ROOT, path), 'utf8')

describe('design-token hygiene', () => {
  it('status colors resolve through semantic tokens, not Tailwind palette', () => {
    const offenders = allSource
      .filter(({ text }) =>
        /bg-emerald-|text-emerald-|bg-red-500|bg-amber-500|bg-blue-500|text-red-500|text-amber-500/.test(
          text
        )
      )
      .map(({ file }) => file.slice(SRC.length + 1))
    expect(offenders).toEqual([])
  })

  it('fallback/avatar colors reference tokens that exist', () => {
    const text = allSource.map(({ text }) => text).join('\n')
    expect(text).not.toMatch(/var\(--color-on-primary\)/)
    expect(text).not.toMatch(/--color-chart-[67]/)
    expect(text).not.toMatch(/--color-stat-(orange|cyan)-ink/)
  })

  it('theme.css defines the overlay and card-hover tokens consumed by primitives', () => {
    const theme = read('src/styles/theme.css')
    expect(theme).toContain('--color-overlay: var(--overlay)')
    expect(theme).toContain('--overlay:')
    expect(theme).toContain('--shadow-card-hover:')
    // no dead overview-accent tokens
    expect(theme).not.toContain('overview-accent')
  })

  it('cards do not lift on hover and opt into hover elevation only when interactive', () => {
    const css = read('src/styles/index.css')
    expect(css).not.toMatch(/data-slot='card'.*translateY\(-1px\)/s)
    expect(css).toContain(
      "[data-slot='card'][data-card-interactive='true']:hover"
    )
    expect(css).toContain('var(--shadow-card-hover)')
    // Active button feedback belongs solely to ui/button.tsx (no global scale).
    expect(css).not.toMatch(/button:not\(:disabled\):active[\s\S]*?scale\(/)
  })

  it('theme.css declares explicit color-scheme for light, light-only and dark modes', () => {
    const theme = read('src/styles/theme.css')
    expect(theme).toMatch(/:root\s*\{[^}]*color-scheme:\s*light;/)
    expect(theme).toMatch(/:root\.light\s*\{[^}]*color-scheme:\s*light only;/)
    expect(theme).toMatch(/\.dark\s*\{[^}]*color-scheme:\s*dark;/)
  })

  it('theme.css includes CJK fallbacks in --font-mono before generic monospace', () => {
    const theme = read('src/styles/theme.css')
    const monoMatch = theme.match(/--font-mono:\s*([^;]+);/)
    expect(monoMatch).not.toBeNull()
    const monoStack = monoMatch?.[1] ?? ''
    expect(monoStack).toContain("'PingFang SC'")
    expect(monoStack).toContain("'Microsoft YaHei UI'")
    expect(monoStack.indexOf("'Microsoft YaHei UI'")).toBeLessThan(
      monoStack.lastIndexOf('monospace')
    )
  })

  it('badge.tsx gives every soft semantic variant a symmetric border', () => {
    const badge = read('src/components/ui/badge.tsx')
    expect(badge).toContain('border-destructive/40')
    expect(badge).toContain('border-warning/40')
    expect(badge).toContain('border-success/40')
    expect(badge).toContain('border-info/40')
  })

  it('prevents bare text-warning on text containers (WCAG AA requires text-warning-soft-fg)', () => {
    // Non-text icons/markers clear WCAG 1.4.11 (3:1) with --warning, while
    // readable copy must use text-warning-soft-fg (pinned ≥ 4.5:1 by
    // contrast-gate.test.ts). Keep temporary exclusions explicit and tight.
    const ICON_OR_EXEMPT_FILES = new Set([
      'components/common/soft-tone-badge.tsx',
      'components/layout/layout-error-boundary.tsx',
      'features/import/components/import-identify-step.tsx',
      'features/oauth/components/oauth-status-columns.tsx',
      'features/settings/sections/operations/components/database-migration-section.tsx',
      'features/token-routes/components/route-channel-row.tsx',
      // Owned by parallel UI Mission 2; remove once migrated.
      'features/proxy-logs/components/gateway-request-attempts.tsx',
    ])
    const BARE_TEXT_WARNING_RE = /\btext-warning(?![-\w/])/
    const offenders = allSource
      .filter(({ file }) => {
        const rel = file.slice(SRC.length + 1).replaceAll('\\', '/')
        return !ICON_OR_EXEMPT_FILES.has(rel)
      })
      .filter(({ text }) => BARE_TEXT_WARNING_RE.test(text))
      .map(({ file }) => file.slice(SRC.length + 1).replaceAll('\\', '/'))
    expect(offenders).toEqual([])
  })

  it('theme.css defines destructive-soft-fg in both themes (contrast fixes)', () => {
    const theme = read('src/styles/theme.css')
    expect(theme).toContain(
      '--color-destructive-soft-fg: var(--destructive-soft-fg)'
    )
    // Light ships a standalone darker ink (aliasing --destructive only
    // reached ~4.0:1 on the destructive/10 tint); dark keeps the lighter
    // readable value so soft-destructive text clears AA on dark surfaces.
    // Pinned by contrast-gate.test.ts; see a11y-checklist.md §4/§7.
    expect(theme).toMatch(/--destructive-soft-fg: oklch\(0\.495 0\.15 24\)/)
    expect(theme).toMatch(/--destructive-soft-fg: oklch\(0\.74 0\.13 24\)/)
  })
})
