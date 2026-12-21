// metapi-go/features/proxy-logs/lib — localStorage-backed auto-refresh
// preference for the proxy logs page. Unlike observability, proxy logs are
// one view and do not need a provider.
//
// `false` disables auto-refresh entirely; a positive number is the
// `refetchInterval` (in ms) forwarded to `useProxyLogs`. The default is Off
// so an explicit opt-in is required before background polling starts.

import {
  useStoredRefreshInterval,
  type RefreshInterval,
} from '@/hooks/use-stored-refresh-interval'

export type ProxyLogsAutoRefreshInterval = RefreshInterval

export const PROXY_LOGS_AUTO_REFRESH_PRESETS = [
  {
    id: '5s',
    labelKey: 'proxyLogs.page.autoRefresh.interval5s',
    value: 5_000,
  },
  {
    id: '15s',
    labelKey: 'proxyLogs.page.autoRefresh.interval15s',
    value: 15_000,
  },
  {
    id: '30s',
    labelKey: 'proxyLogs.page.autoRefresh.interval30s',
    value: 30_000,
  },
  {
    id: 'off',
    labelKey: 'proxyLogs.page.autoRefresh.intervalOff',
    value: false,
  },
] as const

const STORAGE_KEY = 'metapi-go:proxy-logs:auto-refresh'
const DEFAULT_INTERVAL_MS: ProxyLogsAutoRefreshInterval = false

/**
 * Resolve the proxy-logs auto-refresh interval (in ms, or `false` to disable)
 * and a setter that persists the choice to localStorage. Re-mounts (route
 * navigation, reloads) restore the last choice so an operator's preferred
 * cadence survives without re-toggling each visit.
 */
export function useProxyLogsAutoRefresh() {
  return useStoredRefreshInterval(STORAGE_KEY, DEFAULT_INTERVAL_MS)
}
