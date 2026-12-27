import { useTranslation } from 'react-i18next'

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

import type { accountCredentialFields } from '../lib/accounts-schema'
import {
  VerifyCredentialFeedback,
  type VerifiedCredentialFieldsProps,
} from './account-credential-verification'

export function SessionFields({
  form,
  verification,
  onVerify,
  fields,
}: VerifiedCredentialFieldsProps & {
  fields: ReturnType<typeof accountCredentialFields>
}) {
  const { t } = useTranslation()
  return (
    <>
      <FormField
        control={form.control}
        name='accessToken'
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t(
                fields.anyRouter
                  ? 'accounts.formSession.personalToken'
                  : 'accounts.formSession.accessToken'
              )}
            </FormLabel>
            <FormControl>
              <Textarea
                rows={3}
                autoComplete='off'
                spellCheck={false}
                placeholder={t(
                  fields.anyRouter
                    ? 'accounts.formSession.personalPlaceholder'
                    : 'accounts.formSession.accessTokenPlaceholder'
                )}
                className='font-mono text-xs'
                {...field}
                value={field.value ?? ''}
              />
            </FormControl>
            <FormDescription>
              {t(
                fields.anyRouter || fields.newApi
                  ? 'accounts.formSession.personalHint'
                  : 'accounts.formSession.accessTokenHint'
              )}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      {fields.userId && (
        <FormField
          control={form.control}
          name='platformUserId'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('accounts.formSession.platformUserId')}</FormLabel>
              <FormControl>
                <Input
                  ref={field.ref}
                  type='number'
                  placeholder={t(
                    'accounts.formSession.platformUserIdPlaceholder'
                  )}
                  value={field.value ?? ''}
                  onChange={(event) =>
                    field.onChange(
                      event.target.value === ''
                        ? undefined
                        : Number(event.target.value)
                    )
                  }
                  onBlur={field.onBlur}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      )}

      <VerifyCredentialFeedback
        verification={verification}
        onVerify={onVerify}
      />

      {fields.refresh && (
        <>
          <FormField
            control={form.control}
            name='refreshToken'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('accounts.formSession.refreshToken')}</FormLabel>
                <FormControl>
                  <Input
                    type='password'
                    autoComplete='new-password'
                    className='font-mono text-xs'
                    placeholder={t(
                      'accounts.formSession.refreshTokenPlaceholder'
                    )}
                    {...field}
                    value={field.value ?? ''}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            control={form.control}
            name='tokenExpiresAt'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('accounts.formSession.tokenExpiresAt')}
                </FormLabel>
                <FormControl>
                  <Input
                    ref={field.ref}
                    type='number'
                    placeholder={t(
                      'accounts.formSession.tokenExpiresAtPlaceholder'
                    )}
                    value={field.value ?? ''}
                    onChange={(event) =>
                      field.onChange(
                        event.target.value === ''
                          ? undefined
                          : Number(event.target.value)
                      )
                    }
                    onBlur={field.onBlur}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </>
      )}
    </>
  )
}
