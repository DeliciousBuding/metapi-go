import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Check } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  downstreamKeysQueryKeys,
  type DownstreamKeysResponse,
} from '@/features/downstream-keys'
import { useRoutes } from '@/features/token-routes'
import { api, type OverviewReport } from '@/lib/api'
import { formatInt } from '@/lib/format'
import { isExactModelPattern } from '@/lib/helpers/model-pattern'
import { cn } from '@/lib/utils'

import { deriveOnboardingSteps, firstCallEvidence } from './onboarding-steps'

const completedUsage = { kind: 'usage', status: 'completed', limit: 1 } as const

type Inventory = {
  accountCount?: number
  upstreamChannelCount?: number
}

export function OnboardingChecklist({
  report,
  ...inventory
}: Inventory & { report: OverviewReport }) {
  const { t } = useTranslation()
  const evidence = firstCallEvidence(report)
  // Only a quiet or unsuccessful window with earlier history needs another
  // read. Never request the full all-time trend or initiate a model call.
  const history = useQuery({
    queryKey: ['gateway-requests', 'list', completedUsage],
    queryFn: () => api.getGatewayRequests(completedUsage),
    enabled: evidence === 'check-history',
    staleTime: 60_000,
  })
  if (evidence === 'completed') return null
  if (evidence === 'unknown' && report.summary?.totalCount > 0) {
    // Existing traffic on a legacy server: leave a verification link without
    // reloading every inventory or taking over the page with first-use steps.
    return (
      <Link
        to='/downstream-keys'
        className='text-muted-foreground hover:text-primary inline-flex w-fit flex-wrap items-center gap-2 text-sm hover:underline'
      >
        {t('dashboard.onboarding.unknown')} ·{' '}
        {t('dashboard.onboarding.verifyCall')}
        <ArrowRight className='size-4' aria-hidden='true' />
      </Link>
    )
  }
  if (evidence === 'check-history') {
    if (history.isPending) return null
    if (history.isError) {
      return (
        <QueryErrorBanner
          error={history.error}
          messageKey='dashboard.onboarding.historyError'
          onRetry={() => void history.refetch()}
          isRetrying={history.isFetching}
        />
      )
    }
    if (
      history.data.summary.completedCount > 0 &&
      history.data.items[0]?.terminalStatus === 'completed'
    )
      return null
  }

  return (
    <ConfigurationSteps
      {...inventory}
      verification={evidence === 'unknown' ? 'unknown' : 'pending'}
    />
  )
}

function ConfigurationSteps({
  accountCount,
  upstreamChannelCount,
  verification,
}: Inventory & { verification: 'pending' | 'unknown' }) {
  const { t } = useTranslation()
  const routes = useRoutes()
  const keys = useQuery({
    queryKey: downstreamKeysQueryKeys.list(),
    queryFn: async () => {
      const data = (await api.getDownstreamApiKeys()) as DownstreamKeysResponse
      if (!Array.isArray(data?.items))
        throw new Error(t('dashboard.overviewInsights.unavailable'))
      return data
    },
    staleTime: 15_000,
  })

  if (routes.error || keys.error) {
    return (
      <QueryErrorBanner
        error={routes.error ?? keys.error}
        messageKey='dashboard.onboarding.inventoryError'
        onRetry={() => {
          if (routes.error) void routes.refetch()
          if (keys.error) void keys.refetch()
        }}
        isRetrying={routes.isFetching || keys.isFetching}
      />
    )
  }

  const steps = deriveOnboardingSteps(
    {
      accounts: accountCount,
      upstreamChannels: upstreamChannelCount,
      routes: routes.data?.length,
      keys: keys.data?.items?.length,
    },
    verification
  )
  const next = steps?.find((step) => !step.count)
  if (!steps || !next) return null

  let search: Record<string, string | number | boolean> | undefined
  if (next.id === 'upstreams') search = { connect: true }
  if (next.id === 'verify') {
    // A list of keys is not a user selection. Only prefill a unique key
    // and a concrete public route, never a pattern or a display label.
    const key = keys.data?.items.length === 1 ? keys.data.items[0] : undefined
    const model = routes.data
      ?.find(
        (route) => route.enabled && isExactModelPattern(route.modelPattern)
      )
      ?.modelPattern.trim()
    if (key?.enabled && Number.isSafeInteger(key.id) && key.id > 0 && model)
      search = { verify: key.id, model }
  }

  return (
    <Card className='ring-primary/25'>
      <CardContent className='space-y-4'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='min-w-0 space-y-1'>
            <h2 className='text-base font-semibold'>
              {t('dashboard.onboarding.title')}
            </h2>
            <p className='text-muted-foreground text-sm'>
              {t(`dashboard.onboarding.steps.${next.id}.hint`)}
            </p>
          </div>
          <Link to={next.to} search={search} className={buttonVariants()}>
            {t(`dashboard.onboarding.${next.action}`)}
            <ArrowRight aria-hidden='true' />
          </Link>
        </div>
        <ol className='grid gap-3 border-t pt-4 sm:grid-cols-2 xl:grid-cols-4'>
          {steps.map((step, index) => {
            let status = t('dashboard.onboarding.stepPending')
            if (step.id === 'verify')
              status = t(`dashboard.onboarding.${step.verification}`)
            else if (step.count)
              status = t('dashboard.onboarding.configured', {
                value: formatInt(step.count),
              })
            return (
              <li
                key={step.id}
                aria-current={step === next ? 'step' : undefined}
                className='flex min-w-0 items-start gap-2.5'
              >
                <span
                  aria-hidden='true'
                  className={cn(
                    'grid size-7 shrink-0 place-items-center rounded-full text-xs font-medium tabular-nums',
                    'bg-muted text-muted-foreground',
                    Boolean(step.count) && 'bg-success/10 text-success-soft-fg',
                    step === next && 'bg-primary text-primary-foreground'
                  )}
                >
                  {step.count ? <Check className='size-4' /> : index + 1}
                </span>
                <div className='flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-2 sm:block'>
                  <p className='flex min-h-7 items-center font-medium'>
                    {t(`dashboard.onboarding.steps.${step.id}.title`)}
                  </p>
                  <p className='text-muted-foreground text-xs leading-5 tabular-nums'>
                    {status}
                  </p>
                </div>
              </li>
            )
          })}
        </ol>
      </CardContent>
    </Card>
  )
}
