import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Cell, Pie, PieChart } from 'recharts'

import { ModelPill } from '@/components/common/model-pill'
import {
  ChartContainer,
  ChartTooltip,
  type ChartConfig,
} from '@/components/ui/chart'
import { toBcp47 } from '@/i18n/languages'
import { EM_DASH, formatInt } from '@/lib/format'

import type { ModelCostRow, SiteDistributionSlice } from '../types'
import { chartColor, seriesKey } from './chart-series'
import { formatChartCurrency } from './charts-currency'

function percentOf(value: number, total: number): string {
  return `${total > 0 ? ((value / total) * 100).toFixed(1) : '0.0'}%`
}

type DonutTooltipRender = (
  datum: Record<string, unknown>,
  value: number
) => { title: ReactNode; rows: Array<{ label: string; value: string }> }

type DonutTooltipPayload = {
  payload?: Record<string, unknown>
  value?: number | string
}

function DonutTooltip({
  active,
  payload,
  render,
}: {
  active?: boolean
  payload?: DonutTooltipPayload[]
  render: DonutTooltipRender
}) {
  if (!active || !payload?.length) {
    return null
  }
  const item = payload[0]
  const datum = item.payload ?? {}
  const rawValue = item.value
  const value = typeof rawValue === 'number' ? rawValue : Number(rawValue ?? 0)
  const { title, rows } = render(datum, value)
  return (
    <div className='border-border/50 bg-background grid min-w-32 gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs shadow-xl'>
      <div className='font-medium'>{title}</div>
      <div className='grid gap-1.5'>
        {rows.map((row) => (
          <div
            key={row.label}
            className='flex justify-between gap-3 leading-none'
          >
            <span className='text-muted-foreground'>{row.label}</span>
            <span className='font-medium tabular-nums'>{row.value}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

/** Balance share by site — donut. */
export function SiteDistributionChart({
  data,
  labels,
}: {
  data: SiteDistributionSlice[]
  labels: { balance: string; accounts: string; share: string }
}) {
  const { t } = useTranslation()
  const pieData = useMemo(
    () =>
      data.map((slice, index) => ({
        siteName: slice.siteName,
        value: slice.totalBalance,
        accountCount: slice.accountCount,
        totalSpend: slice.totalSpend,
        key: seriesKey(index),
      })),
    [data]
  )
  const total = useMemo(
    () => pieData.reduce((sum, slice) => sum + slice.value, 0),
    [pieData]
  )
  const config = useMemo<ChartConfig>(() => {
    const cfg: ChartConfig = {}
    pieData.forEach((slice, index) => {
      cfg[slice.key] = { label: slice.siteName, color: chartColor(index) }
    })
    return cfg
  }, [pieData])
  const render: DonutTooltipRender = (datum, value) => ({
    title: String(datum.siteName ?? EM_DASH),
    rows: [
      { label: labels.balance, value: formatChartCurrency(value) },
      { label: labels.accounts, value: String(datum.accountCount ?? 0) },
      { label: labels.share, value: percentOf(value, total) },
    ],
  })
  return (
    <div className='flex h-full min-h-0 flex-col gap-3'>
      <ChartContainer
        config={config}
        className='h-[260px] w-full shrink-0'
        aria-label={t('dashboard.charts.siteDistributionTitle')}
      >
        <PieChart>
          <ChartTooltip content={<DonutTooltip render={render} />} />
          <Pie
            data={pieData}
            dataKey='value'
            nameKey='siteName'
            innerRadius='62%'
            outerRadius='85%'
            paddingAngle={2}
            stroke='var(--border)'
            strokeWidth={1}
            isAnimationActive={false}
          >
            {pieData.map((slice) => (
              <Cell key={slice.key} fill={`var(--color-${slice.key})`} />
            ))}
          </Pie>
        </PieChart>
      </ChartContainer>
      <ul
        className='grid min-h-0 flex-1 grid-cols-1 content-start gap-x-4 gap-y-2 overflow-y-auto pr-2 text-xs sm:grid-cols-2 lg:grid-cols-3'
        tabIndex={0}
        aria-label={t('dashboard.traffic.siteDistribution.title')}
      >
        {pieData.map((slice, index) => (
          <li key={slice.key} className='flex min-w-0 items-center gap-2'>
            <span
              className='h-2.5 w-2.5 shrink-0 rounded-sm'
              style={{ backgroundColor: chartColor(index) }}
              aria-hidden='true'
            />
            <span
              className='text-muted-foreground min-w-0 flex-1 truncate'
              title={slice.siteName}
            >
              {slice.siteName}
            </span>
            <span className='font-medium tabular-nums'>
              {percentOf(slice.value, total)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Spend share by model — donut (30d). */
export function ModelCostChart({
  data,
  labels,
}: {
  data: ModelCostRow[]
  labels: { cost: string; calls: string; tokens: string; share: string }
}) {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.resolvedLanguage || i18n.language)
  const pieData = useMemo(
    () =>
      data.map((row, index) => ({
        model: row.label || row.model,
        rawModel: row.model,
        value: row.cost,
        calls: row.calls,
        tokens: row.tokens,
        key: seriesKey(index),
      })),
    [data]
  )
  const total = useMemo(
    () => pieData.reduce((sum, slice) => sum + slice.value, 0),
    [pieData]
  )
  const config = useMemo<ChartConfig>(() => {
    const cfg: ChartConfig = {}
    pieData.forEach((slice, index) => {
      cfg[slice.key] = { label: slice.model, color: chartColor(index) }
    })
    return cfg
  }, [pieData])
  const render: DonutTooltipRender = (datum, value) => ({
    title:
      datum.rawModel && datum.rawModel !== 'other' ? (
        <ModelPill
          model={String(datum.rawModel)}
          label={String(datum.model)}
          variant='inline'
        />
      ) : (
        String(datum.model ?? EM_DASH)
      ),
    rows: [
      { label: labels.cost, value: formatChartCurrency(value) },
      { label: labels.calls, value: String(datum.calls ?? 0) },
      {
        label: labels.tokens,
        value: formatInt(Number(datum.tokens ?? 0), locale),
      },
      { label: labels.share, value: percentOf(value, total) },
    ],
  })
  return (
    <div className='flex h-full min-h-0 flex-col gap-3 sm:flex-row sm:items-center'>
      <ChartContainer
        config={config}
        className='h-[190px] w-full shrink-0 sm:h-full sm:w-[48%]'
        aria-label={t('dashboard.charts.modelCostTitle')}
      >
        <PieChart>
          <ChartTooltip content={<DonutTooltip render={render} />} />
          <Pie
            data={pieData}
            dataKey='value'
            nameKey='model'
            innerRadius='62%'
            outerRadius='85%'
            paddingAngle={2}
            stroke='var(--border)'
            strokeWidth={1}
            isAnimationActive={false}
          >
            {pieData.map((slice) => (
              <Cell key={slice.key} fill={`var(--color-${slice.key})`} />
            ))}
          </Pie>
        </PieChart>
      </ChartContainer>
      <ul
        className='flex min-h-0 min-w-0 flex-1 flex-col gap-2 overflow-y-auto pr-1 text-xs'
        tabIndex={0}
        aria-label={t('dashboard.models.costDistribution.title')}
      >
        {pieData.map((slice, index) => (
          <li key={slice.key} className='flex min-w-0 items-center gap-2'>
            <span
              className='h-2.5 w-2.5 shrink-0 rounded-sm'
              style={{ backgroundColor: chartColor(index) }}
              aria-hidden='true'
            />
            <span className='min-w-0 flex-1 truncate' title={slice.model}>
              {slice.rawModel && slice.rawModel !== 'other' ? (
                <ModelPill
                  model={slice.rawModel}
                  label={slice.model}
                  variant='inline'
                />
              ) : (
                <span className='text-muted-foreground'>{slice.model}</span>
              )}
            </span>
            <span className='text-muted-foreground shrink-0 tabular-nums'>
              {percentOf(slice.value, total)}
            </span>
            <span className='shrink-0 font-medium tabular-nums'>
              {formatChartCurrency(slice.value)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
