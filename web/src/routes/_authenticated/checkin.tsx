import { createFileRoute } from '@tanstack/react-router'

import {
  buildInitialCheckinLogsQuery,
  checkinQueryKeys,
  checkinRouteSearchSchema,
  fetchCheckinLogs,
  parseCheckinSearch,
} from '@/features/checkin'
import { CheckinPage } from '@/features/checkin/components/checkin-page'

export const Route = createFileRoute('/_authenticated/checkin')({
  validateSearch: checkinRouteSearchSchema,
  staticData: { title: 'checkin.page.title' },
  loader: async ({ context, location }) => {
    const search = parseCheckinSearch(location.searchStr)
    if (search.view !== 'logs') return
    const initialQuery = buildInitialCheckinLogsQuery(search)
    await context.queryClient.prefetchQuery({
      staleTime: 15_000,
      queryKey: checkinQueryKeys.logsList(initialQuery),
      queryFn: () => fetchCheckinLogs(initialQuery),
    })
  },
  component: CheckinPage,
})
