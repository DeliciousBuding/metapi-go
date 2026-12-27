import { useQuery } from '@tanstack/react-query'

import { type GatewayRequestsQuery, api } from '@/lib/api'
import { isGatewayRequestId } from '@/lib/helpers/gateway-request-id'

const gatewayRequestsKeys = {
  all: ['gateway-requests'] as const,
  list: (params: GatewayRequestsQuery) =>
    ['gateway-requests', 'list', params] as const,
  detail: (id: string | null) => ['gateway-requests', 'detail', id] as const,
}

export function useGatewayRequests(
  params: GatewayRequestsQuery,
  interval: number | false
) {
  return useQuery({
    queryKey: gatewayRequestsKeys.list(params),
    queryFn: () => api.getGatewayRequests(params),
    placeholderData: (previous) => previous,
    // Request and attempt logs are batched (default 1 s). A verification
    // deep link can arrive before the write. Re-read only the first miss.
    refetchInterval: ({ state }) => {
      if (
        params.kind === 'usage' &&
        params.downstreamKeyId &&
        !params.offset &&
        isGatewayRequestId(params.search) &&
        state.status === 'success' &&
        state.dataUpdateCount === 1 &&
        state.data?.total === 0
      ) {
        return 1500
      }
      return interval
    },
  })
}

export function useGatewayRequest(id: string | null) {
  return useQuery({
    queryKey: gatewayRequestsKeys.detail(id),
    queryFn: async () => {
      if (id === null) throw new Error('Request detail requires an ID')
      const detail = await api.getGatewayRequest(id)
      if (detail.id !== id) throw new Error('Unexpected request ID')
      return detail
    },
    enabled: id !== null,
  })
}
