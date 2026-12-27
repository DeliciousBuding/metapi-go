import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'
import { api, type OverviewReport } from '@/lib/api'

import { reportFixture } from '../../__tests__/report-fixture'
import { AttentionPanel } from '../attention-panel'
import { ModelUsagePanel } from '../model-usage-panel'
import { UpstreamHealthPanel } from '../upstream-health-panel'

vi.mock('@/lib/api', () => ({
  api: {
    getAttention: vi.fn(),
    getOverviewReport: vi.fn(),
    markEventRead: vi.fn(),
    markSiteAnnouncementRead: vi.fn(),
  },
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    search,
    children,
    ...props
  }: {
    to: string
    search?: Record<string, string>
    children: ReactNode
  }) => (
    <a {...props} href={`${to}?${new URLSearchParams(search)}`}>
      {children}
    </a>
  ),
}))
function mount(element: ReactNode) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return {
    ...render(
      <QueryClientProvider client={queryClient}>{element}</QueryClientProvider>
    ),
    queryClient,
  }
}
beforeEach(async () => {
  vi.resetAllMocks()
  await i18n.changeLanguage('en')
})
afterEach(cleanup)
describe('overview operational insights', () => {
  it('removes obsolete homepage notices after same-label rows refresh and reorder', async () => {
    const critical = {
      severity: 'critical',
      category: 'event',
      label: 'All proxies failed',
      target: '/settings/operations/program-logs',
      createdAt: '2026-10-18T00:00:00Z',
    }
    const warning = { ...critical, severity: 'warning' }
    const other = {
      ...critical,
      severity: 'info',
      label: 'Another incident',
      target: '/accounts?accountId=8',
    }
    vi.mocked(api.getAttention).mockResolvedValue({
      items: [critical, warning, other],
      total: 3,
    })
    const { queryClient } = mount(<AttentionPanel />)
    expect(await screen.findAllByRole('listitem')).toHaveLength(3)
    screen.getByRole('link', { name: 'Another incident' }).focus()
    await act(async () => {
      queryClient.setQueryData(['dashboard-attention', 20], {
        items: [other, warning],
        total: 2,
      })
    })
    await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(2))
    const rows = screen.getAllByRole('listitem')
    expect(within(rows[0]).getByRole('link')).toHaveAttribute(
      'href',
      '/accounts?accountId=8'
    )
    expect(within(rows[0]).getByRole('link')).toHaveFocus()
    expect(rows[0]).toHaveTextContent('Another incident')
    expect(rows[1]).toHaveTextContent(/warning/i)
    expect(screen.queryByText(/^critical$/i)).not.toBeInTheDocument()
  })
  it('shares one range query across panels and supports the Chinese locale alias', async () => {
    await i18n.changeLanguage('zhCN')
    vi.mocked(api.getOverviewReport).mockResolvedValue(
      reportFixture({
        siteAvailability: [
          {
            siteId: 1,
            siteName: 'Example upstream',
            totalRequests: 1200,
            successCount: 1199,
            failedCount: 1,
            averageLatencyMs: 125,
          },
        ],
        models: [
          { model: 'example-model', cost: 1.25, calls: 1200, tokens: 24000 },
        ],
      })
    )
    mount(
      <>
        <UpstreamHealthPanel />
        <ModelUsagePanel />
      </>
    )
    expect(await screen.findByText('Example upstream')).toBeInTheDocument()
    expect(await screen.findByText('example-model')).toBeInTheDocument()
    expect(screen.getByText('$1.2500')).toBeInTheDocument()
    expect(api.getOverviewReport).toHaveBeenCalledTimes(1)
  })
  it('prioritizes failures and preserves the server window in diagnostic links', async () => {
    vi.mocked(api.getOverviewReport).mockResolvedValue(
      reportFixture({
        siteAvailability: [
          {
            siteId: 1,
            siteName: 'Idle',
            totalRequests: 0,
            successCount: 0,
            failedCount: 0,
            averageLatencyMs: null,
          },
          {
            siteId: 2,
            siteName: 'Busy',
            totalRequests: 100,
            successCount: 99,
            failedCount: 1,
            averageLatencyMs: 125,
          },
          {
            siteId: 3,
            siteName: 'Failing',
            totalRequests: 10,
            successCount: 7,
            failedCount: 3,
            averageLatencyMs: 50,
          },
        ],
      })
    )
    mount(<UpstreamHealthPanel />)
    await screen.findByText('Failing')
    const rows = screen.getAllByRole('row')
    expect(
      rows
        .slice(1)
        .map((row) => within(row).getAllByRole('cell')[0].textContent)
    ).toEqual(['Failing', 'Busy', 'Idle'])
    expect(within(rows[3]).getAllByText('—')).toHaveLength(2)
    const url = new URL(
      screen
        .getByRole('link', { name: 'Failing: 3 failed requests' })
        .getAttribute('href') ?? '',
      'http://localhost'
    )
    expect(Object.fromEntries(url.searchParams)).toEqual({
      view: 'attempts',
      siteId: '3',
      status: 'failed',
      ...reportFixture().window,
    })
  })
  it('does not call missing upstream data a healthy empty list', async () => {
    vi.mocked(api.getOverviewReport).mockResolvedValue({
      ...reportFixture(),
      siteAvailability: null,
    } as unknown as OverviewReport)
    mount(<UpstreamHealthPanel />)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Data unavailable'
    )
    expect(
      screen.queryByText('No enabled upstream sites.')
    ).not.toBeInTheDocument()
  })
  it('reports fetch errors instead of a reassuring empty state', async () => {
    vi.mocked(api.getOverviewReport).mockRejectedValue(
      new Error('report unavailable')
    )
    mount(<UpstreamHealthPanel />)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'report unavailable'
    )
  })
  it('keeps Other non-clickable and gives real models the same all-time bounds', async () => {
    vi.mocked(api.getOverviewReport).mockResolvedValue(
      reportFixture({
        period: 'all',
        window: { to: '2026-10-06T04:00:00Z' },
        models: [
          { model: 'gpt-test', cost: 2, calls: 40, tokens: 1000 },
          { model: 'other', cost: 1, calls: 2, tokens: 200 },
        ],
      })
    )
    mount(<ModelUsagePanel period='all' />)
    const link = await screen.findByRole('link', { name: 'gpt-test' })
    const url = new URL(link.getAttribute('href') ?? '', 'http://localhost')
    expect(Object.fromEntries(url.searchParams)).toEqual({
      view: 'attempts',
      q: 'gpt-test',
      to: '2026-10-06T04:00:00Z',
    })
    expect(
      screen.queryByRole('link', { name: 'Other models' })
    ).not.toBeInTheDocument()
  })
  it('keeps unread announcements separate and avoids a second check-in warning', async () => {
    vi.mocked(api.getAttention).mockResolvedValue({
      total: 2,
      items: [
        {
          category: 'site_announcement',
          severity: 'warning',
          target: '/site-announcements',
          label: 'New models',
        },
        {
          category: 'event',
          severity: 'critical',
          target: '/settings/system-info/program-logs',
          label: 'checkin failed',
        },
      ],
    })
    mount(<AttentionPanel checkinFailures={3} />)
    const warning = await screen.findByRole('link', {
      name: /Failed check-ins today/,
    })
    expect(warning).toHaveAttribute(
      'href',
      '/checkin?view=accounts&focus=attention'
    )
    expect(
      await screen.findByRole('link', { name: 'New models' })
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(
      screen.getByRole('heading', { name: 'Unread notifications' })
    ).toBeInTheDocument()
  })

  it('links an unread check-in failure to recovery without counting it as an active problem', async () => {
    vi.mocked(api.getAttention).mockResolvedValue({
      total: 1,
      items: [
        {
          category: 'event',
          severity: 'critical',
          target: '/settings/system-info/program-logs',
          label: 'checkin failed',
        },
      ],
    })
    mount(<AttentionPanel />)
    expect(
      await screen.findByRole('heading', { name: 'Unread notifications' })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('heading', { name: 'Needs attention' })
    ).not.toBeInTheDocument()
    expect(
      within(screen.getByRole('listitem')).getByRole('link')
    ).toHaveAttribute('href', '/checkin?view=accounts&focus=attention')
  })

  it('localizes current notices and links to their actual entity', async () => {
    vi.mocked(api.getAttention).mockResolvedValue({
      total: 1,
      items: [
        {
          severity: 'warning',
          category: 'expired_account',
          label: 'untranslated',
          target: '/accounts?accountId=42',
          params: { username: 'Alex' },
        },
      ],
    })
    mount(<AttentionPanel />)
    expect(await screen.findByRole('link', { name: /Alex/ })).toHaveAttribute(
      'href',
      '/accounts?accountId=42'
    )
    expect(screen.queryByText('untranslated')).not.toBeInTheDocument()
  })

  it('renders non-gap recentSamples bars with color semantics, empty sample copy, and site TTFB', async () => {
    vi.mocked(api.getOverviewReport).mockResolvedValue(
      reportFixture({
        siteAvailability: [
          {
            siteId: 1,
            siteName: 'Active Site',
            totalRequests: 20,
            successCount: 17,
            failedCount: 3,
            averageLatencyMs: 800,
            averageFirstByteMs: 210,
            recentSamples: [
              {
                bucketTs: '2026-11-27T01:00:00Z',
                total: 10,
                success: 10,
                avgLatencyMs: 600,
              },
              {
                bucketTs: '2026-11-27T02:00:00Z',
                total: 8,
                success: 7,
                avgLatencyMs: 900,
              },
              {
                bucketTs: '2026-11-27T03:00:00Z',
                total: 2,
                success: 0,
                avgLatencyMs: 1200,
              },
            ],
          },
          {
            siteId: 2,
            siteName: 'Quiet Site',
            totalRequests: 0,
            successCount: 0,
            failedCount: 0,
            averageLatencyMs: null,
            averageFirstByteMs: null,
            recentSamples: [],
          },
        ],
      })
    )

    mount(<UpstreamHealthPanel />)
    await screen.findByText('Active Site')

    const group = screen.getByRole('group', {
      name: 'Active Site: 3 active UTC hour samples',
    })
    const bars = within(group).getAllByRole('button')
    expect(bars).toHaveLength(3)
    expect(bars[0]).toHaveClass('bg-success')
    expect(bars[1]).toHaveClass('bg-warning')
    expect(bars[2]).toHaveClass('bg-destructive')
    expect(bars[0]).toHaveAttribute(
      'aria-label',
      '11-27 01:00 UTC · 10/10 ok · avg 600 ms'
    )

    expect(screen.getByText('No samples')).toBeInTheDocument()
    expect(screen.getByText('TTFB 210 ms')).toBeInTheDocument()
  })

  it('formats long total latency with autoSeconds consistently alongside TTFB and drops the redundant totals dl from ModelUsagePanel', async () => {
    vi.mocked(api.getOverviewReport).mockResolvedValue(
      reportFixture({
        summary: {
          totalCount: 50,
          successCount: 49,
          failedCount: 1,
          totalTokensAll: 99_999,
          totalCost: 12.34,
          averageLatencyMs: 8_420,
        },
        siteAvailability: [
          {
            siteId: 1,
            siteName: 'Slow Upstream',
            totalRequests: 50,
            successCount: 49,
            failedCount: 1,
            averageLatencyMs: 8_420,
            averageFirstByteMs: 1_200,
          },
        ],
        models: [
          { model: 'gpt-5.5', cost: 10, calls: 40, tokens: 80_000 },
          { model: 'claude-sonnet-5-5', cost: 2.34, calls: 10, tokens: 19_999 },
        ],
      })
    )

    const { container } = mount(
      <>
        <UpstreamHealthPanel />
        <ModelUsagePanel />
      </>
    )

    expect(await screen.findByText('8.4 s')).toBeInTheDocument()
    expect(screen.getByText('TTFB 1.2 s')).toBeInTheDocument()
    expect(screen.queryByText('8,420 ms')).not.toBeInTheDocument()
    // ModelUsagePanel no longer duplicates the 3-column summary <dl>.
    expect(container.querySelector('dl')).toBeNull()
    expect(screen.getByText('gpt-5.5')).toBeInTheDocument()
  })

  it('shares the limit=20 attention cache, merges consecutive duplicates, and optimistically marks read', async () => {
    vi.mocked(api.markEventRead).mockResolvedValue({ success: true })
    const dupEvent = {
      severity: 'critical' as const,
      category: 'event',
      label: 'All proxies failed',
      target: '/settings/operations/program-logs',
      createdAt: '2026-10-18T01:00:00Z',
      params: { eventId: 91 },
    }
    vi.mocked(api.getAttention).mockResolvedValue({
      total: 3,
      items: [
        dupEvent,
        {
          ...dupEvent,
          createdAt: '2026-10-18T00:55:00Z',
          params: { eventId: 90 },
        },
        {
          severity: 'warning',
          category: 'expired_account',
          label: 'Account expired: ops',
          target: '/accounts?accountId=7',
          createdAt: '2026-10-18T00:50:00Z',
          params: { username: 'ops' },
        },
      ],
    })
    const { queryClient } = mount(<AttentionPanel />)

    expect(await screen.findByText('×2')).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: 'Needs attention' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: 'Unread notifications' })
    ).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('ops')
    expect(screen.queryByText('3')).not.toBeInTheDocument()
    expect(api.getAttention).toHaveBeenCalledWith(20)
    expect(queryClient.getQueryData(['dashboard-attention', 20])).toBeDefined()

    fireEvent.click(screen.getByRole('link', { name: /All proxies failed/ }))
    expect(api.markEventRead).toHaveBeenCalledWith(91)
    await waitFor(() => {
      const cached = queryClient.getQueryData<{
        items: unknown[]
        total: number
      }>(['dashboard-attention', 20])
      expect(cached?.total).toBe(2)
    })
  })
})
