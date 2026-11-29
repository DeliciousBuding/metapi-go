import { useTranslation } from 'react-i18next'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { useRuntimeSettingsSection } from '../../../hooks/use-runtime-settings-section'
import { RoutingFallbackFields } from './routing-fallback-fields'
import {
  DEFAULT_VALUES,
  deriveServerValues,
  routingSchema,
  type RoutingFormValues,
} from './routing-form'
import { RoutingWeightFields } from './routing-weight-fields'

const FORM_ID = 'settings-proxy-models-routing-form'

export function RoutingSection() {
  const { t } = useTranslation()
  const section = useRuntimeSettingsSection<RoutingFormValues>({
    schema: routingSchema,
    defaultValues: DEFAULT_VALUES,
    deriveServerValues,
    toastKeys: {
      saved: 'settings.proxyModels.routing.toast.saved',
      saveFailed: 'settings.proxyModels.routing.toast.saveFailed',
    },
  })

  return (
    <SettingsFormSection
      title={t('settings.proxyModels.routing.title')}
      description={t('settings.proxyModels.routing.description')}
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
      <RoutingFallbackFields />
      <RoutingWeightFields />
    </SettingsFormSection>
  )
}
