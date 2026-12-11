import { X } from 'lucide-react'
import { type ReactNode, useEffect } from 'react'

export const INPUT_CLASS =
  'mt-1.5 w-full rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-3 py-2 text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)'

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
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <button
        type="button"
        aria-label="Close modal"
        className="fixed inset-0 bg-black/55 cursor-default"
        onClick={onClose}
      />
      <div
        role="dialog"
        aria-modal="true"
        className={`relative z-10 w-full ${maxWidthClass} max-h-[90vh] flex flex-col rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden`}
      >
        <div className="px-6 py-4 border-b border-(--e-hairline) flex items-start justify-between gap-4 shrink-0">
          <div>
            <h2 className="font-serif-editorial text-2xl font-normal tracking-tight text-(--e-ink)">
              {title}
            </h2>
            {subtitle && <p className="text-sm text-(--e-secondary) mt-1">{subtitle}</p>}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors shrink-0"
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
