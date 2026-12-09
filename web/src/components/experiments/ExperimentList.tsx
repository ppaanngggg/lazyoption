import { Loader2, Trash2 } from 'lucide-react'
import type { Experiment } from '../../lib/api'
import { statusBadgeClass } from '../../lib/format'

interface ExperimentListProps {
  experiments: Experiment[]
  loading: boolean
  selectedId: number | null
  onSelect: (id: number) => void
  onDelete: (id: number) => void
}

export function ExperimentList({
  experiments,
  loading,
  selectedId,
  onSelect,
  onDelete,
}: ExperimentListProps) {
  return (
    <div className="lg:col-span-4 rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
      <div className="px-4 py-3 border-b border-[var(--e-hairline)] flex items-center justify-between text-xs">
        <span className="font-medium text-[var(--e-ink)]">Saved Experiments</span>
        <span className="font-mono-num text-[var(--e-muted)]">{experiments.length}</span>
      </div>

      {loading ? (
        <div className="p-6 text-center text-xs text-[var(--e-muted)]">
          Loading experiments...
        </div>
      ) : experiments.length === 0 ? (
        <div className="p-6 text-center text-xs text-[var(--e-muted)] space-y-2">
          <p>No replay experiments saved yet.</p>
          <p>Run your first experiment to compare strategy configs &amp; equity curves.</p>
        </div>
      ) : (
        <div className="divide-y divide-[var(--e-hairline)] max-h-[72vh] overflow-y-auto">
          {experiments.map((exp) => {
            const active = exp.id === selectedId
            const retPositive = exp.total_return_pct >= 0
            return (
              <div
                key={exp.id}
                onClick={() => onSelect(exp.id)}
                className={`px-4 py-3 cursor-pointer transition-colors ${
                  active
                    ? 'bg-[var(--e-row-active)] shadow-[inset_2px_0_0_var(--e-ink)]'
                    : 'hover:bg-[var(--e-row-active)]'
                }`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-[var(--e-ink)] truncate">
                      {exp.name}
                    </div>
                    <div className="font-mono-num text-[11px] text-[var(--e-muted)] mt-0.5">
                      {exp.from_date} → {exp.to_date}
                    </div>
                  </div>
                  <span
                    className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase shrink-0 ${statusBadgeClass(
                      exp.status,
                    )}`}
                  >
                    {exp.status === 'running' && (
                      <Loader2 className="w-2.5 h-2.5 animate-spin" />
                    )}
                    {exp.status}
                  </span>
                </div>

                <div className="mt-2 flex items-center justify-between text-[11px] font-mono-num">
                  {exp.status === 'completed' ? (
                    <>
                      <span
                        className={
                          retPositive ? 'text-[var(--e-profit)]' : 'text-[var(--e-loss)]'
                        }
                      >
                        {retPositive ? '+' : ''}
                        {exp.total_return_pct.toFixed(2)}%
                      </span>
                      <span className="text-[var(--e-muted)]">
                        DD {exp.max_drawdown_pct.toFixed(2)}% · {exp.orders_filled} fills
                      </span>
                    </>
                  ) : (
                    <span className="text-[var(--e-muted)]">
                      {exp.strategies_snapshot.length} strategies · {exp.fill_model}
                    </span>
                  )}

                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      onDelete(exp.id)
                    }}
                    className="p-1 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-loss)] hover:bg-[var(--e-loss-fill)] transition-colors"
                    title="Delete experiment"
                  >
                    <Trash2 className="w-3 h-3" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
