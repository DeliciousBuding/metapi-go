// metapi-go/features/observability/sections/flow — three-column traffic flow
// explorer (Downstream Key → Requested Model → Upstream Site/Channel) powered
// by GET /api/stats/flow. Uses a crisp CSS Grid + responsive SVG Bézier curves
// with restrained semantic tokens, hover preview + click lock, URL-synced
// period/metric/failedOnly state, deep-link drill-downs into /proxy-logs and
// /channels, and an sr-only data table for assistive technologies.

import { GitFork, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
} from '@/components/ui/empty'
import { KpiValue } from '@/components/ui/kpi-value'
import {
  SegmentedControl,
  SegmentedControlItem,
} from '@/components/ui/segmented-control'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toBcp47 } from '@/i18n/languages'
import type { OverviewPeriod } from '@/lib/api'
import { formatCurrency, formatInt, formatRatio } from '@/lib/format'

import { useTrafficFlow } from '../../api'
import { ObservabilityErrorBanner } from '../../components/observability-error-banner'
import { useFlowUrlState } from '../../context/flow-url-context'
import { FlowDiagram } from './flow-diagram'
import { FlowEdgeTable } from './flow-edge-table'
import {
  buildFlowGraph,
  resolveSelectionHighlight,
  resolveTopPeerPaths,
  type FlowMetric,
} from './flow-graph'
import { FlowSelectionDetails } from './flow-selection-details'

const PERIODS: readonly OverviewPeriod[] = ['24h', '7d', '30d', 'all']
const METRICS: readonly FlowMetric[] = ['requests', 'cost', 'tokens']

export type FlowUrlState = {
  period?: OverviewPeriod
  metric?: FlowMetric
  failedOnly?: boolean
}

export function FlowSection({
  urlState,
  onUrlStateChange,
}: {
  urlState?: FlowUrlState
  onUrlStateChange?: (patch: FlowUrlState) => void
} = {}) {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.language || 'en')
  const urlContext = useFlowUrlState()
  const resolvedUrlState = urlState ?? urlContext?.urlState
  const resolvedUrlChange = onUrlStateChange ?? urlContext?.onUrlStateChange

  const [localPeriod, setLocalPeriod] = useState<OverviewPeriod>('24h')
  const [localMetric, setLocalMetric] = useState<FlowMetric>('requests')
  const [localFailedOnly, setLocalFailedOnly] = useState(false)
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null)

  const isUrlControlled = resolvedUrlChange !== undefined
  const period = isUrlControlled
    ? (resolvedUrlState?.period ?? '24h')
    : localPeriod
  const metric = isUrlControlled
    ? (resolvedUrlState?.metric ?? 'requests')
    : localMetric
  const failedOnly = isUrlControlled
    ? Boolean(resolvedUrlState?.failedOnly)
    : localFailedOnly

  const setPeriod = useCallback(
    (next: OverviewPeriod) => {
      if (resolvedUrlChange) resolvedUrlChange({ period: next })
      else setLocalPeriod(next)
    },
    [resolvedUrlChange]
  )
  const setMetric = useCallback(
    (next: FlowMetric) => {
      if (resolvedUrlChange) resolvedUrlChange({ metric: next })
      else setLocalMetric(next)
    },
    [resolvedUrlChange]
  )
  const setFailedOnly = useCallback(
    (next: boolean) => {
      if (resolvedUrlChange) resolvedUrlChange({ failedOnly: next })
      else setLocalFailedOnly(next)
    },
    [resolvedUrlChange]
  )

  const flowQuery = useTrafficFlow({ period, topN: 20 })
  const data = flowQuery.data

  const filteredEdges = useMemo(() => {
    const edges = data?.edges ?? []
    return failedOnly ? edges.filter((edge) => edge.failedCount > 0) : edges
  }, [data?.edges, failedOnly])

  const graph = useMemo(
    () =>
      buildFlowGraph(filteredEdges, metric, {
        unassignedKey: t('observability.flow.unassignedKey'),
        unknownModel: t('observability.flow.unknownModel'),
        unassignedUpstream: t('observability.flow.unassignedUpstream'),
        channelPrefix: t('observability.flow.channelPrefix'),
        sitePrefix: '#',
      }),
    [filteredEdges, metric, t]
  )

  const allNodes = useMemo(
    () => [...graph.keys, ...graph.models, ...graph.upstreams],
    [graph.keys, graph.models, graph.upstreams]
  )

  const selectedNode = useMemo(
    () =>
      selectedNodeId
        ? (allNodes.find((node) => node.id === selectedNodeId) ?? null)
        : null,
    [allNodes, selectedNodeId]
  )

  // Clear stale selection if filters/period removed the selected node.
  useEffect(() => {
    if (selectedNodeId && !selectedNode) {
      setSelectedNodeId(null)
    }
  }, [selectedNode, selectedNodeId])

  const hoveredNode = useMemo(
    () =>
      hoveredNodeId
        ? (allNodes.find((node) => node.id === hoveredNodeId) ?? null)
        : null,
    [allNodes, hoveredNodeId]
  )

  // Click locks selection; hovering previews connected paths when nothing is locked.
  const activeHighlightNodeId = selectedNode?.id ?? hoveredNode?.id ?? null

  const highlight = useMemo(
    () => resolveSelectionHighlight(graph, activeHighlightNodeId),
    [graph, activeHighlightNodeId]
  )

  const selectionHighlight = useMemo(
    () => resolveSelectionHighlight(graph, selectedNode?.id ?? null),
    [graph, selectedNode?.id]
  )

  const topPeerPaths = useMemo(
    () => resolveTopPeerPaths(graph, selectedNode),
    [graph, selectedNode]
  )

  const toggleNode = useCallback((nodeId: string) => {
    setSelectedNodeId((prev) => (prev === nodeId ? null : nodeId))
  }, [])

  // When failedOnly is active, summarize the filtered failed paths honestly
  // rather than showing global all-traffic totals that contradict the graph.
  const summaryTotals = useMemo(() => {
    if (!failedOnly) {
      return {
        requests: data?.totalRequests ?? 0,
        failed: data?.totalFailed ?? 0,
        tokens: data?.totalTokens ?? 0,
        cost: data?.totalCost ?? 0,
      }
    }
    return filteredEdges.reduce(
      (acc, edge) => ({
        requests: acc.requests + (edge.requests > 0 ? edge.requests : 0),
        failed: acc.failed + (edge.failedCount > 0 ? edge.failedCount : 0),
        tokens: acc.tokens + (edge.totalTokens > 0 ? edge.totalTokens : 0),
        cost: acc.cost + (edge.totalCost > 0 ? edge.totalCost : 0),
      }),
      { requests: 0, failed: 0, tokens: 0, cost: 0 }
    )
  }, [data, failedOnly, filteredEdges])

  const totalRequests = summaryTotals.requests
  const totalFailed = summaryTotals.failed
  const totalTokens = summaryTotals.tokens
  const totalCost = summaryTotals.cost
  const successCount = Math.max(0, totalRequests - totalFailed)

  const summaryStrip = (
    <div className='bg-card grid grid-cols-2 overflow-hidden rounded-xl border lg:grid-cols-4'>
      <div className='flex flex-col gap-1 border-r border-b p-3.5 lg:border-b-0'>
        <span className='text-muted-foreground text-xs'>
          {t('observability.flow.summary.requests')}
        </span>
        <KpiValue size='lg'>{formatInt(totalRequests, locale)}</KpiValue>
      </div>
      <div className='flex flex-col gap-1 border-b p-3.5 lg:border-r lg:border-b-0'>
        <span className='text-muted-foreground text-xs'>
          {t('observability.flow.summary.failed')}
        </span>
        <div className='flex items-baseline gap-2'>
          <KpiValue
            size='lg'
            className={
              totalFailed > 0 ? 'text-destructive-soft-fg' : 'text-foreground'
            }
          >
            {formatInt(totalFailed, locale)}
          </KpiValue>
          <span className='text-muted-foreground text-xs tabular-nums'>
            {totalRequests > 0
              ? t('observability.flow.summary.successRate', {
                  rate: formatRatio(successCount, totalRequests),
                })
              : '—'}
          </span>
        </div>
      </div>
      <div className='flex flex-col gap-1 border-r p-3.5'>
        <span className='text-muted-foreground text-xs'>
          {t('observability.flow.summary.tokens')}
        </span>
        <KpiValue size='lg'>{formatInt(totalTokens, locale)}</KpiValue>
      </div>
      <div className='flex flex-col gap-1 p-3.5'>
        <span className='text-muted-foreground text-xs'>
          {t('observability.flow.summary.cost')}
        </span>
        <KpiValue size='lg'>
          {formatCurrency(totalCost, { fractionDigits: 4, locale })}
        </KpiValue>
      </div>
    </div>
  )

  return (
    <div className='flex flex-col gap-4'>
      {/* Controls bar: period + metric + failed-only switch */}
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <SegmentedControl
            size='xs'
            aria-label={t('observability.flow.periodLabel')}
          >
            {PERIODS.map((value) => (
              <SegmentedControlItem
                key={value}
                size='xs'
                active={period === value}
                onClick={() => setPeriod(value)}
              >
                {t(`dashboard.operations.period.${value}`)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>

          <SegmentedControl
            size='xs'
            aria-label={t('observability.flow.metricLabel')}
          >
            {METRICS.map((value) => (
              <SegmentedControlItem
                key={value}
                size='xs'
                active={metric === value}
                onClick={() => setMetric(value)}
              >
                {t(`observability.flow.metric.${value}`)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        </div>

        <label className='flex cursor-pointer items-center gap-2 text-xs'>
          <Switch checked={failedOnly} onCheckedChange={setFailedOnly} />
          <span className='text-muted-foreground font-medium'>
            {t('observability.flow.failedOnly')}
          </span>
        </label>
      </div>

      {flowQuery.isError && !flowQuery.isLoading ? (
        <ObservabilityErrorBanner
          messageKey='observability.flow.loadFailed'
          isRetrying={flowQuery.isFetching && !flowQuery.isLoading}
          onRetry={() => void flowQuery.refetch()}
        />
      ) : (
        <>
          {flowQuery.isLoading ? (
            <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
              {[0, 1, 2, 3].map((i) => (
                <Skeleton key={i} className='h-20 rounded-xl' />
              ))}
            </div>
          ) : (
            summaryStrip
          )}

          <Card>
            <CardHeader className='flex flex-row flex-wrap items-start justify-between gap-2'>
              <div>
                <CardTitle className='flex items-center gap-2'>
                  <GitFork className='size-4' aria-hidden='true' />
                  {t('observability.flow.cardTitle')}
                </CardTitle>
                <CardDescription className='text-xs'>
                  {t('observability.flow.cardDescription')}
                </CardDescription>
              </div>
              {selectedNode && (
                <Button
                  type='button'
                  size='xs'
                  variant='ghost'
                  onClick={() => setSelectedNodeId(null)}
                >
                  <X className='size-3.5' aria-hidden='true' />
                  {t('observability.flow.clearSelection')}
                </Button>
              )}
            </CardHeader>

            <CardContent className='space-y-4'>
              {flowQuery.isLoading && (
                <Skeleton className='h-72 w-full rounded-lg' />
              )}
              {!flowQuery.isLoading && filteredEdges.length === 0 && (
                <Empty className='min-h-40 border'>
                  <EmptyHeader>
                    <EmptyMedia variant='icon'>
                      <GitFork />
                    </EmptyMedia>
                    <EmptyDescription>
                      {failedOnly && (data?.edges?.length ?? 0) > 0
                        ? t('observability.flow.emptyFailedFilter')
                        : t('observability.flow.empty')}
                    </EmptyDescription>
                  </EmptyHeader>
                </Empty>
              )}
              {!flowQuery.isLoading && filteredEdges.length > 0 && (
                <>
                  <FlowDiagram
                    graph={graph}
                    highlight={highlight}
                    selectedNodeId={selectedNode?.id ?? null}
                    hoveredNodeId={hoveredNode?.id ?? null}
                    metric={metric}
                    locale={locale}
                    onSelect={toggleNode}
                    onHover={setHoveredNodeId}
                  />
                  <FlowSelectionDetails
                    selectedNode={selectedNode}
                    topPeerPaths={topPeerPaths}
                    metric={metric}
                    matchingEdgeCount={selectionHighlight.matchingEdgeCount}
                    timeWindow={data?.window}
                    failedOnly={failedOnly}
                    locale={locale}
                  />
                  <FlowEdgeTable edges={filteredEdges} locale={locale} />
                </>
              )}
            </CardContent>
          </Card>
        </>
      )}
    </div>
  )
}
