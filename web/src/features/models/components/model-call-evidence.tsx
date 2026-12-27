import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Button, buttonVariants } from '@/components/ui/button'
import { toBcp47 } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatDateTime, formatLatency } from '@/lib/format'

import { modelsKeys } from '../types'

const limit = 20

/** Usage search also matches paths, IDs, reasons and partial model names.
 * Only show exact requested identities, never the aggregate for the search. */
export function ModelCallEvidence({
  model,
  downstreamKeyId,
}: {
  model: string
  downstreamKeyId?: number
}) {
  const { t, i18n } = useTranslation()
  const search = { q: model, downstreamKeyId }
  const query = useQuery({
    queryKey: [...modelsKeys.all, 'calls', search],
    queryFn: () =>
      api.getGatewayRequests({
        kind: 'usage',
        search: model,
        downstreamKeyId,
        limit,
        offset: 0,
      }),
    retry: false,
    refetchOnWindowFocus: false,
  })
  const calls = query.isError
    ? []
    : (query.data?.items.filter(
        (row) =>
          row.modelRequested === model &&
          (downstreamKeyId === undefined ||
            row.downstreamApiKeyId === downstreamKeyId)
      ) ?? [])
  const latest = calls[0]
  const issue = calls.find(
    (row) =>
      row.terminalStatus !== 'completed' &&
      row.terminalStatus !== 'client_cancelled'
  )
  const rows = calls.slice(0, 1)
  if (issue && issue !== latest) rows.push(issue)

  return (
    <section
      className='min-w-0 space-y-1.5 text-xs [overflow-wrap:anywhere]'
      aria-label={t('models.calls.title')}
    >
      <div className='flex flex-wrap items-center justify-between gap-x-2'>
        <h3 className='text-sm font-medium'>{t('models.calls.title')}</h3>
        <Link
          to='/proxy-logs'
          search={search}
          className={buttonVariants({
            size: 'sm',
            variant: 'link',
            className: 'px-0',
          })}
        >
          {t('models.calls.logs')}
        </Link>
      </div>
      <p className='text-muted-foreground'>
        {downstreamKeyId
          ? t('models.calls.keyScope', { id: downstreamKeyId })
          : t('models.calls.modelScope')}
      </p>
      {query.isError && (
        <div className='flex flex-wrap items-center gap-2' role='status'>
          {t('models.calls.error')}
          <Button
            size='xs'
            variant='outline'
            disabled={query.isFetching}
            onClick={() => void query.refetch()}
          >
            {t('common.retry')}
          </Button>
        </div>
      )}
      {query.isPending && <p role='status'>{t('common.loading')}</p>}
      {query.isSuccess && rows.length === 0 && (
        <p>{t('models.calls.none', { limit })}</p>
      )}
      {rows.length > 0 && (
        <ul className='divide-y'>
          {rows.map((row, index) => (
            <li key={row.id}>
              <Link
                to='/proxy-logs'
                search={{ ...search, requestId: row.id }}
                className='focus-visible:ring-ring flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1 rounded-sm py-2 hover:underline focus-visible:ring-2'
              >
                <span className='font-medium'>
                  {t(index ? 'models.calls.issue' : 'models.calls.latest')} ·{' '}
                  {t(`requestLogs.status.${row.terminalStatus}`)}
                </span>
                <span className='text-muted-foreground tabular-nums'>
                  {formatDateTime(row.startedAt, toBcp47(i18n.language))} ·{' '}
                  {formatLatency(row.latencyMs)}
                </span>
                {row.downstreamPath && (
                  <span className='text-muted-foreground w-full font-mono'>
                    {row.downstreamPath.split('?')[0]}
                  </span>
                )}
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
