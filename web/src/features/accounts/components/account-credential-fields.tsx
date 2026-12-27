import type { UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'

import {
  accountCredentialFields,
  type AccountFormValues,
} from '../lib/accounts-schema'
import type { CredentialMode } from '../types'
import { ApiKeyFields } from './account-api-key-fields'
import { useCredentialVerification } from './account-credential-verification'
import { PasswordFields } from './account-password-fields'
import { SessionFields } from './account-session-fields'

export function AccountCredentialFields({
  form,
  open,
  credentialMode,
  showPasswordMode,
  platform,
}: {
  form: UseFormReturn<AccountFormValues>
  open: boolean
  credentialMode: CredentialMode
  showPasswordMode: boolean
  platform?: string | null
}) {
  const { t } = useTranslation()
  const fields = accountCredentialFields(platform)
  const feedback = useCredentialVerification(
    form,
    open,
    credentialMode,
    platform
  )
  const siteId = form.watch('siteId')
  return (
    <>
      {/* Credential mode toggle */}
      <FormItem>
        <FormLabel>{t('accounts.form.credentialMode')}</FormLabel>
        <Tabs
          value={credentialMode}
          onValueChange={(value) => {
            form.clearErrors()
            form.setValue('credentialMode', value as CredentialMode, {
              shouldDirty: true,
            })
          }}
        >
          <TabsList
            className='max-w-full flex-wrap'
            aria-label={t('accounts.form.credentialMode')}
          >
            <TabsTrigger value='session'>
              {t(
                fields.anyRouter
                  ? 'accounts.form.modePersonal'
                  : 'accounts.form.modeSession'
              )}
            </TabsTrigger>
            <TabsTrigger value='apikey'>
              {t('accounts.form.modeApiKey')}
            </TabsTrigger>
            {showPasswordMode && (
              <TabsTrigger value='password'>
                {t('accounts.form.modePassword')}
              </TabsTrigger>
            )}
          </TabsList>
        </Tabs>
      </FormItem>

      {siteId > 0 && credentialMode === 'session' && (
        <SessionFields form={form} fields={fields} {...feedback} />
      )}
      {siteId > 0 && credentialMode === 'apikey' && (
        <ApiKeyFields form={form} {...feedback} />
      )}
      {siteId > 0 && credentialMode === 'password' && (
        <PasswordFields form={form} anyRouter={fields.anyRouter} />
      )}

      {/* Connection name (optional) — hidden in password mode, where
                username is the site login name collected by PasswordFields */}
      {siteId > 0 && credentialMode !== 'password' && (
        <FormField
          control={form.control}
          name='username'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('accounts.form.connectionName')}</FormLabel>
              <FormControl>
                <Input
                  placeholder={t('accounts.form.connectionNamePlaceholder')}
                  {...field}
                  value={field.value ?? ''}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      )}
    </>
  )
}
