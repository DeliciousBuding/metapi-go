import type { KeyboardEvent, MouseEvent } from 'react'

const INTERACTIVE_TARGET_SELECTOR =
  'button, a, [role="menuitem"], input, select, textarea, [contenteditable="true"]'

export function isInteractiveRowTarget(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    target.closest(INTERACTIVE_TARGET_SELECTOR) !== null
  )
}

/**
 * Guard row click activation so dragging to select text (model name,
 * timestamp, request ID) or clicking nested controls never opens the detail
 * sheet accidentally.
 */
export function handleProxyLogRowClick(
  event: MouseEvent<HTMLElement>,
  onActivate: () => void
) {
  if (isInteractiveRowTarget(event.target)) return
  if (window.getSelection()?.toString()) return
  onActivate()
}

export function handleProxyLogRowKeyDown(
  event: KeyboardEvent<HTMLElement>,
  onActivate: () => void
) {
  if (event.key !== 'Enter' && event.key !== ' ') return
  if (isInteractiveRowTarget(event.target)) return

  event.preventDefault()
  onActivate()
}
