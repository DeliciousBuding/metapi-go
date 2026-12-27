import axios from 'axios'
import { ChevronRight, RefreshCw, RotateCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { toBcp47 } from '@/i18n/languages'
import { toast } from '@/lib/toast'

import {
  type CheckinAccountStatus,
  useOverview,
  useOverviewAction,
} from '../overview'

function attention(item: CheckinAccountStatus) {
  return ['auth', 'manual', 'failed', 'pending'].includes(item.status)
}

function WalletHistory({ item }: { item: CheckinAccountStatus }) {
  const { t, i18n } = useTranslation()
  const quota = (n: number | null) =>
    n === null ? '—' : n.toLocaleString(toBcp47(i18n.language))
  const records = [...(item.records ?? [])].sort((a, b) =>
    b.date.localeCompare(a.date)
  )
  return (
    <div className='bg-muted/30 mt-3 space-y-3 rounded-md p-3 text-xs'>
      <div className='flex flex-wrap gap-x-5 gap-y-2'>
        <span>
          {t('checkin.overview.read')}{' '}
          <strong>{t(`checkin.overview.access.${item.readAccess}`)}</strong>
        </span>
        <span>
          {t('checkin.overview.write')}{' '}
          <strong>{t(`checkin.overview.access.${item.writeAccess}`)}</strong>
        </span>
        <span>
          {t('checkin.overview.total')}{' '}
          <strong>{quota(item.totalCheckins)}</strong>
        </span>
        <span>
          {t('checkin.overview.quota')}{' '}
          <strong>{quota(item.totalQuota)}</strong>
        </span>
        <span>
          {t('checkin.overview.verified')}{' '}
          {item.verifiedAt
            ? new Date(item.verifiedAt * 1000).toLocaleString(
                toBcp47(i18n.language)
              )
            : '—'}
        </span>
      </div>
      <p className='text-muted-foreground'>{t('checkin.overview.coverage')}</p>
      {item.missed === null ? (
        <p>{t('checkin.overview.noHistory')}</p>
      ) : (
        <p>
          {t('checkin.overview.missed', { count: item.missed.length })}{' '}
          {item.missed.join(', ')}
        </p>
      )}
      {records.length > 0 && (
        <ul className='grid max-h-48 grid-cols-[repeat(auto-fill,minmax(10rem,1fr))] gap-1 overflow-y-auto tabular-nums'>
          {records.map((r) => (
            <li
              key={r.date}
              className='bg-background flex justify-between gap-2 rounded border px-2 py-1.5'
            >
              <time dateTime={r.date}>{r.date}</time>
              <span>+{quota(r.quota)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function AccountRow({
  item,
  busy,
  disabled,
  onVerify,
}: {
  item: CheckinAccountStatus
  busy: boolean
  disabled: boolean
  onVerify: () => void
}) {
  const { t, i18n } = useTranslation()
  const nonSuccessVariant = attention(item) ? 'warning' : 'outline'
  const label = item.username || '#' + item.accountId
  const time = (n: number) =>
    new Date(n * 1000).toLocaleString(toBcp47(i18n.language), {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  return (
    <li className='min-w-0 px-3 py-3 sm:px-4'>
      <div className='grid min-w-0 grid-cols-2 items-center gap-2 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1.3fr)_auto]'>
        <div className='min-w-0'>
          <div className='truncate font-medium' title={label}>
            {label}
          </div>
          <div
            className='text-muted-foreground truncate text-xs'
            title={item.site}
          >
            {item.site} · #{item.accountId}
          </div>
        </div>
        <div className='justify-self-end sm:justify-self-start'>
          <Badge
            variant={
              item.status === 'confirmed' ? 'success' : nonSuccessVariant
            }
          >
            {t(`checkin.overview.status.${item.status}`)}
          </Badge>
        </div>
        <div className='text-muted-foreground min-w-0 text-xs leading-5 tabular-nums'>
          <div>{t('checkin.overview.attempts', { count: item.attempts })}</div>
          {item.nextRun > 0 && (
            <div>
              {t(
                item.nextRetry
                  ? 'checkin.overview.retryAt'
                  : 'checkin.overview.next'
              )}{' '}
              {time(item.nextRun)}
            </div>
          )}
        </div>
        <div className='justify-self-end sm:min-w-24 sm:text-end'>
          {item.canReconcile && (
            <Button
              size='sm'
              variant='outline'
              disabled={disabled}
              onClick={onVerify}
              aria-label={t('checkin.overview.verifyAccount', {
                name: label,
                site: item.site,
              })}
            >
              {busy ? <Spinner /> : <RefreshCw />}
              {t('checkin.overview.verify')}
            </Button>
          )}
        </div>
      </div>
      <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 text-xs'>
        <span>{t(`checkin.overview.protocol.${item.protocol}`)}</span>
        <span>
          {t(`checkin.overview.credential.${item.credential}`, {
            defaultValue: item.credential,
          })}
        </span>
        {item.lastAttempt > 0 && (
          <span>
            {t('checkin.overview.last')} {time(item.lastAttempt)}
          </span>
        )}
      </div>
      {attention(item) && (
        <p className='mt-1 text-xs'>
          {t(`checkin.overview.hint.${item.status}`)}
        </p>
      )}
      {item.protocol === 'new-api' && (
        <details className='group mt-2'>
          <summary className='text-muted-foreground hover:text-foreground flex w-fit cursor-pointer list-none items-center gap-1 text-xs'>
            <ChevronRight
              className='size-3 group-open:rotate-90'
              aria-hidden='true'
            />
            {t('checkin.overview.history')} · {item.day}
            {item.missed?.length
              ? ' · ' +
                t('checkin.overview.missed', { count: item.missed.length })
              : ''}
          </summary>
          <WalletHistory item={item} />
        </details>
      )}
    </li>
  )
}

export function CheckinOverview({
  focus,
  onFocusChange,
}: {
  focus: string
  onFocusChange: (focus: string) => void
}) {
  const { t } = useTranslation()
  const q = useOverview()
  const action = useOverviewAction()
  async function run(id: number | null) {
    try {
      const result = await action.mutateAsync(id)
      if (result.kind === 'retry') {
        const text = t('checkin.toast.summary', result.summary)
        if (result.summary.failed > 0) toast.warning(text)
        else toast.success(text)
      } else {
        const text = t(`checkin.overview.status.${result.status}`)
        if (result.status === 'confirmed') toast.success(text)
        else toast.info(text)
      }
    } catch (e) {
      if (!axios.isAxiosError(e))
        toast.error(t('checkin.overview.operationError'))
    }
  }
  if (q.isPending)
    return (
      <div role='status' className='flex justify-center gap-2 p-8'>
        <Spinner aria-hidden='true' />
        {t('checkin.overview.loading')}
      </div>
    )
  if (q.isError)
    return (
      <div role='alert' className='flex flex-wrap items-center gap-2 p-4'>
        {t('checkin.overview.error')}
        <Button variant='outline' onClick={() => void q.refetch()}>
          {t('proxyLogs.page.refresh')}
        </Button>
      </div>
    )
  const { items, automatic, maxAttempts } = q.data
  const failed = items.filter((x) => x.canRetry).length
  const groups = [
    { id: '', label: t('checkin.overview.all'), list: items },
    {
      id: 'attention',
      label: t('checkin.overview.attention'),
      list: items.filter(attention),
    },
    {
      id: 'confirmed',
      label: t('checkin.overview.status.confirmed'),
      list: items.filter((x) => x.status === 'confirmed'),
    },
  ]
  const visible = (groups.find((g) => g.id === focus) ?? groups[0]).list
  return (
    <section
      className='space-y-3 pt-1'
      aria-label={t('checkin.overview.accounts')}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap gap-1'>
          {groups.map((group) => (
            <Button
              key={group.id}
              size='sm'
              variant={group.id === focus ? 'secondary' : 'ghost'}
              aria-pressed={group.id === focus}
              onClick={() => onFocusChange(group.id)}
            >
              {group.label}{' '}
              <span className='tabular-nums'>{group.list.length}</span>
            </Button>
          ))}
        </div>
        <div className='flex gap-2'>
          <Button
            size='icon-sm'
            variant='outline'
            aria-label={t('proxyLogs.page.refresh')}
            disabled={q.isFetching}
            onClick={() => void q.refetch()}
          >
            {q.isFetching ? <Spinner /> : <RefreshCw />}
          </Button>
          <Button
            size='sm'
            variant='outline'
            disabled={!failed || action.isPending}
            onClick={() => void run(null)}
          >
            {action.isPending && action.variables === null ? (
              <Spinner />
            ) : (
              <RotateCw />
            )}
            {t('checkin.overview.retry', { count: failed })}
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground text-xs'>
        {automatic
          ? t('checkin.overview.policy', { max: maxAttempts })
          : t('checkin.overview.disabled')}
      </p>
      {visible.length === 0 ? (
        <p className='text-muted-foreground p-8 text-center'>
          {t('checkin.overview.empty')}
        </p>
      ) : (
        <ul className='divide-y rounded-lg border'>
          {visible.map((item) => (
            <AccountRow
              key={item.accountId}
              item={item}
              disabled={action.isPending}
              busy={action.isPending && action.variables === item.accountId}
              onVerify={() => void run(item.accountId)}
            />
          ))}
        </ul>
      )}
    </section>
  )
}
