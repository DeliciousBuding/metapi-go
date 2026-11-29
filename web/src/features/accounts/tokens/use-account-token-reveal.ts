// metapi-go/features/accounts/tokens — shared lazy plaintext-reveal hook for
// account API tokens. Plaintext is fetched only on explicit reveal/copy behind
// master-token reauth and kept strictly in component state (never cached).

import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useReauth } from '@/components/common/reauth-provider'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import {
  extractApiErrorBody,
  isReauthRequired,
  resolveResponseMessage,
} from '@/lib/http-client'
import { toast } from '@/lib/toast'

import type { AccountToken } from '../types'

export function useAccountTokenReveal(token: AccountToken) {
  const { t } = useTranslation()
  const { requestReauth } = useReauth()
  const isMaskedPending = token.valueStatus === 'masked_pending'
  const [revealedValue, setRevealedValue] = useState<string | null>(null)
  const [revealPending, setRevealPending] = useState(false)
  const canReveal = !isMaskedPending

  function copyValue(value: string) {
    void copyText(value).then((ok) => {
      if (!ok) {
        toast.error(t('common.copyFailed'))
      }
    })
  }

  function requestValue(options: { onReady?: (value: string) => void } = {}) {
    requestReauth({
      description: t('reauth.operations.accountTokenReveal'),
      replay: async (confirmToken) => {
        setRevealPending(true)
        try {
          const data = await api.getAccountTokenValue(token.id, confirmToken)
          const value = typeof data?.token === 'string' ? data.token : ''
          if (!value) {
            throw new Error('Empty token value')
          }
          setRevealedValue(value)
          options.onReady?.(value)
        } catch (error) {
          // A rejected master token keeps the dialog open with its inline
          // error; every other failure is surfaced here and closes it.
          if (!isReauthRequired(error)) {
            toast.error(
              resolveResponseMessage(extractApiErrorBody(error)) ??
                t('accounts.tokens.toast.revealFailed')
            )
          }
          throw error
        } finally {
          setRevealPending(false)
        }
      },
    })
  }

  return {
    isMaskedPending,
    revealedValue,
    revealPending,
    onRevealRequest:
      canReveal && !revealedValue ? () => requestValue() : undefined,
    onCopyRequest:
      canReveal && !revealedValue
        ? () => requestValue({ onReady: copyValue })
        : undefined,
  }
}
