import { Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'
import {
  BTN_CAUTION_CLASS,
  BTN_DANGER_CLASS,
  BTN_PRIMARY_CLASS,
  BTN_SECONDARY_CLASS,
} from './formStyles'
import { Modal, ModalBody, ModalFooter } from './Modal'

export interface ConfirmModalProps {
  title: string
  description: ReactNode
  confirmLabel?: string
  cancelLabel?: string
  tone?: 'danger' | 'caution' | 'default'
  isPending?: boolean
  error?: string | null
  onConfirm: () => void
  onClose: () => void
}

export function ConfirmModal({
  title,
  description,
  confirmLabel = 'Confirm',
  cancelLabel = 'Cancel',
  tone = 'default',
  isPending = false,
  error = null,
  onConfirm,
  onClose,
}: ConfirmModalProps) {
  const confirmBtnClass =
    tone === 'danger'
      ? BTN_DANGER_CLASS
      : tone === 'caution'
        ? BTN_CAUTION_CLASS
        : BTN_PRIMARY_CLASS

  return (
    <Modal title={title} maxWidthClass="max-w-md" preventClose={isPending} onClose={onClose}>
      <ModalBody className="space-y-3">
        <div className="text-sm text-(--e-secondary) leading-relaxed">{description}</div>
        {error && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
            {error}
          </div>
        )}
      </ModalBody>
      <ModalFooter>
        <button
          type="button"
          disabled={isPending}
          onClick={onClose}
          className={BTN_SECONDARY_CLASS}
        >
          {cancelLabel}
        </button>
        <button type="button" disabled={isPending} onClick={onConfirm} className={confirmBtnClass}>
          {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
          <span>{confirmLabel}</span>
        </button>
      </ModalFooter>
    </Modal>
  )
}
