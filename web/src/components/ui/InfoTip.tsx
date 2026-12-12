import { HelpCircle } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { GLOSSARY, type GlossaryKey } from '../../lib/glossary'

interface InfoTipProps {
  term?: GlossaryKey
  title?: string
  description?: string
  className?: string
}

/**
 * Minimalist editorial tooltip rendered via portal so it never clips inside drawers or overflow containers.
 * Supports hover, click, and keyboard focus.
 */
export function InfoTip({ term, title, description, className = '' }: InfoTipProps) {
  const entry = term ? GLOSSARY[term] : undefined
  const resolvedTitle = title ?? entry?.title ?? ''
  const resolvedDesc = description ?? entry?.description ?? ''

  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number; placement: 'top' | 'bottom' }>({
    top: 0,
    left: 0,
    placement: 'top',
  })

  const updatePosition = useCallback(() => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const tipWidth = 264
    const margin = 12
    const spaceAbove = rect.top
    const placement: 'top' | 'bottom' = spaceAbove > 110 ? 'top' : 'bottom'

    let left = rect.left + rect.width / 2 - tipWidth / 2
    if (left < margin) left = margin
    if (left + tipWidth > window.innerWidth - margin) {
      left = Math.max(margin, window.innerWidth - margin - tipWidth)
    }

    const top = placement === 'top' ? rect.top - 8 : rect.bottom + 8
    setPos({ top, left, placement })
  }, [])

  const show = useCallback(() => {
    updatePosition()
    setOpen(true)
  }, [updatePosition])

  const hide = useCallback(() => {
    setOpen(false)
  }, [])

  useEffect(() => {
    if (!open) return
    const onScrollOrResize = () => updatePosition()
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    window.addEventListener('scroll', onScrollOrResize, true)
    window.addEventListener('resize', onScrollOrResize)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('scroll', onScrollOrResize, true)
      window.removeEventListener('resize', onScrollOrResize)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [open, updatePosition])

  if (!resolvedTitle && !resolvedDesc) return null

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        aria-label={resolvedTitle ? `About ${resolvedTitle}` : 'More info'}
        onMouseEnter={show}
        onMouseLeave={hide}
        onFocus={show}
        onBlur={hide}
        onClick={(e) => {
          e.stopPropagation()
          if (open) hide()
          else show()
        }}
        className={`inline-flex items-center justify-center text-(--e-muted) hover:text-(--e-ink) focus:text-(--e-ink) focus:outline-none transition-colors align-middle ${className}`}
      >
        <HelpCircle className="w-3.5 h-3.5" />
      </button>

      {open &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="tooltip"
            style={{
              position: 'fixed',
              top: pos.top,
              left: pos.left,
              width: 264,
              transform: pos.placement === 'top' ? 'translateY(-100%)' : 'none',
            }}
            className="z-[100] pointer-events-none rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) px-3 py-2.5 text-left"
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
