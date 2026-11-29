// metapi-go/features/settings/sections/operations/components — shared
// runtime-database types, query key, and external-connection test hook used by
// both the runtime-config section and the migration section. Living in its own
// module avoids a component import cycle (database-section ↔ database-migration-section).

import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { useReauthReplay } from '@/components/common/reauth-provider'
import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

export type RuntimeDatabaseConfig = {
  active?: { dialect: string; connection: string; ssl?: boolean }
  saved?: {
    dialect: 'sqlite' | 'postgres'
    connectionStringMasked?: string
    hasConnectionString?: boolean
    ssl?: boolean
  }
  restartRequired?: boolean
}

export const runtimeDatabaseQueryKeys = {
  all: ['runtime-database-config'] as const,
}

export type ExternalDatabaseConnectionInput = {
  dialect: 'sqlite' | 'postgres'
  connectionString: string
  ssl: boolean
}

/** Test an external SQLite/PostgreSQL DSN with transparent master-token reauth replay. */
export function useTestExternalDatabaseMutation() {
  const { t } = useTranslation()
  const handleReauth = useReauthReplay()

  const mutation = useMutation({
    mutationFn: async (input: {
      values: ExternalDatabaseConnectionInput
      confirmToken?: string
    }) => {
      const data = {
        dialect: input.values.dialect,
        connectionString: input.values.connectionString.trim(),
        ssl: input.values.ssl,
      }
      return input.confirmToken
        ? api.testExternalDatabaseConnection(data, input.confirmToken)
        : api.testExternalDatabaseConnection(data)
    },
    onSuccess: () =>
      toast.success(t('settings.operations.database.toast.testOk')),
    onError: (error, input) => {
      if (
        handleReauth(
          error,
          t('reauth.operations.databaseTest'),
          (confirmToken) =>
            mutation.mutateAsync({
              values: input.values,
              confirmToken,
            })
        )
      ) {
        return
      }
      toast.error(t('settings.operations.database.toast.testFailed'))
    },
  })

  return mutation
}
