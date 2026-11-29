// metapi-go/features/settings/sections/basic/components — site & branding
// section. Five branding keys (systemName / logo / footer / about /
// serverAddress) read from and written back through
// GET/PUT /api/settings/runtime via the shared settings form.
//
// homePageContent was removed: the field was stored but
// never rendered anywhere (zero render consumers), so admins wrote landing
// page content that no one could ever see. Old "home_page_content" rows in
// the settings store are simply ignored.

import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { useRuntimeSettingsSection } from '../../../hooks/use-runtime-settings-section'
import { asString, type RuntimeSettings } from '../../../lib/runtime-settings'

const FORM_ID = 'settings-basic-site-form'

const siteSchema = z.object({
  systemName: z.string().optional(),
  logo: z.string().optional(),
  footer: z.string().optional(),
  about: z.string().optional(),
  serverAddress: z.string().optional(),
})

type SiteFormValues = z.infer<typeof siteSchema>

const DEFAULT_VALUES: SiteFormValues = {
  systemName: '',
  logo: '',
  footer: '',
  about: '',
  serverAddress: '',
}

function deriveServerValues(
  data: RuntimeSettings | undefined
): SiteFormValues | null {
  if (!data) {
    return null
  }
  return {
    systemName: asString(data.systemName),
    logo: asString(data.logo),
    footer: asString(data.footer),
    about: asString(data.about),
    serverAddress: asString(data.serverAddress),
  }
}

export function SiteSection() {
  const { t } = useTranslation()
  const section = useRuntimeSettingsSection<SiteFormValues>({
    schema: siteSchema,
    defaultValues: DEFAULT_VALUES,
    deriveServerValues,
    toastKeys: {
      saved: 'settings.basic.site.toast.saved',
      saveFailed: 'settings.basic.site.toast.saveFailed',
    },
  })

  return (
    <SettingsFormSection
      title={t('settings.basic.site.title')}
      description={t('settings.basic.site.description')}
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
      <FormField
        control={section.form.control}
        name='systemName'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('settings.basic.site.fields.systemName')}</FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                placeholder={t(
                  'settings.basic.site.fields.systemNamePlaceholder'
                )}
              />
            </FormControl>
            <FormDescription>
              {t('settings.basic.site.fields.systemNameHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={section.form.control}
        name='logo'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('settings.basic.site.fields.logo')}</FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                placeholder='https://example.com/logo.png'
              />
            </FormControl>
            <FormDescription>
              {t('settings.basic.site.fields.logoHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={section.form.control}
        name='footer'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('settings.basic.site.fields.footer')}</FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                placeholder={t('settings.basic.site.fields.footerPlaceholder')}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={section.form.control}
        name='about'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('settings.basic.site.fields.about')}</FormLabel>
            <FormControl>
              <Textarea {...field} value={field.value ?? ''} rows={4} />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={section.form.control}
        name='serverAddress'
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('settings.basic.site.fields.serverAddress')}
            </FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                placeholder='https://api.example.com'
              />
            </FormControl>
            <FormDescription>
              {t('settings.basic.site.fields.serverAddressHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </SettingsFormSection>
  )
}
