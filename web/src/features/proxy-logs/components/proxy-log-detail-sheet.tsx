// metapi-go/features/proxy-logs/components — proxy log detail Sheet.
// i18n: all user-visible strings migrated to t() calls.

import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import type { ProxyLogAttempt } from '@/lib/api'

import { useProxyLog } from '../api'
import {
  useDetailReturnFocus,
  useDetailSheetKeyboardNav,
} from '../lib/detail-navigation'
import { sharedLogFilters } from '../lib/proxy-logs-schema'
import type { ProxyLog, ProxyLogDetail } from '../types'
import { DetailDiagnostics } from './proxy-log-detail-diagnostics'
import { DetailPayload } from './proxy-log-detail-payload'
import {
  DetailHeader,
  DetailOverview,
  type DetailNavigation,
} from './proxy-log-detail-summary'

export { BillingSection } from './billing-section'
export { CurrentRouteDiagnosis } from './current-route-diagnosis'

type ProxyLogDetailSheetProps = DetailNavigation & {
  log: ProxyLog | null
  attemptId?: number | null
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Switch the sheet to another attempt of the same request. */
  onViewAttempt?: (attempt: ProxyLogAttempt) => void
}

export function ProxyLogDetailSheet({
  log,
  attemptId = log?.id ?? null,
  open,
  onOpenChange,
  onViewAttempt,
  hasPrev,
  hasNext,
  onNavigatePrev,
  onNavigateNext,
}: ProxyLogDetailSheetProps) {
  const { t } = useTranslation()
  const detailQuery = useProxyLog(attemptId)
  const returnFocus = useDetailReturnFocus(`attempt-log-${attemptId}`, () =>
    onOpenChange(false)
  )
  const detail: ProxyLogDetail | null = detailQuery.data ?? log
  useDetailSheetKeyboardNav({
    open: open && attemptId !== null,
    hasPrev,
    hasNext,
    onPrev: onNavigatePrev,
    onNext: onNavigateNext,
  })

  const isDetailLoading = detailQuery.isLoading && detailQuery.isFetching

  return (
    <Sheet open={open} onOpenChange={returnFocus.onOpenChange}>
      <SheetContent
        finalFocus={returnFocus.finalFocus}
        side='right'
        className='flex w-full flex-col gap-0 sm:max-w-lg'
      >
        {detail ? (
          <DetailHeader
            detail={detail}
            hasPrev={hasPrev}
            hasNext={hasNext}
            onNavigatePrev={onNavigatePrev}
            onNavigateNext={onNavigateNext}
          />
        ) : (
          <SheetHeader>
            <SheetTitle>{t('requestLogs.attemptDetail')}</SheetTitle>
          </SheetHeader>
        )}

        <div key={attemptId} className='flex-1 space-y-4 overflow-y-auto p-4'>
          <QueryErrorBanner
            error={detailQuery.error}
            messageKey='requestLogs.attemptError'
            onRetry={() => void detailQuery.refetch()}
            isRetrying={detailQuery.isFetching}
          />
          {isDetailLoading && (
            <div className='text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm'>
              <Spinner className='size-4' />
              {t('proxyLogs.detail.loading')}
            </div>
          )}
          {detail && (
            <>
              {detail.gatewayRequestId ? (
                <Link
                  to='/proxy-logs'
                  search={(prev) => ({
                    ...sharedLogFilters(prev),
                    view: 'requests',
                    requestId: detail.gatewayRequestId ?? undefined,
                    attemptId: detail.id,
                  })}
                  className='text-primary focus-visible:ring-ring rounded text-sm hover:underline focus-visible:ring-2'
                >
                  {t('requestLogs.backToRequests')}
                </Link>
              ) : (
                <p className='text-muted-foreground text-xs'>
                  {t('requestLogs.unlinked')}
                </p>
              )}
              <DetailOverview detail={detail} />
              <DetailDiagnostics
                detail={detail}
                onViewAttempt={onViewAttempt}
              />
              <DetailPayload detail={detail} />
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
