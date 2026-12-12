import { ChevronRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'

interface DetailTopBarProps {
  parentLabel: string
  parentTo: string
  currentLabel: string
  actions?: ReactNode
}

export function DetailTopBar({ parentLabel, parentTo, currentLabel, actions }: DetailTopBarProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 pb-3.5 border-b border-(--e-hairline)">
      <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-sm min-w-0">
        <Link
          to={parentTo}
          className="text-(--e-muted) hover:text-(--e-ink) transition-colors shrink-0"
        >
          {parentLabel}
        </Link>
        <ChevronRight className="w-3.5 h-3.5 text-(--e-muted) shrink-0" />
        <span className="font-mono-num text-(--e-ink) truncate">{currentLabel}</span>
      </nav>
      {actions && <div className="flex flex-wrap items-center gap-2 shrink-0">{actions}</div>}
    </div>
  )
}
