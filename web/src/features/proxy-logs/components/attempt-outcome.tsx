import { useTranslation } from 'react-i18next'

import { SoftToneBadge } from '@/components/common/soft-tone-badge'

// A failed relay can already have received 200. Color the attempt by the
// recorded result and show the HTTP observation independently.
export function AttemptOutcome({
  status,
  httpStatus,
}: {
  status: string | null
  httpStatus?: number | null
}) {
  const { t } = useTranslation()
  const result =
    status === 'success' || status === 'failed' ? status : 'unknown'
  const tone = {
    success: 'success',
    failed: 'destructive',
    unknown: 'neutral',
  } as const
  return (
    <span className='inline-flex shrink-0 items-center gap-1.5 text-xs'>
      {httpStatus != null && httpStatus >= 100 && httpStatus <= 599 && (
        <SoftToneBadge tone={tone[result]} title={`HTTP ${httpStatus}`}>
          {httpStatus}
        </SoftToneBadge>
      )}{' '}
      {t(`httpStatus.${result}`)}
    </span>
  )
}
