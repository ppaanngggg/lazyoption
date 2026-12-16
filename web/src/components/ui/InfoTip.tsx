import { HelpCircle } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { GLOSSARY, type GlossaryKey } from '../../lib/glossary'
import { computeVerticalTooltipPosition, TOOLTIP_WIDTH, useEscapeOverlay } from './overlayStack'

export interface InfoTipProps {
  term?: GlossaryKey
  title?: string
  description?: string
  className?: string
}

/**
 * Minimalist editorial tooltip rendered via portal so it never clips inside drawers or overflow containers.
 * Supports hover, focus, and click-to-pin (clicking while hovered pins the tooltip open instead of dismissing it).
 */
export function InfoTip({ term, title, description, className = '' }: InfoTipProps) {
  const entry = term ? GLOSSARY[term] : undefined
  const resolvedTitle = title ?? entry?.title ?? ''
  const resolvedDesc = description ?? entry?.description ?? ''

  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const tipRef = useRef<HTMLDivElement | null>(null)

  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const [pinned, setPinned] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number }>({ top: 0, left: 0 })

  const open = pinned || hovered || focused

  const updatePosition = useCallback(() => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const measuredHeight = tipRef.current?.getBoundingClientRect().height || 88
    const next = computeVerticalTooltipPosition(rect, TOOLTIP_WIDTH, measuredHeight)
    setPos({ top: next.top, left: next.left })
  }, [])

  const closeAll = useCallback(() => {
    setPinned(false)
    setHovered(false)
    setFocused(false)
  }, [])

  useEscapeOverlay(open, closeAll)

  useLayoutEffect(() => {
    if (!open) return
    updatePosition()
  }, [open, updatePosition])

  useEffect(() => {
    if (!open) return
    const onScrollOrResize = () => updatePosition()
    window.addEventListener('scroll', onScrollOrResize, true)
    window.addEventListener('resize', onScrollOrResize)
    return () => {
      window.removeEventListener('scroll', onScrollOrResize, true)
      window.removeEventListener('resize', onScrollOrResize)
    }
  }, [open, updatePosition])

  useEffect(() => {
    if (!pinned) return
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node
      if (triggerRef.current?.contains(target) || tipRef.current?.contains(target)) {
        return
      }
      setPinned(false)
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
  }, [pinned])

  if (!resolvedTitle && !resolvedDesc) return null

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        aria-label={resolvedTitle ? `About ${resolvedTitle}` : 'More info'}
        aria-expanded={open}
        onMouseEnter={() => setHovered(true)}
        onMouseLeave={() => setHovered(false)}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onClick={(e) => {
          e.stopPropagation()
          if (pinned) {
            setPinned(false)
            setHovered(false)
          } else {
            setPinned(true)
          }
        }}
        className={`inline-flex items-center justify-center text-(--e-muted) hover:text-(--e-ink) focus:text-(--e-ink) focus:outline-none transition-colors align-middle ${className}`}
      >
        <HelpCircle className="w-3.5 h-3.5" />
      </button>

      {open &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={tipRef}
            role="tooltip"
            style={{
              position: 'fixed',
              top: pos.top,
              left: pos.left,
              width: TOOLTIP_WIDTH,
            }}
            className="z-100 pointer-events-none rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) px-3 py-2.5 text-left"
          >
            {resolvedTitle && (
              <div className="text-xs font-medium text-(--e-ink) leading-snug">{resolvedTitle}</div>
            )}
            {resolvedDesc && (
              <div className="text-xs text-(--e-secondary) leading-relaxed mt-1">
                {resolvedDesc}
              </div>
            )}
          </div>,
          document.body,
        )}
    </>
  )
}
