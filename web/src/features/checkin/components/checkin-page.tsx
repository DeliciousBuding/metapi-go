import { useNavigate } from '@tanstack/react-router'
import { History, Users } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { useOverview, useOverviewActions } from '../overview'
import type { CheckinLogRow, CheckinRowActions } from '../types'
import { CheckinDetailSheet } from './checkin-detail-sheet'
import { CheckinFilterBar } from './checkin-filter-bar'
import { CheckinLogTable } from './checkin-log-table'
import { CheckinOverview } from './checkin-overview'
import { CheckinPageHeader } from './checkin-page-header'
import { useCheckinLogTable } from './use-checkin-log-table'

export function CheckinPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [detail, setDetail] = useState<CheckinLogRow | null>(null)
  const rowActions = useMemo<CheckinRowActions>(
    () => ({
      onViewDetail: setDetail,
      // Historical logs cannot determine whether a new submission is safe.
      onTriggerAccount: (row) =>
        void navigate({
          to: '/checkin',
          search: { view: 'accounts', accountId: row.checkin_logs.accountId },
        }),
    }),
    [navigate]
  )
  const logs = useCheckinLogTable(rowActions)
  const { accountId, updateUrlState } = logs.filters
  const accounts = logs.view === 'accounts'
  const query = useOverview(accounts)
  const actions = useOverviewActions()

  // A view change is a navigation. Preserve the account, drop view-specific
  // filters, and let Back recover the entire previous search.
  function switchView(view: 'accounts' | 'logs') {
    void navigate({ to: '/checkin', search: { view, accountId } })
  }

  return (
    <div className='page-padding flex h-full min-w-0 flex-col gap-3'>
      <CheckinPageHeader query={accounts ? query : logs.query} />
      <Tabs
        value={logs.view}
        onValueChange={(view) =>
          switchView(view === 'logs' ? 'logs' : 'accounts')
        }
        className='min-h-0 flex-1'
      >
        <TabsList aria-label={t('checkin.page.title')}>
          <TabsTrigger value='accounts'>
            <Users aria-hidden='true' />
            {t('checkin.overview.accounts')}
          </TabsTrigger>
          <TabsTrigger value='logs'>
            <History aria-hidden='true' />
            {t('checkin.overview.logs')}
          </TabsTrigger>
        </TabsList>
        <TabsContent value='accounts' className='min-h-0 overflow-auto'>
          {accounts && (
            <CheckinOverview
              query={query}
              actions={actions}
              focus={logs.focus}
              accountId={accountId}
              onFocusChange={(focus) =>
                updateUrlState({ filters: { focus, accountId: '' } })
              }
            />
          )}
        </TabsContent>
        <TabsContent value='logs' className='flex min-h-0 flex-col gap-3'>
          {!accounts && (
            <>
              {!logs.query.error && <CheckinFilterBar {...logs.filters} />}
              <CheckinLogTable
                table={logs.table}
                query={logs.query}
                handleResetFilters={logs.filters.handleResetFilters}
                onViewAccounts={() => switchView('accounts')}
              />
              <CheckinDetailSheet
                row={detail}
                open={!!detail}
                onOpenChange={(open) => {
                  if (!open) setDetail(null)
                }}
              />
            </>
          )}
        </TabsContent>
      </Tabs>
    </div>
  )
}
