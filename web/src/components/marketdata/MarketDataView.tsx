import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  Download,
  Loader2,
  RefreshCw,
  RotateCcw,
  Square,
  Trash2,
  X,
} from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import {
  api,
  type DTEBucket,
  type IndexCloseInventory,
  type MarketDataJob,
  type MonthInventory,
} from '../../lib/api'
import { formatCurrency, statusBadgeClass } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BTN_PRIMARY_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'
import { KpiCard } from '../ui/KpiCard'
import { StatePanel } from '../ui/StatePanel'
import { DownloadJobModal } from './DownloadJobModal'

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val.toFixed(2)} ${units[idx]}`
}

function formatCostUSD(cost: number): string {
  if (!cost || cost <= 0) return formatCurrency(0, 2)
  return cost < 1 ? formatCurrency(cost, 4) : formatCurrency(cost, 2)
}

function formatIndexCloseSource(source: string): string {
  switch (source.toLowerCase()) {
    case 'fred':
      return 'FRED'
    case 'yahoo':
      return 'Yahoo'
    default:
      return source.toUpperCase()
  }
}

function formatIndexTargetLabel(symbol: string): string {
  switch (symbol.toUpperCase()) {
    case 'XSP':
      return 'XSP ÷10'
    case 'SPXW':
      return 'SPXW ×1'
    default:
      return symbol
  }
}

function formatDteScope(minDte: number, maxDte: number): string {
  if (maxDte < 0) return minDte > 0 ? `${minDte}+ DTE` : 'Full Chain'
  if (minDte === 0 && maxDte === 0) return '0DTE Only'
  return `${minDte}–${maxDte} DTE`
}

function monthDateBounds(month: string): { from_date: string; to_date: string } {
  const [yStr, mStr] = month.split('-')
  const year = Number(yStr)
  const mon = Number(mStr)
  const lastDay = new Date(year, mon, 0).getDate()
  return {
    from_date: `${month}-01`,
    to_date: `${month}-${String(lastDay).padStart(2, '0')}`,
  }
}

interface DteBucketPillsProps {
  buckets: DTEBucket[] | undefined
  completeDays: number
  mode: 'symbol' | 'month'
  monthSpan?: { minDte: number; maxDte: number }
}

function DteBucketPills({ buckets, completeDays, mode, monthSpan }: DteBucketPillsProps) {
  if (!buckets || buckets.length === 0) {
    return mode === 'month' ? (
      <span className="text-xs font-mono-num text-(--e-muted)">—</span>
    ) : null
  }

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {buckets.map((b) => {
        const isPartial = completeDays > 0 && b.days < completeDays
        const title =
          mode === 'symbol'
            ? `${b.label}: ${b.days}/${completeDays} complete days (${b.exp_files} expiration files)`
            : `${b.label}: ${b.days}/${completeDays} days · ${b.exp_files} exp files${
                monthSpan ? ` (month span ${monthSpan.minDte}–${monthSpan.maxDte} DTE)` : ''
              }`

        return (
          <span
            key={b.key}
            title={title}
            className={`inline-flex items-center gap-1 ${
              mode === 'symbol' ? 'px-2' : 'px-1.5'
            } py-0.5 rounded-(--r-sm) border text-xs font-mono-num ${
              isPartial
                ? 'border-(--e-caution)/45 bg-(--e-caution-fill) text-(--e-caution)'
                : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-ink)'
            }`}
          >
            <span>{b.label}</span>
            {mode === 'symbol' ? (
              <span className={isPartial ? 'text-(--e-caution)' : 'text-(--e-muted)'}>
                {b.days}d
              </span>
            ) : (
              isPartial && (
                <span>
                  {b.days}/{completeDays}d
                </span>
              )
            )}
          </span>
        )
      })}
    </div>
  )
}

type DeleteTarget =
  | {
      kind: 'symbol'
      key: string
      symbol: string
      completeDays: number
      bytes: number
    }
  | {
      kind: 'month'
      key: string
      symbol: string
      month: string
      fromDate: string
      toDate: string
      bytes: number
    }

export function MarketDataView() {
  const queryClient = useQueryClient()
  const [downloadOpen, setDownloadOpen] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const [cancelingJobId, setCancelingJobId] = useState<number | null>(null)
  const [retryingJobId, setRetryingJobId] = useState<number | null>(null)
  const [syncingSeries, setSyncingSeries] = useState<string | null>(null)
  const [deletingKey, setDeletingKey] = useState<string | null>(null)
  const [confirmDeleteTarget, setConfirmDeleteTarget] = useState<DeleteTarget | null>(null)

  const inventoryQuery = useQuery({
    queryKey: queryKeys.marketDataInventory,
    queryFn: api.getMarketDataInventory,
  })

  const jobsQuery = useQuery({
    queryKey: queryKeys.marketDataJobs,
    queryFn: api.getMarketDataJobs,
  })

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const cancelMutation = useMutation({
    mutationFn: (id: number) => api.cancelMarketDataJob(id),
    onMutate: (id) => {
      setCancelingJobId(id)
    },
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
    },
    onError: (err: Error) => setActionError(err.message),
    onSettled: () => {
      setCancelingJobId(null)
    },
  })

  const retryMutation = useMutation({
    mutationFn: (job: MarketDataJob) =>
      api.createMarketDataJob({
        symbols: job.symbols,
        from_date: job.from_date,
        to_date: job.to_date,
        min_dte: job.min_dte,
        max_dte: job.max_dte,
        force: false,
      }),
    onMutate: (job) => {
      setRetryingJobId(job.id)
    },
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
    },
    onError: (err: Error) => setActionError(err.message),
    onSettled: () => {
      setRetryingJobId(null)
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: DeleteTarget) =>
      api.deleteMarketDataPartitions(
        target.kind === 'symbol'
          ? { symbol: target.symbol }
          : { symbol: target.symbol, from_date: target.fromDate, to_date: target.toDate },
      ),
    onMutate: (target) => {
      setDeletingKey(target.key)
    },
    onSuccess: () => {
      setActionError(null)
      setConfirmDeleteTarget(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataInventory })
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
    },
    onSettled: () => {
      setDeletingKey(null)
    },
  })

  const syncIndexClosesMutation = useMutation({
    mutationFn: (series: string) => api.syncIndexCloses({ series }),
    onMutate: (series) => {
      setSyncingSeries(series)
    },
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataInventory })
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
    },
    onError: (err: Error) => setActionError(err.message),
    onSettled: () => {
      setSyncingSeries(null)
    },
  })

  const [expandedSymbols, setExpandedSymbols] = useState<Record<string, boolean>>({})

  const inv = inventoryQuery.data
  const jobs = jobsQuery.data ?? []
  const activeJobs = jobs.filter((j) => j.status === 'running' || j.status === 'queued')
  const recentJobs = jobs.filter((j) => j.status !== 'running' && j.status !== 'queued')
  const marketDataSources = settingsQuery.data?.market_data?.sources ?? []

  const allExpanded = Boolean(
    inv && inv.symbols.length > 0 && inv.symbols.every((s) => expandedSymbols[s.symbol]),
  )
  const toggleSymbol = (symbol: string) => {
    setExpandedSymbols((prev) => ({ ...prev, [symbol]: !prev[symbol] }))
  }
  const toggleAllSymbols = () => {
    if (!inv || inv.symbols.length === 0) return
    if (allExpanded) {
      setExpandedSymbols({})
    } else {
      const next: Record<string, boolean> = {}
      for (const s of inv.symbols) {
        next[s.symbol] = true
      }
      setExpandedSymbols(next)
    }
  }

  return (
    <div className="space-y-6">
      {/* Page Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl text-(--e-ink) tracking-tight">
            Market Data
          </h2>
          <p className="text-sm text-(--e-muted) mt-1">
            Monthly-archived Zstd Parquet cache partitioned by trading date and expiration.
          </p>
        </div>

        <button type="button" onClick={() => setDownloadOpen(true)} className={BTN_PRIMARY_CLASS}>
          <Download className="w-4 h-4" />
          <span>Download Data</span>
        </button>
      </div>

      {/* KPI Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <KpiCard label="Cached Symbols" value={inv?.total_symbols ?? 0} />
        <KpiCard label="Complete Days" value={inv?.total_complete_days ?? 0} />
        <KpiCard label="Disk Usage" value={formatBytes(inv?.total_bytes ?? 0)} />
        <KpiCard
          label="Active Jobs"
          value={
            <span className="inline-flex items-center gap-2">
              <span>{activeJobs.length}</span>
              {activeJobs.length > 0 && (
                <Loader2 className="w-4 h-4 animate-spin text-(--e-caution)" />
              )}
            </span>
          }
          tone={activeJobs.length > 0 ? 'caution' : 'default'}
        />
      </div>

      {actionError && (
        <div
          role="alert"
          className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-4 py-3 flex items-center justify-between gap-3 text-sm text-(--e-loss)"
        >
          <span>{actionError}</span>
          <button
            type="button"
            onClick={() => setActionError(null)}
            aria-label="Dismiss error"
            className="text-(--e-loss) hover:opacity-75 shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      )}

      {/* Section 1: Download Jobs */}
      <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface)">
        <div className="px-5 py-3.5 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <h3 className="text-base font-medium text-(--e-ink)">Download Jobs</h3>
          <span className="text-xs text-(--e-muted) font-mono-num">
            {activeJobs.length} active · {recentJobs.length} recent
          </span>
        </div>

        {jobsQuery.isError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Failed to load download jobs"
              error={jobsQuery.error}
              onRetry={() => jobsQuery.refetch()}
            />
          </div>
        ) : jobsQuery.isLoading ? (
          <StatePanel kind="loading" compact message="Loading download jobs…" />
        ) : jobs.length === 0 ? (
          <div className="p-8 text-center text-sm text-(--e-muted)">
            No download jobs yet. Click <strong>Download Data</strong> to fetch DTE-filtered
            1-minute partitions from your configured market data provider.
          </div>
        ) : (
          <div className="divide-y divide-(--e-hairline)">
            {jobs.map((job) => {
              const done = job.completed_units + job.skipped_units
              const pct =
                job.total_units > 0 ? Math.min(100, Math.round((done / job.total_units) * 100)) : 0
              const isActive = job.status === 'running' || job.status === 'queued'
              const isCanceling = cancelingJobId === job.id
              const isRetrying = retryingJobId === job.id

              return (
                <div key={job.id} className="px-5 py-4 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div className="flex flex-wrap items-center gap-2 min-w-0">
                      <span className="font-mono-num text-sm font-medium text-(--e-ink)">
                        #{job.id}
                      </span>
                      <span
                        className={`px-2 py-0.5 rounded-(--r-sm) border text-xs font-mono-num uppercase ${statusBadgeClass(job.status)}`}
                      >
                        {job.status}
                      </span>
                      <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-secondary)">
                        {job.experiment_id ? (
                          <Link
                            to={`/experiments/${job.experiment_id}`}
                            className="hover:underline"
                          >
                            Experiment #{job.experiment_id}
                          </Link>
                        ) : (
                          job.source.toUpperCase()
                        )}
                      </span>
                      <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-mono-num text-(--e-secondary)">
                        {formatDteScope(job.min_dte, job.max_dte)}
                      </span>
                      <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-mono-num text-(--e-ink)">
                        {formatCostUSD(job.cost_usd)}
                      </span>
                      <span className="text-sm font-mono-num text-(--e-ink)">
                        {job.symbols.join(', ')} · {job.from_date} → {job.to_date}
                      </span>
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      {isActive && (
                        <button
                          type="button"
                          disabled={isCanceling}
                          onClick={() => cancelMutation.mutate(job.id)}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-xs font-medium text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors"
                        >
                          {isCanceling ? (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          ) : (
                            <Square className="w-3 h-3" />
                          )}
                          <span>{isCanceling ? 'Canceling…' : 'Cancel'}</span>
                        </button>
                      )}
                      {(job.status === 'failed' || job.status === 'canceled') && (
                        <button
                          type="button"
                          disabled={isRetrying}
                          onClick={() => retryMutation.mutate(job)}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-50 transition-colors"
                        >
                          {isRetrying ? (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          ) : (
                            <RotateCcw className="w-3 h-3" />
                          )}
                          <span>{isRetrying ? 'Retrying…' : 'Retry'}</span>
                        </button>
                      )}
                    </div>
                  </div>

                  {/* Progress Bar */}
                  <div className="space-y-1.5">
                    <div className="h-1.5 w-full rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) overflow-hidden">
                      <div
                        className={`h-full transition-all duration-300 ${
                          job.status === 'failed'
                            ? 'bg-(--e-loss)'
                            : job.status === 'completed'
                              ? 'bg-(--e-profit)'
                              : 'bg-(--e-ink)'
                        }`}
                        style={{ width: `${job.status === 'completed' ? 100 : pct}%` }}
                      />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-(--e-muted) font-mono-num">
                      <span>
                        {done} / {job.total_units} days ({pct}%) · {job.completed_units} downloaded
                        · {job.skipped_units} cached · {formatBytes(job.bytes_written)} ·{' '}
                        {formatCostUSD(job.cost_usd)}
                      </span>
                      {job.current_item && (
                        <span className="text-(--e-secondary) truncate">{job.current_item}</span>
                      )}
                    </div>
                  </div>

                  {job.error_msg && (
                    <div className="text-xs text-(--e-loss) font-mono-num break-all">
                      {job.error_msg}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </section>

      {/* Section 1.5: Official Index Settlement Closes */}
      {inv?.index_closes && inv.index_closes.length > 0 && (
        <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface)">
          <div className="px-5 py-3.5 border-b border-(--e-hairline) flex items-center justify-between gap-3">
            <h3 className="text-base font-medium text-(--e-ink) inline-flex items-center gap-1.5">
              <span>Index Settlement Closes</span>
              <InfoTip term="index_settlement_closes" />
            </h3>
            <span className="text-xs text-(--e-muted) font-mono-num">indices/daily-close</span>
          </div>

          <div className="divide-y divide-(--e-hairline)">
            {inv.index_closes.map((ic: IndexCloseInventory) => {
              const isSyncing = syncingSeries === ic.series
              const totalApplicable = ic.covered_days + ic.missing_days
              const sourceLabels = (ic.sources ?? []).map(formatIndexCloseSource).join(' + ')
              return (
                <div
                  key={ic.series}
                  className="px-5 py-3.5 flex flex-wrap items-center justify-between gap-3"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium text-(--e-ink)">{ic.label}</span>
                      <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-mono-num text-(--e-secondary)">
                        {ic.series}
                      </span>
                      {ic.applies_to.map((sym) => (
                        <span
                          key={sym}
                          className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-mono-num text-(--e-muted)"
                        >
                          {formatIndexTargetLabel(sym)}
                        </span>
                      ))}
                      {totalApplicable > 0 && ic.missing_days === 0 && (
                        <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/40 bg-(--e-profit-fill) text-xs font-mono-num text-(--e-profit)">
                          Calibrated ({ic.covered_days}d)
                        </span>
                      )}
                      {totalApplicable > 0 && ic.missing_days > 0 && (
                        <span
                          title={
                            ic.missing_dates && ic.missing_dates.length > 0
                              ? `Missing official closes for: ${ic.missing_dates.join(', ')}`
                              : undefined
                          }
                          className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-caution-fill) text-xs font-mono-num text-(--e-caution)"
                        >
                          Missing {ic.missing_days}d
                        </span>
                      )}
                    </div>
                    <div className="text-xs font-mono-num text-(--e-muted)">
                      {ic.synced ? (
                        <>
                          {ic.min_date} → {ic.max_date} · {ic.trading_days} trading days ·{' '}
                          {formatBytes(ic.bytes)}
                          {sourceLabels ? ` · ${sourceLabels}` : ''}
                        </>
                      ) : (
                        'Not synced · 0DTE H2E settlement falls back to 15:59 Put-Call Parity'
                      )}
                    </div>
                  </div>

                  <button
                    type="button"
                    disabled={isSyncing}
                    onClick={() => syncIndexClosesMutation.mutate(ic.series)}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-50 transition-colors shrink-0"
                  >
                    {isSyncing ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <RefreshCw className="w-3.5 h-3.5" />
                    )}
                    <span>{isSyncing ? 'Syncing…' : 'Sync'}</span>
                  </button>
                </div>
              )
            })}
          </div>
        </section>
      )}

      {/* Section 2: Cached Inventory */}
      <section className="space-y-4">
        <div className="flex items-center justify-between gap-3">
          <h3 className="text-base font-medium text-(--e-ink)">Cached Inventory</h3>
          <div className="flex items-center gap-3">
            {inv && inv.symbols.length > 0 && (
              <button
                type="button"
                onClick={toggleAllSymbols}
                className="text-xs font-medium text-(--e-secondary) hover:text-(--e-ink) transition-colors"
              >
                {allExpanded ? 'Collapse All' : 'Expand All'}
              </button>
            )}
            <span className="text-xs text-(--e-muted) font-mono-num">
              {inv?.root_dir || 'data/market'}
            </span>
          </div>
        </div>

        {inventoryQuery.isError ? (
          <StatePanel
            kind="error"
            title="Failed to scan local Parquet cache"
            error={inventoryQuery.error}
            onRetry={() => inventoryQuery.refetch()}
          />
        ) : inventoryQuery.isLoading ? (
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface)">
            <StatePanel kind="loading" compact message="Scanning local Parquet cache…" />
          </div>
        ) : !inv || inv.symbols.length === 0 ? (
          <StatePanel
            kind="empty"
            title="No cached market data"
            message="Download 0DTE or multi-DTE 1-minute data once; partitions are reused across all experiments."
          />
        ) : (
          inv.symbols.map((sym) => {
            const symDeleting = deletingKey === sym.symbol
            const isExpanded = Boolean(expandedSymbols[sym.symbol])
            const minDate = sym.months.reduce(
              (acc, m) => (!acc || (m.min_date && m.min_date < acc) ? m.min_date : acc),
              '',
            )
            const maxDate = sym.months.reduce(
              (acc, m) => (!acc || (m.max_date && m.max_date > acc) ? m.max_date : acc),
              '',
            )
            return (
              <div
                key={sym.symbol}
                className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-hidden"
              >
                <div
                  className={`px-5 py-4 flex flex-wrap items-center justify-between gap-3 ${
                    isExpanded ? 'border-b border-(--e-hairline)' : ''
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => toggleSymbol(sym.symbol)}
                    aria-expanded={isExpanded}
                    className="flex-1 min-w-0 text-left flex items-start gap-2.5 group"
                  >
                    {isExpanded ? (
                      <ChevronDown className="w-4 h-4 mt-1.5 text-(--e-muted) group-hover:text-(--e-ink) shrink-0 transition-colors" />
                    ) : (
                      <ChevronRight className="w-4 h-4 mt-1.5 text-(--e-muted) group-hover:text-(--e-ink) shrink-0 transition-colors" />
                    )}
                    <div className="space-y-1.5 min-w-0">
                      <div className="flex flex-wrap items-center gap-3">
                        <span className="font-serif-editorial text-xl text-(--e-ink)">
                          {sym.symbol}
                        </span>
                        <span className="text-xs font-mono-num text-(--e-muted)">
                          {minDate && maxDate ? `${minDate} → ${maxDate} · ` : ''}
                          {sym.complete_days} complete days ({sym.months.length} mo) ·{' '}
                          {sym.option_exp_files} exp files · {formatBytes(sym.total_bytes)}
                          {sym.min_dte !== undefined && sym.max_dte !== undefined
                            ? ` · ${sym.min_dte === sym.max_dte ? `${sym.min_dte}D` : `${sym.min_dte}–${sym.max_dte}D`}`
                            : ''}
                        </span>
                      </div>
                      <DteBucketPills
                        buckets={sym.dte_buckets}
                        completeDays={sym.complete_days}
                        mode="symbol"
                      />
                    </div>
                  </button>

                  <button
                    type="button"
                    disabled={symDeleting}
                    onClick={() => {
                      deleteMutation.reset()
                      setConfirmDeleteTarget({
                        kind: 'symbol',
                        key: sym.symbol,
                        symbol: sym.symbol,
                        completeDays: sym.complete_days,
                        bytes: sym.total_bytes,
                      })
                    }}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-loss) hover:border-(--e-loss)/50 disabled:opacity-50 transition-colors shrink-0"
                  >
                    {symDeleting ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Trash2 className="w-3.5 h-3.5" />
                    )}
                    <span>Delete {sym.symbol}</span>
                  </button>
                </div>

                {isExpanded && (
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="border-b border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-muted) uppercase tracking-wider">
                          <th className="text-left px-5 py-2.5 font-medium">Month</th>
                          <th className="text-left px-4 py-2.5 font-medium">Date Span</th>
                          <th className="text-right px-4 py-2.5 font-medium">Complete Days</th>
                          <th className="text-left px-4 py-2.5 font-medium">
                            <span className="inline-flex items-center gap-1">
                              DTE Coverage <InfoTip term="dte_coverage" />
                            </span>
                          </th>
                          <th className="text-right px-4 py-2.5 font-medium">Exp Files</th>
                          <th className="text-right px-4 py-2.5 font-medium">Disk Size</th>
                          <th className="text-right px-5 py-2.5 font-medium">Action</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-(--e-hairline)">
                        {sym.months.map((m: MonthInventory) => {
                          const rowKey = `${sym.symbol}:${m.month}`
                          const rowDeleting = deletingKey === rowKey || symDeleting
                          return (
                            <tr key={m.month} className="hover:bg-(--e-subtle)/40">
                              <td className="px-5 py-2.5 font-mono-num font-medium text-(--e-ink)">
                                {m.month}
                              </td>
                              <td className="px-4 py-2.5 font-mono-num text-(--e-secondary)">
                                {m.min_date} → {m.max_date}
                              </td>
                              <td className="px-4 py-2.5 text-right font-mono-num text-(--e-ink)">
                                {m.complete_days} / {m.total_days}
                              </td>
                              <td className="px-4 py-2.5">
                                <DteBucketPills
                                  buckets={m.dte_buckets}
                                  completeDays={m.complete_days}
                                  mode="month"
                                  monthSpan={
                                    m.min_dte !== undefined && m.max_dte !== undefined
                                      ? { minDte: m.min_dte, maxDte: m.max_dte }
                                      : undefined
                                  }
                                />
                              </td>
                              <td
                                className="px-4 py-2.5 text-right font-mono-num text-(--e-secondary)"
                                title={
                                  m.min_dte !== undefined && m.max_dte !== undefined
                                    ? `DTE range: ${m.min_dte}–${m.max_dte} DTE`
                                    : undefined
                                }
                              >
                                {m.option_exp_files}
                              </td>
                              <td className="px-4 py-2.5 text-right font-mono-num text-(--e-ink)">
                                {formatBytes(m.bytes)}
                              </td>
                              <td className="px-5 py-2.5 text-right">
                                <button
                                  type="button"
                                  disabled={rowDeleting}
                                  onClick={() => {
                                    const bounds = monthDateBounds(m.month)
                                    deleteMutation.reset()
                                    setConfirmDeleteTarget({
                                      kind: 'month',
                                      key: rowKey,
                                      symbol: sym.symbol,
                                      month: m.month,
                                      fromDate: bounds.from_date,
                                      toDate: bounds.to_date,
                                      bytes: m.bytes,
                                    })
                                  }}
                                  className="inline-flex items-center gap-1 text-xs text-(--e-loss) hover:underline disabled:opacity-50"
                                >
                                  {rowDeleting ? (
                                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                                  ) : (
                                    <Trash2 className="w-3.5 h-3.5" />
                                  )}
                                  <span>Delete</span>
                                </button>
                              </td>
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>
            )
          })
        )}
      </section>

      {confirmDeleteTarget && (
        <ConfirmModal
          title={
            confirmDeleteTarget.kind === 'symbol'
              ? `Delete All ${confirmDeleteTarget.symbol} Cache`
              : `Delete ${confirmDeleteTarget.symbol} (${confirmDeleteTarget.month})`
          }
          description={
            confirmDeleteTarget.kind === 'symbol' ? (
              <>
                Permanently remove all cached Parquet partitions for{' '}
                <span className="font-mono-num font-medium text-(--e-ink)">
                  {confirmDeleteTarget.symbol}
                </span>{' '}
                ({confirmDeleteTarget.completeDays} complete days,{' '}
                {formatBytes(confirmDeleteTarget.bytes)})? Re-downloading from your data provider
                may incur additional API cost.
              </>
            ) : (
              <>
                Permanently remove cached partitions for{' '}
                <span className="font-mono-num font-medium text-(--e-ink)">
                  {confirmDeleteTarget.symbol}
                </span>{' '}
                in <span className="font-mono-num text-(--e-ink)">{confirmDeleteTarget.month}</span>{' '}
                ({formatBytes(confirmDeleteTarget.bytes)})? Re-downloading may incur additional API
                cost.
              </>
            )
          }
          confirmLabel={
            confirmDeleteTarget.kind === 'symbol'
              ? `Delete ${confirmDeleteTarget.symbol}`
              : `Delete ${confirmDeleteTarget.month}`
          }
          tone="danger"
          isPending={deleteMutation.isPending}
          error={
            deleteMutation.error instanceof Error
              ? deleteMutation.error.message
              : deleteMutation.error
                ? String(deleteMutation.error)
                : null
          }
          onConfirm={() => deleteMutation.mutate(confirmDeleteTarget)}
          onClose={() => {
            deleteMutation.reset()
            setConfirmDeleteTarget(null)
          }}
        />
      )}

      {downloadOpen && (
        <DownloadJobModal
          sources={marketDataSources}
          onClose={() => setDownloadOpen(false)}
          onCreated={() => {
            setDownloadOpen(false)
            queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
          }}
        />
      )}
    </div>
  )
}
