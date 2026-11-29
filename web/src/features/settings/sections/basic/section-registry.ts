// metapi-go/features/settings/sections/basic — Basic subarea:
// site/branding + administrator authentication. These two sections were
// extracted from the retired `general` subarea, whose remaining sections now
// live in proxy-models (proxy-transport, routing) and operations (scheduling).
// Group labels are gone: the sidebar's collapsible tree shows one flat
// section list per subarea.
//
// Each section is React.lazy so its form dependencies land in a separate
// async chunk; the surrounding Suspense boundary lives in settings-page.tsx.

import { Settings } from 'lucide-react'

import {
  createSettingsSubarea,
  lazySection,
} from '../../lib/create-settings-subarea'

const BASIC_SECTIONS = [
  {
    id: 'site',
    title: 'settings.basic.site.title',
    description: 'settings.basic.site.description',
    load: lazySection(() => import('./components/site-section'), 'SiteSection'),
  },
  {
    id: 'authentication',
    title: 'settings.basic.authentication.title',
    description: 'settings.basic.authentication.description',
    load: lazySection(
      () => import('./components/authentication-section'),
      'AuthenticationSection'
    ),
  },
] as const

export const basicSubarea = createSettingsSubarea({
  id: 'basic',
  title: 'settings.subareas.basic',
  description: 'settings.subareas.basic.description',
  icon: Settings,
  basePath: '/settings/basic',
  defaultSection: 'site',
  sections: BASIC_SECTIONS,
})
