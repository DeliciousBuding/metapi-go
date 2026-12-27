// @vitest-environment node

// metapi-go/src/__tests__ — property-based round-trip and adversarial fuzz
// tests for URL/table search-state encoding and decoding across:
//   - lib/helpers/searchParams (sorting + string-list wire codecs)
//   - components/data-table (encodeSorting)
//   - features/proxy-logs (proxyLogsSearchSchema, readProxyLogsSearch/buildProxyLogsHref,
//     readGatewayRequestsSearch/buildGatewayRequestsHref)
//   - features/token-routes (routesSearchSchema, readTokenRoutesSearch/buildTokenRoutesHref)
//   - features/channels (channelsSearchSchema)
//   - features/checkin (checkinSearchSchema)

import { describe, expect, it } from 'vitest'

import { encodeSorting } from '@/components/data-table'
import { channelsSearchSchema } from '@/features/channels/lib/channels-schema'
import { checkinSearchSchema } from '@/features/checkin/lib/checkin-schema'
import {
  buildGatewayRequestsHref,
  readGatewayRequestsSearch,
} from '@/features/proxy-logs/components/gateway-request-search'
import {
  buildProxyLogsHref,
  readProxyLogsSearch,
} from '@/features/proxy-logs/components/use-proxy-logs-url-state'
import { proxyLogsSearchSchema } from '@/features/proxy-logs/lib/proxy-logs-schema'
import {
  buildTokenRoutesHref,
  readTokenRoutesSearch,
} from '@/features/token-routes/components/use-token-routes-url-state'
import { routesSearchSchema } from '@/features/token-routes/lib/routes-schema'
import {
  encodeSortingParam,
  encodeStringListParam,
  parseSortingParam,
  parseStringListParam,
  type SortingItem,
} from '@/lib/helpers/searchParams'
import { forAll, shrinkArray, type Rng } from '@/test-utils/property'

const ADVERSARIAL_STRINGS = [
  '',
  ' ',
  '[]',
  'null',
  'undefined',
  'NaN',
  'Infinity',
  '-1',
  '0',
  '999999',
  '1.5',
  '<script>alert(1)</script>',
  'javascript:alert(1)',
  '\u0000\u0007\u001b[31m',
  'a,b,c',
  '[{"id":"name","desc":true}]',
  '[{"id":123,"desc":"nope"}]',
  '[broken-json',
  'a:desc,b:asc,c:bogus',
  ':::,,,',
  '中文查询?&=+%#',
] as const

function genRawQueryValue(rng: Rng): unknown {
  switch (rng.int(0, 7)) {
    case 0:
      return rng.pick(ADVERSARIAL_STRINGS)
    case 1:
      return rng.int(-500, 500)
    case 2:
      return rng.float(-100, 300)
    case 3:
      return rng.bool()
    case 4:
      return null
    case 5:
      return undefined
    case 6:
      return rng.array((r) => r.pick(ADVERSARIAL_STRINGS), 0, 3)
    default:
      return rng.string(0, 24)
  }
}

function genRawSearchString(rng: Rng, keys: readonly string[]): string {
  const params = new URLSearchParams()
  const count = rng.int(0, 10)
  for (let i = 0; i < count; i += 1) {
    const key = rng.bool(0.85) ? rng.pick(keys) : rng.string(1, 8)
    const kind = rng.int(0, 2)
    let raw: string
    if (kind === 0) {
      raw = rng.pick(ADVERSARIAL_STRINGS)
    } else if (kind === 1) {
      raw = String(rng.int(-20, 250))
    } else {
      raw = rng.string(0, 20)
    }
    params.append(key, raw)
  }
  const s = params.toString()
  if (rng.bool() && s) {
    return `?${s}`
  }
  return s
}

function queryPartOf(href: string): string {
  const idx = href.indexOf('?')
  return idx === -1 ? '' : href.slice(idx)
}

describe('URL & table search-state — property-based round-trip and resilience invariants', () => {
  it('sorting codec satisfies parse(encode(items)) == items and parse(encode(parse(raw))) == parse(raw)', () => {
    const columnIds = [
      'name',
      'createdAt',
      'latency',
      'status',
      'site_id',
    ] as const
    forAll(
      (rng) =>
        rng.array<SortingItem>(
          (r) => ({ id: r.pick(columnIds), desc: r.bool() }),
          0,
          6
        ),
      (items) => {
        const encoded = encodeSortingParam(items)
        expect(parseSortingParam(encoded)).toEqual(items)
        expect(parseSortingParam(encodeSorting(items))).toEqual(items)
        expect(encodeSortingParam(encoded)).toBe(encoded)
      },
      { runs: 300, seed: 0x3001, shrink: shrinkArray }
    )

    // Idempotence over arbitrary raw inputs (CSV, JSON, garbage)
    forAll(
      (rng) =>
        rng.bool(0.5) ? rng.pick(ADVERSARIAL_STRINGS) : rng.string(0, 30),
      (raw) => {
        const first = parseSortingParam(raw)
        const encoded = encodeSortingParam(first)
        const second = parseSortingParam(encoded)
        expect(second).toEqual(first)
      },
      { runs: 300, seed: 0x3002 }
    )
  })

  it('string-list codec satisfies idempotent round-trip parse(encode(parse(raw))) == parse(raw)', () => {
    forAll(
      (rng) =>
        rng.bool(0.5) ? rng.pick(ADVERSARIAL_STRINGS) : rng.string(0, 30),
      (raw) => {
        const first = parseStringListParam(raw)
        const encoded = encodeStringListParam(first)
        const second = parseStringListParam(encoded)
        expect(second).toEqual(first)
        expect(encodeStringListParam(encoded)).toBe(encoded)
      },
      { runs: 300, seed: 0x3003 }
    )
  })

  it('proxy-logs URL state satisfies parse(serialize(parse(raw))) == parse(raw) and degrades malformed queries safely', () => {
    const keys = [
      'view',
      'q',
      'page',
      'pageSize',
      'status',
      'siteId',
      'channelId',
      'downstreamKeyId',
      'client',
      'from',
      'to',
      'latencyMin',
      'latencyMax',
      'sort',
    ] as const

    forAll(
      (rng) => genRawSearchString(rng, keys),
      (rawSearch) => {
        const parsed = readProxyLogsSearch(rawSearch)
        expect(parsed.pageIndex).toBeGreaterThanOrEqual(0)
        expect(parsed.pageSize).toBeGreaterThanOrEqual(1)
        expect(parsed.pageSize).toBeLessThanOrEqual(200)
        expect(['all', 'success', 'failed']).toContain(parsed.filters.status)

        const href = buildProxyLogsHref({}, rawSearch)
        expect(href.startsWith('/proxy-logs')).toBe(true)
        const reparsed = readProxyLogsSearch(queryPartOf(href))
        expect(reparsed).toEqual(parsed)
      },
      { runs: 350, seed: 0x3004 }
    )
  })

  it('gateway-requests URL state satisfies parse(serialize(parse(raw))) == parse(raw) on both /proxy-logs and /audit-logs', () => {
    const keys = [
      'q',
      'page',
      'pageSize',
      'requestStatus',
      'downstreamKeyId',
      'from',
      'to',
      'requestId',
    ] as const

    for (const basePath of ['/proxy-logs', '/audit-logs'] as const) {
      forAll(
        (rng) => genRawSearchString(rng, keys),
        (rawSearch) => {
          const parsed = readGatewayRequestsSearch(rawSearch)
          expect(parsed.pageIndex).toBeGreaterThanOrEqual(0)
          expect(parsed.pageSize).toBeGreaterThanOrEqual(1)
          expect(parsed.pageSize).toBeLessThanOrEqual(200)

          const href = buildGatewayRequestsHref({}, rawSearch, basePath)
          expect(href.startsWith(basePath)).toBe(true)
          const reparsed = readGatewayRequestsSearch(queryPartOf(href))
          expect(reparsed).toEqual(parsed)
        },
        { runs: 250, seed: 0x3005 }
      )
    }
  })

  it('keeps client IP only alongside a valid key, without downgrading a broken key link', () => {
    const ip = '192.0.2.9'
    const read = (suffix: string) =>
      readTokenRoutesSearch('?workspaceClientIp=' + ip + suffix).filters
    expect(read('').workspaceClientIp).toBe('')
    expect(read('&workspaceKeyId=broken')).toMatchObject({
      workspaceKeyId: 'invalid',
      workspaceClientIp: '',
    })
    expect(read('&workspaceKeyId=42')).toMatchObject({
      workspaceKeyId: '42',
      workspaceClientIp: ip,
    })
  })

  it('token-routes URL state satisfies round-trip idempotence (dropping one-shot routeId) and bounds invariants', () => {
    const keys = [
      'q',
      'enabled',
      'accountId',
      'tokenId',
      'siteId',
      'routeId',
      'edit',
      'workspaceModel',
      'workspaceEndpoint',
      'workspaceKeyId',
      'workspaceClientIp',
      'page',
      'pageSize',
    ] as const

    forAll(
      (rng) => genRawSearchString(rng, keys),
      (rawSearch) => {
        const parsed = readTokenRoutesSearch(rawSearch)
        expect(parsed.pageIndex).toBeGreaterThanOrEqual(0)
        expect(parsed.pageSize).toBeGreaterThanOrEqual(1)
        expect(parsed.pageSize).toBeLessThanOrEqual(200)

        const href = buildTokenRoutesHref({}, rawSearch)
        expect(href.startsWith('/token-routes')).toBe(true)
        const reparsed = readTokenRoutesSearch(queryPartOf(href))
        // `routeId` is a one-shot drilldown intentionally not re-serialized.
        expect(reparsed).toEqual({
          ...parsed,
          filters: { ...parsed.filters, routeId: '' },
        })
        // Second round-trip is strictly fixed-point.
        const href2 = buildTokenRoutesHref({}, queryPartOf(href))
        expect(readTokenRoutesSearch(queryPartOf(href2))).toEqual(reparsed)
      },
      { runs: 350, seed: 0x3006 }
    )
  })

  it('route Zod search schemas never throw on arbitrary router-parsed adversarial objects', () => {
    const schemas = [
      { name: 'proxyLogsSearchSchema', schema: proxyLogsSearchSchema },
      { name: 'routesSearchSchema', schema: routesSearchSchema },
      { name: 'channelsSearchSchema', schema: channelsSearchSchema },
      { name: 'checkinSearchSchema', schema: checkinSearchSchema },
    ] as const

    const candidateKeys = [
      'view',
      'requestStatus',
      'requestId',
      'q',
      'page',
      'pageSize',
      'sort',
      'status',
      'reason',
      'site',
      'siteId',
      'channelId',
      'downstreamKeyId',
      'accountId',
      'tokenId',
      'routeId',
      'edit',
      'enabled',
      'client',
      'from',
      'to',
      'latencyMin',
      'latencyMax',
      'workspaceModel',
      'workspaceEndpoint',
      'workspaceKeyId',
      'workspaceClientIp',
      'unknownExtra',
    ] as const

    forAll(
      (rng) => {
        const obj: Record<string, unknown> = {}
        const fieldCount = rng.int(0, 12)
        for (let i = 0; i < fieldCount; i += 1) {
          obj[rng.pick(candidateKeys)] = genRawQueryValue(rng)
        }
        return obj
      },
      (rawInput) => {
        for (const { schema } of schemas) {
          const parsed = schema.parse(rawInput)
          expect(parsed.pageSize).toBeGreaterThanOrEqual(1)
          expect(parsed.pageSize).toBeLessThanOrEqual(200)
          expect(parsed.page).toBeGreaterThanOrEqual(0)
        }
      },
      { runs: 300, seed: 0x3007 }
    )
  })
})
