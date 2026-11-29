import { Link } from '@tanstack/react-router'
import { BarChart3 } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  SegmentedControl,
  SegmentedControlItem,
} from '@/components/ui/segmented-control'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toBcp47 } from '@/i18n/languages'
import { formatInt } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useUsageHeatmap } from '../../api'
import { ObservabilityErrorBanner } from '../../components/observability-error-banner'
import type { UsageHeatmapCell } from '../../types'

const MAX_HEATMAP_KEYS = 16
const ONE_HOUR_MS = 3_600_000

type HeatmapDimension = 'site' | 'model'

// Heatmap buckets are keyed by UTC hour server-side; labels keep UTC so the
// grid lines up with the bucket strings instead of drifting per viewer zone.
function formatBucket(iso: string): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return `${String(date.getUTCMonth() + 1).padStart(2, '0')}-${String(
    date.getUTCDate()
  ).padStart(2, '0')} ${String(date.getUTCHours()).padStart(2, '0')}:00 UTC`
}

/** "HH:00" (UTC) for the compact time-axis tick row above the heatmap. */
function formatBucketHourUtc(iso: string): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return `${String(date.getUTCHours()).padStart(2, '0')}:00`
}

/**
 * Which buckets get a visible time-axis label above the heatmap, plus the
 * track index each label aligns to. Labels are spaced ≥ tickEvery*15px and
 * are ~23px wide, so no two ticks collide; tickEvery targets ≤ 6 labels.
 */
function tickSpanValues(bucketCount: number): number[] {
  const tickEvery = Math.max(3, Math.ceil(bucketCount / 6))
  const ticks: number[] = []
  for (let i = 0; i < bucketCount; i += tickEvery) {
    ticks.push(i)
  }
  return ticks
}

function buildBucketWindow(bucketIso: string): { from?: string; to?: string } {
  const startMs = Date.parse(bucketIso)
  if (!Number.isFinite(startMs)) return {}
  return {
    from: new Date(startMs).toISOString(),
    to: new Date(startMs + ONE_HOUR_MS).toISOString(),
  }
}

function parseSiteId(key: string): number | undefined {
  const trimmed = key.trim()
  let numeric = Number.NaN
  if (/^\d+$/.test(trimmed)) {
    numeric = Number(trimmed)
  } else {
    const match = /^site-(\d+)$/i.exec(trimmed)
    if (match) numeric = Number(match[1])
  }
  return Number.isInteger(numeric) && numeric > 0 ? numeric : undefined
}

function buildHeatmapCellSearch(
  dimension: HeatmapDimension,
  keyName: string,
  label: string,
  bucket: string
): Record<string, string | number> {
  const window = buildBucketWindow(bucket)
  if (dimension === 'site') {
    const siteId = parseSiteId(keyName)
    return {
      view: 'attempts',
      ...(siteId ? { siteId } : { q: label }),
      ...window,
    }
  }
  return {
    view: 'attempts',
    q: keyName || label,
    ...window,
  }
}

function heatmapLayout(cells: UsageHeatmapCell[]) {
  const buckets = [...new Set(cells.map((cell) => cell.bucket))].sort()
  const totals = new Map<string, number>()
  const labels = new Map<string, string>()
  for (const cell of cells) {
    totals.set(cell.key, (totals.get(cell.key) ?? 0) + cell.calls)
    if (!labels.has(cell.key) && cell.label?.trim()) {
      labels.set(cell.key, cell.label.trim())
    }
  }
  const keys = [...totals.entries()]
    .sort((a, b) => b[1] - a[1])
    .slice(0, MAX_HEATMAP_KEYS)
    .map(([key]) => key)

  const index = new Map<string, UsageHeatmapCell>()
  for (const cell of cells) {
    index.set(`${cell.bucket}\u0000${cell.key}`, cell)
  }

  let maxCalls = 1
  for (const cell of cells) {
    if (cell.calls > maxCalls) maxCalls = cell.calls
  }

  return { buckets, keys, labels, index, maxCalls }
}

export function UsageHeatmapCard() {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.language || 'en')
  const [dimension, setDimension] = useState<HeatmapDimension>('site')
  const heatmap = useUsageHeatmap({ days: 7, dimension })

  const layout = useMemo(
    () => heatmapLayout(heatmap.data?.cells ?? []),
    [heatmap.data]
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center gap-2'>
          <BarChart3 className='size-4' />
          {t('observability.overview.heatmap.title')}
        </CardTitle>
        <CardDescription className='text-xs'>
          {t('observability.overview.heatmap.description')}
        </CardDescription>
        <CardAction>
          <SegmentedControl
            size='xs'
            aria-label={t('observability.overview.heatmap.title')}
          >
            <SegmentedControlItem
              size='xs'
              active={dimension === 'site'}
              onClick={() => setDimension('site')}
            >
              {t('observability.health.inventory.sites')}
            </SegmentedControlItem>
            <SegmentedControlItem
              size='xs'
              active={dimension === 'model'}
              onClick={() => setDimension('model')}
            >
              {t('models.page.title')}
            </SegmentedControlItem>
          </SegmentedControl>
        </CardAction>
      </CardHeader>
      <CardContent>
        {heatmap.isError && !heatmap.isLoading ? (
          <ObservabilityErrorBanner
            messageKey='observability.overview.heatmap.loadFailed'
            isRetrying={heatmap.isFetching && !heatmap.isLoading}
            onRetry={() => void heatmap.refetch()}
          />
        ) : (
          renderHeatmapBody(heatmap.isLoading, layout, dimension, locale, t)
        )}
      </CardContent>
    </Card>
  )
}

function renderHeatmapBody(
  loading: boolean,
  layout: ReturnType<typeof heatmapLayout>,
  dimension: HeatmapDimension,
  locale: string,
  t: (key: string) => string
): ReactNode {
  if (loading) {
    return <Skeleton className='h-48 w-full rounded-md' />
  }
  if (layout.keys.length === 0) {
    return (
      <div className='flex min-h-24 flex-col items-center justify-center gap-2 rounded-lg border border-dashed py-8 text-center'>
        <p className='text-muted-foreground text-sm'>
          {t('observability.overview.heatmap.empty')}
        </p>
      </div>
    )
  }
  return (
    <TooltipProvider delay={120}>
      <div className='overflow-x-auto'>
        <div className='min-w-max'>
          <div className='relative h-3'>
            {
              // Ticks align with the grid's bucket tracks: 160px label track +
              // 1px gap between the 14px tracks (track i starts at 161+i*15px).
              tickSpanValues(layout.buckets.length).map((index) => (
                <span
                  key={layout.buckets[index]}
                  className='text-muted-foreground text-3xs absolute top-0 leading-3 whitespace-nowrap tabular-nums'
                  style={{ left: 161 + index * 15 }}
                  title={formatBucket(layout.buckets[index])}
                >
                  {formatBucketHourUtc(layout.buckets[index])}
                </span>
              ))
            }
          </div>
          <div
            className='grid gap-px'
            style={{
              gridTemplateColumns: `160px repeat(${layout.buckets.length}, 14px)`,
            }}
          >
            <div className='bg-card sticky left-0 z-10 border-r' />
            {layout.buckets.map((bucket) => (
              <div
                key={bucket}
                role='img'
                className='size-[14px]'
                title={formatBucket(bucket)}
                aria-label={formatBucket(bucket)}
              />
            ))}
            {layout.keys.map((key) => (
              <HeatmapRow
                key={key}
                keyName={key}
                label={layout.labels.get(key) ?? key}
                dimension={dimension}
                buckets={layout.buckets}
                index={layout.index}
                maxCalls={layout.maxCalls}
                locale={locale}
              />
            ))}
          </div>
          <div className='text-muted-foreground mt-2 flex items-center justify-end gap-2 text-xs'>
            <span>{t('observability.overview.heatmap.utcNote')}</span>
            <span>{t('observability.overview.heatmap.legendLow')}</span>
            <div className='flex gap-px'>
              {[0, 0.25, 0.5, 0.75, 1].map((alpha) => (
                <div
                  key={alpha}
                  className={cn(
                    'size-3 rounded-sm',
                    alpha === 0 && 'bg-muted/50'
                  )}
                  style={
                    alpha > 0
                      ? {
                          backgroundColor: `color-mix(in srgb, var(--chart-1) ${Math.round(alpha * 100)}%, var(--muted))`,
                        }
                      : undefined
                  }
                />
              ))}
            </div>
            <span>{t('observability.overview.heatmap.legendHigh')}</span>
          </div>
        </div>
      </div>
    </TooltipProvider>
  )
}

function HeatmapRow({
  keyName,
  label,
  dimension,
  buckets,
  index,
  maxCalls,
  locale,
}: {
  keyName: string
  label: string
  dimension: HeatmapDimension
  buckets: string[]
  index: Map<string, UsageHeatmapCell>
  maxCalls: number
  locale: string
}) {
  return (
    <>
      <div className='bg-card sticky left-0 z-10 flex items-center gap-1 truncate border-r pr-2 text-xs'>
        <span className='truncate' title={label}>
          {label}
        </span>
      </div>
      {buckets.map((bucket) => {
        const cell = index.get(`${bucket}\u0000${keyName}`)
        const calls = cell?.calls ?? 0
        const intensity = calls > 0 ? Math.max(0.18, calls / maxCalls) : 0
        const tooltipLabel = `${label} · ${formatBucket(bucket)} · ${formatInt(calls, locale)}`
        const cellStyle =
          calls > 0
            ? {
                backgroundColor: `color-mix(in srgb, var(--chart-1) ${Math.round(intensity * 100)}%, var(--muted))`,
              }
            : undefined

        if (calls > 0) {
          return (
            <Tooltip key={bucket}>
              <TooltipTrigger
                render={
                  <Link
                    to='/proxy-logs'
                    search={buildHeatmapCellSearch(
                      dimension,
                      keyName,
                      label,
                      bucket
                    )}
                    aria-label={tooltipLabel}
                    className='focus-visible:ring-focus-ring block h-[14px] w-[14px] rounded-[2px] transition-opacity outline-none hover:opacity-80 focus-visible:ring-1'
                    style={cellStyle}
                  />
                }
              />
              <TooltipContent side='top' className='text-xs tabular-nums'>
                {tooltipLabel}
              </TooltipContent>
            </Tooltip>
          )
        }

        return (
          <Tooltip key={bucket}>
            <TooltipTrigger
              render={
                <span
                  aria-label={tooltipLabel}
                  className='bg-muted/50 block h-[14px] w-[14px] rounded-[2px]'
                />
              }
            />
            <TooltipContent side='top' className='text-xs tabular-nums'>
              {tooltipLabel}
            </TooltipContent>
          </Tooltip>
        )
      })}
    </>
  )
}
