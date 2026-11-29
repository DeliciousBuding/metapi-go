import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { useRuntimeSettingsSection } from '../../../hooks/use-runtime-settings-section'
import { NotificationChannels } from './notifications-channels'
import { NotificationToggle } from './notifications-fields'
import {
  notifySchema,
  DEFAULT_VALUES,
  deriveServerValues,
  notificationsToPayload,
  type NotifyFormValues,
} from './notifications-form-values'

const FORM_ID = 'settings-content-notifications-form'

export function NotificationsSection() {
  const { t } = useTranslation()
  const section = useRuntimeSettingsSection<NotifyFormValues>({
    schema: notifySchema,
    defaultValues: DEFAULT_VALUES,
    deriveServerValues,
    toPayload: (changed, baseline) => notificationsToPayload(changed, baseline),
    toastKeys: {
      saved: 'settings.content.notifications.toast.saved',
      saveFailed: 'settings.content.notifications.toast.saveFailed',
    },
  })

  const testMutation = useMutation({
    mutationFn: async () => api.testNotification(),
    onSuccess: () =>
      toast.success(t('settings.content.notifications.toast.testSent')),
    onError: () =>
      toast.error(t('settings.content.notifications.toast.testFailed')),
  })

  return (
    <SettingsFormSection
      title={t('settings.content.notifications.title')}
      description={t('settings.content.notifications.description')}
      hideHeaderCopy
      headerActions={
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={testMutation.isPending}
          onClick={() => testMutation.mutate()}
        >
          {testMutation.isPending
            ? t('settings.common.testing')
            : t('settings.content.notifications.test')}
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
      <FormField
        control={section.form.control}
        name='notifyCooldownSec'
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('settings.content.notifications.fields.notifyCooldownSec')}
            </FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                type='number'
                min={0}
              />
            </FormControl>
            <FormDescription>
              {t('settings.content.notifications.fields.notifyCooldownSecHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      {section.data ? <NotificationChannels data={section.data} /> : null}

      <div className='space-y-3 rounded-lg border p-4'>
        <h3 className='text-sm font-medium'>
          {t('settings.content.notifications.muteGroup')}
        </h3>
        <NotificationToggle name='muteTokenExpired' />
        <NotificationToggle name='muteLowBalance' />
        <NotificationToggle name='muteProxyAllFailed' />
      </div>
    </SettingsFormSection>
  )
}
