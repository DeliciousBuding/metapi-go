// metapi-go/routes — observability workspace.
//
// Single route for the Observability hub. The active section lives in the
// `section` search param (validated by `observabilitySearchSchema`) so a
// deep link restores the exact section. Flow exploration params (`period`,
// `metric`, `failedOnly`) are also URL-backed so refresh and sharing keep the
// exact filter view.

import { createFileRoute, useNavigate } from '@tanstack/react-router'

import {
  ObservabilityPage,
  observabilitySearchSchema,
  type ObservabilitySectionId,
} from '@/features/observability'

export const Route = createFileRoute('/_authenticated/observability')({
  validateSearch: observabilitySearchSchema,
  staticData: { title: 'observability.title' },
  component: ObservabilityRoute,
})

function ObservabilityRoute() {
  const { section, period, metric, failedOnly } = Route.useSearch()
  const navigate = useNavigate()

  return (
    <ObservabilityPage
      activeSection={section}
      flowState={{ period, metric, failedOnly }}
      onFlowStateChange={(patch) => {
        const nextPeriod = patch.period ?? period
        const nextMetric = patch.metric ?? metric
        const nextFailedOnly =
          patch.failedOnly !== undefined ? patch.failedOnly : failedOnly
        void navigate({
          to: '/observability',
          replace: true,
          search: {
            section: 'flow',
            ...(nextPeriod && nextPeriod !== '24h'
              ? { period: nextPeriod }
              : {}),
            ...(nextMetric && nextMetric !== 'requests'
              ? { metric: nextMetric }
              : {}),
            ...(nextFailedOnly ? { failedOnly: true } : {}),
          },
        })
      }}
      onSectionChange={(sectionId: ObservabilitySectionId) =>
        navigate({
          to: '/observability',
          search: { section: sectionId },
        })
      }
    />
  )
}
