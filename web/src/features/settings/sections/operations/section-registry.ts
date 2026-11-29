// metapi-go/features/settings/sections/operations — System & Ops subarea:
// scheduling + database/data-migration + maintenance +
// danger zone + logs + update center. Absorbs the retired `system-info`
// subarea and scheduling (from the retired `general` subarea). The data
// migration action was split out of the database page into its own section
// Each section is React.lazy so its form/table
// dependencies land in a separate async chunk; the surrounding Suspense
// boundary lives in settings-page.tsx.

import { ServerCog } from 'lucide-react'

import {
  createSettingsSubarea,
  lazySection,
} from '../../lib/create-settings-subarea'

const OPERATIONS_SECTIONS = [
  {
    id: 'scheduling',
    title: 'settings.operations.scheduling.title',
    description: 'settings.operations.scheduling.description',
    load: lazySection(
      () => import('./components/scheduling-section'),
      'SchedulingSection'
    ),
  },
  {
    id: 'database',
    title: 'settings.operations.database.title',
    description: 'settings.operations.database.description',
    load: lazySection(
      () => import('./components/database-section'),
      'DatabaseSection'
    ),
  },
  {
    id: 'data-migration',
    title: 'settings.operations.dataMigration.title',
    description: 'settings.operations.dataMigration.description',
    load: lazySection(
      () => import('./components/database-migration-section'),
      'DatabaseMigrationSection'
    ),
  },
  {
    id: 'maintenance',
    title: 'settings.operations.maintenance.title',
    description: 'settings.operations.maintenance.description',
    load: lazySection(
      () => import('./components/maintenance-section'),
      'MaintenanceSection'
    ),
  },
  {
    id: 'program-logs',
    wide: true,
    title: 'settings.operations.programLogs.title',
    description: 'settings.operations.programLogs.description',
    load: lazySection(
      () => import('./components/program-logs-section'),
      'ProgramLogsSection'
    ),
  },
  {
    id: 'audit-logs',
    wide: true,
    title: 'settings.operations.auditLogs.title',
    description: 'settings.operations.auditLogs.description',
    readonly: true,
    load: lazySection(
      () => import('./components/audit-logs-section'),
      'AuditLogsSection'
    ),
  },
  {
    id: 'update-center',
    title: 'settings.operations.updateCenter.title',
    description: 'settings.operations.updateCenter.description',
    readonly: true,
    load: lazySection(
      () => import('./components/update-center-section'),
      'UpdateCenterSection'
    ),
  },
  {
    id: 'danger-zone',
    title: 'settings.operations.dangerZone.title',
    description: 'settings.operations.dangerZone.description',
    load: lazySection(
      () => import('./components/danger-zone-section'),
      'DangerZoneSection'
    ),
  },
] as const

export const operationsSubarea = createSettingsSubarea({
  id: 'operations',
  title: 'settings.subareas.operations',
  description: 'settings.subareas.operations.description',
  icon: ServerCog,
  basePath: '/settings/operations',
  defaultSection: 'program-logs',
  sections: OPERATIONS_SECTIONS,
})
