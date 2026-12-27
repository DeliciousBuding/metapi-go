import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'

import { useAccounts } from '../api'
import { accountSchema, type Account } from '../types'

export function AccountLookup({
  accountId,
  onResolved,
}: {
  accountId: number
  onResolved: (account?: Account) => void
}) {
  const { t } = useTranslation()
  const { data, error, isFetching, refetch } = useAccounts({
    staleTime: 0,
    retry: false,
  })
  const parsed = useMemo(() => {
    const row = data?.accounts.find((item) => Number(item?.id) === accountId)
    return row && accountSchema.safeParse(row)
  }, [data, accountId])
  useEffect(() => {
    if (!isFetching && !error && parsed?.success) onResolved(parsed.data)
  }, [isFetching, error, parsed, onResolved])

  if (!error && (isFetching || !data || parsed?.success)) {
    return (
      <div role='status' className='flex items-center gap-2 text-sm'>
        <Spinner />
        {t('common.loading')}
      </div>
    )
  }
  return (
    <QueryErrorBanner
      error={error ?? parsed?.error ?? new Error('Account not found')}
      messageKey={
        !error && !parsed
          ? 'accounts.page.missing'
          : 'accounts.page.lookupError'
      }
      onRetry={() => void refetch()}
      isRetrying={isFetching}
    >
      <Button variant='ghost' size='sm' onClick={() => onResolved()}>
        {t('common.close')}
      </Button>
    </QueryErrorBanner>
  )
}
