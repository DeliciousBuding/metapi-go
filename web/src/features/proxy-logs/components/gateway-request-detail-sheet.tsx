import { Link } from '@tanstack/react-router'
import { FlaskConical } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { buttonVariants } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { routeCheckEndpointFromPath } from '@/features/token-routes'
import { toBcp47 } from '@/i18n/languages'
import { buildModelTesterSearch } from '@/lib/helpers/model-tester-link'

import { useProxyLog } from '../api'
import {
  useDetailReturnFocus,
  useDetailSheetKeyboardNav,
} from '../lib/detail-navigation'
import { useGatewayRequest } from '../lib/gateway-requests'
import { CopyRequestDiagnostics } from './copy-request-diagnostics'
import { GatewayRequestAttempts } from './gateway-request-attempts'
import { GatewayRequestSummary } from './gateway-request-summary'
import { CurrentRouteDiagnosis } from './proxy-log-detail-sheet'
import { DetailNavigationButtons } from './proxy-log-detail-summary'

export function GatewayRequestDetailSheet({
  id,
  attemptId,
  onAttemptChange,
  onClose,
  hasPrev,
  hasNext,
  onNavigatePrev,
  onNavigateNext,
}: {
  id: string | null
  attemptId: number | null
  onAttemptChange: (attemptId: number | null) => void
  onClose: () => void
  hasPrev?: boolean
  hasNext?: boolean
  onNavigatePrev?: () => void
  onNavigateNext?: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.language)
  const query = useGatewayRequest(id)
  const detail = query.isError ? undefined : query.data
  const selectedAttempt = detail?.attempts.find(
    (attempt) => attempt.id === attemptId
  )
  const attemptQuery = useProxyLog(selectedAttempt?.id ?? null)
  const { onOpenChange, finalFocus } = useDetailReturnFocus(
    `request-log-${id}`,
    onClose
  )

  useDetailSheetKeyboardNav({
    open: id !== null,
    hasPrev,
    hasNext,
    onPrev: onNavigatePrev,
    onNext: onNavigateNext,
  })

  const endpoint = routeCheckEndpointFromPath(detail?.downstreamPath)
  const reproSearch = useMemo(
    () =>
      buildModelTesterSearch({
        model: detail?.modelRequested,
        endpoint,
      }),
    [detail?.modelRequested, endpoint]
  )

  return (
    <Sheet open={id !== null} onOpenChange={onOpenChange}>
      <SheetContent
        finalFocus={finalFocus}
        className='flex w-full flex-col gap-0 sm:max-w-xl'
      >
        <SheetHeader>
          <div className='flex items-center justify-between gap-2'>
            <SheetTitle>{t('requestLogs.detailTitle')}</SheetTitle>
            <DetailNavigationButtons
              hasPrev={hasPrev}
              hasNext={hasNext}
              onNavigatePrev={onNavigatePrev}
              onNavigateNext={onNavigateNext}
            />
          </div>
          <SheetDescription className='sr-only'>
            {t('requestLogs.observedHint')}
          </SheetDescription>
          {detail && (
            <div className='flex flex-wrap items-center gap-2 pt-1'>
              <CopyRequestDiagnostics key={detail.id} detail={detail} />
              {reproSearch && (
                <Link
                  to='/model-tester'
                  search={reproSearch}
                  className={buttonVariants({ size: 'sm', variant: 'ghost' })}
                >
                  <FlaskConical className='size-3.5' aria-hidden='true' />
                  {t('requestLogs.reproduceInTester')}
                </Link>
              )}
            </div>
          )}
        </SheetHeader>
        <div
          key={id}
          className='min-h-0 flex-1 space-y-4 overflow-y-auto px-4 pb-4'
        >
          {query.isLoading && <Skeleton className='h-44 w-full' />}
          <QueryErrorBanner
            error={query.error}
            messageKey='requestLogs.detailError'
            onRetry={() => void query.refetch()}
            isRetrying={query.isFetching}
          />
          {detail && (
            <>
              <GatewayRequestSummary detail={detail} locale={locale} />
              {attemptId !== null && !selectedAttempt && (
                <p role='status' className='text-warning-soft-fg text-sm'>
                  {t('requestLogs.missingAttempt')}
                </p>
              )}
              <GatewayRequestAttempts
                detail={detail}
                locale={locale}
                selectedId={selectedAttempt?.id}
                onAttemptChange={onAttemptChange}
                attemptQuery={attemptQuery}
              />
              <CurrentRouteDiagnosis
                model={detail.modelRequested}
                endpoint={endpoint}
                keyId={detail.downstreamApiKeyId}
              />
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
