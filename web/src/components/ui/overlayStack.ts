import { useEffect, useRef } from 'react'

export type EscapeHandler = () => unknown

interface OverlayEntry {
  id: number
  /**
   * Called when Escape is pressed and this entry is at the top of the stack.
   * Return `false` to explicitly keep the overlay open (e.g., while submitting)
   * without allowing Escape to fall through to lower overlays.
   */
  onEscape: EscapeHandler
}

const stack: OverlayEntry[] = []
let nextId = 1
let listenerAttached = false

function handleGlobalKeyDown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || stack.length === 0) return
  const top = stack[stack.length - 1]
  e.preventDefault()
  e.stopPropagation()
  top.onEscape()
}

function attachListenerIfNeeded() {
  if (listenerAttached || typeof window === 'undefined') return
  window.addEventListener('keydown', handleGlobalKeyDown, true)
  listenerAttached = true
}

function detachListenerIfEmpty() {
  if (!listenerAttached || stack.length > 0 || typeof window === 'undefined') return
  window.removeEventListener('keydown', handleGlobalKeyDown, true)
  listenerAttached = false
}

/**
 * Push a dismissible overlay onto the global LIFO Escape stack.
 * Returns an unregister function.
 */
export function registerOverlay(onEscape: EscapeHandler): () => void {
  const id = nextId++
  stack.push({ id, onEscape })
  attachListenerIfNeeded()

  return () => {
    const idx = stack.findIndex((entry) => entry.id === id)
    if (idx !== -1) {
      stack.splice(idx, 1)
    }
    detachListenerIfEmpty()
  }
}

/**
 * React hook that registers an active overlay on the LIFO Escape stack.
 * Uses a ref for `onEscape` so callback identity changes do not reorder the stack.
 */
export function useEscapeOverlay(active: boolean, onEscape: EscapeHandler) {
  const callbackRef = useRef(onEscape)
  callbackRef.current = onEscape

  useEffect(() => {
    if (!active) return
    return registerOverlay(() => callbackRef.current())
  }, [active])
}

// ---------------------------------------------------------------------------
// Ref-counted body scroll lock (safe for nested modals/drawers)
// ---------------------------------------------------------------------------

let scrollLockCount = 0
let savedBodyOverflow: string | null = null

export function lockBodyScroll(): () => void {
  if (typeof document === 'undefined') return () => {}
  if (scrollLockCount === 0) {
    savedBodyOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
  }
  scrollLockCount += 1

  let released = false
  return () => {
    if (released) return
    released = true
    scrollLockCount = Math.max(0, scrollLockCount - 1)
    if (scrollLockCount === 0) {
      document.body.style.overflow = savedBodyOverflow ?? ''
      savedBodyOverflow = null
    }
  }
}

export function useBodyScrollLock(locked: boolean) {
  useEffect(() => {
    if (!locked) return
    return lockBodyScroll()
  }, [locked])
}

// ---------------------------------------------------------------------------
// Shared portal tooltip positioning helpers
// ---------------------------------------------------------------------------

export const TOOLTIP_WIDTH = 264
export const TOOLTIP_MARGIN = 12
export const TOOLTIP_GAP = 8

export interface PortalTooltipPosition {
  top: number
  left: number
  placement: 'top' | 'bottom' | 'left' | 'right'
}

/**
 * Computes clamped fixed coordinates for a tooltip anchored above or below a trigger rect.
 * Uses the measured tooltip height when available, falling back to a conservative estimate.
 */
export function computeVerticalTooltipPosition(
  anchor: DOMRect,
  tipWidth = TOOLTIP_WIDTH,
  tipHeight = 88,
  margin = TOOLTIP_MARGIN,
  gap = TOOLTIP_GAP,
): PortalTooltipPosition {
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1024
  const vh = typeof window !== 'undefined' ? window.innerHeight : 768

  const spaceAbove = anchor.top - margin - gap
  const spaceBelow = vh - anchor.bottom - margin - gap

  const placement: 'top' | 'bottom' =
    spaceAbove >= tipHeight || spaceAbove >= spaceBelow ? 'top' : 'bottom'

  let left = anchor.left + anchor.width / 2 - tipWidth / 2
  left = Math.min(Math.max(left, margin), Math.max(margin, vw - margin - tipWidth))

  let top = placement === 'top' ? anchor.top - gap - tipHeight : anchor.bottom + gap
  top = Math.min(Math.max(top, margin), Math.max(margin, vh - margin - tipHeight))

  return { top, left, placement }
}

/**
 * Computes clamped fixed coordinates for a tooltip anchored to the left or right of a menu rect,
 * falling back to above/below when horizontal space is insufficient.
 */
export function computeSideTooltipPosition(
  itemRect: DOMRect,
  containerRect: DOMRect,
  tipWidth = TOOLTIP_WIDTH,
  tipHeight = 88,
  margin = TOOLTIP_MARGIN,
  gap = TOOLTIP_GAP,
): PortalTooltipPosition {
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1024
  const vh = typeof window !== 'undefined' ? window.innerHeight : 768

  const spaceLeft = containerRect.left - margin
  const spaceRight = vw - containerRect.right - margin

  if (spaceLeft >= tipWidth + gap) {
    const top = Math.min(Math.max(itemRect.top, margin), Math.max(margin, vh - margin - tipHeight))
    return { top, left: containerRect.left - tipWidth - gap, placement: 'left' }
  }

  if (spaceRight >= tipWidth + gap) {
    const top = Math.min(Math.max(itemRect.top, margin), Math.max(margin, vh - margin - tipHeight))
    return { top, left: containerRect.right + gap, placement: 'right' }
  }

  return computeVerticalTooltipPosition(containerRect, tipWidth, tipHeight, margin, gap)
}
