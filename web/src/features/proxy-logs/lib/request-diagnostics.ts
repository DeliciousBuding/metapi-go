import type { GatewayRequestDetail } from '@/lib/api'
import { gatewayRequestStatusSchema } from '@/lib/api/gateway-requests'

type Attempt = GatewayRequestDetail['attempts'][number]

// Dispatch count, persisted rows and observed retry ordinals are independent.
export function attemptHistory(detail: GatewayRequestDetail) {
  const recorded = detail.attempts.length
  const partial = detail.partial === true || detail.attemptCount !== recorded
  const ordinalGap = detail.attempts.some(({ retryCount }, i, rows) => {
    const previous = i === 0 ? -1 : rows[i - 1].retryCount
    return previous !== null && retryCount !== null && retryCount > previous + 1
  })
  const unknownOrdinals = detail.attempts.some(
    (attempt) => attempt.retryCount === null
  )
  return {
    recorded,
    partial,
    ordinalGap: !ordinalGap && (unknownOrdinals || partial) ? null : ordinalGap,
  }
}

function measurement(value: unknown) {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0
    ? value
    : null
}

function flag(value: unknown) {
  return typeof value === 'boolean' ? value : null
}

function observations(row: GatewayRequestDetail | Attempt) {
  const code = measurement(row.httpStatus)
  return {
    httpStatus:
      code !== null && Number.isInteger(code) && code >= 100 && code <= 599
        ? code
        : null,
    latencyMs: measurement(row.latencyMs),
    firstByteLatencyMs: measurement(row.firstByteLatencyMs),
    firstOutputLatencyMs: measurement(row.firstOutputLatencyMs),
    promptTokens: measurement(row.promptTokens),
    completionTokens: measurement(row.completionTokens),
    totalTokens: measurement(row.totalTokens),
    estimatedCost: measurement(row.estimatedCost),
  }
}

// Public issue payload. Never spread a server object, copy free text (including
// reasonCode), or depend on the transport parser having stripped extra fields.
export function requestDiagnostics(detail: GatewayRequestDetail): string {
  const transport =
    detail.transport === 'http' || detail.transport === 'websocket'
      ? detail.transport
      : null
  const outcome = gatewayRequestStatusSchema.safeParse(detail.terminalStatus)
  const request = {
    terminalStatus: outcome.success ? outcome.data : null,
    transport,
    outputStarted: flag(detail.outputStarted),
    ...observations(detail),
    usagePartial: flag(detail.usagePartial),
    attemptCount: measurement(detail.attemptCount),
    ...attemptHistory(detail),
    attempts: detail.attempts.map((attempt) => ({
      retryCount: measurement(attempt.retryCount),
      status:
        attempt.status === 'success' || attempt.status === 'failed'
          ? attempt.status
          : null,
      isStream: flag(attempt.isStream),
      ...observations(attempt),
      cacheReadTokens: measurement(attempt.cacheReadTokens),
      cacheCreationTokens: measurement(attempt.cacheCreationTokens),
    })),
  }
  // The WebSocket upgrade response is not the HTTP status of an individual turn.
  if (transport !== 'http') request.httpStatus = null
  return JSON.stringify(request, null, 2)
}
