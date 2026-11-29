// metapi-go/features/settings/sections/operations/components — database
// section. Runtime DB selection is restart-pending configuration; the data
// migration action lives in its own standalone section
// (`data-migration`, database-migration-section.tsx) — split out of this
// page so every section page renders a single card / single h1-h2 pair
// (the "hidden section" fix).

import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { SectionCard } from '@/components/common/section-card'
import { SectionError } from '@/components/common/section-error'
import { SectionSkeleton } from '@/components/common/section-skeleton'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { Notice } from '@/components/ui/notice'
import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

import { FormNavigationGuard } from '../../../components/form-navigation-guard'
import { SettingsFormActions } from '../../../components/settings-form-actions'
import { useSettingsForm } from '../../../hooks/use-settings-form'
import {
  collectChangedFields,
  hasChanges,
} from '../../../lib/collect-changed-fields'
import {
  runtimeDatabaseQueryKeys,
  useTestExternalDatabaseMutation,
  type RuntimeDatabaseConfig,
} from './database-shared'
import { DatabaseTargetFormFields } from './database-target-fields'

const SAVE_FORM_ID = 'settings-operations-database-form'

const databaseSchema = z.object({
  dialect: z.enum(['sqlite', 'postgres']),
  connectionString: z.string(),
  ssl: z.boolean(),
})

type DatabaseFormValues = z.infer<typeof databaseSchema>

const DEFAULT_VALUES: DatabaseFormValues = {
  dialect: 'sqlite',
  connectionString: '',
  ssl: false,
}

function deriveServerValues(
  data: RuntimeDatabaseConfig | undefined
): DatabaseFormValues | null {
  if (!data) return null
  if (!data.saved) return DEFAULT_VALUES
  return {
    dialect: data.saved.dialect,
    connectionString: '',
    ssl: Boolean(data.saved.ssl),
  }
}

export function DatabaseSection() {
  const { t } = useTranslation()

  const configQuery = useQuery<RuntimeDatabaseConfig>({
    queryKey: runtimeDatabaseQueryKeys.all,
    queryFn: async () =>
      (await api.getRuntimeDatabaseConfig()) as RuntimeDatabaseConfig,
    staleTime: 30 * 1000,
  })

  const serverValues = deriveServerValues(configQuery.data)
  const { form, baseline, syncFromServer } =
    useSettingsForm<DatabaseFormValues>({
      schema: databaseSchema,
      defaultValues: DEFAULT_VALUES,
      serverValues,
    })

  const dialect = form.watch('dialect')
  const savedConfig = configQuery.data?.saved
  const isDirty = form.formState.isDirty
  let connectionPlaceholder = './data/target.db'
  if (savedConfig?.hasConnectionString) {
    connectionPlaceholder =
      savedConfig.connectionStringMasked ||
      t('settings.operations.database.fields.connectionSaved')
  } else if (dialect === 'postgres') {
    connectionPlaceholder = 'postgres://user:pass@host:5432/db'
  }

  const testMutation = useTestExternalDatabaseMutation()

  const saveMutation = useMutation({
    mutationFn: async (values: Partial<DatabaseFormValues>) =>
      api.updateRuntimeDatabaseConfig(values),
    onSuccess: (response) => {
      const saved = (response as RuntimeDatabaseConfig).saved
      if (saved) {
        syncFromServer({
          dialect: saved.dialect,
          connectionString: '',
          ssl: Boolean(saved.ssl),
        })
      }
      void configQuery.refetch()
      toast.success(t('settings.operations.database.toast.saved'))
    },
    onError: () =>
      toast.error(t('settings.operations.database.toast.saveFailed')),
  })

  function requireConnection(messageKey: string): string | null {
    const connection = form.getValues('connectionString').trim()
    if (connection) return connection
    form.setError('connectionString', { message: messageKey })
    return null
  }

  function onSave(values: DatabaseFormValues) {
    const changed = collectChangedFields(values, baseline)
    const connection = values.connectionString.trim()
    const requiresConnection =
      !savedConfig?.hasConnectionString || changed.dialect !== undefined
    if (requiresConnection && !connection) {
      requireConnection(
        'settings.operations.database.schema.connectionRequired'
      )
      return
    }
    if (connection) {
      changed.connectionString = connection
    } else {
      delete changed.connectionString
    }
    if (!hasChanges(changed)) {
      toast.info(t('settings.common.noChanges'))
      return
    }
    saveMutation.mutate(changed)
  }

  const testConnection = form.handleSubmit((values) => {
    const connection = requireConnection(
      'settings.operations.database.schema.testConnectionRequired'
    )
    if (!connection) return
    testMutation.mutate({
      values: { ...values, connectionString: connection },
    })
  })

  if (configQuery.isLoading) {
    return <SectionSkeleton />
  }
  if (configQuery.isError || !configQuery.data) {
    return (
      <SectionError
        title={t('settings.operations.database.title')}
        messageKey='settings.common.loadFailed'
        onRetry={() => void configQuery.refetch()}
      />
    )
  }

  const active = configQuery.data.active

  return (
    <SectionCard
      title={t('settings.operations.database.title')}
      description={t('settings.operations.database.description')}
    >
      <div className='space-y-4'>
        {active ? (
          <div className='bg-muted/25 rounded-lg border p-3'>
            <p className='text-muted-foreground text-xs font-medium'>
              {t('settings.operations.database.currentRuntime')}
            </p>
            <code className='text-foreground mt-1 block text-xs break-all'>
              {active.dialect} · {active.connection}
              {active.ssl ? ' · SSL' : ''}
            </code>
          </div>
        ) : null}
        {configQuery.data.restartRequired ? (
          <Notice tone='warning'>
            {t('settings.operations.database.restartRequired')}
          </Notice>
        ) : null}

        <Form {...form}>
          <form
            id={SAVE_FORM_ID}
            onSubmit={form.handleSubmit(onSave)}
            className='space-y-4'
          >
            <DatabaseTargetFormFields
              dialect={dialect}
              dialectLabel='settings.operations.database.fields.dialect'
              connectionLabel='settings.operations.database.fields.connectionString'
              connectionPlaceholder={connectionPlaceholder}
              connectionHint={
                savedConfig?.hasConnectionString
                  ? 'settings.operations.database.fields.connectionSavedHint'
                  : 'settings.operations.database.fields.connectionStringHint'
              }
              sslLabel='settings.operations.database.fields.ssl'
              sslHint='settings.operations.database.fields.sslHint'
            />

            <div className='flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={testMutation.isPending}
                onClick={() => void testConnection()}
              >
                {testMutation.isPending
                  ? t('settings.common.testing')
                  : t('settings.operations.database.testConnection')}
              </Button>
              <SettingsFormActions
                formId={SAVE_FORM_ID}
                isDirty={isDirty}
                isPending={saveMutation.isPending}
                onReset={() => syncFromServer(serverValues ?? DEFAULT_VALUES)}
                saveLabel={t('settings.operations.database.saveAsRuntime')}
              />
            </div>
          </form>
        </Form>
      </div>
      <FormNavigationGuard enabled={isDirty} />
    </SectionCard>
  )
}
