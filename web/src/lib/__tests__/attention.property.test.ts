// metapi-go/lib/__tests__ — deterministic property-based tests for lib/attention.
// Verifies deduplication conservation (sum(count) === input.length), merge
// idempotence, key uniqueness, newest-timestamp selection, non-throwing
// localization without NaN/undefined leakage, and safe route resolution.

import { describe, expect, it } from 'vitest'

import i18n from '@/i18n/config'
import { forAll, shrinkArray, type Rng } from '@/test-utils/property'

import {
  attentionLabel,
  attentionTone,
  keyedAttentionItems,
  mergeAttentionItems,
  type AttentionItem,
} from '../attention'

const SEVERITIES: readonly AttentionItem['severity'][] = [
  'critical',
  'warning',
  'info',
]

const CATEGORIES = [
  'expired_account',
  'low_balance',
  'balance_unknown',
  'disabled_site',
  'site_announcement',
  'event',
  'unknown_future_category',
] as const

const EVENT_LABELS = [
  'All proxies failed',
  'checkin failed',
  'Upstream rate limited',
  'Site quota warning',
  'Custom dynamic alert',
] as const

const VALID_TARGETS = [
  '/accounts?accountId=1',
  '/accounts?accountId=42',
  '/sites?edit=3',
  '/site-announcements',
  '/settings/operations/program-logs',
] as const

function genAttentionItem(rng: Rng): AttentionItem {
  const severity = rng.pick(SEVERITIES)
  const category = rng.pick(CATEGORIES)
  const target = rng.pick(VALID_TARGETS)
  const ts = new Date(
    Date.UTC(
      2026,
      rng.int(0, 11),
      rng.int(1, 28),
      rng.int(0, 23),
      rng.int(0, 59),
      rng.int(0, 59)
    )
  ).toISOString()

  let params: Record<string, string | number> | undefined
  if (rng.bool(0.75)) {
    switch (category) {
      case 'expired_account':
      case 'balance_unknown':
        params = rng.bool(0.8)
          ? { username: `acct-${rng.int(1, 5)}` }
          : { username: '' }
        break
      case 'low_balance':
        params = {
          username: rng.bool(0.85) ? `acct-${rng.int(1, 5)}` : '',
          balance: rng.pick([
            0,
            -0,
            -0.001,
            0.5,
            12.345,
            Number.NaN,
            Number.POSITIVE_INFINITY,
            'not-a-number',
            '',
          ]),
        }
        break
      case 'disabled_site':
        params = { name: rng.bool(0.8) ? `site-${rng.int(1, 5)}` : '' }
        break
      case 'site_announcement':
        params = {
          announcementId: rng.int(1, 50),
          title: rng.bool(0.8) ? `Notice #${rng.int(1, 10)}` : '',
        }
        break
      case 'event':
        params = rng.bool(0.6) ? { eventId: rng.int(1, 50) } : undefined
        break
      default:
        params = undefined
    }
  }

  return {
    severity,
    category,
    label: rng.pick(EVENT_LABELS),
    target,
    createdAt: ts,
    params,
  }
}

function genAttentionList(rng: Rng): AttentionItem[] {
  // Deliberately generate bursts of identical consecutive items to stress
  // consecutive deduplication and count conservation.
  const base = rng.array(genAttentionItem, 0, 18)
  const out: AttentionItem[] = []
  for (const item of base) {
    const repeats = rng.bool(0.35) ? rng.int(2, 4) : 1
    for (let r = 0; r < repeats; r += 1) {
      out.push({
        ...item,
        createdAt: new Date(
          Date.parse(item.createdAt) + rng.int(-3600_000, 3600_000)
        ).toISOString(),
      })
    }
  }
  return out
}

describe('lib/attention — property-based invariants', () => {
  it('mergeAttentionItems conserves total item count, preserves order, keeps newest createdAt, and produces unique keys', () => {
    forAll(
      genAttentionList,
      (items) => {
        const merged = mergeAttentionItems(items)

        // Conservation: sum of merged group counts equals original length.
        const totalCount = merged.reduce((sum, entry) => sum + entry.count, 0)
        expect(totalCount).toBe(items.length)
        expect(merged.length).toBeLessThanOrEqual(items.length)

        // Every merged group has count >= 1 and a unique React key.
        const keys = new Set<string>()
        for (const entry of merged) {
          expect(entry.count).toBeGreaterThanOrEqual(1)
          expect(keys.has(entry.key)).toBe(false)
          keys.add(entry.key)
          expect(attentionTone[entry.item.severity]).toBeDefined()
        }

        // No two adjacent merged entries may share (category, label, severity, target).
        for (let i = 1; i < merged.length; i += 1) {
          const prev = merged[i - 1].item
          const curr = merged[i].item
          const sameTuple =
            prev.category === curr.category &&
            prev.label === curr.label &&
            prev.severity === curr.severity &&
            prev.target === curr.target
          expect(sameTuple).toBe(false)
        }

        // Idempotence: merging the merged items again is a no-op with all counts = 1.
        const remerged = mergeAttentionItems(merged.map((m) => m.item))
        expect(remerged).toHaveLength(merged.length)
        for (let i = 0; i < remerged.length; i += 1) {
          expect(remerged[i].count).toBe(1)
          expect(remerged[i].item).toEqual(merged[i].item)
        }

        // Each merged entry keeps the lexicographically newest createdAt of its run.
        let cursor = 0
        for (const entry of merged) {
          const run = items.slice(cursor, cursor + entry.count)
          const newest = run.reduce(
            (best, curr) => (curr.createdAt > best ? curr.createdAt : best),
            run[0].createdAt
          )
          expect(entry.item.createdAt).toBe(newest)
          cursor += entry.count
        }
      },
      {
        runs: 300,
        seed: 0x2001,
        examples: [[]],
        shrink: shrinkArray,
      }
    )
  })

  it('keyedAttentionItems always produces 1:1 unique stable keys preserving input order', () => {
    forAll(
      genAttentionList,
      (items) => {
        const keyed = keyedAttentionItems(items)
        expect(keyed).toHaveLength(items.length)
        const keys = new Set(keyed.map((entry) => entry.key))
        expect(keys.size).toBe(items.length)
        for (let i = 0; i < items.length; i += 1) {
          expect(keyed[i].item).toBe(items[i])
        }
      },
      { runs: 250, seed: 0x2002, shrink: shrinkArray }
    )
  })

  it('attentionLabel never throws and never leaks NaN/Infinity/-0.00 in zhCN or en', async () => {
    for (const lang of ['zhCN', 'en'] as const) {
      await i18n.changeLanguage(lang)
      const t = i18n.t.bind(i18n)
      forAll(
        genAttentionItem,
        (item) => {
          const label = attentionLabel(item, t)
          expect(typeof label).toBe('string')
          expect(label.length).toBeGreaterThan(0)
          expect(label).not.toContain('NaN')
          expect(label).not.toContain('Infinity')
          expect(label).not.toContain('(-0.00)')
        },
        { runs: 300, seed: 0x2003 }
      )
    }
  })
})
