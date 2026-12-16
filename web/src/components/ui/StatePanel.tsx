import { AlertCircle, Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'

export interface StatePanelProps {
  kind: 'loading' | 'error' | 'empty'
  title?: string
  message?: ReactNode
  error?: unknown
  onRetry?: () => void
  action?: ReactNode
  compact?: boolean
  className?: string
}

export function StatePanel({
  kind,
  title,
  message,
  error,
  onRetry,
  action,
  compact = false,
  className = '',
}: StatePanelProps) {
  if (kind === 'loading') {
    return (
      <div
        className={`flex items-center justify-center gap-2 text-sm text-(--e-muted) ${
          compact ? 'py-6' : 'py-14'
        } ${className}`}
      >
        <Loader2 className="w-4 h-4 animate-spin shrink-0" />
        <span>{message ?? title ?? 'Loading…'}</span>
      </div>
    )
  }

  if (kind === 'error') {
    const resolvedError =
      message ?? (error instanceof Error ? error.message : error ? String(error) : 'Unknown error')
    return (
      <div
        role="alert"
        className={`rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-sm text-(--e-loss) ${className}`}
      >
        <div className="flex items-start gap-2 min-w-0">
          <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
          <div className="min-w-0 break-words">
            {title && <span className="font-medium">{title}: </span>}
            <span>{resolvedError}</span>
          </div>
        </div>
        {onRetry && (
          <button
            type="button"
            onClick={onRetry}
            className="shrink-0 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-xs font-medium text-(--e-loss) hover:border-(--e-loss) transition-colors"
          >
            Retry
          </button>
        )}
      </div>
    )
  }

  return (
    <div
      className={`rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-center ${
        compact ? 'px-4 py-6' : 'px-6 py-12'
      } ${className}`}
    >
      {title && <p className="text-sm font-medium text-(--e-ink)">{title}</p>}
      {message && <p className={`text-sm text-(--e-muted) ${title ? 'mt-1' : ''}`}>{message}</p>}
      {action && <div className="mt-4 flex justify-center">{action}</div>}
    </div>
  )
}
