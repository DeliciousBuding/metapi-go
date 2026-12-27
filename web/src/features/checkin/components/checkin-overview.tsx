import { Link } from '@tanstack/react-router'
import { RotateCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { toBcp47 } from '@/i18n/languages'
import { formatAbsoluteDateTime } from '@/lib/format'

import type {
  CheckinAccountStatus,
  useOverview,
  useOverviewActions,
} from '../overview'
import { AccountRow } from './checkin-account-row'

type Actions = ReturnType<typeof useOverviewActions>

function RoundResult({ round }: { round: Actions['round'] }) {
  const { t } = useTranslation()
  if (!round.data) return null
  const { summary, failedIds } = round.data
  return (
    <div
      role='status'
      className='bg-muted/40 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2'
    >
      <span>{t('checkin.toast.summary', summary)}</span>
      {summary.failed > 0 && (
        <>
          <Link
            to='/checkin'
            search={{ view: 'accounts', focus: 'attention' }}
            className='text-primary underline underline-offset-4'
          >
            {t('checkin.overview.attention')}
          </Link>
          {failedIds.length > 0 && (
            <details>
              <summary className='cursor-pointer'>
                {t('checkin.overview.failedRound')}
              </summary>
              <div className='flex max-h-28 flex-wrap gap-x-3 overflow-auto'>
                {failedIds.map((accountId) => (
                  <Link
                    key={accountId}
                    to='/checkin'
                    search={{ view: 'accounts', accountId }}
                    className='text-primary py-1 underline underline-offset-4'
                  >
                    #{accountId}
                  </Link>
                ))}
              </div>
            </details>
          )}
        </>
      )}
    </div>
  )
}

function BatchActions({
  items,
  actions,
  attentionOnly,
}: {
  attentionOnly: boolean
  items: CheckinAccountStatus[]
  actions: Actions
}) {
  const { t } = useTranslation()
  const [confirm, setConfirm] = useState(false)
  const { round, busy } = actions
  const failed = items.filter(
    (item) => item.canRetry && item.status === 'failed'
  ).length
  const canRun =
    !attentionOnly &&
    items.some(
      (item) =>
        item.status === 'due' || item.status === 'unknown' || item.canRetry
    ) &&
    !items.some(
      (item) => item.status === 'pending' || item.status === 'running'
    )
  if (!failed && !canRun) return null
  return (
    <div className='flex flex-wrap items-center gap-1'>
      {failed > 0 && (
        <Button
          size='sm'
          variant='outline'
          disabled={busy}
          onClick={() => round.mutate('failed')}
        >
          {round.isPending && round.variables === 'failed' ? (
            <Spinner />
          ) : (
            <RotateCw />
          )}
          {t('checkin.overview.retry', { count: failed })}
        </Button>
      )}
      {canRun && (
        <>
          <Button
            size='sm'
            variant='ghost'
            disabled={busy}
            onClick={() => setConfirm(true)}
          >
            {round.isPending && round.variables === 'all' && <Spinner />}
            {t('checkin.page.runAll')}
          </Button>
          <ConfirmDialog
            open={confirm}
            title={t('checkin.page.runAll')}
            description={t('checkin.overview.runScope')}
            confirmLabel={t('checkin.page.runAll')}
            cancelLabel={t('common.cancel')}
            confirmDisabled={busy}
            onCancel={() => setConfirm(false)}
            onConfirm={() => {
              setConfirm(false)
              round.mutate('all')
            }}
          />
        </>
      )}
    </div>
  )
}

export function CheckinOverview({
  query,
  actions,
  accountId,
  focus,
  onFocusChange,
}: {
  query: ReturnType<typeof useOverview>
  actions: Actions
  accountId?: number
  focus: string
  onFocusChange: (focus: string) => void
}) {
  const { t, i18n } = useTranslation()
  if (query.isPending)
    return (
      <div role='status' className='flex justify-center gap-2 p-8'>
        <Spinner aria-hidden='true' />
        {t('checkin.overview.loading')}
      </div>
    )
  if (query.isError)
    return (
      <div role='alert' className='flex flex-wrap items-center gap-2 p-4'>
        {t('checkin.overview.error')}
        <Button
          variant='outline'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('common.retry')}
        </Button>
      </div>
    )
  const { items, automatic } = query.data
  const groups = [
    { id: '', label: t('checkin.overview.all'), list: items },
    {
      id: 'confirmed',
      label: t('checkin.overview.status.confirmed'),
      list: items.filter((x) => x.status === 'confirmed'),
    },
    {
      id: 'due',
      label: t('checkin.overview.status.due'),
      list: items.filter((x) => x.status === 'due'),
    },
    {
      id: 'attention',
      label: t('checkin.overview.attention'),
      list: items.filter((x) =>
        ['auth', 'manual', 'failed', 'pending'].includes(x.status)
      ),
    },
  ]
  const visible = accountId
    ? items.filter((item) => item.accountId === accountId)
    : (groups.find((g) => g.id === focus) ?? groups[0]).list
  const next = visible.reduce((first, item) => {
    const time = item.nextRetry || item.nextRun
    return time && (!first || time < first) ? time : first
  }, 0)
  return (
    <section
      className='space-y-3 p-1'
      aria-label={t('checkin.overview.accounts')}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-xs'>
          <span>
            {automatic
              ? t('checkin.overview.schedule', {
                  time: next
                    ? formatAbsoluteDateTime(
                        next * 1000,
                        toBcp47(i18n.language)
                      )
                    : '—',
                })
              : t('checkin.overview.disabled')}
          </span>
          <span>
            {t('checkin.overview.clock', {
              zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
            })}
          </span>
        </div>
        {!accountId && (!focus || focus === 'attention') && (
          <BatchActions
            items={items}
            actions={actions}
            attentionOnly={focus === 'attention'}
          />
        )}
      </div>
      <RoundResult round={actions.round} />
      {items.length > 0 && (
        <div
          className='grid grid-cols-2 gap-1 sm:flex sm:flex-wrap'
          role='group'
          aria-label={t('checkin.overview.today')}
        >
          {groups.map((group) => (
            <Button
              key={group.id}
              size='sm'
              variant={!accountId && group.id === focus ? 'secondary' : 'ghost'}
              aria-pressed={!accountId && group.id === focus}
              className='justify-between gap-2'
              onClick={() => onFocusChange(group.id)}
            >
              {group.label}{' '}
              <span className='font-semibold tabular-nums'>
                {group.list.length}
              </span>
            </Button>
          ))}
        </div>
      )}
      {accountId && (
        <Button variant='outline' size='sm' onClick={() => onFocusChange('')}>
          {t('checkin.overview.clearAccount', { id: accountId })}
        </Button>
      )}
      {visible.length === 0 ? (
        <div className='text-muted-foreground space-y-3 py-8 text-center'>
          <p>
            {accountId
              ? t('checkin.overview.missing', { id: accountId })
              : t('checkin.overview.empty')}
          </p>
          {items.length === 0 && (
            <Button variant='outline' render={<Link to='/accounts' />}>
              {t('checkin.page.manageAccounts')}
            </Button>
          )}
        </div>
      ) : (
        <ul className='bg-card divide-y rounded-lg border'>
          {visible.map((item) => (
            <AccountRow key={item.accountId} item={item} actions={actions} />
          ))}
        </ul>
      )}
    </section>
  )
}
