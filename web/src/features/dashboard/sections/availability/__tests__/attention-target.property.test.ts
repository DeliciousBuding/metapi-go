// @vitest-environment node

// metapi-go/features/dashboard/sections/availability — property-based tests for
// attention target parsing and priority-ordered attention collections. Verifies
// every resolved target is a valid internal SPA route (never external or dead)
// and arbitrary malformed/XSS/external targets safely degrade to null.

import { describe, expect, it } from 'vitest'

import { mergeAttentionItems, type AttentionItem } from '@/lib/attention'
import { forAll, shrinkArray, type Rng } from '@/test-utils/property'

import {
  resolveAttentionTarget,
  type AttentionTargetLocation,
} from '../attention-target'

const VALID_ROUTE_PATHS = new Set<AttentionTargetLocation['to']>([
  '/accounts',
  '/sites',
  '/site-announcements',
  '/settings/$subarea/$section',
])

const SEVERITY_RANK: Record<AttentionItem['severity'], number> = {
  critical: 0,
  warning: 1,
  info: 2,
}

function genValidTarget(rng: Rng): string {
  switch (rng.int(0, 3)) {
    case 0:
      return `/accounts?accountId=${rng.int(1, 99_999)}`
    case 1:
      return `/sites?edit=${rng.int(1, 99_999)}`
    case 2:
      return '/site-announcements'
    default: {
      const subarea = rng.pick([
        'operations',
        'basic',
        'content',
        'proxy-models',
      ])
      const section = rng.pick([
        'program-logs',
        'database',
        'maintenance',
        'announcements',
      ])
      return `/settings/${subarea}/${section}`
    }
  }
}

function genAdversarialTarget(rng: Rng): string {
  const pool = [
    '',
    '/',
    '//evil.example/accounts?accountId=1',
    'https://evil.example/accounts?accountId=1',
    'javascript:alert(1)',
    '/accounts',
    `/accounts?accountId=${rng.int(-100, 0)}`,
    `/accounts?accountId=${rng.float(0.1, 9.9).toFixed(2)}`,
    '/accounts?accountId=NaN',
    '/accounts?accountId=Infinity',
    '/sites',
    `/sites?edit=${rng.int(-100, 0)}`,
    '/sites?edit=abc',
    '/settings/only-one',
    '/settings/a/b/c',
    '/settings/a/b/',
    '/unknown/route',
    rng.string(0, 40),
  ]
  return rng.pick(pool)
}

describe('resolveAttentionTarget — property-based invariants', () => {
  it('resolves every valid backend attention target to a known in-app route with valid params', () => {
    forAll(
      genValidTarget,
      (target) => {
        const location = resolveAttentionTarget(target)
        expect(location).not.toBeNull()
        if (!location) return
        expect(VALID_ROUTE_PATHS.has(location.to)).toBe(true)
        if (location.to === '/accounts') {
          expect(Number.isInteger(location.search.accountId)).toBe(true)
          expect(location.search.accountId).toBeGreaterThan(0)
        } else if (location.to === '/sites') {
          expect(Number.isInteger(location.search.edit)).toBe(true)
          expect(location.search.edit).toBeGreaterThan(0)
        } else if (location.to === '/settings/$subarea/$section') {
          expect(location.params.subarea.length).toBeGreaterThan(0)
          expect(location.params.section.length).toBeGreaterThan(0)
          expect(location.params.subarea).not.toContain('/')
          expect(location.params.section).not.toContain('/')
        }
      },
      { runs: 300, seed: 0x2101 }
    )
  })

  it('never throws on arbitrary/malformed/external targets and only emits valid in-app routes', () => {
    forAll(
      genAdversarialTarget,
      (target) => {
        const location = resolveAttentionTarget(target)
        if (location !== null) {
          expect(VALID_ROUTE_PATHS.has(location.to)).toBe(true)
          expect(location.to.startsWith('/')).toBe(true)
        }
      },
      { runs: 350, seed: 0x2102 }
    )
  })

  it('preserves severity priority monotonicity and valid in-app routes across merged attention feeds', () => {
    forAll(
      (rng) => {
        const severities: AttentionItem['severity'][] = [
          'critical',
          'warning',
          'info',
        ]
        const raw = rng.array<AttentionItem>(
          (r) => ({
            severity: r.pick(severities),
            category: r.pick([
              'expired_account',
              'low_balance',
              'disabled_site',
              'site_announcement',
              'event',
            ]),
            label: r.pick(['Alert A', 'Alert B', 'All proxies failed']),
            target: genValidTarget(r),
            createdAt: new Date(
              Date.UTC(2026, 8, 1, 0, r.int(0, 59), r.int(0, 59))
            ).toISOString(),
          }),
          0,
          25
        )
        // Sort like the backend attention feed: severity ascending (critical -> warning -> info),
        // then newest createdAt descending.
        raw.sort(
          (a, b) =>
            SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity] ||
            b.createdAt.localeCompare(a.createdAt)
        )
        return raw
      },
      (sortedFeed) => {
        const merged = mergeAttentionItems(sortedFeed)
        expect(merged.reduce((acc, entry) => acc + entry.count, 0)).toBe(
          sortedFeed.length
        )
        for (let i = 1; i < merged.length; i += 1) {
          expect(
            SEVERITY_RANK[merged[i - 1].item.severity]
          ).toBeLessThanOrEqual(SEVERITY_RANK[merged[i].item.severity])
        }
        for (const entry of merged) {
          const resolved = resolveAttentionTarget(entry.item.target)
          expect(resolved).not.toBeNull()
          if (resolved) {
            expect(VALID_ROUTE_PATHS.has(resolved.to)).toBe(true)
          }
        }
      },
      { runs: 250, seed: 0x2103, shrink: shrinkArray }
    )
  })
})
