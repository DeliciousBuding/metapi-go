import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { buttonVariants } from '@/components/ui/button'

// Direct connections and route channels have independent ID spaces.
export function ModelSourceLink({
  kind,
  id,
}: {
  kind: 'direct' | 'account'
  id?: number
}) {
  const { t } = useTranslation()
  if (!id || !Number.isSafeInteger(id) || id <= 0) return null
  const className = buttonVariants({
    size: 'sm',
    variant: 'link',
    className: 'px-0',
  })
  if (kind === 'direct') {
    return (
      <Link
        to='/channels'
        search={() => ({ channelId: undefined, upstreamId: id })}
        className={className}
      >
        {t('models.supply.openUpstream', { id })}
      </Link>
    )
  }
  return (
    <Link to='/accounts' search={{ accountId: id }} className={className}>
      {t('models.supply.openAccount', { id })}
    </Link>
  )
}
