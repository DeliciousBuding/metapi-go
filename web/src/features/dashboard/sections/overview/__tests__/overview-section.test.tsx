import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'
import { api } from '@/lib/api'

import { OverviewSection } from '../overview-section'
import { gatewayFixture } from './report-fixture'

vi.mock('@/lib/api', () => ({
  api: {
    getDashboardSnapshot: vi.fn(),
    getRoutesSummary: vi.fn(),
    getActiveAnnouncements: vi.fn(),
    getAttention: vi.fn(),
    getOverviewReport: vi.fn(),
    getSchedulerStatus: vi.fn(),
    probeModelsNow: vi.fn(),
    getDownstreamApiKeys: vi.fn(),
  },
}))

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({
    to,
    children,
    search,
  }: {
    to: string
    children: ReactNode
    search?: Record<string, string>
  }) => (
    <a href={search ? `${to}?${new URLSearchParams(search)}` : to}>
      {children}
    </a>
  ),
}))

const { mockToastSuccess } = vi.hoisted(() => ({
  mockToastSuccess: vi.fn(),
}))
vi.mock('@/lib/toast', () => ({
  toast: {
    success: mockToastSuccess,
    error: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
  },
}))

const mockGetDashboardSnapshot = vi.mocked(api.getDashboardSnapshot)
const mockGetSchedulerStatus = vi.mocked(api.getSchedulerStatus)
const mockProbeModelsNow = vi.mocked(api.probeModelsNow)
const mockGetDownstreamApiKeys = vi.mocked(api.getDownstreamApiKeys)

function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: 0, refetchOnWindowFocus: false },
    },
  })
}

function renderWithClient(ui: ReactNode) {
  const queryClient = createQueryClient()
  return render(
    <QueryClientProvider client={queryClient}>{ui}</QueryClientProvider>
  )
}

beforeEach(() => {
  localStorage.removeItem('metapi.overview.period')
  vi.mocked(api.getOverviewReport)
    .mockReset()
    .mockResolvedValue(gatewayFixture())
  mockGetDashboardSnapshot.mockReset()
  mockGetSchedulerStatus.mockReset()
  mockProbeModelsNow.mockReset()
  mockGetDownstreamApiKeys.mockReset()
  // Non-checklist queries resolve to empty-but-valid shapes so the section
  // renders without throwing; the snapshot is overridden per test.
  mockGetSchedulerStatus.mockResolvedValue({ items: [], generatedAt: '' })
  // Routes + keys default to "none built", so the onboarding checklist can
  // reach a verdict instead of staying hidden behind an unanswered count.
  vi.mocked(api.getRoutesSummary).mockReset().mockResolvedValue([])
  vi.mocked(api.getActiveAnnouncements)
    .mockReset()
    .mockResolvedValue({ items: [] })
  vi.mocked(api.getAttention)
    .mockReset()
    .mockResolvedValue({ items: [], total: 0 })
  mockGetDownstreamApiKeys.mockResolvedValue({ items: [] })
})

afterEach(() => cleanup())

describe('OverviewSection onboarding checklist', () => {
  it('focuses a new installation on one setup action and skips empty analytics and maintenance', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({
      siteCount: 2,
      upstreamChannelCount: 0,
      totalAccounts: 0,
    })
    renderWithClient(<OverviewSection />)
    expect(
      await screen.findByRole('link', { name: 'Connect upstream' })
    ).toHaveAttribute('href', '/channels?connect=true')
    expect(screen.getAllByRole('listitem')).toHaveLength(4)
    expect(
      screen.queryByRole('region', { name: 'Downstream service' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('group', { name: 'Reporting period' })
    ).not.toBeInTheDocument()
    expect(screen.queryByText('Upstream performance')).not.toBeInTheDocument()
    expect(screen.queryByText('Model usage ranking')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Resources & maintenance')
    ).not.toBeInTheDocument()
    expect(mockGetSchedulerStatus).not.toHaveBeenCalled()
    expect(api.getAttention).toHaveBeenCalledExactlyOnceWith(20)
    expect(api.getOverviewReport).toHaveBeenCalledExactlyOnceWith('7d')
    expect(mockProbeModelsNow).not.toHaveBeenCalled()
  })

  it('retires setup on refresh only when a real model call completes and puts attention before results', async () => {
    vi.mocked(api.getRoutesSummary).mockResolvedValue([{ id: 1 }])
    mockGetDownstreamApiKeys.mockResolvedValue({ items: [{ id: 2 }] })
    mockGetDashboardSnapshot.mockResolvedValue({
      upstreamChannelCount: 0,
      totalAccounts: 4,
      todayCheckin: { failed: 2 },
    })
    const report = gatewayFixture({
      totalCount: 1,
      completedCount: 1,
      coverageStartedAt: '2026-10-01T00:00:00Z',
    })
    report.summary.totalCount = 1
    vi.mocked(api.getOverviewReport)
      .mockResolvedValueOnce(gatewayFixture())
      .mockResolvedValue(report)
    renderWithClient(<OverviewSection />)
    expect(
      await screen.findByRole('link', { name: 'Verify with a key' })
    ).toHaveAttribute('href', '/downstream-keys')
    fireEvent.click(screen.getByRole('button', { name: 'Refresh report' }))
    const rate = await screen.findByRole('link', {
      name: /Request completion rate/,
    })
    expect(rate).toHaveTextContent('100.0%')
    expect(
      screen.queryByRole('link', { name: 'Verify with a key' })
    ).not.toBeInTheDocument()
    const issue = screen.getByRole('link', { name: /Failed check-ins today/ })
    expect(issue).toHaveAttribute(
      'href',
      '/checkin?view=accounts&focus=attention'
    )
    expect(
      issue.compareDocumentPosition(rate) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      rate.compareDocumentPosition(screen.getByText('Upstream performance')) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(api.getOverviewReport).toHaveBeenCalledTimes(2)
    expect(api.getAttention).toHaveBeenCalledTimes(1)
    expect(mockGetDownstreamApiKeys).toHaveBeenCalledTimes(1)
  })

  it('keeps one error and retry path when the shared request report fails', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({
      upstreamChannelCount: 0,
      totalAccounts: 0,
    })
    vi.mocked(api.getOverviewReport).mockRejectedValueOnce(
      new Error('report offline')
    )
    renderWithClient(<OverviewSection />)
    expect(await screen.findByRole('alert')).toHaveTextContent('report offline')
    expect(
      screen.queryByRole('link', { name: 'Connect upstream' })
    ).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByRole('link', { name: 'Connect upstream' })
    ).toBeInTheDocument()
    expect(api.getOverviewReport).toHaveBeenCalledTimes(2)
  })

  it('does not flash the checklist while the snapshot is still loading', async () => {
    // Never resolves — simulates the loading window before the first byte
    // lands. siteCount stays undefined, so the panel must not render.
    mockGetDashboardSnapshot.mockImplementation(
      () => new Promise<{ siteCount: number }>(() => {})
    )

    renderWithClient(<OverviewSection />)

    expect(
      screen.queryByRole('heading', { name: 'Make your first model call' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: /Connect upstream/i })
    ).not.toBeInTheDocument()
  })
})

describe('OverviewSection load-error branch', () => {
  it('surfaces a snapshot failure with an error banner and a working Retry', async () => {
    mockGetDashboardSnapshot
      .mockRejectedValueOnce(new Error('boom'))
      .mockResolvedValue({ siteCount: 3 })

    renderWithClient(<OverviewSection />)

    // The failure is no longer silent: a banner replaces the
    // old "—" stat cards until Retry recovers the query.
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(
      'Failed to load the dashboard overview: boom'
    )

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(mockGetDashboardSnapshot).toHaveBeenCalledTimes(2)
    })
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })
  })

  it('keeps an unavailable balance unknown instead of reporting zero', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({
      siteCount: 3,
      totalBalance: null,
    })
    renderWithClient(<OverviewSection />)
    expect(await screen.findByText('Active-site balance —')).toBeInTheDocument()
  })
})

describe('OverviewSection model-probe scheduler card', () => {
  it('takes the failed check-in job to accounts needing attention', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({ siteCount: 1 })
    mockGetSchedulerStatus.mockResolvedValue({
      items: [
        {
          job: 'checkin',
          enabled: true,
          lastStatus: 'failed',
          runs24h: 1,
          success24h: 0,
        },
      ],
      generatedAt: '',
    })
    renderWithClient(<OverviewSection />)
    expect(
      await screen.findByRole('link', { name: 'Review check-in accounts' })
    ).toHaveAttribute('href', '/checkin?view=accounts&focus=attention')
  })

  it('offers a manual trigger for the model-probe job and queues it', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({ siteCount: 3 })
    mockGetSchedulerStatus.mockResolvedValue({
      items: [
        {
          job: 'model-probe',
          enabled: true,
          lastStatus: 'success',
          runs24h: 2,
          success24h: 2,
        },
        {
          job: 'checkin',
          enabled: true,
          lastStatus: 'success',
          runs24h: 1,
          success24h: 1,
        },
      ],
      generatedAt: '',
    })
    mockProbeModelsNow.mockResolvedValue({
      success: true,
      queued: true,
      reused: false,
      jobId: 'probe-1',
      status: 'pending',
    })

    renderWithClient(<OverviewSection />)

    // All scheduled tasks are healthy → panel starts collapsed; expand to reveal the table & trigger.
    const expandButton = await screen.findByRole('button', { name: 'Expand' })
    expect(expandButton).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(expandButton)

    const trigger = await screen.findByRole('button', {
      name: 'Run now',
    })
    expect(trigger).toBeInTheDocument()
    // Only model-probe exposes a manual trigger — other jobs stay honest.
    expect(screen.getAllByRole('button', { name: 'Run now' })).toHaveLength(1)

    fireEvent.click(trigger)
    await waitFor(() => {
      expect(mockProbeModelsNow).toHaveBeenCalledTimes(1)
    })
    await waitFor(() => {
      expect(mockToastSuccess).toHaveBeenCalledWith(
        'Model availability probe queued — recent runs appear here when the pass completes.'
      )
    })
  })

  it('shows the recent runs list when expanded, with honest failure verdicts', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({ siteCount: 3 })
    mockGetSchedulerStatus.mockResolvedValue({
      items: [
        {
          job: 'model-probe',
          enabled: true,
          lastStatus: 'failed',
          runs24h: 2,
          success24h: 1,
          recentRuns: [
            {
              startedAt: '2026-08-23T01:00:00Z',
              completedAt: '2026-08-23T01:00:05Z',
              accountsConsidered: 2,
              accountsProbed: 2,
              targetsScanned: 3,
              success: 2,
              failed: 1,
              inconclusive: 0,
              skipped: 0,
            },
            {
              startedAt: '2026-08-23T00:30:00Z',
              completedAt: '2026-08-23T00:30:04Z',
              accountsConsidered: 2,
              accountsProbed: 2,
              targetsScanned: 2,
              success: 2,
              failed: 0,
              inconclusive: 0,
              skipped: 0,
            },
          ],
        },
      ],
      generatedAt: '',
    })

    renderWithClient(<OverviewSection />)

    const toggle = await screen.findByRole('button', {
      name: 'Recent runs',
    })
    fireEvent.click(toggle)

    // The failed pass carries the destructive verdict; the clean pass stays
    // success — the list never hides a failed run behind a green badge.
    expect(await screen.findByText('Failed')).toBeInTheDocument()
    expect(screen.getByText('Completed')).toBeInTheDocument()
    expect(screen.getByText('3 targets')).toBeInTheDocument()
    expect(
      screen.getByText('ok 2 / failed 1 / inconclusive 0 / skipped 0')
    ).toBeInTheDocument()
  })

  it('hides the trigger when the model-probe scheduler is disabled', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({ siteCount: 3 })
    mockGetSchedulerStatus.mockResolvedValue({
      items: [
        {
          job: 'model-probe',
          enabled: false,
          lastStatus: 'never',
          note: 'not enabled (MODEL_AVAILABILITY_PROBE_ENABLED)',
          runs24h: 0,
          success24h: 0,
        },
      ],
      generatedAt: '',
    })

    renderWithClient(<OverviewSection />)

    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Run now' })
      ).not.toBeInTheDocument()
    )
  })
})

describe('overview report range', () => {
  it('selects and restores the range through the Chinese controls', async () => {
    await i18n.changeLanguage('zhCN')
    try {
      mockGetDashboardSnapshot.mockResolvedValue({
        siteCount: 1,
        totalAccounts: 1,
      })
      const first = renderWithClient(<OverviewSection />)
      expect(
        screen.getByRole('group', { name: '统计范围' })
      ).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: '近 30 天' }))
      await waitFor(() =>
        expect(api.getOverviewReport).toHaveBeenCalledWith('30d')
      )
      expect(localStorage.getItem('metapi.overview.period')).toBe('30d')
      first.unmount()
      renderWithClient(<OverviewSection />)
      expect(screen.getByRole('button', { name: '近 30 天' })).toHaveAttribute(
        'aria-pressed',
        'true'
      )
    } finally {
      await i18n.changeLanguage('en')
    }
  })

  it('switches the shared analytical query to all retained history', async () => {
    mockGetDashboardSnapshot.mockResolvedValue({
      siteCount: 1,
      upstreamChannelCount: 0,
      totalAccounts: 1,
    })
    renderWithClient(<OverviewSection />)
    await waitFor(() =>
      expect(api.getOverviewReport).toHaveBeenCalledWith('7d')
    )
    fireEvent.click(screen.getByRole('button', { name: 'All time' }))
    await waitFor(() =>
      expect(api.getOverviewReport).toHaveBeenCalledWith('all')
    )
    expect(screen.getByRole('button', { name: 'All time' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
  })
})
