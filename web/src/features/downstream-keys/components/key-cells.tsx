// metapi-go/features/downstream-keys — downstream-key table
// cell renderers (model policy summary badge, quota + 24h usage).
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { toBcp47 } from '@/i18n/languages'
import { formatCurrency } from '@/lib/format'

import { parseIdArray } from '../lib/credential-refs'
import type { DownstreamApiKeyItem } from '../types'
import { normalizeModelRules } from './key-form-shared'

export function KeyModelPolicyCell({
  supportedModels,
  allowedRouteIds,
}: {
  supportedModels?: DownstreamApiKeyItem['supportedModels']
  allowedRouteIds?: DownstreamApiKeyItem['allowedRouteIds']
}) {
  const { t } = useTranslation()
  const rules = normalizeModelRules(supportedModels)
  const routeGrantCount = parseIdArray(allowedRouteIds).length
  if (rules.includes('*')) {
    return (
      <Badge variant='success'>
        {t('settings.downstream.keys.models.summary.all', {
          defaultValue: 'All models',
        })}
      </Badge>
    )
  }
  if (rules.length === 0 && routeGrantCount > 0) {
    return (
      <Badge variant='outline'>
        {t('settings.downstream.keys.models.summary.routes', {
          count: routeGrantCount,
          defaultValue: '{{count}} route grants',
        })}
      </Badge>
    )
  }
  if (rules.length === 0) {
    return (
      <Badge variant='warning'>
        {t('settings.downstream.keys.models.summary.none', {
          defaultValue: 'No models authorized',
        })}
      </Badge>
    )
  }
  return (
    <Badge variant='outline'>
      {t('settings.downstream.keys.models.summary.rules', {
        count: rules.length,
        defaultValue: '{{count}} rules',
      })}
    </Badge>
  )
}

// Exported so the usage-cell test can render it in isolation (same pattern as
// KeySheetForm). Renders quota usage plus the per-key 24h proxy_logs summary.
export function KeyUsageCell({ item }: { item: DownstreamApiKeyItem }) {
  const { t, i18n } = useTranslation()
  const locale = toBcp47(i18n.language)
  const adaptiveMoney = { adaptive: true, locale }
  const fullMoney = { fractionDigits: 6, locale }
  const usedCost = item.usedCost ?? 0
  const cost24h = item.usage24h?.cost ?? 0
  const costTitle =
    item.maxCost == null
      ? `${formatCurrency(usedCost, fullMoney)} / ${t('settings.common.unlimited')}`
      : `${formatCurrency(usedCost, fullMoney)} / ${formatCurrency(item.maxCost, fullMoney)}`
  const cost24hTitle = formatCurrency(cost24h, fullMoney)
  return (
    <div className='tabular-nums'>
      <div>
        {t('settings.downstream.keys.requests', {
          used: item.usedRequests ?? 0,
          max: item.maxRequests ?? t('settings.common.unlimited'),
        })}
      </div>
      <div title={costTitle}>
        {t('settings.downstream.keys.cost', {
          used: formatCurrency(usedCost, adaptiveMoney),
          max:
            item.maxCost == null
              ? t('settings.common.unlimited')
              : formatCurrency(item.maxCost, adaptiveMoney),
        })}
      </div>
      <div className='mt-1 border-t pt-1' title={cost24hTitle}>
        {t('settings.downstream.keys.usage24h', {
          requests: item.usage24h?.requests ?? 0,
          tokens: item.usage24h?.tokens ?? 0,
          cost: formatCurrency(cost24h, adaptiveMoney),
        })}
      </div>
    </div>
  )
}
