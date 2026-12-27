import type { Table } from '@tanstack/react-table'
import { CalendarCheck, Users } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { useAccounts } from '@/features/accounts'

import type { useCheckinLogs } from '../api'
import type { CheckinLogRow } from '../types'

export function CheckinLogTable({
  query,
  onViewAccounts,
  table,
  handleResetFilters,
}: {
  query: ReturnType<typeof useCheckinLogs>
  onViewAccounts: () => void
  table: Table<CheckinLogRow>
  handleResetFilters: () => void
}) {
  const { isLoading, isFetching, error, refetch } = query
  const { t } = useTranslation()
  // The account selector already fetches the snapshot, including all sites.
  const { data } = useAccounts({ enabled: !error })
  const sitesData = data?.sites
  const siteOptions = useMemo(
    () =>
      (sitesData ?? []).flatMap(({ name }) =>
        name ? [{ value: name, label: name }] : []
      ),
    [sitesData]
  )
  return (
    <DataTablePage
      table={table}
      isLoading={isLoading}
      isFetching={isFetching}
      error={error as Error | null}
      errorMessageKey='checkin.page.loadError'
      onErrorRetry={() => refetch()}
      isErrorRetrying={isFetching}
      emptyIcon={<CalendarCheck className='size-6' />}
      emptyTitle={t('checkin.page.emptyTitle')}
      emptyDescription={t('checkin.page.emptyDescription')}
      emptyAction={
        <Button variant='outline' onClick={onViewAccounts}>
          <Users />
          {t('checkin.overview.accounts')}
        </Button>
      }
      skeletonKeyPrefix='checkin-skeleton'
      toolbarProps={{
        searchPlaceholder: t('checkin.page.searchPlaceholder'),
        searchDebounceMs: 300,
        filters: [
          {
            columnId: 'status',
            title: t('checkin.page.filterStatusTitle'),
            singleSelect: true,
            options: [
              {
                label: t('checkin.page.filterStatusSuccess'),
                value: 'success',
              },
              {
                label: t('checkin.page.filterStatusFailed'),
                value: 'failed',
              },
              {
                label: t('checkin.page.filterStatusSkipped'),
                value: 'skipped',
              },
            ],
          },
          {
            columnId: 'reason',
            title: t('checkin.page.filterReasonTitle'),
            options: [
              {
                label: t('checkin.page.filterReasonVerification'),
                value: 'verification',
              },
              {
                label: t('checkin.page.filterReasonAuth'),
                value: 'auth',
              },
              {
                label: t('checkin.page.filterReasonNetwork'),
                value: 'network',
              },
              {
                label: t('checkin.page.filterReasonSite'),
                value: 'site',
              },
              {
                label: t('checkin.page.filterReasonState'),
                value: 'state',
              },
              {
                label: t('checkin.page.filterReasonUnknown'),
                value: 'unknown',
              },
            ],
          },
          ...(siteOptions.length > 0
            ? [
                {
                  columnId: 'site',
                  title: t('checkin.page.filterSiteTitle'),
                  options: siteOptions,
                },
              ]
            : []),
        ],
        onReset: handleResetFilters,
      }}
    />
  )
}
