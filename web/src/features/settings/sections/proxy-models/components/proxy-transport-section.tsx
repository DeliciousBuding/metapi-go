import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { useRuntimeSettingsSection } from '../../../hooks/use-runtime-settings-section'
import {
  ProxyRequestFields,
  ProxyAvailabilityFields,
} from './proxy-transport-fields'
import {
  DEFAULT_VALUES,
  deriveServerValues,
  proxyTransportSchema,
  proxyTransportToPayload,
  type ProxyTransportFormValues,
} from './proxy-transport-schema'

const FORM_ID = 'settings-proxy-models-proxy-transport-form'

export function ProxyTransportSection() {
  const { t } = useTranslation()
  const section = useRuntimeSettingsSection<ProxyTransportFormValues>({
    schema: proxyTransportSchema,
    defaultValues: DEFAULT_VALUES,
    deriveServerValues,
    toPayload: (changed) => proxyTransportToPayload(changed),
    toastKeys: {
      saved: 'settings.proxyModels.proxyTransport.toast.saved',
      saveFailed: 'settings.proxyModels.proxyTransport.toast.saveFailed',
    },
  })

  // POST /api/settings/system-proxy/test reports an unreachable proxy as
  // HTTP 200 + `{success:false, reachable:false, message}` — the verdict lives
  // in the envelope, not the status code. A failed probe must surface its real
  // outcome (and reason), never a "proxy reachable" celebration.
  const testProxyMutation = useMutation({
    mutationFn: async (proxyUrl: string) => {
      const result = await api.testSystemProxy({ proxyUrl })
      const probe = result as {
        success?: boolean
        reachable?: boolean
        latencyMs?: number
        message?: string
      } | null
      if (probe && probe.success === false) {
        throw new Error(
          probe.message ||
            t('settings.proxyModels.proxyTransport.toast.proxyFailed')
        )
      }
      return probe
    },
    onSuccess: (probe) => {
      const latency = probe?.latencyMs
      if (typeof latency === 'number' && latency > 0) {
        toast.success(
          t('settings.proxyModels.proxyTransport.toast.proxyOk', {
            ms: latency,
          })
        )
      } else {
        toast.success(
          t('settings.proxyModels.proxyTransport.toast.proxyOkGeneric')
        )
      }
    },
    onError: (error) => {
      const responseData = (
        error as {
          response?: { data?: { message?: string; error?: string } }
        } | null
      )?.response?.data
      const message =
        responseData?.message ||
        responseData?.error ||
        (error instanceof Error ? error.message : '') ||
        t('settings.proxyModels.proxyTransport.toast.proxyFailed')
      toast.error(message)
    },
  })

  const systemProxyUrl = section.form.watch('systemProxyUrl')

  return (
    <SettingsFormSection
      title={t('settings.proxyModels.proxyTransport.title')}
      description={t('settings.proxyModels.proxyTransport.description')}
      hideHeaderCopy
      headerActions={
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={testProxyMutation.isPending || !systemProxyUrl}
          onClick={() => {
            if (systemProxyUrl) {
              testProxyMutation.mutate(systemProxyUrl)
            }
          }}
        >
          {testProxyMutation.isPending
            ? t('settings.common.testing')
            : t('settings.proxyModels.proxyTransport.testProxy')}
        </Button>
      }
      isLoading={section.isLoading}
      isError={section.isError}
      hasData={Boolean(section.data)}
      onRetry={() => void section.refetch()}
      formId={FORM_ID}
      form={section.form}
      isDirty={section.isDirty}
      isPending={section.isPending}
      onSubmit={section.onSubmit}
      onReset={section.onReset}
    >
      <ProxyRequestFields control={section.form.control} />
      <ProxyAvailabilityFields control={section.form.control} />
    </SettingsFormSection>
  )
}
