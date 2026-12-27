import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'

import type { CreateAccountResult, LoginAccountResult } from '../api'
import type { CredentialMode } from '../types'

// Project only the evidence used by this sheet. The wire response can also
// contain access tokens, encrypted credentials and upstream error text.
export function accountSetupResult(
  accountId: number,
  siteId: number,
  mode: CredentialMode,
  result: CreateAccountResult | LoginAccountResult
) {
  const discovery = result.modelRefresh
  const modelCount =
    discovery?.refresh?.modelCount ??
    ('modelCount' in result ? result.modelCount : undefined)
  let title = 'accounts.created.title'
  if (mode === 'password') {
    title =
      'reusedAccount' in result && result.reusedAccount === true
        ? 'accounts.toast.loginRelogged'
        : 'accounts.toast.loginSucceeded'
  }
  let identity = 'accounts.setup.unknown'
  if (mode === 'apikey') identity = 'accounts.setup.apiKey'
  else if (
    mode === 'password' ||
    ('tokenType' in result && result.tokenType === 'session')
  )
    identity = 'accounts.setup.verified'
  let sync = 'accounts.setup.unknown'
  switch (result.tokenSyncStatus) {
    case 'synced':
      if (isCount(result.tokenCount)) sync = 'accounts.setup.synced'
      break
    case 'failed':
      sync = 'accounts.setup.syncFailed'
      break
    case 'empty':
      sync = 'accounts.setup.empty'
      break
    case 'skipped':
      sync = 'accounts.setup.skipped'
      break
  }
  let inventory = 'accounts.setup.unknown'
  if (discovery?.skipped === true) inventory = 'accounts.setup.skipped'
  else if (discovery?.success === false)
    inventory = 'accounts.setup.discoveryFailed'
  else if (discovery?.success === true && isCount(modelCount))
    inventory = 'accounts.setup.listed'
  const checkin = mode === 'apikey' ? 'unsupported' : result.checkinStatus
  return {
    accountId,
    siteId,
    title,
    identity,
    showCheckin: checkin !== 'unsupported',
    checkin: checkinLabels.get(checkin ?? '') ?? 'accounts.setup.unknown',
    sync,
    tokenCount: isCount(result.tokenCount) ? result.tokenCount : undefined,
    inventory,
    modelCount: isCount(modelCount) ? modelCount : undefined,
  }
}

const checkinLabels = new Map([
  ['confirmed', 'accounts.setup.confirmed'],
  ['due', 'accounts.setup.due'],
  ['pending', 'accounts.setup.pending'],
  ['auth', 'accounts.setup.auth'],
  ['failed', 'accounts.setup.failed'],
  ['manual', 'accounts.setup.manual'],
  ['running', 'accounts.setup.running'],
  ['disabled', 'accounts.setup.disabled'],
  ['unsupported', 'accounts.setup.unsupported'],
  ['legacy', 'accounts.setup.legacy'],
])

function isCount(count: unknown): count is number {
  return typeof count === 'number' && Number.isSafeInteger(count) && count >= 0
}

export function AccountSetupResult({
  result,
  onClose,
}: {
  result: ReturnType<typeof accountSetupResult>
  onClose: () => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const title = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    title.current?.focus()
  }, [])
  const { accountId, siteId, showCheckin } = result
  const unknown = t('accounts.setup.unknown')
  const rows = [
    [t('accounts.setup.identity'), t(result.identity)],
    [t('accounts.setup.read'), t(result.checkin)],
    ...(showCheckin
      ? [[t('accounts.setup.write'), t('accounts.setup.unverified')]]
      : []),
    [t('accounts.setup.sync'), t(result.sync, { count: result.tokenCount })],
    [
      t('accounts.setup.inventory'),
      t(result.inventory, { count: result.modelCount }),
    ],
    [t('accounts.detail.balance'), unknown],
    [t('accounts.setup.call'), unknown],
  ]
  return (
    <>
      <SheetHeader className='shrink-0 border-b'>
        <SheetTitle ref={title} tabIndex={-1}>
          {t(result.title)} #{accountId}
        </SheetTitle>
        <SheetDescription>{t('accounts.setup.description')}</SheetDescription>
      </SheetHeader>
      <div className='min-h-0 flex-1 overflow-y-auto p-4'>
        <dl className='divide-y text-sm'>
          {rows.map(([label, value]) => (
            <div
              key={label}
              className='grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 py-3 wrap-anywhere'
            >
              <dt className='text-muted-foreground'>{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      </div>
      <SheetFooter className='shrink-0 border-t'>
        {showCheckin && (
          <Button
            onClick={() =>
              void navigate({
                to: '/checkin',
                search: { view: 'accounts', accountId },
              })
            }
          >
            {t('accounts.setup.viewCheckin')}
          </Button>
        )}
        <Button
          variant={showCheckin ? 'outline' : 'default'}
          onClick={() =>
            void navigate({
              to: '/token-routes',
              search: { accountId, siteId },
            })
          }
        >
          {t('accounts.created.action')}
        </Button>
        <Button
          variant='outline'
          onClick={() => {
            onClose()
            void navigate({
              to: '/accounts',
              search: (previous) => ({ ...previous, accountId }),
            })
          }}
        >
          {t('accounts.setup.manage')}
        </Button>
        <Button variant='ghost' onClick={onClose}>
          {t('common.close')}
        </Button>
      </SheetFooter>
    </>
  )
}
