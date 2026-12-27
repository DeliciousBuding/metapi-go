import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { SoftToneDot, type SoftTone } from '@/components/common/soft-tone-badge'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  acknowledgeAttentionItem,
  attentionLabel,
  attentionQuery,
  attentionTone,
  mergeAttentionItems,
  type AttentionItem,
} from '@/lib/attention'
import { eventTitleSlug } from '@/lib/event-titles'

import { resolveAttentionTarget } from '../../availability/attention-target'

const SEVERITY_TO_SOFT_TONE: Record<AttentionItem['severity'], SoftTone> = {
  critical: 'destructive',
  warning: 'warning',
  info: 'info',
}

function isCheckinFailure(item: AttentionItem) {
  if (item.category !== 'event') return false
  const slug = eventTitleSlug(item.label)
  return slug === 'checkinFailed' || slug === 'checkinFailedCloudflare'
}

function AttentionRows({
  rows,
}: {
  rows: ReturnType<typeof mergeAttentionItems>
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  return (
    <ul className='divide-border divide-y'>
      {rows.map(({ key, item, count }) => {
        const target = isCheckinFailure(item)
          ? ({
              to: '/checkin',
              search: { view: 'accounts', focus: 'attention' },
            } as const)
          : resolveAttentionTarget(item.target)
        const label = attentionLabel(item, t)
        const tone = attentionTone[item.severity] ?? attentionTone.info
        const softTone = SEVERITY_TO_SOFT_TONE[item.severity] ?? 'info'
        return (
          <li key={key} className='flex items-start gap-2 py-2 last:pb-0'>
            <Badge variant={tone.variant}>
              <SoftToneDot tone={softTone} />
              {t(`dashboard.overviewInsights.${item.severity}`)}
            </Badge>
            {count > 1 && (
              <Badge
                variant='outline'
                title={t('dashboard.availability.monitors.mergedCount', {
                  count,
                })}
              >
                ×{count}
              </Badge>
            )}
            {target ? (
              <Link
                {...target}
                onClick={() => acknowledgeAttentionItem(queryClient, item)}
                className='hover:text-primary flex min-w-0 flex-1 items-start gap-1 leading-5 hover:underline'
              >
                <span className='min-w-0 wrap-anywhere'>{label}</span>
                <ArrowUpRight
                  aria-hidden='true'
                  className='mt-1 ml-auto size-3.5 shrink-0'
                />
              </Link>
            ) : (
              <span className='min-w-0 leading-5 wrap-anywhere'>{label}</span>
            )}
          </li>
        )
      })}
    </ul>
  )
}

export function AttentionPanel({
  checkinFailures = 0,
}: {
  checkinFailures?: number
}) {
  const { t } = useTranslation()
  // AttentionBell owns polling. Observe its exact cache entry, including reads.
  const query = useQuery({ ...attentionQuery(), staleTime: 15_000 })
  const items = query.isError ? undefined : query.data?.items
  const available = Array.isArray(items)
  const rows = available ? mergeAttentionItems(items) : []
  const issues = []
  const unread = []
  for (const row of rows) {
    if (
      row.item.category === 'event' ||
      row.item.category === 'site_announcement'
    ) {
      if (checkinFailures > 0 && isCheckinFailure(row.item)) continue
      unread.push(row)
    } else {
      issues.push(row)
    }
  }
  const hasIssues = issues.length > 0 || checkinFailures > 0
  if (available && !hasIssues && !unread.length) return null
  if (query.isPending && !hasIssues) return <Skeleton className='h-12 w-full' />

  return (
    <Card size='sm'>
      <CardContent className='space-y-3'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h2 className='font-semibold'>
            {t(
              hasIssues || !available
                ? 'dashboard.overviewInsights.attentionTitle'
                : 'dashboard.overviewInsights.unread'
            )}
          </h2>
          <Link
            to='/dashboard/$section'
            params={{ section: 'availability' }}
            className='text-primary inline-flex items-center gap-1 text-xs hover:underline'
          >
            {t('dashboard.overviewInsights.allAttention')}
            <ArrowUpRight aria-hidden='true' className='size-3.5' />
          </Link>
        </div>
        <QueryErrorBanner
          error={query.error}
          messageKey='dashboard.overviewInsights.loadError'
          onRetry={() => void query.refetch()}
          isRetrying={query.isFetching}
        />
        {!available && !query.isPending && !query.error && (
          <p role='status' className='text-muted-foreground'>
            {t('dashboard.overviewInsights.unavailable')}
          </p>
        )}
        {checkinFailures > 0 && (
          <Link
            to='/checkin'
            search={{ view: 'accounts', focus: 'attention' }}
            className='hover:text-primary flex items-start gap-2 hover:underline'
          >
            <Badge variant='warning'>
              {t('dashboard.overviewInsights.warning')}
            </Badge>
            <span>
              {t('dashboard.overviewInsights.checkinFailures', {
                count: checkinFailures,
              })}
            </span>
            <ArrowUpRight
              aria-hidden='true'
              className='mt-1 ml-auto size-3.5 shrink-0'
            />
          </Link>
        )}
        {issues.length > 0 && <AttentionRows rows={issues.slice(0, 3)} />}
        {unread.length > 0 && (
          <div>
            {hasIssues && (
              <h2 className='text-muted-foreground border-t pt-3 font-medium'>
                {t('dashboard.overviewInsights.unread')}
              </h2>
            )}
            <AttentionRows rows={unread.slice(0, 3)} />
          </div>
        )}
      </CardContent>
    </Card>
  )
}
