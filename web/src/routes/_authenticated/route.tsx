// metapi-go/routes — authenticated layout route (auth guard).
// beforeLoad checks the session state established by the root bootstrap
// (server-side cookie session, #1034; the stored expiry mirrors it for
// synchronous cold-load guards). On failure, redirects to /sign-in with the
// current href as the redirect target.
//
// errorComponent mounts LayoutErrorBoundary so a render-time crash in any
// authenticated page replaces only the page content — the sidebar/nav shell
// (AppHeader + AppSidebar + SidebarProvider) stays mounted and interactive.
// Without this, a page crash would bubble to the router's
// defaultErrorComponent (ErrorPage) and the whole shell would be lost.
//
// notFoundComponent mirrors that for `notFound()` throws from a loader /
// beforeLoad (a missing resource, not a missing path — the latter is handled
// by the `$` catch-all): the 404 renders inside the shell instead of falling
// back to the router-level defaultNotFoundComponent.

import { createFileRoute, redirect } from '@tanstack/react-router'

import {
  AuthenticatedLayout,
  LayoutErrorBoundary,
  NotFoundPage,
} from '@/components/layout'
import { registerSettingsNavProvider } from '@/components/layout/lib/settings-nav-registry'
import { getSettingsSubareas } from '@/features/settings'
import {
  ensureActiveSession,
  isAuthSessionExpired,
  wasAuthSessionExpiredOnLastBoot,
} from '@/lib/auth-session'

// Shell boundary inversion (docs/internal/web-package-boundaries.md): the shell
// owns its nav registries, and feature-owned nav metadata is wired here.
// The composition root may import everything, so components/layout never
// imports features. Module scope runs before any render of this route; every
// authenticated page matches it, so both registries are populated before the
// shell first renders.
registerSettingsNavProvider(getSettingsSubareas)

export const Route = createFileRoute('/_authenticated')({
  beforeLoad: async ({ location }) => {
    if (!(await ensureActiveSession())) {
      const sessionExpired =
        wasAuthSessionExpiredOnLastBoot() || isAuthSessionExpired()
      throw redirect({
        to: '/sign-in',
        search: sessionExpired
          ? { redirect: location.href, reason: 'sessionExpired' }
          : { redirect: location.href },
      })
    }
  },
  component: AuthenticatedLayout,
  errorComponent: LayoutErrorBoundary,
  notFoundComponent: NotFoundPage,
})
