import { RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { PageHeader } from '@/components/common/page-header'
import { QuietRefreshStatus } from '@/components/common/quiet-refresh-status'
import { Button } from '@/components/ui/button'
import { useDelayedSpin } from '@/hooks/use-quiet-refresh'

import type { useCheckinLogs } from '../api'

export function CheckinPageHeader({
  query,
}: {
  query: Pick<
    ReturnType<typeof useCheckinLogs>,
    'dataUpdatedAt' | 'error' | 'isFetching'
  > & { refetch: () => void }
}) {
  const { dataUpdatedAt, error, isFetching, refetch } = query
  const { t } = useTranslation()
  const spin = useDelayedSpin(isFetching)
  return (
    <div className='flex shrink-0 items-center justify-between gap-2'>
      <PageHeader title={t('checkin.page.title')} />
      <div className='flex items-center gap-2'>
        <QuietRefreshStatus
          updatedAt={dataUpdatedAt}
          hasError={Boolean(error)}
          className='hidden sm:inline'
        />
        <Button
          variant='outline'
          size='icon-sm'
          onClick={() => void refetch()}
          disabled={isFetching}
          aria-label={t('proxyLogs.page.refresh')}
        >
          <RefreshCw
            aria-hidden='true'
            className={spin ? 'animate-spin' : undefined}
          />
        </Button>
      </div>
    </div>
  )
}
