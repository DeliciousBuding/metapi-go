import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'

import '@/i18n/config'
import { api } from '@/lib/api'

import {
  buildGatewayRequestsHref,
  GatewayRequestsPage,
  readGatewayRequestsSearch,
  ProxyLogsWorkspace,
} from '../components/gateway-requests-page'
import { ProxyLogsAutoRefreshToggle } from '../components/proxy-logs-auto-refresh-toggle'
import { proxyLogsSearchSchema } from '../lib/proxy-logs-schema'
import { useProxyLogsAutoRefresh } from '../lib/use-proxy-logs-auto-refresh'
import { gatewayRequestFixture } from './gateway-request-fixture'

beforeAll(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn((query: string) => ({
      matches: false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  })
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  Object.defineProperty(globalThis, 'ResizeObserver', {
    writable: true,
    value: ResizeObserverStub,
  })
})

beforeEach(() => {
  localStorage.removeItem('metapi-go:proxy-logs:auto-refresh')
  vi.spyOn(api, 'getProxyLogsQuery').mockResolvedValue({
    items: [],
    total: 0,
    page: 1,
    pageSize: 20,
  })
  vi.spyOn(api, 'getProxyLogsMeta').mockResolvedValue({
    clientOptions: [],
    sites: [],
    summary: {
      totalCount: 0,
      successCount: 0,
      failedCount: 0,
      totalCost: 0,
      totalTokensAll: 0,
    },
  })
  vi.spyOn(api, 'getGatewayRequests').mockResolvedValue({
    items: [
      gatewayRequestFixture({
        terminalStatus: 'output_interrupted',
        httpStatus: 200,
      }),
    ],
    total: 1,
    page: 1,
    pageSize: 20,
    summary: {
      totalCount: 1,
      completedCount: 0,
      failedCount: 1,
      cancelledCount: 0,
      rejectedCount: 0,
    },
    coverageStartedAt: '2026-10-16T00:00:00Z',
  })
  vi.spyOn(api, 'getGatewayRequest').mockResolvedValue(
    gatewayRequestFixture({ terminalStatus: 'output_interrupted' })
  )
  vi.spyOn(api, 'getProxyLogDetail').mockResolvedValue({
    ...gatewayRequestFixture().attempts[0],
    status: 'success',
    modelRequested: 'synthetic-model',
    modelActual: 'synthetic-upstream-model',
    latencyMs: 115,
    retryCount: 0,
  })
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderPage(entry = '/proxy-logs', workspace = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <Outlet />
      </QueryClientProvider>
    ),
  })
  const route = createRoute({
    getParentRoute: () => root,
    path: '/proxy-logs',
    validateSearch: proxyLogsSearchSchema,
    component: workspace ? ProxyLogsWorkspace : GatewayRequestsPage,
  })
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: [entry] }),
  })
  render(<RouterProvider router={router} />)
  return { router, client }
}

describe('request list navigation and read states', () => {
  it('finds a just-sent verification request after the log batch is committed', async () => {
    const keyId = 7
    const id = 'req-' + 'b'.repeat(32)
    vi.mocked(api.getGatewayRequests).mockResolvedValueOnce({
      items: [],
      total: 0,
      page: 1,
      pageSize: 20,
      coverageStartedAt: null,
      summary: {
        totalCount: 0,
        completedCount: 0,
        failedCount: 0,
        cancelledCount: 0,
        rejectedCount: 0,
      },
    })
    renderPage('/proxy-logs?q=' + id + '&downstreamKeyId=' + keyId)
    await waitFor(
      () => expect(api.getGatewayRequests).toHaveBeenCalledTimes(2),
      { timeout: 4000 }
    )
    expect(api.getGatewayRequests).toHaveBeenLastCalledWith(
      expect.objectContaining({
        kind: 'usage',
        search: id,
        downstreamKeyId: keyId,
      })
    )
    expect(api.getGatewayRequest).not.toHaveBeenCalled()
  })

  it('returns keyboard focus to the attempt row when closing a deep link', async () => {
    vi.mocked(api.getProxyLogsQuery).mockResolvedValue({
      items: [await api.getProxyLogDetail(17)],
      page: 1,
      pageSize: 20,
      total: 1,
    })
    renderPage('/proxy-logs?view=attempts&attemptId=17', true)
    const sheet = await screen.findByRole('dialog')
    await screen.findByText(/Request outcome unknown/)
    fireEvent.click(within(sheet).getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Row actions' })).toHaveFocus()
    )
  })

  it('opens an off-page attempt, follows its internal request ID and restores the original location on Back', async () => {
    vi.mocked(api.getProxyLogDetail).mockResolvedValue({
      id: 17,
      gatewayRequestId: 'synthetic-request-1',
      requestId: 'external-reused-id',
      modelRequested: 'synthetic-model',
      modelActual: 'upstream-model',
      createdAt: '2026-10-16T01:00:00Z',
      status: 'failed',
      httpStatus: 200,
      latencyMs: 80,
      retryCount: 0,
      totalTokens: null,
      accountId: 23,
    })
    const { router } = renderPage(
      '/proxy-logs?view=attempts&attemptId=17&status=failed&siteId=6&channelId=8&client=sample&latencyMin=0&latencyMax=500&q=test&downstreamKeyId=7&from=2026-10-16T00%3A00&page=3&pageSize=50',
      true
    )
    const outcome = await screen.findByRole('link', {
      name: 'View request outcome',
    })
    const before = router.state.location.href
    expect(api.getProxyLogsQuery).toHaveBeenCalledWith(
      expect.objectContaining({
        offset: 150,
        limit: 50,
        status: 'failed',
        siteId: 6,
        channelId: 8,
        search: 'test',
        client: 'sample',
        latencyMin: 0,
        latencyMax: 500,
        downstreamKeyId: 7,
      })
    )
    const header = screen.getByRole('heading', { name: /synthetic-model/ })
    expect(header).toHaveTextContent('200')
    expect(header).toHaveTextContent('Failed')
    expect(screen.getByRole('link', { name: '#23' })).toHaveAttribute(
      'href',
      '/accounts?accountId=23'
    )
    fireEvent.click(outcome)
    expect(await screen.findByText('Attempt 1')).toBeVisible()
    expect(screen.getByText('Attempt 1').closest('details')).toHaveAttribute(
      'open'
    )
    expect(api.getGatewayRequest).toHaveBeenCalledWith('synthetic-request-1')
    expect(router.state.location.search).toMatchObject({
      view: 'requests',
      requestId: 'synthetic-request-1',
      attemptId: 17,
      downstreamKeyId: 7,
      from: '2026-10-16T00:00',
      pageSize: 50,
      page: 0,
    })
    expect(router.state.location.search.siteId).toBeUndefined()
    expect(router.state.location.search.q).toBeUndefined()
    router.history.back()
    expect(
      await screen.findByRole('link', { name: 'View request outcome' })
    ).toBeInTheDocument()
    expect(router.state.location.href).toEqual(before)
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() =>
      expect(router.state.location.search.attemptId).toBeUndefined()
    )
    expect(router.state.location.search).toMatchObject({
      view: 'attempts',
      page: 3,
      pageSize: 50,
      status: 'failed',
      q: 'test',
      siteId: 6,
      channelId: 8,
      client: 'sample',
      latencyMin: 0,
      latencyMax: 500,
    })
  })

  it('restores a selected retry and request filters after inspecting its full attempt', async () => {
    const first = gatewayRequestFixture().attempts[0]
    const request = gatewayRequestFixture({
      attemptCount: 2,
      attempts: [
        { ...first, status: 'failed', httpStatus: 200 },
        { ...first, id: 18, retryCount: 1 },
      ],
    })
    vi.mocked(api.getGatewayRequest).mockResolvedValue(request)
    vi.mocked(api.getProxyLogDetail).mockResolvedValue({
      ...first,
      id: 18,
      retryCount: 1,
      status: 'success',
      gatewayRequestId: request.id,
      modelRequested: 'synthetic-model',
      modelActual: 'selected-model',
    })
    const { router } = renderPage(
      '/proxy-logs?requestId=synthetic-request-1&requestStatus=completed&q=checking&page=2&downstreamKeyId=8',
      true
    )
    const retry = (await screen.findByText('Retry 1')).closest('details')
    const summary = screen.getByText('Attempt 1').closest('summary')
    if (!retry || !summary) throw new Error('Missing attempt disclosure')
    expect(summary).toHaveTextContent('Failed')
    expect(summary).toHaveTextContent('200')
    retry.open = true
    fireEvent(retry, new Event('toggle'))
    await waitFor(() => expect(router.state.location.search.attemptId).toBe(18))
    expect(api.getProxyLogDetail).toHaveBeenCalledWith(18)
    fireEvent.click(
      within(retry).getByRole('link', { name: 'View attempt details' })
    )
    expect(
      await screen.findByRole('link', { name: 'View request outcome' })
    ).toBeVisible()
    expect(router.state.location.search).toMatchObject({
      view: 'attempts',
      attemptId: 18,
      downstreamKeyId: 8,
    })
    expect(router.state.location.search.requestId).toBeUndefined()
    router.history.back()
    expect(
      (await screen.findByText('Retry 1')).closest('details')
    ).toHaveAttribute('open')
    expect(router.state.location.search).toMatchObject({
      requestId: request.id,
      requestStatus: 'completed',
      q: 'checking',
      page: 2,
      downstreamKeyId: 8,
      attemptId: 18,
    })
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() =>
      expect(router.state.location.search.requestId).toBeUndefined()
    )
    expect(router.state.location.search.attemptId).toBeUndefined()
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Open request details' })
      ).toHaveFocus()
    )
    expect(router.state.location.search).toMatchObject({
      page: 2,
      requestStatus: 'completed',
      q: 'checking',
    })
  })

  it('ignores an unrelated attempt ID even with legacy filters on a request deep link', async () => {
    renderPage(
      '/proxy-logs?siteId=3&requestId=synthetic-request-1&attemptId=88',
      true
    )
    expect(await screen.findByText(/selected attempt is missing/)).toBeVisible()
    expect(api.getProxyLogDetail).not.toHaveBeenCalled()
    expect(api.getProxyLogsQuery).not.toHaveBeenCalled()
  })

  it('retries a failed attempt lookup without projecting the previous row into it', async () => {
    vi.mocked(api.getProxyLogDetail).mockRejectedValueOnce(
      new Error('temporary error')
    )
    renderPage('/proxy-logs?view=attempts&attemptId=17', true)
    expect(
      await screen.findByText(/Could not load attempt details/)
    ).toBeVisible()
    expect(screen.queryByText(/Request outcome unknown/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText(/Request outcome unknown/)).toBeVisible()
    expect(api.getProxyLogDetail).toHaveBeenCalledTimes(2)
  })

  it('switches views with shared scope intact, discards incompatible filters and supports Back', async () => {
    const { router } = renderPage(
      '/proxy-logs?downstreamKeyId=7&from=2026-10-16T00%3A00&to=2026-10-17T00%3A00&pageSize=50&requestStatus=output_interrupted&q=synthetic',
      true
    )
    const attempts = await screen.findByRole('link', {
      name: 'Attempt records',
    })
    fireEvent.click(attempts)
    await waitFor(() => expect(api.getProxyLogsQuery).toHaveBeenCalled())
    expect(router.state.location.search).toMatchObject({
      view: 'attempts',
      downstreamKeyId: 7,
      pageSize: 50,
      from: '2026-10-16T00:00',
      to: '2026-10-17T00:00',
      requestStatus: 'all',
    })
    expect(router.state.location.search.q).toBeUndefined()
    fireEvent.click(await screen.findByRole('link', { name: 'Requests' }))
    await waitFor(() =>
      expect(router.state.location.search.view).toBe('requests')
    )
    expect(router.state.location.search).toMatchObject({
      downstreamKeyId: 7,
      pageSize: 50,
    })
    router.history.back()
    await waitFor(() =>
      expect(
        screen.getByRole('link', { name: 'Attempt records' })
      ).toHaveAttribute('aria-current', 'page')
    )
  })

  it('keeps legacy attempt deep links honest and clears their filters when switching to requests', async () => {
    const { router } = renderPage(
      '/proxy-logs?siteId=3&status=failed&latencyMin=2000&downstreamKeyId=7',
      true
    )
    fireEvent.click(await screen.findByRole('link', { name: 'Requests' }))
    await waitFor(() => expect(api.getGatewayRequests).toHaveBeenCalled())
    expect(router.state.location.search).not.toHaveProperty('siteId')
    expect(router.state.location.search).not.toHaveProperty('latencyMin')
    expect(router.state.location.search).toMatchObject({
      view: 'requests',
      status: 'all',
      downstreamKeyId: 7,
    })
  })

  it('keeps existing rows visible during quiet manual refresh and shows freshness status', async () => {
    renderPage()
    expect(await screen.findByText('Output interrupted')).toBeInTheDocument()
    expect(await screen.findByTestId('quiet-refresh-status')).toHaveTextContent(
      'Updated just now'
    )
    let resolveRefetch!: (
      value: Awaited<ReturnType<typeof api.getGatewayRequests>>
    ) => void
    vi.mocked(api.getGatewayRequests).mockReturnValueOnce(
      new Promise((resolve) => {
        resolveRefetch = resolve
      })
    )
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(screen.getByText('Output interrupted')).toBeInTheDocument()
    resolveRefetch({
      items: [
        gatewayRequestFixture({
          terminalStatus: 'completed',
          httpStatus: 200,
        }),
      ],
      total: 1,
      page: 1,
      pageSize: 20,
      summary: {
        totalCount: 1,
        completedCount: 1,
        failedCount: 0,
        cancelledCount: 0,
        rejectedCount: 0,
      },
      coverageStartedAt: '2026-10-16T00:00:00Z',
    })
    expect(await screen.findByText('Completed')).toBeInTheDocument()
  })

  it('explains attempts on demand without permanently occupying a banner', async () => {
    renderPage('/proxy-logs?view=attempts', true)
    const help = await screen.findByRole('button', {
      name: 'About these records',
    })
    fireEvent.click(help)
    expect(
      await screen.findByRole('dialog', { name: 'About these records' })
    ).toHaveTextContent('Attempt records are not request outcomes')
  })

  it('changes the controlled refresh interval and restores the preference on remount', async () => {
    function RefreshPreference() {
      return <ProxyLogsAutoRefreshToggle {...useProxyLogsAutoRefresh()} />
    }
    const first = render(<RefreshPreference />)
    fireEvent.click(screen.getByRole('button', { name: 'Auto-refresh: Off' }))
    fireEvent.click(screen.getByRole('menuitem', { name: '15s' }))
    expect(
      screen.getByRole('button', { name: 'Auto-refresh: 15s' })
    ).toBeInTheDocument()
    expect(localStorage.getItem('metapi-go:proxy-logs:auto-refresh')).toBe(
      '15000'
    )
    first.unmount()
    render(<RefreshPreference />)
    fireEvent.click(screen.getByRole('button', { name: 'Auto-refresh: 15s' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Off' }))
    expect(
      screen.getByRole('button', { name: 'Auto-refresh: Off' })
    ).toBeInTheDocument()
    expect(localStorage.getItem('metapi-go:proxy-logs:auto-refresh')).toBe(
      'false'
    )
  })

  it('stays Off when storage is unavailable and still allows an in-memory change', () => {
    const get = vi
      .spyOn(Storage.prototype, 'getItem')
      .mockImplementation(() => {
        throw new Error('storage unavailable')
      })
    const set = vi
      .spyOn(Storage.prototype, 'setItem')
      .mockImplementation(() => {
        throw new Error('storage unavailable')
      })
    function RefreshPreference() {
      return <ProxyLogsAutoRefreshToggle {...useProxyLogsAutoRefresh()} />
    }
    try {
      render(<RefreshPreference />)
      fireEvent.click(screen.getByRole('button', { name: 'Auto-refresh: Off' }))
      fireEvent.click(screen.getByRole('menuitem', { name: '15s' }))
      expect(
        screen.getByRole('button', { name: 'Auto-refresh: 15s' })
      ).toBeVisible()
    } finally {
      get.mockRestore()
      set.mockRestore()
    }
  })

  it('shows model usage without repeating the protocol or endpoint in list rows', async () => {
    vi.mocked(api.getGatewayRequests).mockResolvedValueOnce({
      items: [
        gatewayRequestFixture({
          promptTokens: 20,
          completionTokens: 5,
          estimatedCost: 0.03,
          usagePartial: true,
        }),
      ],
      total: 1,
      page: 1,
      pageSize: 20,
      summary: {
        totalCount: 1,
        completedCount: 1,
        failedCount: 0,
        cancelledCount: 0,
        rejectedCount: 0,
      },
      coverageStartedAt: null,
    })
    renderPage()
    expect(await screen.findByText('synthetic-model')).toBeInTheDocument()
    expect(screen.queryByText('/v1/responses')).not.toBeInTheDocument()
    expect(
      screen.getByLabelText(/Usage or cost records are incomplete/)
    ).toBeInTheDocument()
    expect(api.getGatewayRequests).toHaveBeenCalledWith(
      expect.objectContaining({ kind: 'usage' })
    )
  })

  it('keeps key, range and page in the URL while opening and closing the single detail sheet', async () => {
    const { router } = renderPage(
      '/proxy-logs?downstreamKeyId=7&from=2026-10-16T00%3A00&page=2'
    )
    const open = await screen.findByRole('button', {
      name: 'Open request details',
    })
    expect(screen.getByText('Output interrupted')).toBeInTheDocument()
    expect(screen.getByText('HTTP 200')).toBeInTheDocument()
    expect(api.getGatewayRequests).toHaveBeenCalledWith(
      expect.objectContaining({
        offset: 40,
        downstreamKeyId: 7,
        from: '2026-10-16T00:00',
      })
    )
    fireEvent.click(open)
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        requestId: 'synthetic-request-1',
        page: 2,
        downstreamKeyId: 7,
      })
    )
    expect(
      await screen.findByRole('dialog', { name: 'Request details' })
    ).toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
    await waitFor(() =>
      expect(router.state.location.search).not.toHaveProperty('requestId')
    )
    expect(router.state.location.search).toMatchObject({
      page: 2,
      downstreamKeyId: 7,
      from: '2026-10-16T00:00',
    })
    expect(api.getGatewayRequests).toHaveBeenCalledTimes(1)
  })
  it('shows retry on a read failure, not the successful empty-state action', async () => {
    vi.mocked(api.getGatewayRequests).mockRejectedValueOnce(
      new Error('synthetic request query failed')
    )
    renderPage()
    expect(
      await screen.findByText(/Could not load requests/)
    ).toBeInTheDocument()
    expect(
      screen.queryByText('No model calls in this view')
    ).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Retry/ }))
    expect(await screen.findByText('Output interrupted')).toBeInTheDocument()
  })
  it('preserves latest URL state and defaults malformed navigation values without losing unknowns', () => {
    const href = buildGatewayRequestsHref(
      { pageIndex: 0, filters: { status: 'client_cancelled' } },
      '?q=synthetic&downstreamKeyId=7&from=2026-10-16T00%3A00&page=3&requestId=synthetic-request-1'
    )
    const parsed = readGatewayRequestsSearch(href.split('?')[1])
    expect(parsed).toMatchObject({
      q: 'synthetic',
      pageIndex: 0,
      filters: {
        downstreamKeyId: '7',
        status: 'client_cancelled',
        requestId: 'synthetic-request-1',
      },
    })
    expect(
      readGatewayRequestsSearch(
        '?page=-1&pageSize=broken&requestStatus=success&downstreamKeyId=0'
      )
    ).toMatchObject({
      pageIndex: 0,
      pageSize: 20,
      filters: { status: 'all', downstreamKeyId: '' },
    })
  })
})
