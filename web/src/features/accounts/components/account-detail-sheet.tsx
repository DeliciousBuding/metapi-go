// metapi-go features/accounts/components — account detail side sheet.
// Shows account metadata + the embedded TokensPanel (tokens sub-module).
// Mirrors the legacy metapi design where tokens live inside account detail,
// not on a standalone page. A footer CTA continues the site → account → route
// guided chain ("下一步：配置路由").

import { useNavigate } from '@tanstack/react-router'
import { ExternalLink, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { DetailField } from '@/components/common/detail-field'
import { ExpandableText } from '@/components/common/expandable-text'
import { PlatformBadge } from '@/components/common/platform-badge'
import { useDirtyDialogClose } from '@/components/form/dirty-dialog-close'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import {
  Sheet,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toBcp47 } from '@/i18n/languages'
import {
  EM_DASH,
  formatAbsoluteDateTime,
  formatCurrency,
  formatPrice,
  formatRelativeTime,
} from '@/lib/format'
import { getPlatformDisplayName } from '@/lib/platform-catalog'

import { useRefreshAccount } from '../api'
import { AccountModelsPanel } from '../models/components/account-models-panel'
import { TokensPanel } from '../tokens/components/tokens-panel'
import type { Account } from '../types'

interface AccountDetailSheetProps {
  account: Account | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onEdit?: (account: Account) => void
}

function checkinLabel(account: Account) {
  if (!account.capabilities?.canCheckin)
    return 'accounts.detail.checkinUnsupported'
  return account.checkinEnabled
    ? 'accounts.detail.checkinOn'
    : 'accounts.detail.checkinOff'
}

export function AccountDetailSheet({
  account,
  open,
  onOpenChange,
  onEdit,
}: AccountDetailSheetProps) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const refreshMutation = useRefreshAccount()
  const locale = toBcp47(i18n.language || 'en')

  // The sheet close, credential repair and route actions all respect unsaved
  // token edits reported by TokensPanel.
  const [tokensFormDirty, setTokensFormDirty] = useState(false)
  const [pendingAction, setPendingAction] = useState<(() => void) | null>(null)

  const { handleOpenChange: guardedOpenChange, guard: dirtyCloseGuard } =
    useDirtyDialogClose({
      enabled: tokensFormDirty,
      onDiscard: () => setTokensFormDirty(false),
      onOpenChange,
    })

  if (!account) {
    return (
      <Sheet open={open} onOpenChange={guardedOpenChange}>
        <SheetContent side='right' className='sm:max-w-md' />
      </Sheet>
    )
  }

  function navigateToTokenRoutes(tokenId?: number) {
    if (!account) return
    void navigate({
      to: '/token-routes',
      search: {
        accountId: account.id,
        ...(tokenId ? { tokenId } : {}),
        ...(account.siteId ? { siteId: account.siteId } : {}),
      },
    })
    onOpenChange(false)
  }

  const leaveDetails = (action: () => void) => {
    if (tokensFormDirty) {
      setPendingAction(() => action)
      return
    }
    action()
  }
  const handleConfigureRoutes = (tokenId?: number) =>
    leaveDetails(() => navigateToTokenRoutes(tokenId))

  const handleRefresh = async () => {
    try {
      await refreshMutation.mutateAsync(account.id)
    } catch {
      // http-client toasted
    }
  }

  const site = account.site
  const displayName =
    account.username?.trim() ||
    (account.credentialMode === 'apikey'
      ? t('accounts.detail.fallbackApiKey')
      : t('accounts.detail.fallbackUnnamed'))
  // Same field the accounts list health tooltip surfaces; rendered here as a
  // full block so long reasons are not squeezed into a grid cell.
  const healthReason = account.runtimeHealth?.reason?.trim() || null

  return (
    <Sheet open={open} onOpenChange={guardedOpenChange}>
      <SheetContent
        side='right'
        className='flex w-full flex-col gap-0 sm:max-w-md'
      >
        <SheetHeader>
          <SheetTitle className='flex items-center gap-2'>
            <span className='truncate'>{displayName}</span>
            <Badge
              variant={
                account.credentialMode === 'session' ? 'default' : 'secondary'
              }
            >
              {account.credentialMode === 'session'
                ? t('accounts.columns.credentialModeSession')
                : t('accounts.columns.credentialModeApiKey')}
            </Badge>
          </SheetTitle>
        </SheetHeader>

        <div className='flex-1 space-y-4 overflow-y-auto p-4'>
          {/* Overview grid */}
          <dl className='grid grid-cols-2 gap-x-3 gap-y-2 text-sm'>
            <DetailField
              label={t('accounts.detail.site')}
              title={
                site
                  ? site.name || site.url || `#${site.id}`
                  : `#${account.siteId}`
              }
            >
              {site
                ? site.name || site.url || `#${site.id}`
                : `#${account.siteId}`}
            </DetailField>
            <DetailField
              label={t('accounts.detail.platform')}
              title={getPlatformDisplayName(site?.platform) || undefined}
            >
              {site?.platform ? (
                <PlatformBadge platform={site.platform} />
              ) : (
                '—'
              )}
            </DetailField>
            <DetailField label={t('accounts.detail.balance')}>
              {formatCurrency(account.balance)}
            </DetailField>
            <DetailField label={t('accounts.detail.used')}>
              {formatCurrency(account.balanceUsed)}
            </DetailField>
            <DetailField label={t('accounts.detail.todayReward')}>
              {account.todayReward === null || account.todayReward === undefined
                ? EM_DASH
                : `+${formatCurrency(account.todayReward)}`}
            </DetailField>
            <DetailField label={t('accounts.detail.todaySpend')}>
              {formatCurrency(account.todaySpend)}
            </DetailField>
            <DetailField label={t('accounts.detail.checkin')}>
              {t(checkinLabel(account))}
            </DetailField>
            <DetailField
              label={t('accounts.detail.lastBalanceRefresh')}
              title={
                formatAbsoluteDateTime(account.lastBalanceRefresh, locale) ||
                undefined
              }
            >
              {formatAbsoluteDateTime(account.lastBalanceRefresh, locale) ||
                '—'}
            </DetailField>
            <DetailField label={t('accounts.detail.quota')}>
              {(account.quota ?? 0) > 0 ? (
                <span className='tabular-nums'>
                  {formatCurrency(account.quota)}
                </span>
              ) : (
                '—'
              )}
            </DetailField>
            <DetailField label={t('accounts.detail.unitCost')}>
              {account.unitCost === null || account.unitCost === undefined ? (
                '—'
              ) : (
                <span className='tabular-nums'>
                  {formatPrice(account.unitCost)}
                </span>
              )}
            </DetailField>
            <DetailField label={t('accounts.detail.lastCheckin')}>
              {account.lastCheckinAt ? (
                <span
                  title={
                    formatAbsoluteDateTime(account.lastCheckinAt, locale) ||
                    undefined
                  }
                >
                  {formatRelativeTime(account.lastCheckinAt, locale)}
                </span>
              ) : (
                '—'
              )}
            </DetailField>
          </dl>

          {healthReason && (
            <div className='bg-muted/40 rounded-lg border p-3 text-sm'>
              <div className='text-muted-foreground mb-1 text-xs font-medium'>
                {t('accounts.detail.healthReason')}
              </div>
              <ExpandableText text={healthReason} className='leading-relaxed' />
            </div>
          )}

          {account.tags && account.tags.length > 0 && (
            <div className='flex flex-wrap gap-1'>
              {account.tags.map((tag) => (
                <Badge key={tag} variant='outline' className='text-2xs'>
                  {tag}
                </Badge>
              ))}
            </div>
          )}

          <div className='flex flex-wrap justify-end gap-2'>
            {onEdit && (
              <Button
                variant='outline'
                size='sm'
                onClick={() =>
                  leaveDetails(() => {
                    onOpenChange(false)
                    onEdit(account)
                  })
                }
              >
                {t('accounts.detail.editCredentials')}
              </Button>
            )}
            <Button
              variant='outline'
              size='sm'
              onClick={handleRefresh}
              disabled={refreshMutation.isPending}
            >
              <RefreshCw
                className={
                  refreshMutation.isPending ? 'animate-spin' : undefined
                }
              />
              {t('accounts.detail.refreshBalance')}
            </Button>
          </div>

          <Separator />

          {/* Embedded models sub-module (#998): manual upstream refresh,
              manual add/remove, honest persisted availability. */}
          <AccountModelsPanel accountId={account.id} site={site} />

          <Separator />

          {/* Embedded tokens sub-module */}
          <TokensPanel
            accountId={account.id}
            onConfigureRoutes={handleConfigureRoutes}
            onFormDirtyChange={setTokensFormDirty}
          />
        </div>

        <SheetFooter>
          <Button onClick={() => handleConfigureRoutes()} variant='default'>
            <ExternalLink />
            {t('accounts.detail.configureRoutes')}
          </Button>
        </SheetFooter>

        {dirtyCloseGuard}

        <ConfirmDialog
          open={pendingAction !== null}
          title={t('settings.common.unsavedTitle')}
          description={t('settings.common.unsavedDescription')}
          confirmLabel={t('settings.common.discardChanges')}
          cancelLabel={t('settings.common.keepEditing')}
          destructive
          onConfirm={() => {
            setPendingAction(null)
            setTokensFormDirty(false)
            pendingAction?.()
          }}
          onCancel={() => setPendingAction(null)}
        />
      </SheetContent>
    </Sheet>
  )
}
