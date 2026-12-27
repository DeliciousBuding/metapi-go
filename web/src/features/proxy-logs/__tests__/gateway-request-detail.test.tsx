import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { useState, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import '@/i18n/config'
import { api } from '@/lib/api'

import { GatewayRequestDetailSheet } from '../components/gateway-request-detail-sheet'
import { gatewayRequestFixture } from './gateway-request-fixture'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    children,
    search,
  }: {
    to?: string
    children: ReactNode
    search?: Record<string, string | number>
  }) => (
    <a
      href={`${to ?? '/token-routes'}?${new URLSearchParams(Object.entries(search ?? {}).map(([key, value]) => [key, String(value)]))}`}
    >
      {children}
    </a>
  ),
}))

beforeEach(() => {
  vi.spyOn(api, 'getGatewayRequest').mockResolvedValue(gatewayRequestFixture())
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

function renderDetail() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const close = vi.fn()
  function Detail() {
    const [attemptId, setAttemptId] = useState<number | null>(null)
    return (
      <GatewayRequestDetailSheet
        id='synthetic-request-1'
        attemptId={attemptId}
        onAttemptChange={setAttemptId}
        onClose={close}
      />
    )
  }
  render(
    <QueryClientProvider client={client}>
      <Detail />
    </QueryClientProvider>
  )
  return { client, close }
}

describe('gateway request detail', () => {
  it('shows output interruption beside the actual committed 200 and only uses structured diagnosis context', async () => {
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        terminalStatus: 'output_interrupted',
        reasonCode: 'unexpected_eof',
      })
    )
    renderDetail()
    expect(await screen.findByText('Output interrupted')).toBeInTheDocument()
    expect(screen.getByText('HTTP 200')).toBeInTheDocument()
    expect(screen.getByText('unexpected_eof')).toBeInTheDocument()
    const href = screen
      .getByRole('link', { name: 'Open route workspace' })
      .getAttribute('href')
    expect(href).toContain('workspaceModel=synthetic-model')
    expect(href).toContain('workspaceKeyId=7')
    expect(screen.queryByText('Completed')).not.toBeInTheDocument()
  })
  it('renders an honest zero-attempt rejection without an invented Attempt 1', async () => {
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        terminalStatus: 'rejected_no_route',
        attemptCount: 0,
        attempts: [],
        outputStarted: false,
        httpStatus: 503,
      })
    )
    renderDetail()
    expect(await screen.findByText('No available route')).toBeInTheDocument()
    expect(screen.getByText(/No upstream dispatch/)).toBeInTheDocument()
    expect(screen.queryByText('Attempt 1')).not.toBeInTheDocument()
    expect(api.getProxyLogDetail).not.toHaveBeenCalled()
  })
  it('keeps zero usage and unknown usage separate and loads attempt billing only when expanded', async () => {
    renderDetail()
    const summary = await screen.findByText('Attempt 1')
    expect(api.getProxyLogDetail).not.toHaveBeenCalled()
    const disclosure = summary.closest('details')
    if (!disclosure) throw new Error('Missing attempt disclosure')
    disclosure.open = true
    fireEvent(disclosure, new Event('toggle'))
    await waitFor(() => expect(api.getProxyLogDetail).toHaveBeenCalledWith(17))
    expect(screen.getByTitle(/Input 0/)).toHaveTextContent('0 / —')
    expect(screen.getByText(/Estimated cost: Unknown/)).toBeInTheDocument()
  })
  it('shows a retryable query error rather than a successful empty request', async () => {
    vi.mocked(api.getGatewayRequest)
      .mockRejectedValueOnce(new Error('synthetic read failure'))
      .mockResolvedValueOnce(
        gatewayRequestFixture({ attemptCount: 0, attempts: [] })
      )
    renderDetail()
    expect(
      await screen.findByText(/Could not load request details/)
    ).toBeInTheDocument()
    expect(screen.queryByText(/No upstream dispatch/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Retry/ }))
    expect(await screen.findByText('Completed')).toBeInTheDocument()
  })
  it('reports missing attempts and never renders WebSocket handshake 101 as a turn result', async () => {
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        transport: 'websocket',
        terminalStatus: 'client_cancelled',
        httpStatus: null,
        attemptCount: 2,
        attempts: [],
      })
    )
    renderDetail()
    expect(await screen.findByText('Client cancelled')).toBeInTheDocument()
    expect(screen.getByText(/Only 0 of 2 attempts/)).toBeInTheDocument()
    expect(screen.queryByText(/101/)).not.toBeInTheDocument()
  })
  it('keeps nullable imported attempt metadata unknown instead of inventing a success or ordinal', async () => {
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        attempts: [
          {
            ...gatewayRequestFixture().attempts[0],
            modelRequested: null,
            modelActual: null,
            status: null,
            latencyMs: null,
            retryCount: null,
          },
        ],
      })
    )
    renderDetail()
    expect(await screen.findByText('Attempt Unknown')).toBeInTheDocument()
    expect(screen.queryByText('Attempt 1')).not.toBeInTheDocument()
    expect(screen.getByTestId('attempt-waterfall-unknown')).toBeInTheDocument()
  })

  it.each([1, 2])(
    'shows recorded ordinals and distinguishes zero latency on retry %i',
    async (ordinal) => {
      const attempt = gatewayRequestFixture().attempts[0]
      vi.mocked(api.getGatewayRequest).mockResolvedValue(
        gatewayRequestFixture({
          attemptCount: 2,
          attempts: [
            { ...attempt, status: 'failed', httpStatus: 502, latencyMs: null },
            { ...attempt, id: 18, retryCount: ordinal, latencyMs: 0 },
          ],
        })
      )
      renderDetail()
      const first = (await screen.findByText('Attempt 1')).closest('summary')
      const last = screen.getByText(`Attempt ${ordinal + 1}`).closest('summary')
      if (!first || !last) throw new Error('Missing attempt summary')
      expect(
        within(first).getByText('Total latency unknown')
      ).toBeInTheDocument()
      expect(within(last).getByText('0 ms')).toBeInTheDocument()
      expect
        .soft(within(last).queryByText('Total latency unknown'))
        .not.toBeInTheDocument()
      expect(screen.queryByText(/Only 2 of 2 attempts/)).not.toBeInTheDocument()
      expect(Boolean(screen.queryByText(/ordinals have gaps/i))).toBe(
        ordinal === 2
      )
    }
  )

  it('renders an honest multi-segment waterfall when boundaries are valid and marks inverted boundaries unknown', async () => {
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        latencyMs: 500,
        attempts: [
          {
            ...gatewayRequestFixture().attempts[0],
            id: 17,
            retryCount: 0,
            latencyMs: 300,
            firstByteLatencyMs: 60,
            firstOutputLatencyMs: 150,
            isStream: true,
          },
          {
            ...gatewayRequestFixture().attempts[0],
            id: 18,
            retryCount: 1,
            latencyMs: 200,
            firstByteLatencyMs: 120,
            firstOutputLatencyMs: 80,
            isStream: true,
          },
        ],
      })
    )
    renderDetail()
    expect(
      await screen.findByText(/TTFB \(headers\): 60ms/)
    ).toBeInTheDocument()
    expect(screen.getByText(/First output: 150ms/)).toBeInTheDocument()
    expect(screen.getByText(/Stream \/ body: 150ms/)).toBeInTheDocument()
    expect(
      screen.getByText(/Timing boundary unknown or inconsistent/)
    ).toBeInTheDocument()
  })

  it('links to Model Tester without credentials and handles prev/next keyboard navigation', async () => {
    const onPrev = vi.fn()
    const onNext = vi.fn()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <GatewayRequestDetailSheet
          id='synthetic-request-1'
          attemptId={null}
          onAttemptChange={vi.fn()}
          onClose={vi.fn()}
          hasPrev
          hasNext
          onNavigatePrev={onPrev}
          onNavigateNext={onNext}
        />
      </QueryClientProvider>
    )
    const reproLink = await screen.findByRole('link', {
      name: 'Reproduce in Model Tester',
    })
    expect(reproLink.getAttribute('href')).toContain(
      '/model-tester?model=synthetic-model&targetFormat=responses'
    )
    fireEvent.keyDown(window, { key: 'ArrowUp' })
    fireEvent.keyDown(window, { key: 'ArrowDown' })
    fireEvent.keyDown(window, { key: 'k' })
    fireEvent.keyDown(window, { key: 'j' })
    expect(onPrev).toHaveBeenCalledTimes(2)
    expect(onNext).toHaveBeenCalledTimes(2)

    // Modifier keys and editable inputs must not trigger j/k or arrow navigation.
    fireEvent.keyDown(window, { key: 'j', ctrlKey: true })
    fireEvent.keyDown(window, { key: 'k', metaKey: true })
    expect(onPrev).toHaveBeenCalledTimes(2)
    expect(onNext).toHaveBeenCalledTimes(2)

    const input = document.createElement('input')
    document.body.appendChild(input)
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    fireEvent.keyDown(input, { key: 'j' })
    fireEvent.keyDown(input, { key: 'k' })
    expect(onPrev).toHaveBeenCalledTimes(2)
    expect(onNext).toHaveBeenCalledTimes(2)
    input.remove()
  })

  it('shows the local error and links only to recorded resources for the selected attempt', async () => {
    vi.mocked(api.getProxyLogDetail).mockResolvedValueOnce({
      ...gatewayRequestFixture().attempts[0],
      status: 'failed',
      modelRequested: 'synthetic-model',
      modelActual: 'synthetic-upstream-model',
      retryCount: 0,
      routeId: 56,
      accountId: 34,
    })
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        attempts: [
          {
            ...gatewayRequestFixture().attempts[0],
            id: 17,
            channelId: 42,
            status: 'failed',
            httpStatus: 502,
            errorMessage: 'upstream gateway timeout',
          },
        ],
      })
    )
    renderDetail()
    const summary = await screen.findByText('Attempt 1')
    const disclosure = summary.closest('details')
    if (!disclosure) throw new Error('Missing attempt disclosure')
    disclosure.open = true
    fireEvent(disclosure, new Event('toggle'))

    const channelLink = await screen.findByRole('link', { name: 'Channel #42' })
    expect(channelLink).toHaveAttribute('href', '/channels?channelId=42')

    expect(
      await screen.findByRole('link', { name: 'Account #34' })
    ).toHaveAttribute('href', '/accounts?accountId=34')
    expect(screen.getByRole('link', { name: 'Route #56' })).toHaveAttribute(
      'href',
      '/token-routes?routeId=56'
    )
    expect(screen.getByText('upstream gateway timeout')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /copy attempt error/i })
    ).toBeNull()
  })

  it('retries clipboard denial with a redacted report and does not need to expand any attempt', async () => {
    const writeText = vi
      .fn()
      .mockRejectedValueOnce(new Error('denied'))
      .mockResolvedValue(undefined)
    const previous = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText },
    })
    try {
      vi.mocked(api.getGatewayRequest).mockResolvedValueOnce(
        gatewayRequestFixture({
          terminalStatus: 'output_interrupted',
          attempts: [
            {
              ...gatewayRequestFixture().attempts[0],
              status: 'failed',
              errorMessage: 'private details',
            },
          ],
        })
      )
      renderDetail()
      fireEvent.click(
        await screen.findByRole('button', { name: 'Copy redacted diagnostics' })
      )
      expect(
        await screen.findByText(/Check clipboard permissions/)
      ).toBeVisible()
      fireEvent.click(
        screen.getByRole('button', { name: 'Retry copying diagnostics' })
      )
      expect(
        await screen.findByText('Redacted diagnostics copied')
      ).toBeVisible()
      expect(screen.queryByText(/Check clipboard permissions/)).toBeNull()
      expect(writeText).toHaveBeenCalledTimes(2)
      for (const [payload] of writeText.mock.calls) {
        expect(JSON.parse(payload)).toMatchObject({
          terminalStatus: 'output_interrupted',
          httpStatus: 200,
          attempts: [
            {
              status: 'failed',
              httpStatus: 200,
              retryCount: 0,
              promptTokens: 0,
              completionTokens: null,
            },
          ],
        })
        expect(payload).not.toMatch(/private|synthetic/)
      }
      expect(api.getProxyLogDetail).not.toHaveBeenCalled()
    } finally {
      if (previous) Object.defineProperty(navigator, 'clipboard', previous)
      else Reflect.deleteProperty(navigator, 'clipboard')
    }
  })

  it('deduplicates waterfall legend and TimingCell when expanding a streamTiming attempt', async () => {
    const streamTiming = {
      headerMs: 120,
      firstReasoningMs: 260,
      firstTextMs: 520,
      lastContentMs: 1420,
      maxContentGapMs: 185,
      reasoningEvidence: 'visible' as const,
      decodeTokens: 180,
      decodeWindowMs: 900,
      decodeTps: 64.5,
      decodeStatus: 'measured' as const,
    }
    vi.mocked(api.getGatewayRequest).mockResolvedValue(
      gatewayRequestFixture({
        latencyMs: 1420,
        attempts: [
          {
            ...gatewayRequestFixture().attempts[0],
            id: 17,
            retryCount: 0,
            latencyMs: 1420,
            firstByteLatencyMs: 120,
            firstOutputLatencyMs: 260,
            isStream: true,
            streamTiming,
          },
        ],
      })
    )
    renderDetail()
    // Collapsed: summary waterfall displays the full stage legend for quick scanning.
    expect(
      await screen.findByTestId('attempt-waterfall-legend')
    ).toBeInTheDocument()

    // Expand the attempt: summary switches to compact bar while StreamTimingCard
    // takes ownership of the full stage legend and metrics, avoiding double legends
    // and redundant TimingCell.
    const disclosure = screen.getByText('Attempt 1').closest('details')
    if (!disclosure) throw new Error('Missing attempt disclosure')
    disclosure.open = true
    fireEvent(disclosure, new Event('toggle'))

    await waitFor(() =>
      expect(
        screen.queryByTestId('attempt-waterfall-legend')
      ).not.toBeInTheDocument()
    )
    expect(screen.getByTestId('attempt-waterfall')).toHaveAttribute(
      'data-waterfall-compact',
      'true'
    )
    expect(screen.getByTestId('stream-timing-card')).toBeInTheDocument()
    // Only StreamTimingCard shows the max content gap metric (no duplicate in summary).
    expect(screen.getByTestId('stream-timing-max-gap')).toHaveTextContent(
      '185ms'
    )
    expect(screen.getAllByText('185ms')).toHaveLength(1)
  })
})
