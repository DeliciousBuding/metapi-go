import { Inbox, RefreshCw, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useDelayedSpin } from '@/hooks/use-quiet-refresh'

export function ChartError({
  message,
  onRetry,
  isRetrying = false,
}: {
  message: string
  onRetry?: () => void
  isRetrying?: boolean
}) {
  const { t } = useTranslation()
  const showSpin = useDelayedSpin(isRetrying)
  return (
    <div className='flex h-full w-full flex-col items-center justify-center gap-1.5'>
      <TriangleAlert
        className='text-destructive/80 size-5'
        aria-hidden='true'
      />
      <p className='text-destructive text-xs'>{message}</p>
      {onRetry ? (
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={isRetrying}
          onClick={onRetry}
        >
          <RefreshCw
            className={showSpin ? 'size-3.5 animate-spin' : 'size-3.5'}
            aria-hidden='true'
          />
          {t('common.retry')}
        </Button>
      ) : null}
    </div>
  )
}

export function ChartEmpty({ message }: { message: string }) {
  return (
    <div className='flex h-full w-full flex-col items-center justify-center gap-1.5'>
      <Inbox className='text-muted-foreground/60 size-5' aria-hidden='true' />
      <p className='text-muted-foreground text-xs'>{message}</p>
    </div>
  )
}
