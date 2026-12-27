import { useEffect, useRef } from 'react'

// The sheet has no Base UI trigger when opened from a URL or restored by
// Back. Resolve the current row on close, after any j/k navigation or refresh.
export function useDetailReturnFocus(triggerId: string, onClose: () => void) {
  const target = useRef<string | null>(null)
  return {
    onOpenChange(open: boolean) {
      if (open) return
      target.current = triggerId
      onClose()
    },
    finalFocus() {
      // The table can replace its row during the closing transition.
      const button = target.current
        ? document.getElementById(target.current)
        : null
      target.current = null
      if (!button) return null
      // The router resets the scrollable mobile pane on search changes.
      // Base UI restores keyboard focus with preventScroll.
      const rect = button.getBoundingClientRect()
      if (rect.top < 0 || rect.bottom > window.innerHeight) {
        button.scrollIntoView?.({ block: 'center', inline: 'nearest' })
      }
      return button
    },
  }
}

export type DetailNavBounds = {
  hasPrev: boolean
  hasNext: boolean
  prevIndex: number | null
  nextIndex: number | null
}

/**
 * Compute prev/next indices for a detail sheet navigating a list of `length`
 * items at `currentIndex`. Guarantees returned indices stay strictly within
 * `[0, length - 1]` and returns `null` / `false` whenever the list is empty or
 * `currentIndex` is out of range.
 */
export function resolveDetailNavigation(
  currentIndex: number,
  length: number
): DetailNavBounds {
  if (
    !Number.isInteger(length) ||
    length <= 0 ||
    !Number.isInteger(currentIndex) ||
    currentIndex < 0 ||
    currentIndex >= length
  ) {
    return { hasPrev: false, hasNext: false, prevIndex: null, nextIndex: null }
  }
  const hasPrev = currentIndex > 0
  const hasNext = currentIndex < length - 1
  return {
    hasPrev,
    hasNext,
    prevIndex: hasPrev ? currentIndex - 1 : null,
    nextIndex: hasNext ? currentIndex + 1 : null,
  }
}

export function isEditableKeyboardTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target.isContentEditable) return true
  const role = target.getAttribute('role')
  if (
    role === 'combobox' ||
    role === 'listbox' ||
    role === 'slider' ||
    role === 'textbox'
  ) {
    return true
  }
  return false
}

export function useDetailSheetKeyboardNav(options: {
  open: boolean
  hasPrev?: boolean
  hasNext?: boolean
  onPrev?: () => void
  onNext?: () => void
}) {
  const { open, hasPrev, hasNext, onPrev, onNext } = options

  useEffect(() => {
    if (!open || (!onPrev && !onNext)) return

    function handleKeyDown(event: KeyboardEvent) {
      if (
        event.metaKey ||
        event.ctrlKey ||
        event.altKey ||
        event.shiftKey ||
        event.isComposing ||
        event.keyCode === 229
      ) {
        return
      }
      if (isEditableKeyboardTarget(event.target)) return
      if ((event.key === 'ArrowUp' || event.key === 'k') && hasPrev && onPrev) {
        event.preventDefault()
        onPrev()
      } else if (
        (event.key === 'ArrowDown' || event.key === 'j') &&
        hasNext &&
        onNext
      ) {
        event.preventDefault()
        onNext()
      }
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => {
      window.removeEventListener('keydown', handleKeyDown)
    }
  }, [open, hasPrev, hasNext, onPrev, onNext])
}
