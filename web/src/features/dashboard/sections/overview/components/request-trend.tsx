import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Bar, CartesianGrid, ComposedChart, Line, XAxis, YAxis } from 'recharts'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import { Skeleton } from '@/components/ui/skeleton'
import type { OverviewPeriod } from '@/lib/api'
import { formatInt } from '@/lib/format'

import { formatCompactCount } from '../../../components/chart-axis-formatters'
import { overviewTrendRows } from '../overview-trend'
import { useOverviewReport } from '../use-overview-report'

const LOW_SUCCESS_THRESHOLD_PERCENT = 95

type SuccessRateDotProps = {
  cx?: number
  cy?: number
  value?: number | null
  payload?: { date?: string; successPercent?: number | null }
  singlePoint: boolean
}

function renderSuccessRateDot({
  cx,
  cy,
  value,
  payload,
  singlePoint,
}: SuccessRateDotProps) {
  if (
    typeof cx !== 'number' ||
    typeof cy !== 'number' ||
    value === null ||
    value === undefined ||
    !Number.isFinite(value)
  ) {
    return null
  }
  const key = payload?.date ?? `${cx}-${cy}`
  const isDegraded = value < LOW_SUCCESS_THRESHOLD_PERCENT
  const isCritical = value < 80
  if (isDegraded) {
    const tone = isCritical ? 'var(--destructive)' : 'var(--warning)'
    return (
      <circle
        key={key}
        cx={cx}
        cy={cy}
        r={4}
        fill='var(--card)'
        stroke={tone}
        strokeWidth={2}
        data-alert-dot={isCritical ? 'critical' : 'warning'}
      />
    )
  }
  return (
    <circle
      key={key}
      cx={cx}
      cy={cy}
      r={singlePoint ? 4 : 3}
      fill='var(--color-successPercent)'
      stroke='var(--card)'
      strokeWidth={1}
    />
  )
}

export function RequestTrend({ period = '7d' }: { period?: OverviewPeriod }) {
  const { t } = useTranslation()
  const query = useOverviewReport(period)
  const gateway = query.data?.gatewayRequestSummary
  const points = gateway
    ? (query.data?.gatewayRequestPoints ?? [])
    : (query.data?.requestPoints ?? [])
  const requestSummary = query.data?.requestSummary
  const legacyAttemptCount = gateway
    ? 0
    : (requestSummary?.legacyAttemptCount ?? 0)
  const total = points.reduce((sum, point) => sum + point.requests, 0)
  const rows = overviewTrendRows(
    query.data,
    gateway ? 'gateway-request' : 'request'
  )
  const activeSuccessPointCount = rows.filter(
    (row) => row.successPercent !== null
  ).length
  const countLabel = gateway
    ? 'requestLogs.requestCount'
    : 'dashboard.operations.requests'
  const rateLabel = gateway
    ? 'requestLogs.completion'
    : 'dashboard.operations.success'
  return (
    <Card className='h-full min-w-0'>
      <CardHeader>
        <CardTitle>
          {t(
            gateway
              ? 'requestLogs.requestTrend'
              : 'dashboard.operations.requestTrend'
          )}
        </CardTitle>
        <CardDescription>
          {t('dashboard.operations.trendWindow', {
            period: t(`dashboard.operations.period.${period}`),
          })}
          {!gateway && (
            <>
              {' · '}
              {t('dashboard.operations.requestOutcomeBasis')}
            </>
          )}
        </CardDescription>
        <CardAction>
          <Link
            to='/dashboard/$section'
            params={{ section: 'models' }}
            className='text-primary text-xs hover:underline'
          >
            {t('dashboard.operations.performanceDetails')}
          </Link>
        </CardAction>
      </CardHeader>
      <CardContent className='space-y-3'>
        <QueryErrorBanner
          error={query.error}
          messageKey='dashboard.operations.loadError'
          onRetry={() => void query.refetch()}
        />
        {query.isLoading ? <Skeleton className='h-44 w-full' /> : null}
        {!query.isLoading && !query.isError && total === 0 ? (
          <p className='text-muted-foreground flex h-44 items-center justify-center text-sm'>
            {legacyAttemptCount > 0
              ? t('dashboard.operations.requestLegacyAttempts', {
                  count: legacyAttemptCount,
                })
              : t(
                  gateway
                    ? 'requestLogs.noRequests'
                    : 'dashboard.operations.noRequests'
                )}
          </p>
        ) : null}
        {!query.isLoading && !query.isError && total > 0 ? (
          <>
            <p className='text-muted-foreground text-xs'>
              {t('dashboard.operations.requestTrendTotal', {
                count: total,
                value: formatInt(total),
              })}
            </p>
            {legacyAttemptCount > 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t('dashboard.operations.requestLegacyAttempts', {
                  count: legacyAttemptCount,
                })}
              </p>
            ) : null}
            <ChartContainer
              className='h-44 w-full'
              initialDimension={{ width: 640, height: 176 }}
              config={{
                requests: {
                  label: t(countLabel),
                  color: 'var(--chart-1)',
                },
                successPercent: {
                  label: t(rateLabel),
                  color: 'var(--chart-2)',
                },
              }}
            >
              <ComposedChart
                data={rows}
                margin={{ top: 8, right: 0, bottom: 0, left: 0 }}
              >
                <CartesianGrid vertical={false} />
                <XAxis
                  dataKey='date'
                  tickFormatter={(date: string) =>
                    period === '24h' ? date.slice(11, 16) : date.slice(5)
                  }
                  tickLine={false}
                  axisLine={false}
                  minTickGap={24}
                />
                <YAxis
                  yAxisId='requests'
                  tickLine={false}
                  axisLine={false}
                  width={48}
                  allowDecimals={false}
                  tickFormatter={formatCompactCount}
                />
                <YAxis
                  yAxisId='rate'
                  orientation='right'
                  tickLine={false}
                  axisLine={false}
                  width={42}
                  domain={[0, 100]}
                  tickFormatter={(value: number) => `${value}%`}
                />
                <ChartTooltip
                  content={
                    <ChartTooltipContent
                      formatter={(value, name) => (
                        <div className='flex w-full items-center justify-between gap-4'>
                          <span className='text-muted-foreground'>
                            {t(
                              name === 'successPercent' ? rateLabel : countLabel
                            )}
                          </span>
                          <span className='font-medium tabular-nums'>
                            {name === 'successPercent'
                              ? `${Number(value).toFixed(1)}%`
                              : formatInt(Number(value))}
                          </span>
                        </div>
                      )}
                    />
                  }
                />
                <Bar
                  yAxisId='requests'
                  dataKey='requests'
                  fill='var(--color-requests)'
                  radius={[3, 3, 0, 0]}
                  maxBarSize={36}
                  isAnimationActive={false}
                />
                <Line
                  yAxisId='rate'
                  dataKey='successPercent'
                  stroke='var(--color-successPercent)'
                  strokeWidth={2}
                  dot={(dotProps) =>
                    renderSuccessRateDot({
                      cx: dotProps.cx,
                      cy: dotProps.cy,
                      value: dotProps.value,
                      payload: dotProps.payload,
                      singlePoint: activeSuccessPointCount <= 1,
                    })
                  }
                  connectNulls={false}
                  isAnimationActive={false}
                />
              </ComposedChart>
            </ChartContainer>
            <div className='text-muted-foreground flex flex-wrap gap-4 text-xs'>
              <span className='flex items-center gap-1.5'>
                <span className='bg-chart-1 size-2 rounded-sm' />
                {t(countLabel)}
              </span>
              <span className='flex items-center gap-1.5'>
                <span className='bg-chart-2 h-0.5 w-3' />
                {t(rateLabel)}
              </span>
            </div>
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}
