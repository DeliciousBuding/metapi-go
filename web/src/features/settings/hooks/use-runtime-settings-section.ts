// metapi-go/features/settings/hooks — shared hook for runtime-settings sections.
//
// Consolidates the query + memoized server-value derivation + dirty-diff submit
// + reset loop shared across sections backed by GET/PUT /api/settings/runtime.
// Caching `deriveServerValues(data)` by `data` reference avoids reconstructing
// `serverValues` and re-running `JSON.stringify` inside `useSettingsForm` on
// unrelated re-renders (keystrokes, dialog toggles, sibling mutations).

import { useMemo } from 'react'
import type { DefaultValues, FieldValues, UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import type { RuntimeSettingsPayload } from '@/lib/api'
import { toast } from '@/lib/toast'

import { collectChangedFields, hasChanges } from '../lib/collect-changed-fields'
import {
  useRuntimeSettings,
  useUpdateRuntimeSettings,
  type RuntimeSettings,
} from '../lib/runtime-settings'
import { useSettingsForm } from './use-settings-form'

export type UseRuntimeSettingsSectionOptions<TValues extends FieldValues> = {
  schema: z.ZodType<TValues, FieldValues>
  defaultValues: DefaultValues<TValues>
  deriveServerValues: (data: RuntimeSettings | undefined) => TValues | null
  /**
   * Transform the changed form fields into the wire payload for
   * PUT /api/settings/runtime. Return `null` to short-circuit as "no changes".
   * Omit when changed fields already match the runtime-settings payload keys.
   */
  toPayload?: (
    changed: Partial<TValues>,
    baseline: TValues | null,
    values: TValues
  ) => Partial<RuntimeSettingsPayload> | null
  toastKeys: {
    saved: string
    saveFailed: string
  }
  /** Optional side effect run after a successful save (e.g. queue route rebuild). */
  onSaved?: () => void
}

export type RuntimeSettingsSectionController<TValues extends FieldValues> = {
  data: RuntimeSettings | undefined
  isLoading: boolean
  isError: boolean
  refetch: () => Promise<unknown>
  form: UseFormReturn<TValues, unknown, TValues>
  isDirty: boolean
  isPending: boolean
  onSubmit: (values: TValues) => void
  onReset: () => void
}

export function useRuntimeSettingsSection<TValues extends FieldValues>({
  schema,
  defaultValues,
  deriveServerValues,
  toPayload,
  toastKeys,
  onSaved,
}: UseRuntimeSettingsSectionOptions<TValues>): RuntimeSettingsSectionController<TValues> {
  const { t } = useTranslation()
  const { data, isLoading, isError, refetch } = useRuntimeSettings()
  const updateMutation = useUpdateRuntimeSettings()

  const serverValues = useMemo(
    () => deriveServerValues(data),
    [data, deriveServerValues]
  )

  const { form, baseline, syncFromServer } = useSettingsForm<TValues>({
    schema,
    defaultValues,
    serverValues,
  })

  function onSubmit(values: TValues) {
    const changed = collectChangedFields(values, baseline)
    if (!hasChanges(changed)) {
      toast.info(t('settings.common.noChanges'))
      return
    }
    const payload = toPayload
      ? toPayload(changed, baseline, values)
      : (changed as Partial<RuntimeSettingsPayload>)
    if (!payload) {
      toast.info(t('settings.common.noChanges'))
      return
    }
    updateMutation.mutate(payload, {
      onSuccess: () => {
        onSaved?.()
        toast.success(t(toastKeys.saved))
      },
      onError: () => toast.error(t(toastKeys.saveFailed)),
    })
  }

  function onReset() {
    syncFromServer(serverValues ?? (defaultValues as TValues))
  }

  return {
    data,
    isLoading,
    isError,
    refetch,
    form,
    isDirty: form.formState.isDirty,
    isPending: updateMutation.isPending,
    onSubmit,
    onReset,
  }
}
