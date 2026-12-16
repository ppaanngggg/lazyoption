import { ChevronLeft, ChevronRight } from 'lucide-react'

export interface PaginationBarProps {
  total: number
  limit: number
  offset: number
  hasMore?: boolean
  itemLabel?: string
  onOffsetChange: (nextOffset: number) => void
  className?: string
}

export function PaginationBar({
  total,
  limit,
  offset,
  hasMore,
  itemLabel = 'items',
  onOffsetChange,
  className = '',
}: PaginationBarProps) {
  if (total <= limit && offset === 0) return null
  const pageSize = Math.max(1, limit)
  const currentPage = Math.floor(offset / pageSize) + 1
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const start = total === 0 ? 0 : offset + 1
  const end = Math.min(total, offset + pageSize)
  const canGoNext = hasMore ?? offset + pageSize < total

  return (
    <div
      className={`mt-4 pt-3 border-t border-(--e-hairline) flex flex-wrap items-center justify-between gap-3 ${className}`}
    >
      <span className="font-mono-num text-xs text-(--e-muted)">
        Showing {start}–{end} of {total} {itemLabel}
      </span>
      <div className="inline-flex items-center gap-1.5">
        <button
          type="button"
          disabled={offset <= 0}
          onClick={() => onOffsetChange(Math.max(0, offset - pageSize))}
          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
        >
          <ChevronLeft className="w-3.5 h-3.5" />
          <span>Prev</span>
        </button>
        <span className="font-mono-num text-xs text-(--e-secondary) px-2">
          Page {currentPage} / {totalPages}
        </span>
        <button
          type="button"
          disabled={!canGoNext}
          onClick={() => onOffsetChange(offset + pageSize)}
          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
        >
          <span>Next</span>
          <ChevronRight className="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  )
}
