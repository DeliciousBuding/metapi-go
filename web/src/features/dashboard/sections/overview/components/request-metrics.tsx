import { Link } from '@tanstack/react-router'
import { Activity, Coins, ShieldCheck, Timer } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { KpiValue } from '@/components/ui/kpi-value'
import { Skeleton } from '@/components/ui/skeleton'
import { toBcp47 } from '@/i18n/languages'
import type { OverviewPeriod } from '@/lib/api'
import {
  formatCurrency,
  formatDateTime,
  formatInt,
  formatLatency,
} from '@/lib/format'

import { useOverviewReport } from '../use-overview-report'

export function RequestMetrics({ period = '7d' }: { period?: OverviewPeriod }) {
  const { t, i18n } = useTranslation()
  const query = useOverviewReport(period)
  const summary = query.data?.summary
  const requestSummary = query.data?.requestSummary
  const gatewaySummary = query.data?.gatewayRequestSummary
  const useGatewayOutcomes = gatewaySummary !== undefined
  const displayedCount =
    gatewaySummary?.totalCount ?? requestSummary?.totalCount
  const completedCount =
    gatewaySummary?.completedCount ?? requestSummary?.successCount
  const hasRequests = displayedCount !== undefined && displayedCount > 0
  const success =
    displayedCount && completedCount !== undefined
      ? `${((completedCount / displayedCount) * 100).toFixed(1)}%`
      : '—'
  let successHint = '—'
  if (requestSummary) {
    successHint = hasRequests
      ? t('dashboard.operations.failures', {
          count: requestSummary.failedCount,
        })
      : t('dashboard.operations.noCorrelatedRequests')
  }
  if (gatewaySummary) {
    successHint = hasRequests
      ? t('requestLogs.outcomeCounts', {
          failed: gatewaySummary.failedCount,
          cancelled: gatewaySummary.cancelledCount,
          rejected: gatewaySummary.rejectedCount,
        })
      : t('requestLogs.noRequests')
  }
  const hasAttempts = (summary?.totalCount ?? 0) > 0
  const avgLatencyText =
    hasAttempts && summary?.averageLatencyMs != null
      ? formatLatency(summary.averageLatencyMs, {
          autoSeconds: true,
          secondsDigits: 1,
          spaced: true,
        })
      : '—'
  const avgFirstByteText =
    hasAttempts && summary?.averageFirstByteMs != null
      ? formatLatency(summary.averageFirstByteMs, {
          autoSeconds: true,
          secondsDigits: 1,
          spaced: true,
        })
      : '—'

  const metrics = [
    {
      title: useGatewayOutcomes
        ? 'requestLogs.requestCount'
        : 'dashboard.operations.requests',
      value: displayedCount !== undefined ? formatInt(displayedCount) : '—',
      hint: useGatewayOutcomes ? null : t('dashboard.operations.requestHint'),
      isRate: false,
      icon: Activity,
      view: useGatewayOutcomes ? 'requests' : 'attempts',
    },
    {
      title: useGatewayOutcomes
        ? 'requestLogs.completionRate'
        : 'dashboard.operations.requestSuccess',
      value: success,
      hint: successHint,
      icon: ShieldCheck,
      view: useGatewayOutcomes ? 'requests' : 'attempts',
      isRate: true,
    },
    {
      title: 'dashboard.operations.avgLatency',
      value: avgLatencyText,
      hint: (
        <>
          {t('dashboard.operations.avgFirstByte')}{' '}
          <span>{avgFirstByteText}</span>
        </>
      ),
      isRate: false,
      icon: Timer,
      view: 'attempts',
    },
    {
      title: 'dashboard.operations.cost',
      value:
        summary?.totalCost != null ? formatCurrency(summary.totalCost) : '—',
      hint: t('dashboard.operations.costHint'),
      isRate: false,
      icon: Coins,
      view: 'attempts',
    },
  ] as const

  return (
    <section
      className='space-y-3'
      aria-label={t('dashboard.operations.serviceOverview')}
    >
      <QueryErrorBanner
        error={query.error}
        messageKey='dashboard.operations.loadError'
        onRetry={() => void query.refetch()}
        isRetrying={query.isFetching}
      />
      <div className='bg-card grid grid-cols-2 overflow-hidden rounded-xl border xl:grid-cols-4'>
        {metrics.map((metric) => {
          const Icon = metric.icon
          const isRate = metric.isRate
          return (
            <Link
              key={metric.title}
              to='/proxy-logs'
              search={{
                ...query.data?.window,
                view: metric.view,
                // Gateway failures include interrupted output and gateway
                // errors. No single status represents the whole rate.
                ...(!useGatewayOutcomes && isRate
                  ? { status: 'failed' as const }
                  : {}),
              }}
              className='hover:bg-muted/40 focus-visible:ring-ring flex min-w-0 flex-col gap-2 border-b p-4 transition-colors outline-none last:border-r-0 odd:border-r focus-visible:ring-2 focus-visible:ring-inset xl:border-r xl:border-b-0 [&:nth-last-child(-n+2)]:border-b-0'
            >
              <div className='flex min-h-7 items-center gap-2 text-xs font-medium sm:text-sm xl:min-h-8'>
                <Icon
                  aria-hidden='true'
                  className={
                    isRate &&
                    hasRequests &&
                    (gatewaySummary?.failedCount ?? requestSummary?.failedCount)
                      ? 'text-warning-soft-fg size-4 shrink-0'
                      : 'text-muted-foreground size-4 shrink-0'
                  }
                />
                {t(metric.title)}
              </div>
              {query.isLoading ? (
                <Skeleton className='h-8 w-24' />
              ) : (
                <KpiValue className='text-2xl wrap-anywhere xl:text-3xl'>
                  {metric.value}
                </KpiValue>
              )}
              {metric.hint && (
                <span className='text-muted-foreground text-2xs leading-4'>
                  {metric.hint}
                </span>
              )}
            </Link>
          )
        })}
      </div>
      <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-x-6 gap-y-1.5 text-xs leading-5'>
        {summary && (
          <Link
            to='/proxy-logs'
            search={{ ...query.data?.window, view: 'attempts' }}
            className='hover:text-primary flex flex-wrap gap-x-4 gap-y-1 tabular-nums hover:underline'
          >
            <span>
              {t('dashboard.operations.attempts')}{' '}
              <span className='text-foreground font-medium'>
                {formatInt(summary.totalCount)}
              </span>
            </span>
            <span>
              {t('dashboard.operations.tokens')}{' '}
              <span className='text-foreground font-medium'>
                {formatInt(summary.totalTokensAll)}
              </span>
            </span>
          </Link>
        )}
        {gatewaySummary && (
          <p>
            {t('requestLogs.observedHint')}{' '}
            {gatewaySummary.coverageStartedAt
              ? t('requestLogs.coverage', {
                  time: formatDateTime(
                    gatewaySummary.coverageStartedAt,
                    toBcp47(i18n.language)
                  ),
                })
              : t('requestLogs.noCoverage')}
          </p>
        )}
      </div>
    </section>
  )
}
