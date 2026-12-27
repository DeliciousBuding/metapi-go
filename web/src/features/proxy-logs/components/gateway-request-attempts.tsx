import { Link } from '@tanstack/react-router'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ExpandableText } from '@/components/common/expandable-text'
import { ModelPill } from '@/components/common/model-pill'
import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { Skeleton } from '@/components/ui/skeleton'
import type { GatewayRequestDetail } from '@/lib/api'
import {
  formatCurrency,
  formatDateTime,
  formatLatency,
  LATENCY_AUTO_SECONDS_OPTIONS,
} from '@/lib/format'
import { parseProxyLogPathMeta } from '@/lib/helpers/proxyLogPathMeta'

import type { useProxyLog } from '../api'
import { sharedLogFilters } from '../lib/proxy-logs-schema'
import { attemptHistory } from '../lib/request-diagnostics'
import { AttemptOutcome } from './attempt-outcome'
import { AttemptResourceLink } from './attempt-resource-link'
import { AttemptWaterfall } from './attempt-waterfall'
import { BillingSection } from './proxy-log-detail-sheet'
import { RelayBridgeTraceCard } from './relay-bridge-trace'
import { StreamTimingCard } from './stream-timing-card'
import { TimingCell } from './timing-cell'
import { UsageCell } from './usage-cell'

function revealAttempt(element: HTMLElement | null) {
  element?.scrollIntoView?.({ block: 'nearest' })
}

export function GatewayRequestAttempts({
  detail,
  locale,
  selectedId,
  onAttemptChange,
  attemptQuery,
}: {
  detail: GatewayRequestDetail
  locale: string
  selectedId?: number
  onAttemptChange: (attemptId: number | null) => void
  attemptQuery: ReturnType<typeof useProxyLog>
}) {
  const { t } = useTranslation()
  const scaleMaxMs = useMemo(() => {
    const values = [
      detail.latencyMs,
      ...detail.attempts.map((attempt) => attempt.latencyMs ?? 0),
    ].filter((v) => typeof v === 'number' && Number.isFinite(v) && v > 0)
    return values.length > 0 ? Math.max(...values) : 0
  }, [detail])
  const { recorded, partial, ordinalGap } = attemptHistory(detail)
  return (
    <section className='space-y-3 border-t pt-4'>
      <h3 className='text-sm font-semibold'>
        {t('requestLogs.attemptsTitle', {
          count: detail.attemptCount,
        })}
      </h3>
      {recorded > 0 && (
        <p className='text-muted-foreground text-xs leading-5'>
          {t('requestLogs.attemptsHint')}
        </p>
      )}
      {!partial && detail.attemptCount === 0 && (
        <p className='bg-muted/30 rounded-lg border p-4 text-sm'>
          {t('requestLogs.noAttempts')}
        </p>
      )}
      {partial && (
        <p role='status' className='text-warning-soft-fg text-sm'>
          {t('requestLogs.partialAttempts', {
            recorded,
            expected: detail.attemptCount,
          })}
        </p>
      )}
      {ordinalGap && (
        <p role='status' className='text-warning-soft-fg text-sm'>
          {t('proxyLogs.detail.attempts.partialOrdinalGap')}
        </p>
      )}
      <ol className='space-y-2'>
        {detail.attempts.map((attempt) => {
          const isSelectedAttempt = selectedId === attempt.id
          const extra =
            isSelectedAttempt && !attemptQuery.isError
              ? attemptQuery.data
              : undefined
          const resources = {
            accountId: extra?.accountId,
            routeId: extra?.routeId,
            channelId: attempt.channelId ?? extra?.channelId,
            upstreamGrantId: extra?.upstreamGrantId,
            upstreamChannelId: extra?.upstreamChannelId,
          }
          const effectiveStreamTiming =
            attempt.streamTiming ?? extra?.streamTiming ?? null
          const effectiveConversion = attempt.conversion ?? extra?.conversion
          const parsedErrorMessage = attempt.errorMessage
            ? parseProxyLogPathMeta(attempt.errorMessage).errorMessage
            : null

          return (
            <li key={attempt.id} className='rounded-lg border'>
              <details
                open={isSelectedAttempt}
                onToggle={(event) => {
                  // A URL change also emits toggle. Only navigate for a user change.
                  const open = event.currentTarget.open
                  if (open !== isSelectedAttempt)
                    onAttemptChange(open ? attempt.id : null)
                }}
              >
                <summary
                  ref={isSelectedAttempt ? revealAttempt : undefined}
                  className='focus-visible:ring-ring cursor-pointer rounded-lg p-3 outline-none focus-visible:ring-2'
                >
                  <div className='space-y-2'>
                    <span className='ms-1 inline-flex max-w-full flex-wrap items-center gap-2 text-sm'>
                      <span className='font-medium'>
                        {t('requestLogs.attempt', {
                          ordinal:
                            attempt.retryCount === null
                              ? t('requestLogs.unknown')
                              : attempt.retryCount + 1,
                        })}
                      </span>
                      {attempt.retryCount !== null &&
                        attempt.retryCount > 0 && (
                          <span className='text-muted-foreground text-xs'>
                            {t('requestLogs.retryOrdinal', {
                              ordinal: attempt.retryCount,
                            })}
                          </span>
                        )}
                      <AttemptOutcome
                        status={attempt.status}
                        httpStatus={attempt.httpStatus}
                      />
                      <span className='text-muted-foreground tabular-nums'>
                        {attempt.latencyMs === null
                          ? t('requestLogs.unknown')
                          : formatLatency(
                              attempt.latencyMs,
                              LATENCY_AUTO_SECONDS_OPTIONS
                            )}
                      </span>
                    </span>
                    <AttemptWaterfall
                      latencyMs={attempt.latencyMs}
                      firstByteLatencyMs={attempt.firstByteLatencyMs}
                      firstOutputLatencyMs={attempt.firstOutputLatencyMs}
                      isStream={attempt.isStream}
                      streamTiming={effectiveStreamTiming}
                      scaleMaxMs={scaleMaxMs}
                      compact={
                        isSelectedAttempt && effectiveStreamTiming !== null
                      }
                    />
                  </div>
                </summary>
                <div className='space-y-3 border-t p-3'>
                  {attempt.modelActual && (
                    <ModelPill model={attempt.modelActual} />
                  )}
                  <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs break-all'>
                    <span>
                      {[attempt.siteName, attempt.username]
                        .filter(Boolean)
                        .join(' · ') || t('requestLogs.unknownCandidate')}{' '}
                      · {formatDateTime(attempt.createdAt, locale)}
                    </span>
                  </div>
                  <div className='flex flex-wrap items-center gap-x-4 gap-y-2 text-sm'>
                    <Link
                      to='/proxy-logs'
                      search={(prev) => ({
                        ...sharedLogFilters(prev),
                        view: 'attempts',
                        attemptId: attempt.id,
                      })}
                      className='text-primary focus-visible:ring-ring rounded hover:underline focus-visible:ring-2'
                    >
                      {t('requestLogs.attemptDetail')}
                    </Link>
                    <AttemptResourceLink
                      resource='account'
                      detail={resources}
                    />
                    <AttemptResourceLink
                      resource='channel'
                      detail={resources}
                    />
                    <AttemptResourceLink resource='route' detail={resources} />
                  </div>
                  <div className='flex flex-wrap items-center justify-between gap-3'>
                    {!effectiveStreamTiming && <TimingCell {...attempt} />}
                    <UsageCell log={attempt} />
                    <p className='text-muted-foreground text-xs tabular-nums'>
                      {t('requestLogs.estimatedCost')}:{' '}
                      {attempt.estimatedCost == null
                        ? t('requestLogs.unknown')
                        : formatCurrency(attempt.estimatedCost, {
                            fractionDigits: 6,
                          })}
                    </p>
                  </div>
                  {parsedErrorMessage && (
                    <ExpandableText text={parsedErrorMessage} />
                  )}
                  {effectiveStreamTiming && (
                    <StreamTimingCard
                      streamTiming={effectiveStreamTiming}
                      latencyMs={attempt.latencyMs}
                    />
                  )}
                  {effectiveConversion && (
                    <RelayBridgeTraceCard conversion={effectiveConversion} />
                  )}
                  {isSelectedAttempt && (
                    <>
                      <QueryErrorBanner
                        error={attemptQuery.error}
                        messageKey='requestLogs.attemptError'
                        onRetry={() => void attemptQuery.refetch()}
                        isRetrying={attemptQuery.isFetching}
                      />
                      {attemptQuery.isLoading && (
                        <Skeleton className='h-12 w-full' />
                      )}
                      {extra?.billingDetails && (
                        <BillingSection billing={extra.billingDetails} />
                      )}
                    </>
                  )}
                </div>
              </details>
            </li>
          )
        })}
      </ol>
    </section>
  )
}
