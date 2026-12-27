import { CheckCircle2, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'

import { useVerifyAccountToken } from '../api'
import {
  activeAccountValues,
  buildAccountVerifyPayload,
  type AccountFormValues,
} from '../lib/accounts-schema'
import type { CredentialMode } from '../types'

// Inline verification state for the session/apikey credential fields. Resets
// to idle whenever the operator changes site, mode, or credential so a stale
// "verified" result can never be reattached to a different credential.
type VerificationState =
  | { status: 'idle' }
  | { status: 'pending' }
  | { status: 'verified'; tokenType: 'session' | 'apikey' }
  | { status: 'failed'; messageKey: string }

export function useCredentialVerification(
  form: UseFormReturn<AccountFormValues>,
  open: boolean,
  credentialMode: CredentialMode,
  platform?: string | null
) {
  const verifyMutation = useVerifyAccountToken()
  // Inline credential verification (session / apikey only). Password mode
  // binds through the real login submit path, so it never verifies inline.
  const [verification, setVerification] = useState<VerificationState>({
    status: 'idle',
  })
  const verificationRequestId = useRef(0)
  const watchedSiteId = form.watch('siteId')
  const watchedAccessToken = form.watch('accessToken')
  const watchedApiToken = form.watch('apiToken')
  const watchedPlatformUserId = form.watch('platformUserId')
  const watchedProxyUrl = form.watch('proxyUrl')
  useEffect(() => {
    verificationRequestId.current += 1
    setVerification({ status: 'idle' })
    return () => {
      verificationRequestId.current += 1
    }
  }, [
    open,
    watchedSiteId,
    credentialMode,
    watchedAccessToken,
    watchedApiToken,
    watchedPlatformUserId,
    watchedProxyUrl,
    platform,
  ])

  const handleVerify = async () => {
    const credential = credentialMode === 'apikey' ? 'apiToken' : 'accessToken'
    const fail = (messageKey: string) => {
      setVerification({ status: 'failed', messageKey })
      form.setFocus(credential)
    }
    const active = activeAccountValues(form.getValues(), platform)
    if (
      active.platformUserId !== undefined &&
      (!Number.isSafeInteger(active.platformUserId) ||
        active.platformUserId < 1)
    ) {
      form.setError(
        'platformUserId',
        { message: 'accounts.schema.positiveInteger' },
        { shouldFocus: true }
      )
      return
    }
    form.clearErrors('platformUserId')
    const resolved = buildAccountVerifyPayload(active)
    if (!resolved.ok) {
      fail(
        resolved.error === 'site'
          ? 'accounts.verify.siteRequired'
          : 'accounts.verify.tokenRequired'
      )
      return
    }
    const currentRequestId = verificationRequestId.current + 1
    verificationRequestId.current = currentRequestId
    form.clearErrors(credential)
    setVerification({ status: 'pending' })
    try {
      const result = await verifyMutation.mutateAsync(resolved.payload)
      if (verificationRequestId.current !== currentRequestId) return
      if (result?.tokenType !== 'session' && result?.tokenType !== 'apikey') {
        fail('accounts.verify.retryHint')
      } else if (result.tokenType !== credentialMode) {
        fail(
          result.tokenType === 'apikey'
            ? 'accounts.verify.switchKey'
            : 'accounts.verify.switchSession'
        )
      } else {
        setVerification({ status: 'verified', tokenType: result.tokenType })
      }
    } catch {
      if (verificationRequestId.current !== currentRequestId) return
      // Upstream errors can echo the submitted secret.
      fail('accounts.verify.retryHint')
    }
  }
  return { verification, onVerify: handleVerify }
}

export function VerifyCredentialFeedback({
  verification,
  onVerify,
}: {
  verification: VerificationState
  onVerify: () => void
}) {
  const { t } = useTranslation()
  return (
    <div className='space-y-1.5'>
      <Button
        type='button'
        variant='outline'
        size='sm'
        onClick={onVerify}
        disabled={verification.status === 'pending'}
      >
        {verification.status === 'pending' ? (
          <Spinner className='size-3.5' />
        ) : null}
        {t(
          verification.status === 'failed'
            ? 'accounts.verify.retry'
            : 'accounts.verify.button'
        )}
      </Button>
      {verification.status === 'verified' && (
        <p
          role='status'
          className='text-success flex items-center gap-1.5 text-xs'
        >
          <CheckCircle2 className='size-3.5' />
          {t(
            verification.tokenType === 'session'
              ? 'accounts.verify.verified'
              : 'accounts.verify.keyVerified'
          )}
        </p>
      )}
      {verification.status === 'failed' && (
        <div role='alert' className='text-destructive space-y-0.5 text-xs'>
          <p className='flex items-center gap-1.5'>
            <TriangleAlert className='size-3.5' />
            {t('accounts.verify.failed')}
          </p>
          <p>{t(verification.messageKey)}</p>
        </div>
      )}
    </div>
  )
}

export interface VerifiedCredentialFieldsProps {
  form: UseFormReturn<AccountFormValues>
  verification: VerificationState
  onVerify: () => void
}
