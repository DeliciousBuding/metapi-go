import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Inbox, ShieldCheck, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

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
  attentionLabel,
  keyedAttentionItems,
  attentionQuery,
  attentionTone,
  type AttentionItem,
} from '@/lib/attention'
import { formatAbsoluteDateTime, formatRelativeTime } from '@/lib/format'
import { cn } from '@/lib/utils'

import { resolveAttentionTarget } from './attention-target'

/**
 * Merge consecutive duplicate items (same category / label / severity /
 * target — e.g. a persistent "All proxies failed" storm pushing one row per
 * scan window) into a single row carrying a ×N count. The row keeps the
 * newest createdAt; distinct events stay separate.
 */
function mergeAttentionItems(items: AttentionItem[]) {
  const merged: Array<{ key: string; item: AttentionItem; count: number }> = []
  for (const { key, item } of keyedAttentionItems(items)) {
    const previous = merged.at(-1)
    if (
      previous &&
      previous.item.category === item.category &&
      previous.item.label === item.label &&
      previous.item.severity === item.severity &&
      previous.item.target === item.target
    ) {
      previous.count += 1
      if (item.createdAt > previous.item.createdAt) previous.item = item
    } else {
      merged.push({ key, item, count: 1 })
    }
  }
  return merged
}

export function AttentionPanel() {
  const { t, i18n } = useTranslation()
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
      <ul className='space-y-2'>
        {mergeAttentionItems(items).map(({ key, item, count }) => {
          const tone = attentionTone[item.severity] ?? attentionTone.info
          const label = t(
            `dashboard.availability.monitors.severity.${item.severity}`
          )
          const itemLabel = attentionLabel(item, t)
          const relativeTime = formatRelativeTime(item.createdAt, locale)
          // Unrecognized targets (backend drift, malformed url) render as
          // plain text — never a dead anchor.
          const targetLocation = resolveAttentionTarget(item.target)
          return (
            <li key={key} className='flex items-start gap-3'>
              <div className='mt-1 flex shrink-0 items-center gap-1'>
                <Badge variant={tone.variant}>
                  <span
                    aria-hidden='true'
                    className={cn('size-1.5 rounded-full', tone.dot)}
                  />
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
                    className='block truncate text-sm hover:underline'
                    title={itemLabel}
                  >
                    {itemLabel}
                  </Link>
                ) : (
                  <span className='block truncate text-sm' title={itemLabel}>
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
