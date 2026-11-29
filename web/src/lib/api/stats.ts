import { gatewayOverviewFieldsSchema } from './gateway-requests'
import { request, buildQueryString } from './transport'
import type {
  OverviewPeriod,
  OverviewReport,
  SchedulerRunStatus,
  TrafficFlowResponse,
  TriggerModelProbeResponse,
  ModelCostDistributionResponse,
  LatencyHistogramResponse,
  LatencyTrendResponse,
  VerifyBatchResponse,
  VerifyHistoryResponse,
  Announcement,
  AnnouncementsResponse,
  ModelRedirectsResponse,
  RedirectApplyResponse,
  RateOverviewResponse,
  ProxyLogDetail,
  ProxyLogsQuery,
  ProxyLogsResponse,
} from './types'

function normalizeRefresh(refresh: boolean | number | undefined) {
  if (refresh === true) return 1
  if (typeof refresh === 'number') return refresh
  return undefined
}

/**
 * Convert a datetime-local string (`YYYY-MM-DDTHH:mm`, interpreted in the
 * browser's local timezone) or RFC3339 timestamp into a UTC RFC3339 string
 * without fractional seconds (`YYYY-MM-DDTHH:mm:ssZ`). Matches how
 * `proxy_logs.created_at` is stored so lexicographic `>=` / `<=` filters never
 * shift by the viewer's UTC offset.
 *
 * When `endOfMinute` is true and the input carries only minute precision
 * (`YYYY-MM-DDTHH:mm`), seconds are pinned to `:59` so the inclusive upper
 * bound covers the entire selected minute.
 */
function normalizeProxyLogTimeBound(
  value: string | undefined,
  endOfMinute = false
): string | undefined {
  if (!value) return undefined
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const date = new Date(trimmed)
  if (Number.isNaN(date.getTime())) return trimmed
  if (endOfMinute && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(trimmed)) {
    date.setSeconds(59, 0)
  }
  return date.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

export const statsApi = {
  getOverviewReport: async (period: OverviewPeriod) => {
    const result = await request<OverviewReport>(
      `/api/stats/overview?period=${period}`
    )
    gatewayOverviewFieldsSchema.parse(result)
    return result
  },
  getDashboardSnapshot: (options?: {
    refresh?: boolean
    view?: 'summary' | 'insights'
  }) =>
    request(
      `/api/stats/dashboard${buildQueryString({
        view: options?.view ?? 'summary',
        ...(options?.refresh ? { force: 1 } : {}),
      })}`
    ),
  getProxyLogsQuery: (params?: ProxyLogsQuery) =>
    request(
      `/api/stats/proxy-logs${buildQueryString({
        ...params,
        from: normalizeProxyLogTimeBound(params?.from, false),
        to: normalizeProxyLogTimeBound(params?.to, true),
        view: 'query',
      })}`
    ) as Promise<{
      items: ProxyLogsResponse['items']
      total: number
      page: number
      pageSize: number
    }>,
  getProxyLogsMeta: (
    params?: Omit<ProxyLogsQuery, 'limit' | 'offset'> & {
      refresh?: number | boolean
    }
  ) => {
    const queryParams = {
      ...params,
      from: normalizeProxyLogTimeBound(params?.from, false),
      to: normalizeProxyLogTimeBound(params?.to, true),
      view: 'meta',
      refresh: normalizeRefresh(params?.refresh),
    }
    return request(
      `/api/stats/proxy-logs${buildQueryString(queryParams)}`
    ) as Promise<{
      clientOptions: ProxyLogsResponse['clientOptions']
      summary: ProxyLogsResponse['summary']
      sites: Array<{ id: number; name: string; status?: string | null }>
    }>
  },
  getProxyLogDetail: (id: number) =>
    request(`/api/stats/proxy-logs/${id}`) as Promise<ProxyLogDetail>,
  getUsageHeatmap: (params?: { days?: number; dimension?: 'site' | 'model' }) =>
    request(`/api/stats/usage-heatmap${buildQueryString(params)}`),
  getSlowRequests: (params?: {
    limit?: number
    minLatencyMs?: number
    hours?: number
  }) => request(`/api/stats/slow-requests${buildQueryString(params)}`),
  getTrafficFlow: (params?: { period?: OverviewPeriod; topN?: number }) =>
    request<TrafficFlowResponse>(
      `/api/stats/flow${buildQueryString({
        period: params?.period ?? '24h',
        topN: params?.topN ?? 20,
      })}`
    ),
  getSiteDistribution: () => request('/api/stats/site-distribution'),
  getSiteTrend: (days = 7) => request(`/api/stats/site-trend?days=${days}`),
  getBalanceHistory: (accountId: number, days = 30) =>
    request(`/api/stats/balance-history?accountId=${accountId}&days=${days}`),
  // A3: income vs outcome balance analysis.
  getBalanceIncomeOutcome: (days = 30) =>
    request(`/api/stats/balance-income-outcome?days=${days}`),
  // Admin write-operation audit log.
  getAdminAuditLogs: (params?: URLSearchParams) =>
    request(`/api/admin/audit-logs${params ? `?${params.toString()}` : ''}`),
  getAttention: (limit = 20) => request(`/api/stats/attention?limit=${limit}`),
  // A2: model cost distribution + latency chart gallery.
  getModelCostDistribution: (days = 30, topN = 8) =>
    request(
      `/api/stats/model-cost-distribution?days=${days}&topN=${topN}`
    ) as Promise<ModelCostDistributionResponse>,
  getLatencyHistogram: (days = 7, bucketMs = 500) =>
    request(
      `/api/stats/latency-histogram?days=${days}&bucketMs=${bucketMs}`
    ) as Promise<LatencyHistogramResponse>,
  getLatencyTrend: (days = 7) =>
    request(
      `/api/stats/latency-trend?days=${days}`
    ) as Promise<LatencyTrendResponse>,
  // Model availability probe: queue a background scheduler pass. Results
  // land in the scheduler-status recentRuns + model_probe_results history.
  probeModelsNow: () =>
    request('/api/models/probe', {
      method: 'POST',
      skipErrorHandler: true,
    }) as Promise<TriggerModelProbeResponse>,
  // G1: batch model verification + history.
  verifyModelsBatch: (
    models: string[],
    accountId = 0,
    limit = 50,
    // A large batch with the 15s per-probe ceiling can outgrow the 30s
    // default; allow long-running verification passes.
    timeoutMs = 180_000
  ) =>
    request('/api/models/verify-batch', {
      method: 'POST',
      body: JSON.stringify({ models, accountId, limit }),
      timeoutMs,
    }) as Promise<VerifyBatchResponse>,
  getModelVerifyHistory: (limit = 50, model = '') =>
    request(
      `/api/models/verify-history?limit=${limit}${model ? `&model=${encodeURIComponent(model)}` : ''}`
    ) as Promise<VerifyHistoryResponse>,
  // H1: product risk banners.
  getActiveAnnouncements: () =>
    request('/api/announcements/active') as Promise<AnnouncementsResponse>,
  getAnnouncements: () =>
    request('/api/announcements') as Promise<AnnouncementsResponse>,
  createAnnouncement: (payload: {
    title: string
    message: string
    severity: Announcement['severity']
    link?: string | null
    enabled?: boolean
  }) =>
    request('/api/announcements', {
      method: 'POST',
      body: JSON.stringify(payload),
      // The announcements section surfaces its own saveFailed toast.
      skipErrorHandler: true,
    }) as Promise<AnnouncementsResponse>,
  updateAnnouncement: (
    id: number,
    payload: {
      title: string
      message: string
      severity: Announcement['severity']
      link?: string | null
      enabled?: boolean
    }
  ) =>
    request(`/api/announcements/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
      // The announcements section surfaces its own saveFailed toast.
      skipErrorHandler: true,
    }) as Promise<{ success: boolean; revision: boolean }>,
  deleteAnnouncement: (id: number) =>
    request(`/api/announcements/${id}`, {
      method: 'DELETE',
      // The announcements section surfaces its own deleteFailed toast.
      skipErrorHandler: true,
    }) as Promise<{ success: boolean }>,
  dismissAnnouncement: (id: number) =>
    request(`/api/announcements/${id}/dismiss`, {
      method: 'POST',
      body: '{}',
      // The dashboard banner surfaces its own localized dismissFailed toast.
      skipErrorHandler: true,
    }) as Promise<{ success: boolean }>,
  // K1a: model name redirects.
  getModelRedirects: (params?: { accountId?: number; source?: string }) =>
    request(
      `/api/model-redirects${buildQueryString(params)}`
    ) as Promise<ModelRedirectsResponse>,
  updateModelRedirect: (
    id: number,
    payload: { actual?: string; source?: string }
  ) =>
    request(`/api/model-redirects/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
      // The redirects section surfaces its own promoteFailed toast.
      skipErrorHandler: true,
    }) as Promise<{ success: boolean }>,
  deleteModelRedirect: (id: number) =>
    request(`/api/model-redirects/${id}`, {
      method: 'DELETE',
      // The redirects section surfaces its own deleteFailed toast.
      skipErrorHandler: true,
    }) as Promise<{ success: boolean }>,
  generateModelRedirects: (accountId = 0) =>
    request('/api/model-redirects/generate', {
      method: 'POST',
      body: JSON.stringify({ accountId }),
      // The redirects section surfaces its own generateFailed toast.
      skipErrorHandler: true,
    }) as Promise<{
      success: boolean
      created: number
      accounts?: number
    }>,
  applyModelRedirects: (dryRun: boolean) =>
    request('/api/model-redirects/apply', {
      method: 'POST',
      body: JSON.stringify({ dryRun }),
      // The redirects section surfaces its own applyFailed toast.
      skipErrorHandler: true,
    }) as Promise<RedirectApplyResponse>,
  // multiplier/rate overview (GET) + batch edit (PUT).
  getRateOverview: () =>
    request('/api/models/rates') as Promise<RateOverviewResponse>,
  // batch rate editing — unit_cost + weight only
  updateRates: (body: {
    accounts?: Array<{ id: number; unitCost: number }>
    channels?: Array<{ id: number; weight: number }>
  }) =>
    request<{
      success: boolean
      updatedAccounts: number
      updatedChannels: number
    }>('/api/models/rates', { method: 'PUT', body: JSON.stringify(body) }),
  // C1: unified recurring-scheduler run history.
  getSchedulerStatus: () =>
    request<{ items: SchedulerRunStatus[]; generatedAt: string }>(
      '/api/scheduler/status'
    ),
}
