import type { UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'

import { DatabaseTargetFormFields } from './database-target-fields'
import type { MigrationFormValues } from './use-database-migration-form'

export function DatabaseMigrationForm({
  form,
  busy,
  testing,
  migrating,
  onTestConnection,
  onStartMigration,
}: {
  form: UseFormReturn<MigrationFormValues>
  busy: boolean
  testing: boolean
  migrating: boolean
  onTestConnection: () => void
  onStartMigration: () => void
}) {
  const { t } = useTranslation()
  const dialect = form.watch('dialect')
  return (
    <Form {...form}>
      <form className='space-y-4'>
        <DatabaseTargetFormFields
          dialect={dialect}
          disabled={busy}
          dialectLabel='settings.operations.database.migration.fields.dialect'
          connectionLabel='settings.operations.database.migration.fields.connectionString'
          connectionPlaceholder={
            dialect === 'postgres'
              ? 'postgres://user@host:5432/db'
              : './data/target.db'
          }
          connectionHint='settings.operations.database.migration.fields.connectionStringHint'
          sslLabel='settings.operations.database.migration.fields.ssl'
          sslHint='settings.operations.database.migration.fields.sslHint'
        />
        <FormField
          control={form.control}
          name='overwrite'
          render={({ field }) => (
            <FormItem className='flex flex-row items-start gap-3 rounded-lg border p-3'>
              <FormControl>
                <Checkbox
                  checked={field.value}
                  disabled={busy}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
              <div className='space-y-1'>
                <FormLabel className='cursor-pointer'>
                  {t('settings.operations.database.migration.fields.overwrite')}
                </FormLabel>
                <FormDescription>
                  {t(
                    'settings.operations.database.migration.fields.overwriteHint'
                  )}
                </FormDescription>
              </div>
            </FormItem>
          )}
        />

        <div className='flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between'>
          <div className='flex flex-wrap gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={busy}
              onClick={onTestConnection}
            >
              {testing
                ? t('settings.common.testing')
                : t('settings.operations.database.migration.testConnection')}
            </Button>
            <Button
              type='button'
              variant='destructive'
              size='sm'
              disabled={busy}
              onClick={onStartMigration}
            >
              {migrating
                ? t('settings.operations.database.migration.migrating')
                : t('settings.operations.database.migration.startMigration')}
            </Button>
          </div>
        </div>
      </form>
    </Form>
  )
}
