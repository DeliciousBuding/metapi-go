import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { buttonVariants } from '@/components/ui/button'

import type { TestTargetFormat } from '../types'

const linkClass = buttonVariants({
  size: 'sm',
  variant: 'link',
  className: 'px-0',
})

const endpoints: Record<TestTargetFormat, string> = {
  openai: '/v1/chat/completions',
  responses: '/v1/responses',
  claude: '/v1/messages',
  gemini: '/v1beta/models/{model}:generateContent',
}

// This is the submitted probe target, never editable form values or an
// upstream-reported model. No prompt or credential crosses the page boundary.
export function ProbeNextStep({
  model,
  channelId,
  targetFormat,
  hasOutput,
}: {
  model: string
  channelId?: number
  targetFormat: TestTargetFormat
  hasOutput: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='min-w-0 space-y-1 border-t pt-2 text-xs [overflow-wrap:anywhere]'>
      <p className='text-muted-foreground'>
        {t(
          hasOutput
            ? 'modelTester.followUp.output'
            : 'modelTester.followUp.inconclusive'
        )}
      </p>
      <div className='flex flex-wrap items-center gap-x-4 gap-y-1'>
        {channelId && channelId > 0 ? (
          <Link to='/channels' search={{ channelId }} className={linkClass}>
            {t('tokenRoutes.preview.openChannel', { id: channelId })}
          </Link>
        ) : null}
        <Link
          to='/token-routes'
          search={{
            workspaceModel: model,
            workspaceEndpoint: endpoints[targetFormat],
          }}
          className={linkClass}
        >
          {t('modelTester.followUp.inspect')}
        </Link>
        <Link to='/proxy-logs' search={{ q: model }} className={linkClass}>
          {t('models.calls.logs')}
        </Link>
      </div>
    </div>
  )
}
