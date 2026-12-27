import { useEffect, useState } from 'react'
import type { SubmitErrorHandler, UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { useReauthReplay } from '@/components/common/reauth-provider'
import { isReauthRequired } from '@/lib/http-client'
import { toast } from '@/lib/toast'

import {
  resolveCreatedAccountId,
  useCreateAccount,
  useLoginAccount,
  useUpdateAccount,
} from '../api'
import {
  transformFormToPayload,
  type AccountFormValues,
} from '../lib/accounts-schema'
import type { Account } from '../types'
import { accountSetupResult } from './account-setup-result'

const credentialField = {
  password: 'password',
  apikey: 'apiToken',
  session: 'accessToken',
} as const

export function useAccountFormSubmit(
  form: UseFormReturn<AccountFormValues>,
  isEdit: boolean,
  account: Account | null | undefined,
  onOpenChange: (open: boolean) => void
) {
  const { t } = useTranslation()
  const createMutation = useCreateAccount()
  const updateMutation = useUpdateAccount()
  const handleReauth = useReauthReplay()
  const loginMutation = useLoginAccount()
  const [setup, setSetup] = useState<ReturnType<typeof accountSetupResult>>()
  const onSubmit = async (values: AccountFormValues) => {
    const fail = (message: string) => {
      const field = credentialField[values.credentialMode]
      form.setError(field, { type: 'server', message })
    }
    const finish = (result: ReturnType<typeof accountSetupResult>) => {
      if (!Number.isSafeInteger(result.accountId) || result.accountId <= 0) {
        fail('accounts.form.unconfirmed')
        return
      }
      form.reset()
      setSetup(result)
    }
    if (values.credentialMode === 'password') {
      try {
        const result = await loginMutation.mutateAsync({
          siteId: values.siteId,
          username: values.username?.trim() ?? '',
          password: values.password ?? '',
        })
        finish(
          accountSetupResult(
            result?.account?.id ?? 0,
            values.siteId,
            'password',
            result ?? {}
          )
        )
      } catch {
        fail('accounts.form.loginRetry')
      }
      return
    }

    const payload = transformFormToPayload(values, isEdit ? 'update' : 'create')
    if (!payload) {
      toast.error(t('accounts.toast.loginFailed'))
      return
    }
    const save = async (confirmToken?: string) => {
      if (isEdit && account) {
        // An omitted proxy may be redacted or absent on older snapshots.
        // Only an explicit clear should delete a stored proxy.
        if (!form.getFieldState('proxyUrl').isDirty) delete payload.proxyUrl
        if (!form.getFieldState('skipModelFetch').isDirty)
          delete payload.skipModelFetch
        await updateMutation.mutateAsync({
          id: account.id,
          payload,
          confirmToken,
        })
        form.reset()
        onOpenChange(false)
      } else {
        const result = await createMutation.mutateAsync({
          payload,
          confirmToken,
        })
        finish(
          accountSetupResult(
            resolveCreatedAccountId(result) ?? 0,
            values.siteId,
            values.credentialMode,
            result ?? {}
          )
        )
      }
    }
    try {
      await save()
    } catch (error) {
      // A per-account proxy redirects the stored upstream credential; the
      // backend answers reauthRequired until the master token is re-entered.
      const handled = handleReauth(
        error,
        t('reauth.operations.accountProxy'),
        async (confirmToken) => {
          try {
            await save(confirmToken)
          } catch (replayError) {
            if (!isReauthRequired(replayError)) fail('accounts.form.saveRetry')
            throw replayError
          }
        }
      )
      if (!handled) fail('accounts.form.saveRetry')
    }
  }

  const onInvalid: SubmitErrorHandler<AccountFormValues> = () => {
    toast.error(t('accounts.form.invalid'))
  }

  const isSubmitting =
    createMutation.isPending ||
    updateMutation.isPending ||
    loginMutation.isPending
  // Chromium refuses focus while the request still makes the form inert.
  // Wait for the commit that makes the credential editable again.
  const field = credentialField[form.watch('credentialMode')]
  const error = form.formState.errors[field]
  useEffect(() => {
    if (!isSubmitting && error?.type === 'server') form.setFocus(field)
  }, [form, field, error, isSubmitting])

  return {
    onSubmit,
    onInvalid,
    isSubmitting,
    setup,
    clearSetup: () => setSetup(undefined),
  }
}
