import { useMutation, useQuery } from '@tanstack/react-query'
import axios from 'axios'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

import {
  checkinQueryKeys,
  parseTriggerCheckinAllResult,
  useCheckinAccount,
  useRefreshCheckinData,
} from './api'
import { notifyCheckinResult } from './lib/notify-checkin-result'

const count = z.number().int().nonnegative()
const access = z.enum(['allowed', 'denied', 'unknown'])
const day = z.iso.date()
const account = z.object({
  accountId: count.positive(),
  site: z.string(),
  siteOrigin: z.string().optional(),
  username: z.string(),
  protocol: z.enum(['none', 'legacy', 'new-api']),
  credential: z.string(),
  status: z.enum([
    'confirmed',
    'due',
    'pending',
    'failed',
    'auth',
    'manual',
    'unsupported',
    'disabled',
    'unknown',
    'running',
  ]),
  day,
  dayTimeZone: z.string().optional(),
  lastFailureCode: z.string().optional(),
  attempts: count,
  lastAttempt: count,
  verifiedAt: count,
  nextRun: count,
  nextRetry: count,
  canRetry: z.boolean(),
  canReconcile: z.boolean(),
  readAccess: access,
  writeAccess: access,
  totalCheckins: count.nullable(),
  totalQuota: count.nullable(),
  records: z.array(z.object({ date: day, quota: count })).nullable(),
  missed: z.array(day).nullable(),
})
export type CheckinAccountStatus = z.infer<typeof account>
const overview = z.object({
  items: z.array(account),
  automatic: z.boolean(),
  maxAttempts: count.positive(),
})

export function useOverview(enabled: boolean) {
  return useQuery({
    queryKey: [...checkinQueryKeys.all, 'accounts'],
    queryFn: async () => overview.parse(await api.getCheckinAccounts()),
    enabled,
    staleTime: 15_000,
    refetchInterval: 60_000,
  })
}

export function useOverviewActions() {
  const { t } = useTranslation()
  const refresh = useRefreshCheckinData()
  function onError(error: Error) {
    if (!axios.isAxiosError(error))
      toast.error(t('checkin.overview.operationError'))
  }
  const single = useCheckinAccount()
  const verify = useMutation({
    mutationFn: async (id: number) =>
      z
        .object({ success: z.literal(true), status: account.shape.status })
        .parse(await api.reconcileCheckin(id)),
    onSuccess: ({ status }) => {
      const label = t(`checkin.overview.status.${status}`)
      if (status === 'confirmed') toast.success(label)
      else toast.info(label)
    },
    onError,
    onSettled: refresh,
  })
  const round = useMutation({
    mutationFn: async (scope: 'all' | 'failed') => {
      const result = parseTriggerCheckinAllResult(
        scope === 'failed'
          ? await api.retryFailedCheckins()
          : await api.triggerCheckinAll()
      )
      if (!result.summary) throw new Error('Missing check-in summary')
      return {
        summary: result.summary,
        failedIds:
          result.results
            ?.filter((r) => r.Result.Status === 'failed')
            .map((r) => r.AccountID) ?? [],
      }
    },
    onSuccess: ({ summary }) => {
      const description = t('checkin.toast.summary', summary)
      if (summary.failed)
        toast.warning(t('checkin.toast.partialFailed'), { description })
      else if (summary.skipped || !summary.total) toast.info(description)
      else toast.success(t('checkin.toast.complete'), { description })
    },
    onError,
    onSettled: refresh,
  })
  return {
    busy: single.isPending || verify.isPending || round.isPending,
    pendingId: [single, verify].find((action) => action.isPending)?.variables,
    submit: (id: number) =>
      single.mutate(id, {
        onSuccess: (result) => notifyCheckinResult(result, t),
        // The transport already reports HTTP and business-envelope failures.
        onError: (error) => {
          if (error instanceof z.ZodError) onError(error)
        },
      }),
    verify: verify.mutate,
    round,
  }
}
