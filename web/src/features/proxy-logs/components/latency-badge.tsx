// metapi-go/features/proxy-logs/components — latency badge.
// i18n: title attributes resolved via t().

import { Clock, TriangleAlert, Zap, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  SoftToneBadge,
  SoftToneDot,
  type SoftTone,
} from '@/components/common/soft-tone-badge'
import { formatLatency, LATENCY_AUTO_SECONDS_OPTIONS } from '@/lib/format'
import { cn } from '@/lib/utils'

const LATENCY_TIERS = {
  fast: {
    thresholdMs: 500,
    tone: 'success',
    icon: Zap,
  },
  slow: {
    thresholdMs: 2000,
    tone: 'warning',
    icon: Clock,
  },
  unhealthy: {
    thresholdMs: Number.POSITIVE_INFINITY,
    tone: 'destructive',
    icon: TriangleAlert,
  },
} as const satisfies Record<
  string,
  { thresholdMs: number; tone: SoftTone; icon: LucideIcon }
>

function resolveTier(latencyMs: number) {
  if (latencyMs < LATENCY_TIERS.fast.thresholdMs) return LATENCY_TIERS.fast
  if (latencyMs < LATENCY_TIERS.slow.thresholdMs) return LATENCY_TIERS.slow
  return LATENCY_TIERS.unhealthy
}

export type LatencyBadgeProps = {
  latencyMs: number | null | undefined
  firstByteLatencyMs?: number | null
  className?: string
  showDot?: boolean
}

export function LatencyBadge({
  latencyMs,
  firstByteLatencyMs,
  className,
  showDot = false,
}: LatencyBadgeProps) {
  const { t } = useTranslation()
  if (latencyMs === null || latencyMs === undefined || latencyMs < 0) {
    return (
      <span className={cn('text-muted-foreground text-sm', className)}>—</span>
    )
  }
  const tier = resolveTier(latencyMs)
  const LatencyIcon = tier.icon
  const label = formatLatency(latencyMs, LATENCY_AUTO_SECONDS_OPTIONS)
  const title =
    firstByteLatencyMs !== null &&
    firstByteLatencyMs !== undefined &&
    firstByteLatencyMs >= 0
      ? t('proxyLogs.latency.totalAndFirstByte', {
          label,
          firstByte: formatLatency(
            firstByteLatencyMs,
            LATENCY_AUTO_SECONDS_OPTIONS
          ),
        })
      : t('proxyLogs.latency.totalLatency', { label })
  return (
    <SoftToneBadge
      tone={tier.tone}
      showDot={false}
      title={title}
      className={className}
    >
      <LatencyIcon className='size-3' aria-hidden='true' />
      {showDot && <SoftToneDot tone={tier.tone} />}
      {label}
    </SoftToneBadge>
  )
}
