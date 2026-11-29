// metapi-go/features/settings/hooks — unified settings form hook.
//
// The interaction every settings section shares: a server baseline that is
// refreshed only when the server payload actually changes (so a background
// refetch cannot discard what the user is typing), dirty-only diffing on submit
// (so an untouched field is never written back), and a reset that restores the
// last server state rather than the form's initial one. Sections opt in by
// passing a `serverValues` snapshot derived from GET /api/settings/runtime.

import { zodResolver } from '@hookform/resolvers/zod'
import { useCallback, useEffect, useRef } from 'react'
import {
  useForm,
  type DefaultValues,
  type FieldValues,
  type UseFormReturn,
} from 'react-hook-form'
import type { z } from 'zod'

export type UseSettingsFormOptions<TValues extends FieldValues> = {
  schema: z.ZodType<TValues, FieldValues>
  defaultValues: DefaultValues<TValues>
  /** Server-derived form values; the form resets (and baseline refreshes) only when this changes. */
  serverValues?: TValues | null
}

export type SettingsFormController<TValues extends FieldValues> = {
  form: UseFormReturn<TValues, unknown, TValues>
  /** Last server snapshot used for dirty diffing on submit. */
  baseline: TValues | null
  /** Force-reset form + baseline to a server snapshot. */
  syncFromServer: (values: TValues) => void
}

export function useSettingsForm<TValues extends FieldValues>({
  schema,
  defaultValues,
  serverValues,
}: UseSettingsFormOptions<TValues>): SettingsFormController<TValues> {
  const form = useForm<TValues>({
    resolver: zodResolver(schema) as never,
    defaultValues,
  })
  const baselineRef = useRef<TValues | null>(null)
  const lastSyncKeyRef = useRef<string>('')
  const lastServerValuesRef = useRef<TValues | null | undefined>(undefined)

  const syncFromServer = useCallback(
    (values: TValues) => {
      baselineRef.current = structuredClone(values)
      form.reset(values)
    },
    [form]
  )

  useEffect(() => {
    if (!serverValues || Object.is(serverValues, lastServerValuesRef.current)) {
      return
    }
    lastServerValuesRef.current = serverValues
    const key = JSON.stringify(serverValues)
    // Skip refetches that return the same server snapshot — the user may be
    // mid-edit and we must not clobber their input.
    if (key === lastSyncKeyRef.current) {
      return
    }
    lastSyncKeyRef.current = key
    syncFromServer(serverValues)
  }, [serverValues, syncFromServer])

  return {
    form,
    baseline: baselineRef.current,
    syncFromServer,
  }
}
