import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { ModelPill } from '@/components/common/model-pill'
import { toBcp47 } from '@/i18n/languages'
import { formatDateTime } from '@/lib/format'
import { isExactModelPattern } from '@/lib/helpers/model-pattern'

import type { RouteDecision } from '../types'
import { routingStrategyLabel } from '../utils'

export function RouteDecisionSummary({
  decision,
  snapshotAt,
}: {
  decision: RouteDecision
  snapshotAt?: string | null
}) {
  const { t, i18n } = useTranslation()
  const checkedAt = snapshotAt ?? decision.checkedAt ?? decision.generatedAt
  const model = decision.requestedModel ?? decision.model
  const routeId = decision.routeId ?? decision.matchedRouteId
  const pattern = decision.modelPattern ?? decision.matchedRoutePattern
  let identity = model ? <ModelPill model={model} /> : null
  if (
    model &&
    isExactModelPattern(model) &&
    !decision.notEvaluated?.includes('concreteModel')
  ) {
    identity = (
      <Link
        to='/models'
        search={{ model }}
        aria-label={`${t('models.actions.viewDetails')}: ${model}`}
        className='focus-visible:ring-ring inline-flex max-w-full rounded-sm hover:underline focus-visible:ring-2'
      >
        {identity}
      </Link>
    )
  }
  return (
    <>
      <dl className='grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1'>
        <dt className='text-muted-foreground'>
          {t('tokenRoutes.detail.decisionModel')}
        </dt>
        <dd className='min-w-0'>{identity ?? '—'}</dd>
        <dt className='text-muted-foreground'>
          {t('tokenRoutes.preview.checkedAt')}
        </dt>
        <dd>{formatDateTime(checkedAt, toBcp47(i18n.language))}</dd>
        <dt className='text-muted-foreground'>
          {t('tokenRoutes.preview.matchedRoute')}
        </dt>
        <dd className='break-words'>
          {routeId ? (
            <span className='mr-1 font-medium'>#{routeId}</span>
          ) : null}
          {pattern ||
            (decision.matched === false
              ? t('tokenRoutes.preview.noMatch')
              : '—')}
        </dd>
        <dt className='text-muted-foreground'>
          {t('tokenRoutes.preview.strategy')}
        </dt>
        <dd>
          {decision.routingStrategy
            ? t(routingStrategyLabel(decision.routingStrategy))
            : '—'}
        </dd>
      </dl>
      <p className='text-muted-foreground'>
        {t('tokenRoutes.preview.noSelection')}
      </p>
      {decision.notEvaluated?.includes('upstreamAvailability') && (
        <p className='text-muted-foreground'>
          {t('tokenRoutes.preview.untested')}
        </p>
      )}
      {!decision.requiredUpstreamProtocol && (
        <p>{t('tokenRoutes.preview.protocolUnknown')}</p>
      )}
      {decision.allowUpstreamProtocolConversion && (
        <p>{t('tokenRoutes.preview.conversion')}</p>
      )}
      {decision.notEvaluated?.includes('concreteModel') && (
        <p>{t('tokenRoutes.preview.modelUnknown')}</p>
      )}
    </>
  )
}
