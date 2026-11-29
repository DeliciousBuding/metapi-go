// metapi-go/features/settings/sections/content — Notify & Data subarea:
// notification channels + risk-banner announcements
// (messages) + import/export backup (data). Retitled from "data & messages";
// the section set is unchanged, only the front-load order puts messaging
// first. Each section is React.lazy so its form/table dependencies land in a
// separate async chunk; the surrounding Suspense boundary lives in
// settings-page.tsx.

import { MessagesSquare } from 'lucide-react'

import {
  createSettingsSubarea,
  lazySection,
} from '../../lib/create-settings-subarea'

const CONTENT_SECTIONS = [
  {
    id: 'notifications',
    title: 'settings.content.notifications.title',
    description: 'settings.content.notifications.description',
    load: lazySection(
      () => import('./components/notifications-section'),
      'NotificationsSection'
    ),
  },
  {
    id: 'announcements',
    title: 'settings.content.announcements.title',
    description: 'settings.content.announcements.description',
    load: lazySection(
      () => import('./components/announcements-section'),
      'AnnouncementsSection'
    ),
  },
  {
    id: 'import-export',
    title: 'settings.content.importExport.title',
    description: 'settings.content.importExport.description',
    load: lazySection(
      () => import('./components/import-export-section'),
      'ImportExportSection'
    ),
  },
] as const

export const contentSubarea = createSettingsSubarea({
  id: 'content',
  title: 'settings.subareas.content',
  description: 'settings.subareas.content.description',
  icon: MessagesSquare,
  basePath: '/settings/content',
  defaultSection: 'notifications',
  sections: CONTENT_SECTIONS,
})
