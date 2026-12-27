import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { QuietRefreshStatus } from '@/components/common/quiet-refresh-status'
import { Button } from '@/components/ui/button'
import {
  SegmentedControl,
  SegmentedControlItem,
} from '@/components/ui/segmented-control'
import { useDelayedSpin } from '@/hooks/use-quiet-refresh'
import { api, type OverviewPeriod } from '@/lib/api'
import { formatCurrency, formatInt } from '@/lib/format'
import { cn } from '@/lib/utils'

import { AnnouncementBanner } from '../../components/announcement-banner'
import { OnboardingChecklist } from '../../components/onboarding-checklist'
import { AttentionPanel } from './components/attention-panel'
import { MaintenancePanel } from './components/maintenance-panel'
import { ModelUsagePanel } from './components/model-usage-panel'
import { RequestMetrics } from './components/request-metrics'
import { RequestTrend } from './components/request-trend'
import { UpstreamHealthPanel } from './components/upstream-health-panel'
import { useOverviewReport } from './use-overview-report'

type ResourceSnapshot = {
  upstreamChannelCount?: number | null
  siteCount?: number | null
  accountCount?: number | null
  totalAccounts?: number | null
  activeAccounts?: number | null
  totalBalance?: number | null
  todayCheckin?: {
    total: number
    success: number
    skipped: number
    failed: number
  } | null
}

const PERIOD_KEY = 'metapi.overview.period'
const PERIODS: OverviewPeriod[] = ['24h', '7d', '30d', 'all']

function readPeriod(): OverviewPeriod {
  try {
    const saved = localStorage.getItem(PERIOD_KEY) as OverviewPeriod | null
    if (saved && PERIODS.includes(saved)) return saved
  } catch {
    /* Storage can be unavailable; range selection still works. */
  }
  return '7d'
}

export function OverviewSection() {
  const { t } = useTranslation()
  const [period, setPeriod] = useState<OverviewPeriod>(readPeriod)
  function selectPeriod(value: OverviewPeriod) {
    setPeriod(value)
    try {
      localStorage.setItem(PERIOD_KEY, value)
    } catch {
      /* Keep the current in-memory selection. */
    }
  }
  const report = useOverviewReport(period)
  const snapshot = useQuery({
    queryKey: ['dashboard-snapshot'],
    queryFn: () => api.getDashboardSnapshot() as Promise<ResourceSnapshot>,
    refetchInterval: 30_000,
  })
  const isRefreshing = report.isFetching || snapshot.isFetching
  const showRefreshSpin = useDelayedSpin(isRefreshing)
  const updatedAt = Math.max(
    report.dataUpdatedAt ?? 0,
    snapshot.dataUpdatedAt ?? 0
  )
  const hasRefreshError = Boolean(report.isError || snapshot.isError)
  const data = snapshot.data
  const accounts = data?.totalAccounts ?? data?.accountCount
  const results = report.data
  const gateway = results?.gatewayRequestSummary
  const requestCount =
    gateway?.totalCount ?? results?.requestSummary?.totalCount
  const noTraffic =
    !report.isError && results?.summary?.totalCount === 0 && requestCount === 0
  const unconfigured =
    noTraffic &&
    accounts === 0 &&
    data?.upstreamChannelCount === 0 &&
    !gateway?.coverageStartedAt
  const showTrend = !report.isError && (requestCount ?? 0) > 0
  const showAttempts =
    !report.isError && (results?.summary?.totalCount ?? 0) > 0
  return (
    <div className='flex flex-col gap-4'>
      <AttentionPanel
        checkinFailures={
          snapshot.isError ? undefined : data?.todayCheckin?.failed
        }
      />
      <QueryErrorBanner
        error={snapshot.error}
        messageKey='dashboard.overview.error.snapshotLoad'
        onRetry={() => void snapshot.refetch()}
        isRetrying={snapshot.isFetching}
      />
      {results && data && !hasRefreshError && (
        <OnboardingChecklist
          report={results}
          accountCount={accounts ?? undefined}
          upstreamChannelCount={data.upstreamChannelCount ?? undefined}
        />
      )}
      <AnnouncementBanner />
      <div className='flex min-w-0 flex-wrap items-center gap-2'>
        {!unconfigured && (
          <SegmentedControl
            aria-label={t('dashboard.operations.rangeLabel')}
            className='grid min-w-0 flex-1 grid-cols-4 sm:inline-flex sm:flex-none'
          >
            {PERIODS.map((value) => (
              <SegmentedControlItem
                key={value}
                active={period === value}
                onClick={() => selectPeriod(value)}
                className='h-auto min-w-0 shrink px-1.5 whitespace-normal sm:px-3 sm:whitespace-nowrap'
              >
                {t(`dashboard.operations.period.${value}`)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        )}
        <Button
          variant='outline'
          size='icon'
          aria-label={t('dashboard.operations.refresh')}
          disabled={isRefreshing}
          onClick={() => {
            void report.refetch()
            void snapshot.refetch()
          }}
        >
          <RefreshCw
            className={showRefreshSpin ? 'size-4 animate-spin' : 'size-4'}
          />
        </Button>
        <QuietRefreshStatus updatedAt={updatedAt} hasError={hasRefreshError} />
      </div>
      {noTraffic ? (
        !unconfigured && (
          <p className='text-muted-foreground text-sm'>
            {t('dashboard.operations.noRequests')}
          </p>
        )
      ) : (
        <RequestMetrics period={period} />
      )}
      {(showTrend || showAttempts) && (
        <div
          className={cn(
            'grid min-w-0 gap-4',
            showTrend &&
              showAttempts &&
              'xl:grid-cols-[minmax(0,1.7fr)_minmax(320px,1fr)]'
          )}
        >
          {showTrend && <RequestTrend period={period} />}
          {showAttempts && <ModelUsagePanel period={period} />}
        </div>
      )}
      {showAttempts && <UpstreamHealthPanel period={period} />}
      {!unconfigured && !report.isPending && !snapshot.isPending && (
        <>
          <section
            className='space-y-2 rounded-lg border px-4 py-3'
            aria-label={t('dashboard.operations.resources')}
          >
            <div className='text-muted-foreground flex flex-wrap items-center gap-x-6 gap-y-2 text-xs'>
              <span className='text-foreground font-medium'>
                {t('dashboard.operations.resources')}
              </span>
              <Link to='/sites' className='hover:text-primary'>
                {t('dashboard.operations.siteCount', {
                  value: formatInt(data?.siteCount ?? null),
                })}
              </Link>
              <Link to='/accounts' className='hover:text-primary'>
                {t('dashboard.operations.accountCount', {
                  value: formatInt(accounts ?? null),
                  active: formatInt(data?.activeAccounts ?? null),
                })}
              </Link>
              <Link to='/channels' className='hover:text-primary'>
                {t('dashboard.operations.upstreamChannelCount', {
                  value: formatInt(data?.upstreamChannelCount ?? null),
                })}
              </Link>
              <Link to='/accounts' className='hover:text-primary'>
                {t('dashboard.operations.balance', {
                  value:
                    data?.totalBalance == null
                      ? '—'
                      : formatCurrency(data.totalBalance),
                })}
              </Link>
              <Link
                to='/checkin'
                search={{ view: 'accounts', focus: 'attention' }}
                className='hover:text-primary'
              >
                {t('dashboard.operations.checkin', {
                  success: formatInt(data?.todayCheckin?.success ?? null),
                  total: formatInt(data?.todayCheckin?.total ?? null),
                })}
              </Link>
            </div>
          </section>
          <MaintenancePanel />
        </>
      )}
    </div>
  )
}
