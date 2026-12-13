// metapi-go/features/settings/sections/basic/components — authentication
// section. Two surfaces: admin token rotation (POST /api/settings/auth/change)
// and the admin IP allowlist (PUT /api/settings/runtime, adminIpAllowlist).
// The current masked token is shown via GET /api/settings/auth/info.

import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import { clearAuthentication } from '@/lib/auth-session'
import { copyText } from '@/lib/clipboard'
import { toast } from '@/lib/toast'

import { SettingsFormSection } from '../../../components/settings-form-section'
import { useRuntimeSettingsSection } from '../../../hooks/use-runtime-settings-section'
import {
  asString,
  joinListField,
  splitListField,
  type RuntimeSettings,
} from '../../../lib/runtime-settings'

const ALLOWLIST_FORM_ID = 'settings-basic-auth-allowlist-form'
const TOKEN_FORM_ID = 'settings-basic-auth-token-form'

const tokenSchema = z.object({
  oldToken: z
    .string()
    .min(1, 'settings.basic.authentication.schema.oldRequired'),
})

type TokenFormValues = z.infer<typeof tokenSchema>

const allowlistSchema = z.object({
  adminIpAllowlist: z.string().optional(),
})

type AllowlistFormValues = z.infer<typeof allowlistSchema>

const DEFAULT_ALLOWLIST_VALUES: AllowlistFormValues = { adminIpAllowlist: '' }

type AuthInfo = {
  customized?: boolean
  configured?: boolean
  length?: number
  currentAdminIp?: string
}

function deriveAllowlistServerValues(
  data: RuntimeSettings | undefined
): AllowlistFormValues | null {
  if (!data) {
    return null
  }
  return {
    adminIpAllowlist: joinListField(splitListField(data.adminIpAllowlist)),
  }
}

export function AuthenticationSection() {
  const { t } = useTranslation()
  const [showTokenFields, setShowTokenFields] = useState(false)
  const [generatedToken, setGeneratedToken] = useState<string | null>(null)

  const section = useRuntimeSettingsSection<AllowlistFormValues>({
    schema: allowlistSchema,
    defaultValues: DEFAULT_ALLOWLIST_VALUES,
    deriveServerValues: deriveAllowlistServerValues,
    toPayload: (changed) =>
      changed.adminIpAllowlist === undefined
        ? null
        : { adminIpAllowlist: splitListField(changed.adminIpAllowlist) },
    toastKeys: {
      saved: 'settings.basic.authentication.toast.allowlistSaved',
      saveFailed: 'settings.basic.authentication.toast.allowlistSaveFailed',
    },
  })

  const authInfoQuery = useQuery<AuthInfo>({
    queryKey: ['settings-auth-info'] as const,
    queryFn: async () => {
      const info = (await api.getAuthInfo()) as AuthInfo
      return info ?? {}
    },
    staleTime: 30 * 1000,
  })

  function finishRotation() {
    // The old token stops working immediately, so the current session is
    // dead the moment rotation succeeds. Clear it and send the operator to
    // sign in with the new token — staying on this page would just loop
    // on invalid-token 403s.
    clearAuthentication()
    window.location.replace('/sign-in?reason=tokenChanged')
  }

  const tokenMutation = useMutation({
    mutationFn: async (values: TokenFormValues) =>
      api.changeAuthToken(values.oldToken),
    onSuccess: (result) => {
      const newToken = result?.newToken
      if (newToken) {
        // The server chose the secret. Show it exactly once and only then
        // invalidate the local session; redirecting immediately would hide
        // the only copy of the new token.
        setGeneratedToken(newToken)
        toast.success(t('settings.basic.authentication.toast.tokenGenerated'))
        return
      }
      finishRotation()
    },
    onError: () =>
      toast.error(t('settings.basic.authentication.toast.tokenChangeFailed')),
  })

  const tokenForm = useForm<TokenFormValues>({
    resolver: zodResolver(tokenSchema) as never,
    defaultValues: { oldToken: '' },
  })

  let currentTokenLabel = t('settings.basic.authentication.notSet')
  if (authInfoQuery.data?.customized) {
    currentTokenLabel = t('settings.basic.authentication.customizedToken', {
      length: authInfoQuery.data.length ?? 0,
    })
  } else if (authInfoQuery.data?.configured) {
    currentTokenLabel = t('settings.basic.authentication.defaultToken')
  }

  return (
    <SettingsFormSection
      title={t('settings.basic.authentication.title')}
      description={t('settings.basic.authentication.description')}
      isLoading={section.isLoading}
      isError={section.isError}
      hasData={Boolean(section.data)}
      onRetry={() => void section.refetch()}
      formId={ALLOWLIST_FORM_ID}
      form={section.form}
      isDirty={section.isDirty}
      isPending={section.isPending}
      onSubmit={section.onSubmit}
      onReset={section.onReset}
      bodyClassName='space-y-4'
      formClassName='space-y-3'
      beforeForm={
        <>
          <div className='space-y-3'>
            <div className='flex items-center gap-3'>
              <span className='text-muted-foreground text-sm'>
                {t('settings.basic.authentication.currentToken')}
              </span>
              <code className='bg-muted rounded px-2 py-0.5 text-xs'>
                {currentTokenLabel}
              </code>
              {generatedToken ? null : (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={() => setShowTokenFields((prev) => !prev)}
                >
                  {showTokenFields
                    ? t('settings.basic.authentication.cancelChange')
                    : t('settings.basic.authentication.changeToken')}
                </Button>
              )}
            </div>
            {showTokenFields && !generatedToken ? (
              <Form {...tokenForm}>
                <form
                  id={TOKEN_FORM_ID}
                  onSubmit={tokenForm.handleSubmit((values) =>
                    tokenMutation.mutate(values)
                  )}
                  className='space-y-4'
                >
                  <FormField
                    control={tokenForm.control}
                    name='oldToken'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('settings.basic.authentication.fields.oldToken')}
                        </FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            type='password'
                            autoComplete='current-password'
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'settings.basic.authentication.fields.generateHint'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <Button
                    type='submit'
                    form={TOKEN_FORM_ID}
                    disabled={tokenMutation.isPending}
                  >
                    {tokenMutation.isPending
                      ? t('settings.common.saving')
                      : t('settings.basic.authentication.submitToken')}
                  </Button>
                </form>
              </Form>
            ) : null}
            {generatedToken ? (
              <div className='border-warning/40 bg-warning/10 space-y-2 rounded-md border p-3'>
                <p className='text-sm font-medium'>
                  {t('settings.basic.authentication.generatedTitle')}
                </p>
                <code className='bg-background block rounded px-2 py-1 text-xs break-all select-all'>
                  {generatedToken}
                </code>
                <p className='text-muted-foreground text-xs'>
                  {t('settings.basic.authentication.generatedHint')}
                </p>
                <div className='flex gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={async () => {
                      if (await copyText(generatedToken)) {
                        toast.success(
                          t('settings.basic.authentication.generatedCopied')
                        )
                      } else {
                        toast.error(
                          t('settings.basic.authentication.generatedCopyFailed')
                        )
                      }
                    }}
                  >
                    {t('settings.basic.authentication.generatedCopy')}
                  </Button>
                  <Button type='button' size='sm' onClick={finishRotation}>
                    {t('settings.basic.authentication.generatedSaved')}
                  </Button>
                </div>
              </div>
            ) : null}
          </div>

          {authInfoQuery.data?.currentAdminIp ? (
            <div className='text-muted-foreground text-sm'>
              <span>{t('settings.basic.authentication.detectedIp')}</span>
              <code className='bg-muted ml-2 rounded px-2 py-0.5 text-xs'>
                {asString(authInfoQuery.data.currentAdminIp)}
              </code>
            </div>
          ) : null}
        </>
      }
    >
      <FormField
        control={section.form.control}
        name='adminIpAllowlist'
        render={({ field }) => (
          <FormItem>
            <FormLabel>
              {t('settings.basic.authentication.fields.adminIpAllowlist')}
            </FormLabel>
            <FormControl>
              <Textarea
                {...field}
                value={field.value ?? ''}
                rows={4}
                placeholder='127.0.0.1&#10;192.168.1.0/24'
              />
            </FormControl>
            <FormDescription>
              {t('settings.basic.authentication.fields.adminIpAllowlistHint')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </SettingsFormSection>
  )
}
