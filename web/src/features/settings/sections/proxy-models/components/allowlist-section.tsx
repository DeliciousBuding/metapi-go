// metapi-go/features/settings/sections/proxy-models/components — global allowlist
// + brand-blocking section (legacy cards 10-11). globalAllowedModels is an
// inline text input + badges; globalBlockedBrands is a grid of toggle
// switches sourced from api.getBrandList(). Both saves trigger a routes
// rebuild through the shared task observer so completion is not inferred from
// a launch acknowledgement.

import { useTranslation } from 'react-i18next'

import { Switch } from '@/components/ui/switch'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { AllowedModelsField } from './allowed-models-field'
import { useModelAllowlist } from './use-model-allowlist'

const ALLOWLIST_FORM_ID = 'settings-proxy-models-allowlist-form'

export function AllowlistSection() {
  const { t } = useTranslation()
  const {
    data,
    isLoading,
    isError,
    refetch,
    form,
    isDirty,
    onSubmit,
    reset,
    isSaving,
    models,
    brands,
    loadingBrands,
    blockedBrands,
    toggleBrand,
    brandTogglePending,
  } = useModelAllowlist()

  return (
    <SettingsFormSection
      title={t('settings.proxyModels.allowlist.title')}
      description={t('settings.proxyModels.allowlist.description')}
      isLoading={isLoading}
      isError={isError}
      hasData={Boolean(data)}
      onRetry={() => void refetch()}
      formId={ALLOWLIST_FORM_ID}
      form={form}
      isDirty={isDirty}
      isPending={isSaving}
      onSubmit={onSubmit}
      onReset={reset}
      bodyClassName='space-y-4'
      afterForm={
        <div className='space-y-3 rounded-lg border p-4'>
          <div>
            <h3 className='text-sm font-medium'>
              {t('settings.proxyModels.allowlist.fields.globalBlockedBrands')}
            </h3>
            <p className='text-muted-foreground text-xs'>
              {t(
                'settings.proxyModels.allowlist.fields.globalBlockedBrandsHint'
              )}
            </p>
          </div>
          {loadingBrands ? (
            <p className='text-muted-foreground text-sm'>
              {t('settings.proxyModels.allowlist.loadingBrands')}
            </p>
          ) : null}
          {!loadingBrands && brands.length === 0 ? (
            <p className='text-muted-foreground text-sm'>
              {t('settings.proxyModels.allowlist.noBrands')}
            </p>
          ) : null}
          {!loadingBrands && brands.length > 0 ? (
            <div className='grid grid-cols-2 gap-3 sm:grid-cols-3'>
              {brands.map((brand) => (
                <div
                  key={brand}
                  className='flex items-center justify-between gap-2 rounded-md border p-2'
                >
                  <span className='text-sm'>{brand}</span>
                  <Switch
                    checked={!blockedBrands.includes(brand)}
                    onCheckedChange={() => toggleBrand(brand)}
                    disabled={brandTogglePending}
                    aria-label={brand}
                  />
                </div>
              ))}
            </div>
          ) : null}
          {blockedBrands.length > 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t('settings.proxyModels.allowlist.blockedCount', {
                count: blockedBrands.length,
              })}
            </p>
          ) : null}
        </div>
      }
    >
      <AllowedModelsField control={form.control} models={models} />
    </SettingsFormSection>
  )
}
