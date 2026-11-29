// metapi-go/features/settings/sections/proxy-models — Proxy & Models subarea:
// transport/routing behaviour + model semantics
// (redirects, rates, allowlist) + the model-catalog source registry. Absorbs
// the retired `general` (proxy-transport, routing) and `models` subareas.
// Each section is React.lazy so its form/table dependencies land in a
// separate async chunk; the surrounding Suspense boundary lives in
// settings-page.tsx.

import { Boxes } from 'lucide-react'

import {
  createSettingsSubarea,
  lazySection,
} from '../../lib/create-settings-subarea'

const PROXY_MODELS_SECTIONS = [
  {
    id: 'proxy-transport',
    title: 'settings.proxyModels.proxyTransport.title',
    description: 'settings.proxyModels.proxyTransport.description',
    load: lazySection(
      () => import('./components/proxy-transport-section'),
      'ProxyTransportSection'
    ),
  },
  {
    id: 'routing',
    title: 'settings.proxyModels.routing.title',
    description: 'settings.proxyModels.routing.description',
    load: lazySection(
      () => import('./components/routing-section'),
      'RoutingSection'
    ),
  },
  {
    id: 'redirects',
    title: 'settings.proxyModels.redirects.title',
    description: 'settings.proxyModels.redirects.description',
    load: lazySection(
      () => import('./components/redirects-section'),
      'RedirectsSection'
    ),
  },
  {
    id: 'rates',
    wide: true,
    title: 'settings.proxyModels.rates.title',
    description: 'settings.proxyModels.rates.description',
    load: lazySection(
      () => import('./components/rates-section'),
      'RatesSection'
    ),
  },
  {
    id: 'allowlist',
    title: 'settings.proxyModels.allowlist.title',
    description: 'settings.proxyModels.allowlist.description',
    load: lazySection(
      () => import('./components/allowlist-section'),
      'AllowlistSection'
    ),
  },
  {
    id: 'catalog-sources',
    title: 'settings.proxyModels.catalogSources.title',
    description: 'settings.proxyModels.catalogSources.description',
    load: lazySection(
      () => import('./components/catalog-sources-section'),
      'CatalogSourcesSection'
    ),
  },
] as const

export const proxyModelsSubarea = createSettingsSubarea({
  id: 'proxy-models',
  title: 'settings.subareas.proxyModels',
  description: 'settings.subareas.proxyModels.description',
  icon: Boxes,
  basePath: '/settings/proxy-models',
  defaultSection: 'proxy-transport',
  sections: PROXY_MODELS_SECTIONS,
})
