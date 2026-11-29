// Behavior tests for the heatmap time-axis tick row (issue: heatmap had no
// visible time-axis ticks — headers were 14px cells with title only). With
// N buckets the axis labels every ceil(N/6)-th track at 15px stride so ticks
// never collide; exact UTC hover metadata must survive on the cells.
//
// Live-verified against 127.0.0.1:4120 (see wave7-fix-l7b evidence).

import '@testing-library/jest-dom/vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import '@/i18n/config'

import type { UsageHeatmapCell } from '../../../types'
import { OverviewSection } from '../overview-section'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    search,
    children,
    ...rest
  }: {
    to: string
    search?: Record<string, string | number | undefined>
    children?: ReactNode
    'aria-label'?: string
    className?: string
  }) => {
    const query = search
      ? new URLSearchParams(
          Object.entries(search)
            .filter(([, value]) => value !== undefined)
            .map(([key, value]) => [key, String(value)])
        ).toString()
      : ''
    return (
      <a href={query ? `${to}?${query}` : to} {...rest}>
        {children}
      </a>
    )
  },
}))

function makeCells(hours: number[]): UsageHeatmapCell[] {
  const cells: UsageHeatmapCell[] = []
  for (const h of hours) {
    for (const k of [1, 2, 3]) {
      cells.push({
        bucket: `2026-08-23T${String(h).padStart(2, '0')}:00:00Z`,
        key: String(k),
        label: `site-${k}`,
        calls: h * 3 + k,
        tokens: 0,
        spend: 0,
      })
    }
  }
  return cells
}

function makeHeatmapData(hours: number[]) {
  return {
    dimension: 'site' as const,
    days: 30,
    since: '2026-07-25T00:00:00Z',
    source: 'seed',
    cellLimit: 200,
    count: hours.length * 3,
    cells: makeCells(hours),
  }
}

vi.mock('../../../api', () => ({
  useSlowRequests: () => ({
    data: { items: [] },
    isLoading: false,
    isFetching: false,
    isError: false,
    refetch: vi.fn(),
  }),
  useUsageHeatmap: vi.fn(),
}))

import { useUsageHeatmap } from '../../../api'

const mockedHeatmap = vi.mocked(useUsageHeatmap)

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

describe('OverviewSection heatmap time axis', () => {
  it('renders visible HH:00 ticks over a 6-bucket span, spaced without collision', () => {
    mockedHeatmap.mockReturnValue({
      data: makeHeatmapData([5, 6, 7, 8, 9, 10]),
      isLoading: false,
      isFetching: false,
      isError: false,
      refetch: vi.fn(),
    } as never)
    render(<OverviewSection />)

    // tickEvery = max(3, ceil(6/6)) = 3 → ticks at tracks 0, 3
    const tick05 = screen.getByText('05:00')
    const tick08 = screen.getByText('08:00')
    expect(tick05).toBeInTheDocument()
    expect(tick08).toBeInTheDocument()
    // unlabeled tracks must not leak to the axis row
    expect(screen.queryByText('06:00')).not.toBeInTheDocument()
    expect(screen.queryByText('07:00')).not.toBeInTheDocument()
    expect(screen.queryByText('09:00')).not.toBeInTheDocument()
    expect(screen.queryByText('10:00')).not.toBeInTheDocument()
  })

  it('keeps the exact UTC bucket title on the hover-only cells', () => {
    mockedHeatmap.mockReturnValue({
      data: makeHeatmapData([5, 6, 7, 8, 9, 10]),
      isLoading: false,
      isFetching: false,
      isError: false,
      refetch: vi.fn(),
    } as never)
    const { container } = render(<OverviewSection />)

    const headers = container.querySelectorAll('[aria-label]')
    const bucketHeader = [...headers].find((el) =>
      el.getAttribute('aria-label')?.includes('UTC')
    )
    expect(bucketHeader).not.toBeNull()
    expect(bucketHeader?.getAttribute('aria-label')).toContain(
      '08-23 05:00 UTC'
    )
  })

  it('renders at least one tick when the seed holds a single non-empty bucket', () => {
    mockedHeatmap.mockReturnValue({
      data: makeHeatmapData([5]),
      isLoading: false,
      isFetching: false,
      isError: false,
      refetch: vi.fn(),
    } as never)
    render(<OverviewSection />)

    expect(screen.getByText('05:00')).toBeInTheDocument()
  })

  it('resolves row label even when bucket[0] has no call for that key, switches site/model dimension, and links cells to /proxy-logs', () => {
    mockedHeatmap.mockReturnValue({
      data: {
        dimension: 'site',
        days: 7,
        since: '2026-08-16T00:00:00Z',
        source: 'seed',
        cellLimit: 200,
        count: 2,
        cells: [
          {
            bucket: '2026-08-23T05:00:00Z',
            key: '1',
            label: 'Alpha Site',
            calls: 5,
            tokens: 100,
            spend: 0.1,
          },
          {
            // No entry for key '2' at buckets[0] (05:00) — only at 06:00!
            bucket: '2026-08-23T06:00:00Z',
            key: '2',
            label: 'Beta Site',
            calls: 9,
            tokens: 200,
            spend: 0.2,
          },
        ],
      },
      isLoading: false,
      isFetching: false,
      isError: false,
      refetch: vi.fn(),
    } as never)

    render(<OverviewSection />)

    // Row label resolves to 'Beta Site', never falls back to raw '2'
    expect(screen.getByText('Beta Site')).toBeInTheDocument()
    const cellLink = screen.getByRole('link', {
      name: /Beta Site · 08-23 06:00 UTC · 9/,
    })
    expect(cellLink).toHaveAttribute(
      'href',
      '/proxy-logs?view=attempts&siteId=2&from=2026-08-23T06%3A00%3A00.000Z&to=2026-08-23T07%3A00%3A00.000Z'
    )

    // Switch dimension to Models
    fireEvent.click(screen.getByRole('button', { name: 'Models' }))
    expect(mockedHeatmap).toHaveBeenLastCalledWith({
      days: 7,
      dimension: 'model',
    })
  })
})
