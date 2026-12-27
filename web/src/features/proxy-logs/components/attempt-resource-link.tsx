import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import type { ProxyLogDetail } from '../types'

// Direct grants use a separate ID space. The channel drill-down resolves
// route_channels only, and account IDs cannot be inferred from a username.
export function AttemptResourceLink({
  resource,
  detail,
  compact = false,
}: {
  resource: 'account' | 'channel' | 'route'
  detail: Pick<
    ProxyLogDetail,
    | 'accountId'
    | 'channelId'
    | 'routeId'
    | 'upstreamGrantId'
    | 'upstreamChannelId'
  >
  compact?: boolean
}) {
  const { t } = useTranslation()
  const direct =
    detail.upstreamGrantId != null || detail.upstreamChannelId != null
  const id = detail[`${resource}Id`]
  if (
    id == null ||
    !Number.isSafeInteger(id) ||
    id <= 0 ||
    (direct && resource !== 'route')
  )
    return compact ? '—' : null
  const label = compact
    ? `#${id}`
    : `${t(`proxyLogs.detail.${resource}`)} #${id}`
  const className =
    'text-primary focus-visible:ring-ring rounded hover:underline focus-visible:ring-2'
  switch (resource) {
    case 'account':
      return (
        <Link to='/accounts' search={{ accountId: id }} className={className}>
          {label}
        </Link>
      )
    case 'channel':
      return (
        <Link to='/channels' search={{ channelId: id }} className={className}>
          {label}
        </Link>
      )
    case 'route':
      return (
        <Link to='/token-routes' search={{ routeId: id }} className={className}>
          {label}
        </Link>
      )
  }
}
