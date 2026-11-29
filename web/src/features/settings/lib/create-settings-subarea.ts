// metapi-go/features/settings/lib — shared factory for assembling a
// SettingsSubarea from its section metadata and lazy component loaders.
// Keeps each subarea registry declarative without duplicating React.lazy +
// createElement + createSectionRegistry adapter boilerplate.

import {
  createElement,
  lazy,
  type ComponentType,
  type ElementType,
} from 'react'

import { createSectionRegistry } from '@/lib/section-registry'

import type { SettingsSubarea } from '../types'

type SubareaSectionSpec = {
  readonly id: string
  readonly title: string
  readonly description?: string
  readonly readonly?: boolean
  readonly wide?: boolean
  readonly load: () => Promise<{ default: ComponentType }>
}

type SettingsSubareaConfig<TSection extends SubareaSectionSpec> = {
  id: SettingsSubarea['id']
  title: string
  description?: string
  icon?: ElementType
  basePath: string
  defaultSection: TSection['id']
  sections: readonly TSection[]
}

/**
 * Wrap a dynamic import of a named section component into the `{ default }`
 * shape expected by `React.lazy`.
 */
export function lazySection<
  TModule extends Record<TKey, ComponentType>,
  TKey extends keyof TModule,
>(loader: () => Promise<TModule>, exportName: TKey) {
  return () =>
    loader().then((module) => ({
      default: module[exportName] as ComponentType,
    }))
}

export function createSettingsSubarea<TSection extends SubareaSectionSpec>({
  id,
  title,
  description,
  icon,
  basePath,
  defaultSection,
  sections,
}: SettingsSubareaConfig<TSection>): SettingsSubarea {
  type SectionId = TSection['id']

  const builtSections = sections.map(({ load, ...meta }) => {
    const LazyComponent = lazy(load)
    return {
      ...meta,
      build: () => createElement(LazyComponent),
    }
  })

  const registry = createSectionRegistry<SectionId>({
    sections: builtSections,
    defaultSection,
    basePath,
  })

  return {
    id,
    title,
    description,
    icon,
    basePath,
    defaultSection: registry.defaultSection,
    sectionIds: registry.sectionIds,
    getSectionNavItems: registry.getSectionNavItems,
    getSectionContent: (sectionId) =>
      registry.getSectionContent(sectionId as SectionId),
    getSectionMeta: (sectionId) =>
      registry.getSectionMeta(sectionId as SectionId),
  }
}
