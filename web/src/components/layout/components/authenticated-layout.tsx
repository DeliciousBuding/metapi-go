// metapi-go/layout — AuthenticatedLayout: the shell every signed-in route
// renders inside.
//
// SidebarProvider → SkipToMain → AppHeader → (AppSidebar | SidebarInset), with
// TanStack's <Outlet /> putting the matched child route (/dashboard/*, /sites,
// /accounts, /settings/*, …) into the inset panel.
//
// Two things live here rather than in a page because they are shell-wide:
//   - the sidebar's initial open state, read from the `sidebar_state` cookie the
//     SidebarProvider itself persists, so a reload keeps the rail collapsed;
//   - the command palette's open state. SearchModal is mounted inside the router
//     on purpose — picking a result navigates.

import { Outlet } from '@tanstack/react-router'
import * as React from 'react'

import { SkipToMain } from '@/components/skip-to-main'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { getCookie } from '@/lib/cookies'
import { cn } from '@/lib/utils'

import { AppHeader } from './app-header'
import { AppSidebar } from './app-sidebar'

// Defer loading the command palette (~44 kB `cmdk` chunk) until the operator
// opens it via header button or Cmd/Ctrl+K.
const LazySearchModal = React.lazy(() =>
  import('@/components/layout/search-modal').then((module) => ({
    default: module.SearchModal,
  }))
)

function isEditableTarget(target: HTMLElement): boolean {
  const tagName = target.tagName
  if (tagName === 'INPUT' || tagName === 'TEXTAREA' || tagName === 'SELECT') {
    return true
  }
  return target.isContentEditable
}

export function AuthenticatedLayout() {
  const defaultOpen = getCookie('sidebar_state') !== 'false'
  const [searchOpen, setSearchOpen] = React.useState(false)
  const [searchLoaded, setSearchLoaded] = React.useState(false)

  const handleSearchOpenChange = React.useCallback((open: boolean) => {
    if (open) setSearchLoaded(true)
    setSearchOpen(open)
  }, [])

  // Lightweight global Cmd/Ctrl+K listener lives in the shell while the modal
  // chunk is not yet loaded. Once mounted, SearchModal owns the same listener
  // itself so we stop listening here to avoid double-toggling.
  React.useEffect(() => {
    if (searchLoaded) return undefined
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.repeat || event.key.toLowerCase() !== 'k') return
      if (!event.metaKey && !event.ctrlKey) return
      if (
        event.target instanceof HTMLElement &&
        isEditableTarget(event.target)
      ) {
        return
      }
      event.preventDefault()
      handleSearchOpenChange(true)
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [searchLoaded, handleSearchOpenChange])

  return (
    <SidebarProvider defaultOpen={defaultOpen} className='flex-col'>
      <SkipToMain />
      <AppHeader onSearchClick={() => handleSearchOpenChange(true)} />
      <div className='flex min-h-0 w-full flex-1'>
        <AppSidebar />
        <SidebarInset
          id='content'
          className={cn(
            '@container/content',
            'h-[calc(100svh-var(--app-header-height,0px))]',
            'min-h-0 overflow-x-hidden overflow-y-auto',
            'peer-data-[variant=inset]:h-[calc(100svh-var(--app-header-height,0px)-(var(--spacing)*4))]'
          )}
        >
          <Outlet />
        </SidebarInset>
      </div>
      {searchLoaded ? (
        <React.Suspense fallback={null}>
          <LazySearchModal
            open={searchOpen}
            onOpenChange={handleSearchOpenChange}
          />
        </React.Suspense>
      ) : null}
    </SidebarProvider>
  )
}
