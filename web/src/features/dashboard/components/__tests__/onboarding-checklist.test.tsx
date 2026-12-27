import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import '@/i18n/config'
import { api } from '@/lib/api'

import {
  gatewayFixture,
  reportFixture,
} from '../../sections/overview/__tests__/report-fixture'
import { OnboardingChecklist } from '../onboarding-checklist'

const history = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({
  api: {
    getRoutesSummary: vi.fn(),
    getDownstreamApiKeys: vi.fn(),
    getGatewayRequests: history,
  },
}))

const keys = vi.mocked(api.getDownstreamApiKeys)
const routes = vi.mocked(api.getRoutesSummary)

async function mount(
  props: Partial<React.ComponentProps<typeof OnboardingChecklist>> = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute()
  const route = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <OnboardingChecklist
        report={gatewayFixture()}
        accountCount={1}
        upstreamChannelCount={0}
        {...props}
      />
    ),
  })
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return client
}

const activeKey = { id: 9, enabled: true }
const exact = {
  id: 5,
  enabled: true,
  modelPattern: 'public/model-a',
  displayName: 'Display title',
}
const quietPeriod = gatewayFixture({
  coverageStartedAt: '2025-03-01T00:00:00Z',
})

beforeEach(() => {
  vi.resetAllMocks()
  routes.mockResolvedValue([exact])
  keys.mockResolvedValue({ items: [activeKey] })
})
afterEach(cleanup)

describe('OnboardingChecklist', () => {
  it('puts one action on the first gap even when later steps have been configured', async () => {
    await mount({ accountCount: 0 })
    expect(
      await screen.findByRole('link', { name: 'Connect upstream' })
    ).toHaveAttribute('href', '/channels?connect=true')
    expect(screen.getAllByRole('link')).toHaveLength(1)
    const steps = screen.getAllByRole('listitem')
    expect(steps.map((step) => step.textContent)).toEqual([
      expect.stringContaining('Upstream'),
      expect.stringContaining('Model route'),
      expect.stringContaining('Downstream key'),
      expect.stringContaining('Downstream call'),
    ])
    expect(steps[0]).toHaveAttribute('aria-current', 'step')
    expect(history).not.toHaveBeenCalled()
  })

  it('supports direct upstreams without requiring an account', async () => {
    routes.mockResolvedValue([])
    await mount({ accountCount: 0, upstreamChannelCount: 3 })
    expect(
      await screen.findByRole('link', { name: 'Add route' })
    ).toHaveAttribute('href', '/token-routes')
    expect(screen.getByText('Configured · 3')).toBeInTheDocument()
  })

  it('offers just key creation, with no channel diagnostic shortcut', async () => {
    keys.mockResolvedValue({ items: [] })
    await mount()
    expect(
      await screen.findByRole('link', { name: 'Issue key' })
    ).toHaveAttribute('href', '/downstream-keys')
    expect(screen.getAllByRole('link')).toHaveLength(1)
  })

  it('requires a completed gateway call and carries only a concrete enabled public route and the unique key ID', async () => {
    routes.mockResolvedValue([
      { ...exact, enabled: false, modelPattern: 'disabled' },
      { ...exact, modelPattern: 'glob-*' },
      exact,
    ])
    await mount({
      report: gatewayFixture({
        totalCount: 3,
        failedCount: 1,
        cancelledCount: 1,
        rejectedCount: 1,
        coverageStartedAt: '2026-10-02T00:00:00Z',
      }),
    })
    const cta = await screen.findByRole('link', { name: 'Verify with a key' })
    const url = new URL(cta.getAttribute('href') ?? '', 'http://localhost')
    expect(url.pathname).toBe('/downstream-keys')
    expect(Object.fromEntries(url.searchParams)).toEqual({
      verify: '9',
      model: 'public/model-a',
    })
    expect(screen.getByText('No completed call recorded')).toBeInTheDocument()
    expect(screen.getAllByRole('listitem')[3]).toHaveAttribute(
      'aria-current',
      'step'
    )
    expect(history).not.toHaveBeenCalled()
  })

  it.each([
    { items: [activeKey, { id: 10, enabled: true }], model: 'exact' },
    { items: [{ ...activeKey, enabled: false }], model: 'exact' },
    { items: [activeKey], model: 're:^wild' },
    { items: [activeKey], model: 'glob-?' },
  ])(
    'leaves selection to the operator for $items and $model',
    async ({ items, model }) => {
      keys.mockResolvedValue({ items })
      routes.mockResolvedValue([{ ...exact, modelPattern: model }])
      await mount({ report: reportFixture() })
      expect(
        await screen.findByRole('link', { name: 'Verify with a key' })
      ).toHaveAttribute('href', '/downstream-keys')
      expect(screen.getByText('Call history unavailable')).toBeInTheDocument()
    }
  )

  it('keeps a compact verification action for legacy activity without calling it verified', async () => {
    const report = reportFixture()
    report.summary.totalCount = report.summary.successCount = 12
    await mount({ report })
    expect(
      await screen.findByRole('link', { name: /Call history unavailable/ })
    ).toHaveAttribute('href', '/downstream-keys')
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(keys).not.toHaveBeenCalled()
    expect(routes).not.toHaveBeenCalled()
    expect(history).not.toHaveBeenCalled()
  })

  it('skips all onboarding reads for a completed call even after configuration changes', async () => {
    await mount({
      accountCount: 0,
      report: gatewayFixture({
        totalCount: 1,
        completedCount: 1,
        coverageStartedAt: '2026-10-01T00:00:00Z',
      }),
    })
    expect(screen.queryByRole('heading')).not.toBeInTheDocument()
    expect(routes).not.toHaveBeenCalled()
    expect(keys).not.toHaveBeenCalled()
    expect(history).not.toHaveBeenCalled()
  })

  it('checks earlier completed model calls once and does not fetch configuration for a quiet established deployment', async () => {
    history.mockResolvedValue({
      summary: { completedCount: 1 },
      items: [{ terminalStatus: 'completed' }],
    })
    const client = await mount({ report: quietPeriod })
    await waitFor(() => expect(client.isFetching()).toBe(0))
    expect(history).toHaveBeenCalledExactlyOnceWith({
      kind: 'usage',
      status: 'completed',
      limit: 1,
    })
    expect(keys).not.toHaveBeenCalled()
    expect(routes).not.toHaveBeenCalled()
    expect(screen.queryByRole('heading')).not.toBeInTheDocument()
  })

  it('shows a history failure and retries before deciding whether to guide', async () => {
    history
      .mockRejectedValueOnce(new Error('history unavailable'))
      .mockResolvedValue({ summary: { completedCount: 0 }, items: [] })
    await mount({ report: quietPeriod })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'history unavailable'
    )
    expect(keys).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByRole('link', { name: 'Verify with a key' })
    ).toBeInTheDocument()
    expect(history).toHaveBeenCalledTimes(2)
  })

  it('does not create a missing upstream from unknown inventory', async () => {
    const client = await mount({
      accountCount: 0,
      upstreamChannelCount: undefined,
    })
    await waitFor(() => expect(client.isFetching()).toBe(0))
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('rejects malformed key lists and retries just the failed source', async () => {
    keys.mockResolvedValueOnce({ items: 'invalid' })
    await mount()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not load setup progress'
    )
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByRole('link', { name: 'Verify with a key' })
    ).toBeInTheDocument()
    expect(routes).toHaveBeenCalledTimes(1)
    expect(keys).toHaveBeenCalledTimes(2)
  })
})
