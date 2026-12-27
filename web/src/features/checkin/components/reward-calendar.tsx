import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { toBcp47 } from '@/i18n/languages'
import { formatInt } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { CheckinAccountStatus } from '../overview'

// Upstream dates are calendar keys, not instants. UTC here only supplies
// Gregorian weekday arithmetic without a browser-zone/DST date shift.
export function RewardCalendar({ item }: { item: CheckinAccountStatus }) {
  const { t, i18n } = useTranslation()
  const [selected, setSelected] = useState('')
  const [monthKey, setMonth] = useState('')
  const records = new Map(
    item.records?.map((record) => [record.date, record.quota])
  )
  const missed = new Set(
    item.missed?.filter((day) => day < item.day && !records.has(day))
  )
  const months = [
    ...new Set([...records.keys(), ...missed].map((date) => date.slice(0, 7))),
  ].sort()
  if (!months.length)
    return (
      <p className='text-muted-foreground text-xs'>
        {t('checkin.overview.noHistory')}
      </p>
    )
  const month = months.includes(monthKey) ? monthKey : months[months.length - 1]
  const monthIndex = months.indexOf(month)
  const first = new Date(month + '-01T00:00:00Z')
  const count = new Date(
    Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)
  ).getUTCDate()
  const days = Array.from(
    { length: count },
    (_, i) => month + '-' + String(i + 1).padStart(2, '0')
  )
  const locale = toBcp47(i18n.language)
  const weekday = new Intl.DateTimeFormat(locale, {
    weekday: 'short',
    timeZone: 'UTC',
  })
  const current =
    days.includes(selected) && records.has(selected)
      ? selected
      : [...days].reverse().find((day) => records.has(day))
  const reward = (day: string) => '+' + formatInt(records.get(day), locale)
  return (
    <section
      aria-label={t('checkin.overview.history')}
      className='max-w-sm min-w-0 space-y-2 text-xs tabular-nums'
    >
      <div className='flex items-center justify-between gap-2'>
        <Button
          size='icon-sm'
          variant='ghost'
          aria-label={t('checkin.overview.previous')}
          className={months.length === 1 ? 'hidden' : undefined}
          disabled={!monthIndex}
          onClick={() => setMonth(months[monthIndex - 1])}
        >
          <ChevronLeft />
        </Button>
        <span className='mx-auto font-medium'>
          {month} · {t('checkin.overview.history')}
        </span>
        <Button
          size='icon-sm'
          variant='ghost'
          aria-label={t('checkin.overview.following')}
          className={months.length === 1 ? 'hidden' : undefined}
          disabled={monthIndex === months.length - 1}
          onClick={() => setMonth(months[monthIndex + 1])}
        >
          <ChevronRight />
        </Button>
      </div>
      <div className='grid grid-cols-7 gap-1 text-center'>
        {Array.from({ length: 7 }, (_, i) => (
          <span key={i} className='text-muted-foreground'>
            {weekday.format(Date.UTC(2023, 0, 1 + i))}
          </span>
        ))}
        {days.map((day, i) => {
          const style =
            i === 0 ? { gridColumnStart: first.getUTCDay() + 1 } : undefined
          if (records.has(day))
            return (
              <Button
                key={day}
                style={style}
                size='sm'
                variant='ghost'
                aria-label={day + ' ' + reward(day)}
                aria-pressed={current === day}
                className='bg-success/10 text-success-soft-fg aria-pressed:ring-ring h-9 gap-0 px-0 text-xs aria-pressed:ring-2'
                onClick={() => setSelected(day)}
              >
                {i + 1}✓
              </Button>
            )
          const gap = missed.has(day)
          return (
            <time
              key={day}
              style={style}
              dateTime={day}
              className={cn(
                'flex h-9 items-center justify-center rounded-md',
                gap
                  ? 'bg-warning/10 text-warning-soft-fg'
                  : 'text-muted-foreground'
              )}
            >
              <span aria-hidden='true'>
                {i + 1}
                {gap && '×'}
              </span>
              <span className='sr-only'>
                {day}{' '}
                {gap
                  ? t('checkin.overview.missed')
                  : t('checkin.overview.access.unknown')}
              </span>
            </time>
          )
        })}
      </div>
      {current && (
        <p
          aria-live='polite'
          className='flex items-center justify-between gap-2 font-medium'
        >
          <time dateTime={current}>{current}</time>
          <span>{reward(current)}</span>
        </p>
      )}
      <p className='text-muted-foreground leading-5'>
        {t('checkin.overview.coverage')}
      </p>
    </section>
  )
}
