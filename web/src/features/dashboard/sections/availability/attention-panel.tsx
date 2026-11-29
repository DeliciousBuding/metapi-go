import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Inbox, ShieldCheck, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SoftToneDot, type SoftTone } from '@/components/common/soft-tone-badge'
import { Badge } from '@/components/ui/badge'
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
import { Skeleton } from '@/components/ui/skeleton'
import { toBcp47 } from '@/i18n/languages'
import {
  acknowledgeAttentionItem,
  attentionLabel,
  attentionQuery,
  attentionTone,
  mergeAttentionItems,
  type AttentionItem,
} from '@/lib/attention'
import { formatAbsoluteDateTime, formatRelativeTime } from '@/lib/format'

import { resolveAttentionTarget } from './attention-target'

const SEVERITY_TO_SOFT_TONE: Record<AttentionItem['severity'], SoftTone> = {
  critical: 'destructive',
  warning: 'warning',
  info: 'info',
}

export function AttentionPanel() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const locale = toBcp47(i18n.language || 'en')
  const { data, isLoading, isError } = useQuery({
    ...attentionQuery(),
    refetchInterval: 10 * 1000,
  })

  const items = data?.items ?? []

  function renderContent() {
    if (isLoading) return <Skeleton className='h-48 w-full rounded-md' />
    if (isError) {
      return (
        <Empty className='min-h-48 border'>
          <EmptyHeader>
            <EmptyMedia
              variant='icon'
              className='bg-destructive/10 text-destructive-soft-fg'
            >
              <TriangleAlert />
            </EmptyMedia>
            <EmptyDescription className='text-destructive'>
              {t('dashboard.availability.monitors.loadError')}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )
    }
    if (items.length === 0) {
      return (
        <Empty className='min-h-48 border'>
          <EmptyHeader>
            <EmptyMedia variant='icon'>
              <Inbox />
            </EmptyMedia>
            <EmptyDescription>
              {t('dashboard.availability.monitors.empty')}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )
    }
    return (
      <ul className='divide-border divide-y'>
        {mergeAttentionItems(items).map(({ key, item, count }) => {
          const tone = attentionTone[item.severity] ?? attentionTone.info
          const softTone = SEVERITY_TO_SOFT_TONE[item.severity] ?? 'info'
          const label = t(
            `dashboard.availability.monitors.severity.${item.severity}`
          )
          const itemLabel = attentionLabel(item, t)
          const relativeTime = formatRelativeTime(item.createdAt, locale)
          // Unrecognized targets (backend drift, malformed url) render as
          // plain text — never a dead anchor.
          const targetLocation = resolveAttentionTarget(item.target)
          return (
            <li
              key={key}
              className='flex items-start gap-3 py-2 first:pt-0 last:pb-0'
            >
              <div className='mt-0.5 flex shrink-0 items-center gap-1'>
                <Badge variant={tone.variant}>
                  <SoftToneDot tone={softTone} />
                  {label}
                </Badge>
                {count > 1 ? (
                  <Badge
                    variant='outline'
                    title={t('dashboard.availability.monitors.mergedCount', {
                      count,
                    })}
                  >
                    ×{count}
                  </Badge>
                ) : null}
              </div>
              <div className='min-w-0 flex-1'>
                {targetLocation ? (
                  <Link
                    {...targetLocation}
                    onClick={() => acknowledgeAttentionItem(queryClient, item)}
                    className='hover:text-primary block text-sm leading-5 break-words hover:underline'
                    title={itemLabel}
                  >
                    {itemLabel}
                  </Link>
                ) : (
                  <span
                    className='block text-sm leading-5 break-words'
                    title={itemLabel}
                  >
                    {itemLabel}
                  </span>
                )}
              </div>
              {relativeTime ? (
                <time
                  dateTime={item.createdAt}
                  title={formatAbsoluteDateTime(item.createdAt, locale)}
                  className='text-muted-foreground mt-0.5 shrink-0 text-xs tabular-nums'
                >
                  {relativeTime}
                </time>
              ) : null}
            </li>
          )
        })}
      </ul>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center gap-2'>
          <ShieldCheck className='size-4' />
          {t('dashboard.availability.monitors.title')}
        </CardTitle>
        <CardDescription className='text-xs'>
          {t('dashboard.availability.monitors.description')}
        </CardDescription>
      </CardHeader>
      <CardContent>{renderContent()}</CardContent>
    </Card>
  )
}
