import type { OnChangeFn, Updater } from '@tanstack/react-table'
import * as React from 'react'

/**
 * Shallow structural equality (one level, reference-equal leaves) over plain
 * objects and arrays.
 *
 * A no-op table update must keep the previous reference: TanStack's
 * `resetPageIndex` emits `{ ...old, pageIndex }` even when the page index is
 * unchanged, and re-rendering on that fresh object is what re-fuels the
 * auto-reset microtask loop described on `EMPTY_COLUMN_FILTERS`. Returning the
 * same reference lets React's eager state bail-out skip the render entirely.
 */
function isShallowEqual<TValue>(a: TValue, b: TValue): boolean {
  if (Object.is(a, b)) {
    return true
  }
  if (
    typeof a !== 'object' ||
    a === null ||
    typeof b !== 'object' ||
    b === null
  ) {
    return false
  }
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) {
      return false
    }
    return a.every((item, index) => Object.is(item, b[index]))
  }
  const aKeys = Object.keys(a)
  const bKeys = Object.keys(b)
  if (aKeys.length !== bKeys.length) {
    return false
  }
  const aRecord = a as Record<string, unknown>
  const bRecord = b as Record<string, unknown>
  return aKeys.every((key) => Object.is(aRecord[key], bRecord[key]))
}

function resolveUpdater<TValue>(
  updater: Updater<TValue>,
  previous: TValue
): TValue {
  return typeof updater === 'function'
    ? (updater as (old: TValue) => TValue)(previous)
    : updater
}

/** State the table owns alone, with the no-op bail-out above. */
export function useTableState<TValue>(
  initialValue: TValue | (() => TValue)
): [TValue, OnChangeFn<TValue>] {
  const [value, setValue] = React.useState<TValue>(initialValue)

  const onChange = React.useCallback<OnChangeFn<TValue>>((updater) => {
    setValue((previous) => {
      const next = resolveUpdater(updater, previous)
      return isShallowEqual(next, previous) ? previous : next
    })
  }, [])

  return [value, onChange]
}
