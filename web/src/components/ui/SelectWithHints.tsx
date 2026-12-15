import { Check, ChevronDown } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { INPUT_CLASS } from './Modal'

export interface SelectOption<T extends string = string> {
  value: T
  label: string
  description?: string
}

interface SelectWithHintsProps<T extends string = string> {
  value: T
  options: readonly SelectOption<T>[]
  onChange: (value: T) => void
  disabled?: boolean
  className?: string
  placeholder?: string
  hoverDelayMs?: number
  ariaLabel?: string
}

interface TooltipState {
  title: string
  description: string
  top: number
  left: number
  transform: string
}

const TIP_WIDTH = 264
const VIEWPORT_MARGIN = 12

/**
 * Minimalist editorial select with hover-delayed floating explanations:
 * - Hovering and pausing on the closed trigger explains the currently selected option.
 * - Hovering and pausing on any item in the open dropdown explains that option without covering the list.
 * Rendered via portal so neither the menu nor the tooltip clips inside drawers or overflow containers.
 */
export function SelectWithHints<T extends string = string>({
  value,
  options,
  onChange,
  disabled = false,
  className = '',
  placeholder = 'Select...',
  hoverDelayMs = 260,
  ariaLabel,
}: SelectWithHintsProps<T>) {
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const menuRef = useRef<HTMLDivElement | null>(null)
  const hoverTimerRef = useRef<number | null>(null)

  const [open, setOpen] = useState(false)
  const [activeIndex, setActiveIndex] = useState(-1)
  const [menuPos, setMenuPos] = useState<{
    top: number
    left: number
    width: number
    openUp: boolean
  }>({
    top: 0,
    left: 0,
    width: 0,
    openUp: false,
  })
  const [tooltip, setTooltip] = useState<TooltipState | null>(null)

  const selectedOption = options.find((o) => o.value === value)

  const clearHoverTimer = useCallback(() => {
    if (hoverTimerRef.current !== null) {
      window.clearTimeout(hoverTimerRef.current)
      hoverTimerRef.current = null
    }
  }, [])

  const hideTooltip = useCallback(() => {
    clearHoverTimer()
    setTooltip(null)
  }, [clearHoverTimer])

  const updateMenuPosition = useCallback(() => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const estimatedMenuHeight = Math.min(options.length * 36 + 8, 256)
    const spaceBelow = window.innerHeight - rect.bottom - VIEWPORT_MARGIN
    const spaceAbove = rect.top - VIEWPORT_MARGIN
    const openUp = spaceBelow < estimatedMenuHeight && spaceAbove > spaceBelow

    const width = Math.max(rect.width, 140)
    let left = rect.left
    if (left + width > window.innerWidth - VIEWPORT_MARGIN) {
      left = Math.max(VIEWPORT_MARGIN, window.innerWidth - VIEWPORT_MARGIN - width)
    }

    setMenuPos({
      top: openUp ? rect.top - 4 : rect.bottom + 4,
      left,
      width,
      openUp,
    })
  }, [options.length])

  const scheduleTriggerTooltip = useCallback(() => {
    if (open) return
    if (!selectedOption?.description) return
    clearHoverTimer()
    hoverTimerRef.current = window.setTimeout(() => {
      const el = triggerRef.current
      if (!el) return
      const rect = el.getBoundingClientRect()
      const placeAbove = rect.top > 110
      let left = rect.left + rect.width / 2 - TIP_WIDTH / 2
      if (left < VIEWPORT_MARGIN) left = VIEWPORT_MARGIN
      if (left + TIP_WIDTH > window.innerWidth - VIEWPORT_MARGIN) {
        left = Math.max(VIEWPORT_MARGIN, window.innerWidth - VIEWPORT_MARGIN - TIP_WIDTH)
      }
      setTooltip({
        title: selectedOption.label,
        description: selectedOption.description ?? '',
        top: placeAbove ? rect.top - 8 : rect.bottom + 8,
        left,
        transform: placeAbove ? 'translateY(-100%)' : 'none',
      })
    }, hoverDelayMs)
  }, [clearHoverTimer, hoverDelayMs, open, selectedOption])

  const scheduleOptionTooltip = useCallback(
    (opt: SelectOption<T>, optionEl: HTMLElement) => {
      if (!opt.description) {
        hideTooltip()
        return
      }
      clearHoverTimer()
      hoverTimerRef.current = window.setTimeout(() => {
        const optRect = optionEl.getBoundingClientRect()
        const menuRect = menuRef.current?.getBoundingClientRect() ?? optRect
        const gap = 8

        const spaceLeft = menuRect.left - VIEWPORT_MARGIN
        const spaceRight = window.innerWidth - menuRect.right - VIEWPORT_MARGIN

        let left: number
        let top = Math.min(Math.max(optRect.top, VIEWPORT_MARGIN), window.innerHeight - 108)
        let transform = 'none'

        if (spaceLeft >= TIP_WIDTH + gap) {
          left = menuRect.left - TIP_WIDTH - gap
        } else if (spaceRight >= TIP_WIDTH + gap) {
          left = menuRect.right + gap
        } else {
          left = Math.min(
            Math.max(menuRect.left, VIEWPORT_MARGIN),
            window.innerWidth - TIP_WIDTH - VIEWPORT_MARGIN,
          )
          const placeAbove = menuRect.top > 110
          top = placeAbove ? menuRect.top - gap : menuRect.bottom + gap
          transform = placeAbove ? 'translateY(-100%)' : 'none'
        }

        setTooltip({
          title: opt.label,
          description: opt.description ?? '',
          top,
          left,
          transform,
        })
      }, hoverDelayMs)
    },
    [clearHoverTimer, hideTooltip, hoverDelayMs],
  )

  const closeMenu = useCallback(() => {
    setOpen(false)
    setActiveIndex(-1)
    hideTooltip()
  }, [hideTooltip])

  const openMenu = useCallback(() => {
    if (disabled) return
    hideTooltip()
    updateMenuPosition()
    const idx = options.findIndex((o) => o.value === value)
    setActiveIndex(Math.max(idx, 0))
    setOpen(true)
  }, [disabled, hideTooltip, options, updateMenuPosition, value])

  useEffect(() => {
    return () => {
      clearHoverTimer()
    }
  }, [clearHoverTimer])

  useEffect(() => {
    if (!open) return
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return
      }
      closeMenu()
    }
    const onScrollOrResize = (e: Event) => {
      if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) {
        return
      }
      updateMenuPosition()
      hideTooltip()
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        closeMenu()
        triggerRef.current?.focus()
      } else if (e.key === 'ArrowDown') {
        e.preventDefault()
        setActiveIndex((prev) => (prev + 1) % options.length)
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        setActiveIndex((prev) => (prev - 1 + options.length) % options.length)
      } else if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault()
        if (activeIndex >= 0 && activeIndex < options.length) {
          onChange(options[activeIndex].value)
          closeMenu()
          triggerRef.current?.focus()
        }
      }
    }

    document.addEventListener('mousedown', onPointerDown)
    window.addEventListener('scroll', onScrollOrResize, true)
    window.addEventListener('resize', onScrollOrResize)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      window.removeEventListener('scroll', onScrollOrResize, true)
      window.removeEventListener('resize', onScrollOrResize)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [activeIndex, closeMenu, hideTooltip, onChange, open, options, updateMenuPosition])

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-disabled={disabled}
        aria-label={ariaLabel}
        tabIndex={disabled ? -1 : 0}
        onMouseEnter={scheduleTriggerTooltip}
        onMouseLeave={hideTooltip}
        onClick={() => {
          if (disabled) return
          if (open) closeMenu()
          else openMenu()
        }}
        onBlur={() => {
          if (!open) hideTooltip()
        }}
        className={`${INPUT_CLASS} flex items-center justify-between gap-2 text-left ${
          disabled ? 'cursor-default opacity-75' : 'cursor-pointer'
        } ${className}`}
      >
        <span className="truncate">{selectedOption?.label ?? placeholder}</span>
        <ChevronDown
          className={`w-4 h-4 shrink-0 text-(--e-muted) transition-transform ${open ? 'rotate-180' : ''}`}
        />
      </button>

      {open &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={menuRef}
            role="listbox"
            style={{
              position: 'fixed',
              top: menuPos.top,
              left: menuPos.left,
              width: menuPos.width,
              transform: menuPos.openUp ? 'translateY(-100%)' : 'none',
            }}
            onMouseLeave={hideTooltip}
            className="z-[90] max-h-64 overflow-y-auto rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) py-1"
          >
            {options.map((opt, idx) => {
              const isSelected = opt.value === value
              const isActive = idx === activeIndex
              return (
                <button
                  key={opt.value}
                  type="button"
                  role="option"
                  aria-selected={isSelected}
                  onMouseEnter={(e) => {
                    setActiveIndex(idx)
                    scheduleOptionTooltip(opt, e.currentTarget)
                  }}
                  onMouseLeave={hideTooltip}
                  onClick={() => {
                    onChange(opt.value)
                    closeMenu()
                  }}
                  className={`w-full px-3 py-1.5 text-left text-sm flex items-center justify-between gap-2 transition-colors ${
                    isActive
                      ? 'bg-(--e-row-active) text-(--e-ink)'
                      : 'text-(--e-secondary) hover:bg-(--e-row-active) hover:text-(--e-ink)'
                  } ${isSelected ? 'font-medium text-(--e-ink)' : ''}`}
                >
                  <span className="truncate">{opt.label}</span>
                  {isSelected && <Check className="w-3.5 h-3.5 shrink-0 text-(--e-ink)" />}
                </button>
              )
            })}
          </div>,
          document.body,
        )}

      {tooltip &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            role="tooltip"
            style={{
              position: 'fixed',
              top: tooltip.top,
              left: tooltip.left,
              width: TIP_WIDTH,
              transform: tooltip.transform,
            }}
            className="z-[110] pointer-events-none rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) px-3 py-2.5 text-left"
          >
            <div className="text-xs font-medium text-(--e-ink) leading-snug">{tooltip.title}</div>
            <div className="text-xs text-(--e-secondary) leading-relaxed mt-1">
              {tooltip.description}
            </div>
          </div>,
          document.body,
        )}
    </>
  )
}
