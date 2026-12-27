import { Check, ClipboardCopy } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import type { GatewayRequestDetail } from '@/lib/api'
import { copyText } from '@/lib/clipboard'

import { requestDiagnostics } from '../lib/request-diagnostics'

export function CopyRequestDiagnostics({
  detail,
}: {
  detail: GatewayRequestDetail
}) {
  const { t } = useTranslation()
  const [state, setState] = useState<'idle' | 'copying' | 'copied' | 'failed'>(
    'idle'
  )
  const Icon = state === 'copied' ? Check : ClipboardCopy

  return (
    <>
      <Button
        type='button'
        variant='outline'
        size='sm'
        title={t('requestLogs.copyHint')}
        disabled={state === 'copying'}
        onClick={async () => {
          setState('copying')
          const copied = await copyText(requestDiagnostics(detail))
          setState(copied ? 'copied' : 'failed')
        }}
      >
        <Icon className='size-3.5' aria-hidden='true' />
        {t(
          state === 'failed'
            ? 'requestLogs.retryCopy'
            : 'requestLogs.copyDiagnostics'
        )}
      </Button>
      <span
        role='status'
        className='text-muted-foreground text-xs empty:hidden'
      >
        {state === 'failed' && t('requestLogs.diagnosticsFailed')}
        {state === 'copied' && t('requestLogs.diagnosticsCopied')}
      </span>
    </>
  )
}
