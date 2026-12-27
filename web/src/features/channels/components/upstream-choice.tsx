import { Link } from '@tanstack/react-router'
import { ChevronRight, KeyRound, ShieldCheck, UserRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

export function UpstreamChoice({
  onDirect,
  onClose,
}: {
  onDirect: () => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const row =
    'hover:bg-muted focus-visible:ring-ring flex w-full min-w-0 items-center gap-3 rounded-md px-2.5 py-3 text-start outline-none focus-visible:ring-2'
  function choice(Icon: typeof KeyRound, kind: 'direct' | 'account' | 'oauth') {
    return (
      <>
        <Icon className='text-muted-foreground size-5 shrink-0' aria-hidden />
        <span className='min-w-0 flex-1'>
          <span className='block text-sm font-medium'>
            {t('channels.connect.' + kind)}
          </span>
          <span className='text-muted-foreground mt-0.5 block text-sm leading-5'>
            {t('channels.connect.' + kind + 'Hint')}
          </span>
        </span>
        <ChevronRight
          aria-hidden
          className='text-muted-foreground size-4 shrink-0'
        />
      </>
    )
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('channels.connect.title')}</DialogTitle>
          <DialogDescription>
            {t('channels.connect.description')}
          </DialogDescription>
        </DialogHeader>
        <div className='-mx-2 grid min-w-0 gap-1'>
          <button type='button' className={row} onClick={onDirect}>
            {choice(KeyRound, 'direct')}
          </button>
          <Link className={row} to='/accounts' search={{ create: true }}>
            {choice(UserRound, 'account')}
          </Link>
          <Link className={row} to='/oauth' search={{ start: true }}>
            {choice(ShieldCheck, 'oauth')}
          </Link>
        </div>
      </DialogContent>
    </Dialog>
  )
}
