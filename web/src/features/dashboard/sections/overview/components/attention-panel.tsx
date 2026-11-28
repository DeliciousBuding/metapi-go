import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowUpRight, Bell } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { SoftToneDot, type SoftTone } from '@/components/common/soft-tone-badge'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  acknowledgeAttentionItem,
  attentionLabel,
  attentionQuery,
  attentionTone,
  mergeAttentionItems,
  type AttentionItem,
} from '@/lib/attention'

import { resolveAttentionTarget } from '../../availability/attention-target'

const OVERVIEW_ATTENTION_LIMIT = 6

const SEVERITY_TO_SOFT_TONE: Record<AttentionItem['severity'], SoftTone> = {
  critical: 'destructive',
  warning: 'warning',
  info: 'info',
}

export function AttentionPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // Share the default limit=20 query key with AttentionBell and Availability so
  // optimistic mark-as-read updates all surfaces immediately without duplicate fetches.
  const query = useQuery({
    ...attentionQuery(),
    refetchInterval: 60_000,
  })
  const unavailable =
    !query.isPending && !query.error && !Array.isArray(query.data?.items)
  const mergedItems = Array.isArray(query.data?.items)
    ? mergeAttentionItems(query.data.items).slice(0, OVERVIEW_ATTENTION_LIMIT)
    : []

  return (
    <Card className='h-full'>
      <CardHeader>
        <CardTitle className='flex items-center gap-2'>
          <Bell className='text-muted-foreground size-4' />
          {t('dashboard.overviewInsights.attentionTitle')}
          {query.data?.total != null && (
            <Badge variant='secondary' className='ml-auto tabular-nums'>
              {query.data.total}
            </Badge>
          )}
        </CardTitle>
        <CardDescription className='text-xs'>
          {t('dashboard.overviewInsights.attentionDescription')}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <QueryErrorBanner
          error={query.error}
          messageKey='dashboard.overviewInsights.loadError'
          onRetry={() => void query.refetch()}
          isRetrying={query.isFetching}
        />
        {query.isPending && <Skeleton className='h-24 w-full' />}
        {unavailable && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('dashboard.overviewInsights.unavailable')}
          </p>
        )}
        {!query.error && query.data?.items?.length === 0 && (
          <p className='text-muted-foreground py-3 text-sm'>
            {t('dashboard.overviewInsights.attentionEmpty')}
          </p>
        )}
        {!query.error && !unavailable && mergedItems.length > 0 && (
          <ul className='divide-border divide-y'>
            {mergedItems.map(({ key, item, count }) => {
              const target = resolveAttentionTarget(item.target)
              const label = attentionLabel(item, t)
              const tone = attentionTone[item.severity] ?? attentionTone.info
              const softTone = SEVERITY_TO_SOFT_TONE[item.severity] ?? 'info'
              return (
                <li key={key} className='flex items-start gap-2 py-2'>
                  <div className='mt-0.5 flex shrink-0 items-center gap-1'>
                    <Badge variant={tone.variant}>
                      <SoftToneDot tone={softTone} />
                      {t(`dashboard.overviewInsights.${item.severity}`)}
                    </Badge>
                    {count > 1 ? (
                      <Badge
                        variant='outline'
                        title={t(
                          'dashboard.availability.monitors.mergedCount',
                          {
                            count,
                          }
                        )}
                      >
                        ×{count}
                      </Badge>
                    ) : null}
                  </div>
                  {target ? (
                    <Link
                      {...target}
                      onClick={() =>
                        acknowledgeAttentionItem(queryClient, item)
                      }
                      className='hover:text-primary flex min-w-0 flex-1 items-start gap-1 text-sm leading-5'
                    >
                      <span className='min-w-0 break-words'>{label}</span>
                      <ArrowUpRight className='mt-1 ml-auto size-3 shrink-0' />
                    </Link>
                  ) : (
                    <span className='text-sm leading-5'>{label}</span>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        <Link
          to='/dashboard/$section'
          params={{ section: 'availability' }}
          className='text-primary mt-2 inline-flex items-center gap-1 text-xs hover:underline'
        >
          {t('dashboard.overviewInsights.allAttention')}
          <ArrowUpRight className='size-3' />
        </Link>
      </CardContent>
    </Card>
  )
}
