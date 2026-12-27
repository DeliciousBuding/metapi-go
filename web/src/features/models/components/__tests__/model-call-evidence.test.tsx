import '@testing-library/jest-dom/vitest'
import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import '@/i18n/config'
import { api, type GatewayRequest } from '@/lib/api'

import { ModelCallEvidence } from '../model-call-evidence'
import { render } from './diagnostic-render'

const model = 'vendor/a & b'
const call: GatewayRequest = {
  id: 'synthetic-call',
  externalRequestId: null,
  modelRequested: model,
  downstreamApiKeyId: 7,
  downstreamPath: '/v1/responses',
  transport: 'http',
  terminalStatus: 'completed',
  reasonCode: null,
  httpStatus: 200,
  outputStarted: true,
  firstByteLatencyMs: 0,
  firstOutputLatencyMs: null,
  latencyMs: 120,
  startedAt: '2026-10-16T01:00:00Z',
  endedAt: '2026-10-16T01:00:00.120Z',
  attemptCount: 1,
}
function page(...items: GatewayRequest[]) {
  return {
    items,
    total: items.length,
    page: 1,
    pageSize: 20,
    summary: {
      totalCount: items.length,
      completedCount: 0,
      failedCount: 0,
      cancelledCount: 0,
      rejectedCount: 0,
    },
    coverageStartedAt: null,
  }
}
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('checks exact identities within search results and distinguishes cancellation from failure', async () => {
  const list = vi
    .spyOn(api, 'getGatewayRequests')
    .mockResolvedValue(
      page(
        { ...call, id: 'different-model', modelRequested: model + '-mini' },
        { ...call, id: 'different-key', downstreamApiKeyId: 8 },
        { ...call, id: 'cancel', terminalStatus: 'client_cancelled' },
        { ...call, id: 'reject', terminalStatus: 'rejected_policy' }
      )
    )
  render(<ModelCallEvidence model={model} downstreamKeyId={7} />)
  expect(
    await screen.findByRole('link', { name: /Latest · Client cancelled/ })
  ).toHaveAttribute(
    'href',
    '/proxy-logs?q=vendor%2Fa+%26+b&downstreamKeyId=7&requestId=cancel'
  )
  expect(
    screen.getByRole('link', {
      name: /Last failure or rejection · Admission rejected/,
    })
  ).toHaveAttribute(
    'href',
    '/proxy-logs?q=vendor%2Fa+%26+b&downstreamKeyId=7&requestId=reject'
  )
  expect(screen.queryByText(/Completed/)).not.toBeInTheDocument()
  expect(list).toHaveBeenCalledExactlyOnceWith({
    kind: 'usage',
    search: model,
    downstreamKeyId: 7,
    limit: 20,
    offset: 0,
  })
})

it('distinguishes loading and unavailable history from a bounded search without an exact match', async () => {
  const list = vi
    .spyOn(api, 'getGatewayRequests')
    .mockRejectedValueOnce(new Error('forbidden'))
    .mockResolvedValueOnce(
      page({ ...call, modelRequested: model + '-preview' })
    )
  render(<ModelCallEvidence model={model} />)
  expect(screen.getByRole('status')).toBeVisible()
  expect(await screen.findByText(/Call history unavailable/)).toBeVisible()
  expect(screen.queryByText(/No exact model match/)).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(
    await screen.findByText(/No exact model match in the latest 20/)
  ).toBeVisible()
  expect(list).toHaveBeenCalledTimes(2)
  expect(
    screen.getByRole('link', { name: 'Search usage logs' })
  ).toHaveAttribute('href', '/proxy-logs?q=vendor%2Fa+%26+b')
})
