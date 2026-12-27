// @vitest-environment node
import { describe, expect, it } from 'vitest'

import type { GatewayRequestDetail } from '@/lib/api'

import { requestDiagnostics } from '../lib/request-diagnostics'
import { gatewayRequestFixture } from './gateway-request-fixture'

describe('public issue diagnostics', () => {
  it('copies only typed observations, keeping failed usage, zeroes and an ordinal gap distinct', () => {
    const privateText =
      'sk-synthetic user@example.invalid https://private.invalid/ body'
    const attempt = {
      ...gatewayRequestFixture().attempts[0],
      modelRequested: privateText,
      modelActual: privateText,
      siteName: privateText,
      username: privateText,
      errorMessage: privateText,
      channelId: 725,
      conversion: { requestSteps: [privateText] },
      streamTiming: { decodeStatus: privateText },
      requestBody: privateText,
      requestHeaders: { authorization: privateText },
      billingDetails: { customer: privateText },
    }
    const detail = gatewayRequestFixture({
      id: privateText,
      externalRequestId: privateText,
      downstreamPath: privateText,
      downstreamKeyName: privateText,
      modelRequested: privateText,
      reasonCode: privateText,
      attemptCount: 2,
      attempts: [
        {
          ...attempt,
          retryCount: 0,
          status: 'failed',
          httpStatus: 503,
          latencyMs: null,
          promptTokens: 6,
        },
        {
          ...attempt,
          retryCount: 2,
          latencyMs: 0,
          estimatedCost: 0,
          isStream: false,
          cacheReadTokens: 1,
        },
      ],
    })
    expect(JSON.parse(requestDiagnostics(detail))).toEqual({
      terminalStatus: 'completed',
      transport: 'http',
      outputStarted: true,
      httpStatus: 200,
      latencyMs: 120,
      firstByteLatencyMs: 0,
      firstOutputLatencyMs: null,
      promptTokens: null,
      completionTokens: null,
      totalTokens: null,
      estimatedCost: null,
      usagePartial: null,
      attemptCount: 2,
      recorded: 2,
      partial: false,
      ordinalGap: true,
      attempts: [
        {
          retryCount: 0,
          status: 'failed',
          httpStatus: 503,
          isStream: null,
          latencyMs: null,
          firstByteLatencyMs: null,
          firstOutputLatencyMs: null,
          promptTokens: 6,
          completionTokens: null,
          totalTokens: null,
          estimatedCost: null,
          cacheReadTokens: null,
          cacheCreationTokens: null,
        },
        {
          retryCount: 2,
          status: 'success',
          httpStatus: 200,
          isStream: false,
          latencyMs: 0,
          firstByteLatencyMs: null,
          firstOutputLatencyMs: null,
          promptTokens: 0,
          completionTokens: null,
          totalTokens: null,
          estimatedCost: 0,
          cacheReadTokens: 1,
          cacheCreationTokens: null,
        },
      ],
    })
  })

  it('rejects strings in numeric, boolean and enum fields even if a response bypasses parsing', () => {
    const injected = 'private.invalid'
    const malformed = {
      ...gatewayRequestFixture(),
      terminalStatus: injected,
      transport: injected,
      outputStarted: injected,
      latencyMs: injected,
      usagePartial: injected,
      partial: injected,
      attemptCount: injected,
      attempts: [
        {
          ...gatewayRequestFixture().attempts[0],
          retryCount: null,
          isStream: injected,
          status: injected,
          httpStatus: 700,
          completionTokens: injected,
          estimatedCost: injected,
          firstOutputLatencyMs: injected,
        },
      ],
    } as unknown as GatewayRequestDetail
    const report = requestDiagnostics(malformed)
    expect(report).not.toContain(injected)
    expect(JSON.parse(report)).toMatchObject({
      terminalStatus: null,
      transport: null,
      outputStarted: null,
      latencyMs: null,
      attempts: [{ status: null, httpStatus: null, retryCount: null }],
    })
  })

  it.each([
    ['rejected_policy', 0, false],
    ['client_cancelled', 2, true],
  ] as const)(
    'preserves %s and never manufactures a dispatch or WebSocket response',
    (terminalStatus, attemptCount, partial) => {
      const detail = gatewayRequestFixture({
        terminalStatus,
        attemptCount,
        attempts: [],
        transport: 'websocket',
        httpStatus: 101,
      })
      expect(JSON.parse(requestDiagnostics(detail))).toMatchObject({
        terminalStatus,
        attemptCount,
        partial,
        httpStatus: null,
        recorded: 0,
        attempts: [],
      })
    }
  )
})
