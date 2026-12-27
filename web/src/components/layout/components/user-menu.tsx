// metapi-go/layout — header user menu.
//
// Clear local state only after the server confirms cookie revocation.

import { Link, useNavigate } from '@tanstack/react-router'
import { BookOpen, CircleUserRound, Info, LogOut } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { ABOUT_INFO } from '@/lib/about-info'
import { api } from '@/lib/api'
import { clearAuthentication } from '@/lib/auth-session'
import { toast } from '@/lib/toast'
import { useAuthStore } from '@/stores/auth-store'

export function UserMenu() {
  const { t } = useTranslation()
  const navigate = useNavigate()

  const [signingOut, setSigningOut] = useState(false)
  async function handleSignOut() {
    if (signingOut) return
    setSigningOut(true)
    try {
      const result = await api.logout()
      if (result?.success !== true) throw new Error('Unconfirmed logout')
    } catch {
      setSigningOut(false)
      toast.error(t('userMenu.signOutFailed'))
      return
    }
    clearAuthentication()
    useAuthStore.getState().auth.reset()
    await navigate({ to: '/sign-in', replace: true })
  }

  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger
        render={
          <Button
            variant='ghost'
            size='icon'
            className='max-md:size-10'
            aria-label={t('userMenu.trigger')}
          />
        }
      >
        <CircleUserRound className='size-4' />
        <span className='sr-only'>{t('userMenu.trigger')}</span>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end' className='w-56'>
        <DropdownMenuGroup>
          <DropdownMenuLabel>
            {ABOUT_INFO.projectName} v{ABOUT_INFO.version}
          </DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem render={(props) => <Link to='/about' {...props} />}>
            <Info />
            {t('userMenu.about')}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={(props) => (
              <a
                href={ABOUT_INFO.homepage}
                target='_blank'
                rel='noopener noreferrer'
                {...props}
              />
            )}
          >
            <BookOpen />
            {t('userMenu.documentation')}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant='destructive'
            disabled={signingOut}
            onSelect={() => void handleSignOut()}
          >
            <LogOut />
            {t('userMenu.signOut')}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
