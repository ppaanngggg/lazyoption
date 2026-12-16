import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { BACKDROP_CLASS, INPUT_CLASS } from './formStyles'
import { useBodyScrollLock, useEscapeOverlay } from './overlayStack'

export { INPUT_CLASS }

export interface ModalProps {
  title: string
  subtitle?: string
  maxWidthClass?: string
  preventClose?: boolean
  onClose: () => void
  children: ReactNode
}

export function Modal({
  title,
  subtitle,
  maxWidthClass = 'max-w-2xl',
  preventClose = false,
  onClose,
  children,
}: ModalProps) {
  useBodyScrollLock(true)
  useEscapeOverlay(true, () => {
    if (preventClose) return false
    onClose()
  })

  const handleClose = () => {
    if (preventClose) return
    onClose()
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <button
        type="button"
        tabIndex={-1}
        aria-label="Close modal"
        className={BACKDROP_CLASS}
        onClick={handleClose}
      />
      <div
        role="dialog"
        aria-modal="true"
        className={`relative z-10 w-full ${maxWidthClass} max-h-[90vh] flex flex-col rounded-(--r-md) border border-(--e-hairline-strong) bg-(--e-surface) overflow-hidden`}
      >
        <div className="px-6 py-4 border-b border-(--e-hairline) flex items-start justify-between gap-4 shrink-0">
          <div className="min-w-0">
            <h2 className="font-serif-editorial text-2xl font-normal tracking-tight text-(--e-ink)">
              {title}
            </h2>
            {subtitle && <p className="text-sm text-(--e-secondary) mt-1">{subtitle}</p>}
          </div>
          <button
            type="button"
            disabled={preventClose}
            onClick={handleClose}
            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) disabled:opacity-40 disabled:cursor-not-allowed transition-colors shrink-0"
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

export function ModalBody({
  children,
  className = '',
}: {
  children: ReactNode
  className?: string
}) {
  return <div className={`px-6 py-5 overflow-y-auto flex-1 min-h-0 ${className}`}>{children}</div>
}

export function ModalFooter({
  children,
  className = '',
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      className={`px-6 py-3.5 border-t border-(--e-hairline) flex flex-wrap items-center justify-end gap-2.5 shrink-0 ${className}`}
    >
      {children}
    </div>
  )
}
