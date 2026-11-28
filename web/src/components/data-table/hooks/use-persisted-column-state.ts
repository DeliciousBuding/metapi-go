import type {
  ColumnSizingState,
  OnChangeFn,
  VisibilityState,
} from '@tanstack/react-table'
import * as React from 'react'

import { useTableState } from './use-table-state'

const EMPTY_VISIBILITY: VisibilityState = {}
const EMPTY_SIZING: ColumnSizingState = {}

/** Column sizing is written debounced: a resize drag changes it per pointer move. */
const COLUMN_SIZING_PERSIST_DELAY_MS = 250

/**
 * A JSON object read out of localStorage, validated entry by entry.
 *
 * Everything unusable — no key, unreadable storage, invalid JSON, a non-object,
 * an entry `readEntry` rejects — is dropped rather than thrown. These keys are
 * user-editable, and a corrupt column preference must not break the table.
 */
function readStoredRecord<TValue>(
  storageKey: string | undefined,
  readEntry: (value: unknown) => TValue | undefined
): Record<string, TValue> {
  if (!storageKey) return {}

  try {
    const raw = window.localStorage.getItem(storageKey)
    if (!raw) return {}

    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {}
    }

    const record: Record<string, TValue> = {}
    for (const [key, value] of Object.entries(parsed)) {
      const entry = readEntry(value)
      if (entry !== undefined) record[key] = entry
    }
    return record
  } catch {
    return {}
  }
}

function writeStoredRecord(storageKey: string, value: unknown) {
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(value))
  } catch {
    // Private mode and full quotas are ordinary; losing the preference is not
    // worth breaking the table over.
  }
}

/** Stored column visibility: booleans, anything else dropped. */
function readStoredColumnVisibility(
  storageKey: string | undefined
): VisibilityState {
  return readStoredRecord(storageKey, (value) =>
    typeof value === 'boolean' ? value : undefined
  )
}

/**
 * Stored column widths in px: positive finite numbers, anything else dropped.
 * Out-of-range values need no clamping here — TanStack clamps a column's size
 * to its own `minSize`/`maxSize` when it is read back, so a width stored before
 * a column changed cannot escape the bounds it has now.
 */
function readStoredColumnSizing(
  storageKey: string | undefined
): ColumnSizingState {
  return readStoredRecord(storageKey, (value) =>
    typeof value === 'number' && Number.isFinite(value) && value > 0
      ? value
      : undefined
  )
}

type PersistedColumnStateOptions<TValue extends object> = {
  storageKey: string | undefined
  /** Reads and validates what is in storage. Must be a stable reference. */
  read: (storageKey: string | undefined) => TValue
  /** Values the stored ones are merged over. Must be a stable reference. */
  defaults: TValue
  /** Debounce the write; 0 writes on the change itself. */
  debounceMs?: number
}

/**
 * Column state that survives a reload: read once per storage key, written back
 * on change.
 *
 * The read is deliberately *not* per render. Reading and parsing localStorage
 * on every render is what the previous shape did (its memo depended on a
 * destructuring default that was a fresh object each time), and it is pure
 * waste: the stored value cannot change while the component is mounted.
 *
 * A write is skipped once after a re-hydration. When the storage key changes
 * under a mounted hook — the settings pages reuse one table component across
 * sections, each with its own key — the freshly read value is pushed into
 * state, and echoing it straight back to storage would be a no-op at best.
 */
function usePersistedColumnState<TValue extends object>({
  storageKey,
  read,
  defaults,
  debounceMs = 0,
}: PersistedColumnStateOptions<TValue>): [TValue, OnChangeFn<TValue>] {
  const [value, setValue] = useTableState<TValue>(() => ({
    ...defaults,
    ...read(storageKey),
  }))

  const hydratedKeyRef = React.useRef(storageKey)
  const skipNextPersistRef = React.useRef(false)

  React.useEffect(() => {
    if (storageKey === hydratedKeyRef.current) return

    hydratedKeyRef.current = storageKey
    skipNextPersistRef.current = true
    setValue(() => ({ ...defaults, ...read(storageKey) }))
  }, [defaults, read, setValue, storageKey])

  React.useEffect(() => {
    if (!storageKey) return

    if (skipNextPersistRef.current) {
      skipNextPersistRef.current = false
      return
    }

    if (debounceMs <= 0) {
      writeStoredRecord(storageKey, value)
      return
    }

    const timer = window.setTimeout(
      () => writeStoredRecord(storageKey, value),
      debounceMs
    )
    return () => window.clearTimeout(timer)
  }, [debounceMs, storageKey, value])

  return [value, setValue]
}

export function useColumnVisibility(
  storageKey: string | undefined,
  initialVisibility?: VisibilityState
) {
  return usePersistedColumnState<VisibilityState>({
    storageKey,
    read: readStoredColumnVisibility,
    defaults: initialVisibility ?? EMPTY_VISIBILITY,
  })
}

export function useColumnSizing(storageKey: string | undefined) {
  return usePersistedColumnState<ColumnSizingState>({
    storageKey,
    read: readStoredColumnSizing,
    defaults: EMPTY_SIZING,
    debounceMs: COLUMN_SIZING_PERSIST_DELAY_MS,
  })
}
