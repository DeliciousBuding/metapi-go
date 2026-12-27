import { Link } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  RowDisclosureContent,
  RowDisclosureTrigger,
  rowDisclosureClick,
} from '@/components/common/row-disclosure'
import { SafeExternalLink } from '@/components/common/safe-external-link'
import {
  SoftToneBadge,
  type SoftTone,
} from '@/components/common/soft-tone-badge'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { toBcp47 } from '@/i18n/languages'
import { formatAbsoluteDateTime, formatInt } from '@/lib/format'
import { isValidEndpointUrl } from '@/lib/url-validation'

import type { CheckinAccountStatus, useOverviewActions } from '../overview'
import { RewardCalendar } from './reward-calendar'

const tones: Record<CheckinAccountStatus['status'], SoftTone> = {
  confirmed: 'success',
  failed: 'destructive',
  auth: 'destructive',
  manual: 'warning',
  pending: 'warning',
  due: 'info',
  running: 'info',
  disabled: 'neutral',
  unsupported: 'neutral',
  unknown: 'neutral',
}

export function AccountRow({
  item,
  actions,
}: {
  item: CheckinAccountStatus
  actions: ReturnType<typeof useOverviewActions>
}) {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.language)
  const [expanded, setExpanded] = useState(false)
  const id = useId()
  const toggle = () => setExpanded((open) => !open)
  const { accountId, status, site, canReconcile, lastFailureCode } = item
  const name = item.username || '#' + accountId
  const label = name + ' · ' + site
  const next = item.nextRetry || item.nextRun
  const history = item.protocol === 'new-api'
  const hint = status === 'manual' && !canReconcile ? 'manualLegacy' : status
  const verify =
    canReconcile && ['pending', 'manual', 'unknown'].includes(status)
  const retry = status === 'failed' && item.canRetry
  const submit =
    retry ||
    status === 'due' ||
    (status === 'unknown' && item.protocol === 'legacy')
  const submitLabel = retry
    ? t('checkin.overview.retryOne')
    : t('checkin.overview.submit')
  const logs = <Link to='/checkin' search={{ view: 'logs', accountId }} />
  const account = <Link to='/accounts' search={{ accountId }} />
  const time = (seconds: number) =>
    seconds ? formatAbsoluteDateTime(seconds * 1000, locale) : '—'
  const reason =
    lastFailureCode &&
    t(`checkin.failureReason.code.${lastFailureCode}.title`, {
      defaultValue: t('checkin.failureReason.code.unknown_error.title'),
    })
  const today = item.records?.find((record) => record.date === item.day)
  return (
    <li className='min-w-0 px-3 py-2.5 sm:px-4'>
      <div
        className='grid cursor-pointer grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-2 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1.25fr)_minmax(12rem,1fr)] lg:gap-x-4'
        onClick={(event) => rowDisclosureClick(event, toggle)}
      >
        <div className='min-w-0'>
          <RowDisclosureTrigger
            expanded={expanded}
            controls={id}
            onClick={toggle}
            className='max-w-full'
          >
            <span className='min-w-0 wrap-anywhere'>{name}</span>
          </RowDisclosureTrigger>
          <div className='text-muted-foreground ps-6 text-xs wrap-anywhere'>
            {site} · #{accountId}
          </div>
        </div>
        <div className='max-w-40 space-y-1 justify-self-end text-end lg:max-w-none lg:justify-self-start lg:text-start'>
          <SoftToneBadge tone={tones[status]}>
            {t(`checkin.overview.status.${status}`)}
          </SoftToneBadge>
          {status === 'confirmed' && today && (
            <div className='text-muted-foreground text-xs tabular-nums'>
              +{formatInt(today.quota, locale)}
            </div>
          )}
          {status === 'failed' && (
            <p className='text-muted-foreground text-xs wrap-anywhere'>
              {reason || t('checkin.overview.unknownReason')}
            </p>
          )}
        </div>
        <div className='text-muted-foreground text-xs leading-5 tabular-nums'>
          {next > 0 && (
            <div>
              {t(
                item.nextRetry
                  ? 'checkin.overview.retryAt'
                  : 'checkin.overview.next'
              )}{' '}
              <span className='text-foreground'>{time(next)}</span>
            </div>
          )}
          <div>
            {item.day} · {item.dayTimeZone || '—'}
          </div>
        </div>
        <div className='flex flex-wrap items-center justify-end gap-1 max-sm:max-w-40'>
          {status === 'confirmed' &&
            (history ? (
              <Button
                size='sm'
                variant='ghost'
                onClick={toggle}
                aria-expanded={expanded}
                aria-controls={id}
              >
                {t('checkin.overview.rewards')}
              </Button>
            ) : (
              <Button size='sm' variant='ghost' render={logs}>
                {t('checkin.overview.rewards')}
              </Button>
            ))}
          {status === 'failed' && (
            <Button size='sm' variant='ghost' render={logs}>
              {t('checkin.overview.viewReason')}
            </Button>
          )}
          {status === 'auth' && (
            <Button size='sm' variant='outline' render={account}>
              {t('checkin.overview.update')}
            </Button>
          )}
          {['disabled', 'unsupported'].includes(status) && (
            <Button size='sm' variant='ghost' render={account}>
              {t('checkin.detail.viewAccount')}
            </Button>
          )}
          {status === 'manual' &&
            item.siteOrigin &&
            isValidEndpointUrl(item.siteOrigin) && (
              <SafeExternalLink
                url={item.siteOrigin}
                className='text-primary py-1.5 text-sm font-medium'
              >
                {t('checkin.overview.openSite')}
              </SafeExternalLink>
            )}
          {(submit || verify) && (
            <Button
              size='sm'
              variant='outline'
              disabled={actions.busy}
              aria-label={
                verify
                  ? t('checkin.overview.verifyAccount', { name, site })
                  : undefined
              }
              onClick={() =>
                verify ? actions.verify(accountId) : actions.submit(accountId)
              }
            >
              {actions.pendingId === accountId && <Spinner />}
              {verify ? t('checkin.overview.verify') : submitLabel}
            </Button>
          )}
          {!verify && ['pending', 'manual'].includes(status) && (
            <Button size='sm' variant='outline' render={logs}>
              {t('checkin.overview.logs')}
            </Button>
          )}
        </div>
        {['pending', 'manual', 'auth'].includes(status) && (
          <p className='text-muted-foreground col-span-full text-xs leading-5 lg:ps-6'>
            {t(`checkin.overview.hint.${hint}`)}
          </p>
        )}
      </div>
      {expanded && (
        <RowDisclosureContent
          id={id}
          label={label}
          className='mt-3 border-s-2 ps-3 sm:ms-6'
        >
          <div className='grid min-w-0 gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,24rem)]'>
            <div className='min-w-0 space-y-3'>
              <p className='font-medium wrap-anywhere'>
                {t(`checkin.overview.protocol.${item.protocol}`)} ·{' '}
                {t(`checkin.overview.credential.${item.credential}`, {
                  defaultValue: item.credential,
                })}
              </p>
              <dl className='[&_dt]:text-muted-foreground grid grid-cols-2 gap-x-3 gap-y-2 text-xs [&_dd]:mt-1 [&_dd]:font-medium [&_dd]:tabular-nums'>
                <div>
                  <dt>{t('checkin.overview.last')}</dt>
                  <dd>{time(item.lastAttempt)}</dd>
                </div>
                <div>
                  <dt>{t('checkin.overview.attempts')}</dt>
                  <dd>{item.attempts}</dd>
                </div>
                {history && (
                  <>
                    <div>
                      <dt>{t('checkin.overview.verified')}</dt>
                      <dd>{time(item.verifiedAt)}</dd>
                    </div>
                    <div>
                      <dt>{t('checkin.overview.total')}</dt>
                      <dd>{formatInt(item.totalCheckins, locale)}</dd>
                    </div>
                    <div>
                      <dt>{t('checkin.overview.read')}</dt>
                      <dd>{t(`checkin.overview.access.${item.readAccess}`)}</dd>
                    </div>
                    <div>
                      <dt>{t('checkin.overview.write')}</dt>
                      <dd>
                        {t(`checkin.overview.access.${item.writeAccess}`)}
                      </dd>
                    </div>
                    <div>
                      <dt>{t('checkin.overview.quota')}</dt>
                      <dd>{formatInt(item.totalQuota, locale)}</dd>
                    </div>
                  </>
                )}
                {reason && (
                  <div>
                    <dt>{t('checkin.overview.failure')}</dt>
                    <dd>{reason}</dd>
                  </div>
                )}
              </dl>
              <div className='flex flex-wrap gap-2'>
                <Button size='sm' variant='outline' render={logs}>
                  {t('checkin.overview.logs')}
                </Button>
                {canReconcile &&
                  ['confirmed', 'due', 'failed'].includes(status) && (
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={actions.busy}
                      onClick={() => actions.verify(accountId)}
                    >
                      {actions.pendingId === accountId && <Spinner />}
                      {t('checkin.overview.verify')}
                    </Button>
                  )}
              </div>
            </div>
            {history && <RewardCalendar item={item} />}
          </div>
        </RowDisclosureContent>
      )}
    </li>
  )
}
