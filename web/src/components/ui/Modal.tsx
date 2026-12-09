import { useEffect, type ReactNode } from 'react'
import { X } from 'lucide-react'

export const INPUT_CLASS =
  'mt-1.5 w-full rounded-[var(--r-sm)] bg-[var(--e-canvas)] border border-[var(--e-hairline)] px-3 py-2 text-xs text-[var(--e-ink)] placeholder:text-[var(--e-muted)] focus:outline-none focus:border-[var(--e-hairline-strong)]'

interface ModalProps {
  title: string
  subtitle?: string
  maxWidthClass?: string
  onClose: () => void
  children: ReactNode
}

export function Modal({
  title,
  subtitle,
  maxWidthClass = 'max-w-2xl',
  onClose,
  children,
}: ModalProps) {
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [onClose])

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/55"
      onClick={onClose}
    >
      <div
        className={`w-full ${maxWidthClass} max-h-[90vh] flex flex-col rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-6 py-4 border-b border-[var(--e-hairline)] flex items-start justify-between gap-4 shrink-0">
          <div>
            <h2 className="font-serif-editorial text-xl font-normal tracking-tight text-[var(--e-ink)]">
              {title}
            </h2>
            {subtitle && <p className="text-xs text-[var(--e-secondary)] mt-1">{subtitle}</p>}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors shrink-0"
            title="Close"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {children}
      </div>
    </div>
  )
}
