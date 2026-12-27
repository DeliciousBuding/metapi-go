import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { z } from 'zod'

import { api } from '@/lib/api'

import { checkinQueryKeys } from './api'

const count = z.number().int().nonnegative()
const access = z.enum(['allowed', 'denied', 'unknown'])
const day = z.iso.date()
const account = z.object({
  accountId: count.positive(),
  site: z.string(),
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

export function useOverview() {
  return useQuery({
    queryKey: [...checkinQueryKeys.all, 'accounts'],
    queryFn: async () => overview.parse(await api.getCheckinAccounts()),
    refetchInterval: 60_000,
  })
}

export function useOverviewAction() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: async (id: number | null) => {
      if (id === null) {
        const result = z
          .object({
            success: z.boolean(),
            summary: z.object({
              total: count,
              failed: count,
              skipped: count,
              success: count,
            }),
          })
          .refine(
            ({ success, summary: s }) =>
              success === (s.failed === 0) &&
              s.total === s.success + s.failed + s.skipped
          )
          .parse(await api.retryFailedCheckins())
        return {
          kind: 'retry' as const,
          summary: result.summary,
        }
      }
      const result = z
        .object({ success: z.literal(true), status: account.shape.status })
        .parse(await api.reconcileCheckin(id))
      return { kind: 'verify' as const, status: result.status }
    },
    onSettled: () => {
      void client.invalidateQueries({ queryKey: checkinQueryKeys.all })
      void client.invalidateQueries({ queryKey: ['accounts'] })
    },
  })
}
