import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Clock,
  Copy,
  FlaskConical,
  GitCompareArrows,
  Loader2,
  Plus,
  Search,
  Trash2,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, type Experiment, type ExperimentListSortBy } from '../../lib/api'
import { formatCurrency, getStrategyMeta, statusBadgeClass } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { formatSpecDTE } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { ExperimentComparePanel } from './ExperimentComparePanel'
import { NewExperimentModal } from './NewExperimentModal'

type StatusFilter = 'all' | 'completed' | 'running' | 'queued' | 'failed'

function formatDuration(ms: number): string {
  if (!ms || ms <= 0) return '—'
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

const MIN_TRADES_OPTIONS = [0, 10, 30] as const

const SORT_OPTIONS: [ExperimentListSortBy, string][] = [
  ['created_at', 'Newest'],
  ['sharpe_ratio', 'Sharpe'],
  ['romc_pct', 'RoMC'],
  ['romad', 'RoMaD'],
  ['profit_factor', 'Profit Factor'],
  ['expectancy', 'Expectancy'],
  ['avg_ror_pct', 'Avg RoR'],
  ['realized_pl', 'Realized P&L'],
  ['max_drawdown_usd', 'Max DD ($)'],
  ['win_rate', 'Win Rate'],
  ['closed_trades', 'Trades'],
  ['total_return_pct', 'Account Return'],
]

function sizingBadge(mode: string | undefined): string | null {
  switch (mode) {
    case 'fixed':
      return 'Fixed size'
    case 'risk_pct':
      return 'Risk %'
    case 'mixed':
      return 'Mixed sizing'
    default:
      return null
  }
}

function fmtUsd(v: number): string {
  return `${v >= 0 ? '+' : '-'}${formatCurrency(Math.abs(v))}`
}

function fmtSignedPct(v: number, digits = 1): string {
  return `${v >= 0 ? '+' : ''}${v.toFixed(digits)}%`
}

function SortHeader({
  label,
  field,
  sortBy,
  sortDir,
  onSort,
  align = 'left',
  children,
}: {
  label: string
  field: ExperimentListSortBy
  sortBy: ExperimentListSortBy
  sortDir: 'asc' | 'desc'
  onSort: (f: ExperimentListSortBy) => void
  align?: 'left' | 'right'
  children?: React.ReactNode
}) {
  const active = sortBy === field
  const Icon = !active ? ArrowUpDown : sortDir === 'asc' ? ArrowUp : ArrowDown
  return (
    <th
      className={`py-3 pr-4 font-medium ${align === 'right' ? 'text-right' : ''}`}
      aria-sort={active ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'}
    >
      <span className={`inline-flex items-center gap-1 ${align === 'right' ? 'justify-end' : ''}`}>
        <button
          type="button"
          onClick={() => onSort(field)}
          className={`inline-flex items-center gap-1 hover:text-(--e-ink) transition-colors ${
            active ? 'text-(--e-ink)' : ''
          }`}
        >
          {label}
          <Icon className="w-3 h-3" />
        </button>
        {children}
      </span>
    </th>
  )
}

function summarizeStrategies(exp: Experiment): { symbols: string; detail: string } {
  const snaps = exp.strategies_snapshot ?? []
  if (snaps.length === 0) return { symbols: '—', detail: 'No strategies' }

  const symSet = new Set<string>()
  for (const st of snaps) {
    for (const sym of st.spec?.symbols ?? []) {
      if (sym) symSet.add(sym)
    }
  }
  const symbols = Array.from(symSet).join(', ') || 'No symbols'

  if (snaps.length === 1) {
    const st = snaps[0]
    const label = getStrategyMeta(st.structure).label
    const dte = formatSpecDTE(st.spec)
    return { symbols, detail: `${label} · ${dte}` }
  }
  return { symbols, detail: `${snaps.length} strategies` }
}

export function ExperimentsView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [newExpOpen, setNewExpOpen] = useState(false)
  const [cloneSource, setCloneSource] = useState<Experiment | null>(null)
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [selectedIds, setSelectedIds] = useState<number[]>([])
  const [comparing, setComparing] = useState(false)
  const [sortBy, setSortBy] = useState<ExperimentListSortBy>('created_at')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')
  const [minTrades, setMinTrades] = useState<(typeof MIN_TRADES_OPTIONS)[number]>(0)

  const listParams = {
    sort_by: sortBy,
    sort_dir: sortDir,
    min_trades: minTrades > 0 ? minTrades : undefined,
    limit: 200,
  }
  const experimentsQuery = useQuery({
    queryKey: queryKeys.experimentsList(listParams),
    queryFn: () => api.getExperiments(listParams),
    placeholderData: (prev) => prev,
  })

  const handleSort = (field: ExperimentListSortBy) => {
    if (field === sortBy) {
      setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))
    } else {
      setSortBy(field)
      setSortDir(field === 'max_drawdown_usd' ? 'asc' : 'desc')
    }
  }

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
    },
  })

  const experiments = experimentsQuery.data ?? []
  const runningCount = experiments.filter((e) => e.status === 'running').length
  const queuedCount = experiments.filter((e) => e.status === 'queued').length

  const selectedExperiments = useMemo(
    () =>
      selectedIds
        .map((id) => experiments.find((e) => e.id === id && e.status === 'completed'))
        .filter((e): e is Experiment => e !== undefined),
    [selectedIds, experiments],
  )

  const toggleSelect = (id: number) => {
    setSelectedIds((prev) => {
      if (prev.includes(id)) return prev.filter((x) => x !== id)
      if (prev.length >= 10) return prev
      return [...prev, id]
    })
  }

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return experiments.filter((exp) => {
      if (statusFilter !== 'all' && exp.status !== statusFilter) return false
      if (!q) return true
      if (exp.name.toLowerCase().includes(q)) return true
      if (exp.from_date.includes(q) || exp.to_date.includes(q)) return true
      return (exp.strategies_snapshot ?? []).some(
        (st) =>
          st.name.toLowerCase().includes(q) ||
          st.structure.toLowerCase().includes(q) ||
          (st.spec?.symbols ?? []).some((sym) => sym.toLowerCase().includes(q)),
      )
    })
  }, [experiments, search, statusFilter])

  if (comparing && selectedExperiments.length >= 2) {
    return (
      <ExperimentComparePanel
        experiments={selectedExperiments}
        onBack={() => setComparing(false)}
      />
    )
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Experiments
          </h2>
          <p className="text-sm text-(--e-muted) mt-1 font-mono-num">
            {experiments.length} {experiments.length === 1 ? 'run' : 'runs'}
            {runningCount > 0 && ` · ${runningCount} running`}
            {queuedCount > 0 && ` · ${queuedCount} queued`}
          </p>
        </div>

        <div className="flex items-center gap-2">
          {selectedExperiments.length >= 2 && (
            <button
              type="button"
              onClick={() => setComparing(true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-ink) text-sm font-medium hover:bg-(--e-subtle) transition-colors"
            >
              <GitCompareArrows className="w-4 h-4" />
              <span>Compare ({selectedExperiments.length})</span>
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              setCloneSource(null)
              setNewExpOpen(true)
            }}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            <span>New Experiment</span>
          </button>
        </div>
      </div>

      {/* Filter Bar */}
      {experiments.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="relative flex-1 min-w-[220px] max-w-sm">
            <Search className="w-4 h-4 text-(--e-muted) absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter by name, symbol, or strategy..."
              className="w-full pl-9 pr-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-ink)"
            />
          </div>

          <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-0.5">
            {(
              [
                ['all', 'All'],
                ['completed', 'Completed'],
                ['running', 'Running'],
                ['queued', 'Queued'],
                ['failed', 'Failed'],
              ] as [StatusFilter, string][]
            ).map(([val, label]) => (
              <button
                key={val}
                type="button"
                onClick={() => setStatusFilter(val)}
                className={`px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
                  statusFilter === val
                    ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                    : 'text-(--e-secondary) hover:text-(--e-ink)'
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
              <span>Sort</span>
              <select
                value={sortBy}
                onChange={(e) => {
                  const f = e.target.value as ExperimentListSortBy
                  setSortBy(f)
                  setSortDir(f === 'max_drawdown_usd' ? 'asc' : 'desc')
                }}
                className="px-2 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
              >
                {SORT_OPTIONS.map(([val, label]) => (
                  <option key={val} value={val}>
                    {label}
                  </option>
                ))}
              </select>
              <button
                type="button"
                onClick={() => setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))}
                className="px-2 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                aria-label="Toggle sort direction"
              >
                {sortDir === 'desc' ? 'Desc' : 'Asc'}
              </button>
            </label>

            <div className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
              <span>Min trades</span>
              <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-0.5">
                {MIN_TRADES_OPTIONS.map((n) => (
                  <button
                    key={n}
                    type="button"
                    onClick={() => setMinTrades(n)}
                    className={`px-2.5 py-1 rounded-(--r-sm) text-sm transition-colors ${
                      minTrades === n
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                        : 'text-(--e-secondary) hover:text-(--e-ink)'
                    }`}
                  >
                    {n === 0 ? 'All' : `≥${n}`}
                  </button>
                ))}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Full-Width Experiment Table */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        {experimentsQuery.isLoading ? (
          <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            <span>Loading experiments...</span>
          </div>
        ) : experimentsQuery.isError ? (
          <div className="p-6 text-sm text-(--e-loss)">
            Failed to load experiments: {(experimentsQuery.error as Error).message}
          </div>
        ) : experiments.length === 0 ? (
          <div className="p-12 text-center space-y-3">
            <FlaskConical className="w-7 h-7 text-(--e-muted) mx-auto" />
            <div className="text-base font-medium text-(--e-ink)">No experiments yet</div>
            <p className="text-sm text-(--e-muted) max-w-md mx-auto">
              Run a historical replay to evaluate strategy rules, equity curves, and intraday
              executions.
            </p>
            <div className="pt-1">
              <button
                type="button"
                onClick={() => {
                  setCloneSource(null)
                  setNewExpOpen(true)
                }}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
              >
                <Plus className="w-4 h-4" />
                <span>New Experiment</span>
              </button>
            </div>
          </div>
        ) : filtered.length === 0 ? (
          <div className="p-10 text-center text-sm text-(--e-muted)">
            No experiments match your current filter.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th
                    className="py-3 pl-4 pr-2 font-medium w-8"
                    aria-label="Select for comparison"
                  />
                  <SortHeader
                    label="Experiment"
                    field="created_at"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                  />
                  <th className="py-3 pr-4 font-medium">Strategy &amp; Period</th>
                  <SortHeader
                    label="Net P&L / RoMC"
                    field="romc_pct"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="romc" />
                  </SortHeader>
                  <SortHeader
                    label="Sharpe / RoMaD"
                    field="sharpe_ratio"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="romad" />
                  </SortHeader>
                  <SortHeader
                    label="Profit Factor"
                    field="profit_factor"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="profit_factor" />
                  </SortHeader>
                  <SortHeader
                    label="Max DD"
                    field="max_drawdown_usd"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="max_drawdown" />
                  </SortHeader>
                  <SortHeader
                    label="Expectancy"
                    field="expectancy"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="avg_ror" />
                  </SortHeader>
                  <th className="py-3 pr-4 font-medium">Status</th>
                  <th className="py-3 pl-2 pr-5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-(--e-hairline)">
                {filtered.map((exp) => {
                  const plPos = exp.realized_pl >= 0
                  const stratSummary = summarizeStrategies(exp)
                  const done = exp.status === 'completed'
                  const ext = Boolean(exp.has_extended_metrics)
                  const hasMargin = ext && (exp.peak_collateral ?? 0) > 0
                  const isRiskPct = exp.sizing_mode === 'risk_pct'
                  const badge = sizingBadge(exp.sizing_mode)
                  const allWins = (exp.losses ?? 0) === 0 && (exp.wins ?? 0) > 0
                  return (
                    <tr
                      key={exp.id}
                      onClick={() => navigate(`/experiments/${exp.id}`)}
                      className="cursor-pointer hover:bg-(--e-row-active) transition-colors"
                    >
                      <td className="py-3.5 pl-4 pr-2 w-8">
                        {done && (
                          <input
                            type="checkbox"
                            checked={selectedIds.includes(exp.id)}
                            onClick={(e) => e.stopPropagation()}
                            onChange={() => toggleSelect(exp.id)}
                            aria-label={`Select experiment ${exp.id} for comparison`}
                            className="w-4 h-4 accent-(--e-ink) cursor-pointer"
                          />
                        )}
                      </td>
                      <td className="py-3.5 pl-2 pr-4 min-w-[220px]">
                        <Link
                          to={`/experiments/${exp.id}`}
                          onClick={(e) => e.stopPropagation()}
                          className="font-medium text-(--e-ink) hover:underline block truncate max-w-xs"
                        >
                          {exp.name}
                        </Link>
                        <div className="font-mono-num text-xs text-(--e-muted) mt-0.5">
                          #{exp.id} · {exp.created_at}
                        </div>
                      </td>

                      <td className="py-3.5 pr-4 whitespace-nowrap">
                        <div className="font-mono-num text-(--e-ink) flex items-center gap-2">
                          <span>{stratSummary.symbols}</span>
                          {badge && (
                            <span className="px-1.5 rounded-(--r-sm) border border-(--e-hairline) text-xs text-(--e-secondary)">
                              {badge}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-(--e-muted) mt-0.5">{stratSummary.detail}</div>
                        <div className="font-mono-num text-xs text-(--e-muted) mt-0.5">
                          {exp.from_date} → {exp.to_date}
                        </div>
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done ? (
                          <>
                            <div className={plPos ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
                              {fmtUsd(exp.realized_pl)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {hasMargin && !isRiskPct
                                ? `RoMC ${fmtSignedPct(exp.romc_pct ?? 0, 0)} · Peak ${formatCurrency(exp.peak_collateral ?? 0)}`
                                : `Acct ${fmtSignedPct(exp.total_return_pct, 2)}`}
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-ink)">
                              {(exp.sharpe_ratio ?? 0).toFixed(2)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              RoMaD {(exp.romad ?? 0).toFixed(1)}x
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-ink)">
                              {allWins ? '∞' : (exp.profit_factor ?? 0).toFixed(2)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {((exp.win_rate ?? 0) * 100).toFixed(1)}% · {exp.closed_trades ?? 0}{' '}
                              trades
                            </div>
                          </>
                        ) : done ? (
                          <div className="text-xs text-(--e-muted)">{exp.orders_filled} fills</div>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-loss)">
                              -{formatCurrency(exp.max_drawdown_usd ?? 0)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {hasMargin && !isRiskPct
                                ? `-${(exp.max_dd_margin_pct ?? 0).toFixed(1)}% margin`
                                : `-${exp.max_drawdown_pct.toFixed(2)}% acct`}
                            </div>
                          </>
                        ) : done ? (
                          <span className="text-(--e-secondary)">
                            -{exp.max_drawdown_pct.toFixed(2)}%
                          </span>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div
                              className={
                                (exp.expectancy ?? 0) >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                              }
                            >
                              {fmtUsd(exp.expectancy ?? 0)} / trade
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              RoR {fmtSignedPct(exp.avg_ror_pct ?? 0, 1)}
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 whitespace-nowrap">
                        <div className="flex flex-col gap-1.5 min-w-[132px]">
                          <span
                            className={`inline-flex items-center gap-1 self-start px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                              exp.status,
                            )}`}
                          >
                            {exp.status === 'running' && (
                              <Loader2 className="w-3 h-3 animate-spin" />
                            )}
                            {exp.status === 'queued' && <Clock className="w-3 h-3" />}
                            {exp.status}
                          </span>
                          {exp.status === 'running' && (
                            <div className="space-y-1">
                              <div
                                className="h-1.5 w-full rounded-(--r-sm) border border-(--e-hairline) bg-(--e-subtle) overflow-hidden"
                                role="progressbar"
                                aria-valuenow={Math.round(exp.progress_pct ?? 0)}
                                aria-valuemin={0}
                                aria-valuemax={100}
                              >
                                <div
                                  className="h-full bg-(--e-ink) transition-[width] duration-300"
                                  style={{
                                    width: `${Math.min(100, Math.max(0, exp.progress_pct ?? 0))}%`,
                                  }}
                                />
                              </div>
                              <div className="font-mono-num text-xs text-(--e-muted)">
                                {exp.total_days && exp.total_days > 0
                                  ? `${Math.round(exp.progress_pct ?? 0)}% · ${exp.completed_days ?? 0}/${exp.total_days}d`
                                  : 'Starting…'}
                              </div>
                            </div>
                          )}
                          {done && (
                            <div className="font-mono-num text-xs text-(--e-muted)">
                              {formatDuration(exp.elapsed_ms)}
                            </div>
                          )}
                        </div>
                      </td>

                      <td className="py-3.5 pl-2 pr-5 text-right whitespace-nowrap">
                        <div className="inline-flex items-center gap-1">
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              setCloneSource(exp)
                              setNewExpOpen(true)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                            title="Clone & re-run"
                          >
                            <Copy className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              deleteMutation.mutate(exp.id)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                            title="Delete experiment"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {newExpOpen && (
        <NewExperimentModal
          initialExperiment={cloneSource}
          onCreated={(exp) => navigate(`/experiments/${exp.id}`)}
          onClose={() => setNewExpOpen(false)}
        />
      )}
    </div>
  )
}
