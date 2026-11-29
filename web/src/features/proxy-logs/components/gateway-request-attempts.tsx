import { Link } from '@tanstack/react-router'
import { Copy } from 'lucide-react'
import { useMemo, type Dispatch, type SetStateAction } from 'react'
import { useTranslation } from 'react-i18next'

import { ExpandableText } from '@/components/common/expandable-text'
import { HttpStatusBadge } from '@/components/common/http-status-badge'
import { ModelPill } from '@/components/common/model-pill'
import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import type { GatewayRequestDetail } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import {
  formatCurrency,
  formatDateTime,
  formatLatency,
  LATENCY_AUTO_SECONDS_OPTIONS,
} from '@/lib/format'
import { parseProxyLogPathMeta } from '@/lib/helpers/proxyLogPathMeta'
import { toast } from '@/lib/toast'

import type { useProxyLog } from '../api'
import { AttemptWaterfall } from './attempt-waterfall'
import { BillingSection } from './proxy-log-detail-sheet'
import { RelayBridgeTraceCard } from './relay-bridge-trace'
import { StreamTimingCard } from './stream-timing-card'
import { TimingCell } from './timing-cell'
import { UsageCell } from './usage-cell'

export function GatewayRequestAttempts({
  detail,
  locale,
  selectedId,
  setAttemptId,
  attemptQuery,
}: {
  detail: GatewayRequestDetail
  locale: string
  selectedId?: number
  setAttemptId: Dispatch<SetStateAction<number | null>>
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
  // The API orders rows by retryCount. A jump is independent of the row count.
  const hasOrdinalGap = detail.attempts.some(({ retryCount }, i, rows) => {
    const previous = i === 0 ? -1 : rows[i - 1].retryCount
    return previous !== null && retryCount !== null && retryCount > previous + 1
  })
  return (
    <section className='space-y-3 border-t pt-4'>
      <h3 className='text-sm font-semibold'>
        {t('requestLogs.attemptsTitle', {
          count: detail.attemptCount,
        })}
      </h3>
      <p className='text-muted-foreground text-xs leading-5'>
        {t('requestLogs.attemptsHint')}
      </p>
      {detail.attemptCount === 0 && (
        <p className='bg-muted/30 rounded-lg border p-4 text-sm'>
          {t('requestLogs.noAttempts')}
        </p>
      )}
      {(detail.partial || detail.attemptCount !== detail.attempts.length) && (
        <p role='status' className='text-warning-soft-fg text-sm'>
          {t('requestLogs.partialAttempts', {
            recorded: detail.attempts.length,
            expected: detail.attemptCount,
          })}
        </p>
      )}
      {hasOrdinalGap && (
        <p role='status' className='text-warning-soft-fg text-sm'>
          {t('proxyLogs.detail.attempts.partialOrdinalGap')}
        </p>
      )}
      <ol className='space-y-2'>
        {detail.attempts.map((attempt) => {
          const isSelectedAttempt = selectedId === attempt.id
          const effectiveStreamTiming =
            attempt.streamTiming ??
            (isSelectedAttempt
              ? (attemptQuery.data?.streamTiming ?? null)
              : null)
          const effectiveConversion =
            attempt.conversion ??
            (isSelectedAttempt ? (attemptQuery.data?.conversion ?? null) : null)
          const effectiveChannelId =
            attempt.channelId ??
            (isSelectedAttempt ? (attemptQuery.data?.channelId ?? null) : null)
          const parsedErrorMessage = attempt.errorMessage
            ? parseProxyLogPathMeta(attempt.errorMessage).errorMessage
            : null

          return (
            <li key={attempt.id} className='rounded-lg border'>
              <details
                open={isSelectedAttempt}
                onToggle={(event) => {
                  if (event.currentTarget.open) setAttemptId(attempt.id)
                  else
                    setAttemptId((current) =>
                      current === attempt.id ? null : current
                    )
                }}
              >
                <summary className='focus-visible:ring-ring cursor-pointer rounded-lg p-3 outline-none focus-visible:ring-2'>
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
                      <HttpStatusBadge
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
                    {effectiveChannelId ? (
                      <Link
                        to='/channels'
                        search={{ channelId: effectiveChannelId }}
                        className='text-primary shrink-0 font-mono hover:underline'
                      >
                        {`${t('proxyLogs.detail.channel')} #${effectiveChannelId}`}
                      </Link>
                    ) : null}
                  </div>
                  {effectiveStreamTiming ? (
                    <div className='flex flex-wrap items-center justify-between gap-3'>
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
                  ) : (
                    <>
                      <div className='grid grid-cols-2 gap-4'>
                        <TimingCell {...attempt} />
                        <UsageCell log={attempt} />
                      </div>
                      <p className='text-muted-foreground text-xs tabular-nums'>
                        {t('requestLogs.estimatedCost')}:{' '}
                        {attempt.estimatedCost == null
                          ? t('requestLogs.unknown')
                          : formatCurrency(attempt.estimatedCost, {
                              fractionDigits: 6,
                            })}
                      </p>
                    </>
                  )}
                  {parsedErrorMessage && (
                    <div className='flex items-start gap-2'>
                      <div className='min-w-0 flex-1'>
                        <ExpandableText text={parsedErrorMessage} />
                      </div>
                      <Button
                        type='button'
                        size='icon-xs'
                        variant='ghost'
                        className='shrink-0'
                        aria-label={t('requestLogs.copyAttemptError')}
                        onClick={async () => {
                          if (await copyText(parsedErrorMessage)) {
                            toast.success(t('common.copied'))
                          } else {
                            toast.error(t('requestLogs.copyFailed'))
                          }
                        }}
                      >
                        <Copy className='size-3.5' aria-hidden='true' />
                      </Button>
                    </div>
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
                      {attemptQuery.data?.billingDetails && (
                        <BillingSection
                          billing={attemptQuery.data.billingDetails}
                        />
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
