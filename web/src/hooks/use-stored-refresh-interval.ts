import { useCallback, useState } from 'react'

export type RefreshInterval = number | false

// Only persistence is shared. The owning view chooses its key and default.
export function useStoredRefreshInterval(
  key: string,
  defaultInterval: RefreshInterval
) {
  const [intervalMs, setInterval] = useState<RefreshInterval>(() => {
    if (typeof window === 'undefined') return defaultInterval
    try {
      const raw = window.localStorage.getItem(key)
      if (raw === 'false') return false
      const value = Number(raw)
      return Number.isFinite(value) && value > 0 ? value : defaultInterval
    } catch {
      return defaultInterval
    }
  })

  const setIntervalMs = useCallback(
    (value: RefreshInterval) => {
      setInterval(value)
      if (typeof window === 'undefined') return
      try {
        window.localStorage.setItem(key, String(value))
      } catch {
        // The active view still keeps the new preference in memory.
      }
    },
    [key]
  )

  return { intervalMs, setIntervalMs }
}
