import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Database, Download, Loader2, RotateCcw, Square, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import {
  api,
  type CreateMarketDataJobPayload,
  type MarketDataJob,
  type MarketDataSource,
  type MonthInventory,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS } from '../ui/Modal'

type DtePreset = '0dte' | 'weekly' | 'monthly' | 'full'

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

function formatUSD(cost: number): string {
  if (!cost || cost <= 0) return '$0.00'
  if (cost < 1) return `$${cost.toFixed(4)}`
  return `$${cost.toFixed(2)}`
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

function statusBadgeClass(status: MarketDataJob['status']): string {
  switch (status) {
    case 'running':
    case 'queued':
      return 'border-(--e-caution)/40 bg-(--e-caution-fill) text-(--e-caution)'
    case 'completed':
      return 'border-(--e-profit)/40 bg-(--e-profit-fill) text-(--e-profit)'
    case 'failed':
      return 'border-(--e-loss)/40 bg-(--e-loss-fill) text-(--e-loss)'
    default:
      return 'border-(--e-hairline) bg-(--e-canvas) text-(--e-muted)'
  }
}

export function MarketDataView() {
  const queryClient = useQueryClient()
  const [downloadOpen, setDownloadOpen] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)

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
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
    },
    onError: (err: Error) => setActionError(err.message),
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
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
    },
    onError: (err: Error) => setActionError(err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (payload: { symbol?: string; from_date?: string; to_date?: string }) =>
      api.deleteMarketDataPartitions(payload),
    onSuccess: () => {
      setActionError(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataInventory })
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
    },
    onError: (err: Error) => setActionError(err.message),
  })

  const inv = inventoryQuery.data
  const jobs = jobsQuery.data ?? []
  const activeJobs = jobs.filter((j) => j.status === 'running' || j.status === 'queued')
  const recentJobs = jobs.filter((j) => j.status !== 'running' && j.status !== 'queued')
  const marketDataSources = settingsQuery.data?.market_data?.sources ?? []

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

        <button
          type="button"
          onClick={() => setDownloadOpen(true)}
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
        >
          <Download className="w-4 h-4" />
          <span>Download Data</span>
        </button>
      </div>

      {/* KPI Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
          <div className="text-xs uppercase tracking-wider text-(--e-muted)">Cached Symbols</div>
          <div className="font-mono-num text-2xl text-(--e-ink) mt-1">
            {inv?.total_symbols ?? 0}
          </div>
        </div>
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
          <div className="text-xs uppercase tracking-wider text-(--e-muted)">Complete Days</div>
          <div className="font-mono-num text-2xl text-(--e-ink) mt-1">
            {inv?.total_complete_days ?? 0}
          </div>
        </div>
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
          <div className="text-xs uppercase tracking-wider text-(--e-muted)">Disk Usage</div>
          <div className="font-mono-num text-2xl text-(--e-ink) mt-1">
            {formatBytes(inv?.total_bytes ?? 0)}
          </div>
        </div>
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
          <div className="text-xs uppercase tracking-wider text-(--e-muted)">Active Jobs</div>
          <div className="font-mono-num text-2xl text-(--e-ink) mt-1 flex items-center gap-2">
            <span>{activeJobs.length}</span>
            {activeJobs.length > 0 && (
              <Loader2 className="w-4 h-4 animate-spin text-(--e-caution)" />
            )}
          </div>
        </div>
      </div>

      {actionError && (
        <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-4 py-3 flex items-center justify-between gap-3 text-sm text-(--e-loss)">
          <span>{actionError}</span>
          <button
            type="button"
            onClick={() => setActionError(null)}
            className="text-(--e-loss) hover:opacity-75 shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      )}

      {/* Section 1: Download Jobs */}
      <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface)">
        <div className="px-5 py-3.5 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <h3 className="text-base font-medium text-(--e-ink)">Download Jobs</h3>
          <span className="text-xs text-(--e-muted) font-mono-num">
            {activeJobs.length} active · {recentJobs.length} recent
          </span>
        </div>

        {jobsQuery.isLoading ? (
          <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            <span>Loading download jobs...</span>
          </div>
        ) : jobs.length === 0 ? (
          <div className="p-8 text-center text-sm text-(--e-muted)">
            No download jobs yet. Click <strong>Download Data</strong> to fetch DTE-filtered
            1-minute partitions from Databento.
          </div>
        ) : (
          <div className="divide-y divide-(--e-hairline)">
            {jobs.map((job) => {
              const done = job.completed_units + job.skipped_units
              const pct =
                job.total_units > 0 ? Math.min(100, Math.round((done / job.total_units) * 100)) : 0
              const isActive = job.status === 'running' || job.status === 'queued'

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
                        {formatUSD(job.cost_usd)}
                      </span>
                      <span className="text-sm font-mono-num text-(--e-ink)">
                        {job.symbols.join(', ')} · {job.from_date} → {job.to_date}
                      </span>
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      {isActive && (
                        <button
                          type="button"
                          disabled={cancelMutation.isPending}
                          onClick={() => cancelMutation.mutate(job.id)}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-xs font-medium text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                        >
                          <Square className="w-3 h-3" />
                          <span>Cancel</span>
                        </button>
                      )}
                      {(job.status === 'failed' || job.status === 'canceled') && (
                        <button
                          type="button"
                          disabled={retryMutation.isPending}
                          onClick={() => retryMutation.mutate(job)}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                        >
                          <RotateCcw className="w-3 h-3" />
                          <span>Retry</span>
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
                        {formatUSD(job.cost_usd)}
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

      {/* Section 2: Cached Inventory */}
      <section className="space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="text-base font-medium text-(--e-ink)">Cached Inventory</h3>
          <span className="text-xs text-(--e-muted) font-mono-num">
            {inv?.root_dir || 'data/market'}
          </span>
        </div>

        {inventoryQuery.isLoading ? (
          <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            <span>Scanning local Parquet cache...</span>
          </div>
        ) : !inv || inv.symbols.length === 0 ? (
          <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center space-y-2">
            <Database className="w-6 h-6 text-(--e-muted) mx-auto" />
            <p className="text-sm text-(--e-ink) font-medium">No cached market data</p>
            <p className="text-sm text-(--e-muted)">
              Download 0DTE or multi-DTE 1-minute data once; partitions are reused across all
              experiments.
            </p>
          </div>
        ) : (
          inv.symbols.map((sym) => (
            <div
              key={sym.symbol}
              className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden"
            >
              <div className="px-5 py-4 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-3">
                    <span className="font-serif-editorial text-xl text-(--e-ink)">
                      {sym.symbol}
                    </span>
                    <span className="text-xs font-mono-num text-(--e-muted)">
                      {sym.complete_days} complete days · {sym.option_exp_files} exp files ·{' '}
                      {formatBytes(sym.total_bytes)}
                      {sym.min_dte !== undefined && sym.max_dte !== undefined
                        ? ` · ${sym.min_dte === sym.max_dte ? `${sym.min_dte}D` : `${sym.min_dte}–${sym.max_dte}D`}`
                        : ''}
                    </span>
                  </div>
                  {sym.dte_buckets && sym.dte_buckets.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      {sym.dte_buckets.map((b) => {
                        const isPartial = sym.complete_days > 0 && b.days < sym.complete_days
                        return (
                          <span
                            key={b.key}
                            title={`${b.label}: ${b.days}/${sym.complete_days} complete days (${b.exp_files} expiration files)`}
                            className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border text-xs font-mono-num ${
                              isPartial
                                ? 'border-(--e-caution)/45 bg-(--e-caution)/10 text-(--e-caution)'
                                : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-ink)'
                            }`}
                          >
                            <span>{b.label}</span>
                            <span className={isPartial ? 'text-(--e-caution)' : 'text-(--e-muted)'}>
                              {b.days}d
                            </span>
                          </span>
                        )
                      })}
                    </div>
                  )}
                </div>

                <button
                  type="button"
                  disabled={deleteMutation.isPending}
                  onClick={() => deleteMutation.mutate({ symbol: sym.symbol })}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-loss) hover:border-(--e-loss)/50 transition-colors"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>Delete {sym.symbol}</span>
                </button>
              </div>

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
                    {sym.months.map((m: MonthInventory) => (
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
                          {m.dte_buckets && m.dte_buckets.length > 0 ? (
                            <div className="flex flex-wrap items-center gap-1.5">
                              {m.dte_buckets.map((b) => {
                                const isPartial = m.complete_days > 0 && b.days < m.complete_days
                                return (
                                  <span
                                    key={b.key}
                                    title={`${b.label}: ${b.days}/${m.complete_days} days · ${b.exp_files} exp files${
                                      m.min_dte !== undefined && m.max_dte !== undefined
                                        ? ` (month span ${m.min_dte}–${m.max_dte} DTE)`
                                        : ''
                                    }`}
                                    className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border text-xs font-mono-num ${
                                      isPartial
                                        ? 'border-(--e-caution)/45 bg-(--e-caution)/10 text-(--e-caution)'
                                        : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-ink)'
                                    }`}
                                  >
                                    <span>{b.label}</span>
                                    {isPartial && (
                                      <span>
                                        {b.days}/{m.complete_days}d
                                      </span>
                                    )}
                                  </span>
                                )
                              })}
                            </div>
                          ) : (
                            <span className="text-xs font-mono-num text-(--e-muted)">—</span>
                          )}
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
                            disabled={deleteMutation.isPending}
                            onClick={() => {
                              const bounds = monthDateBounds(m.month)
                              deleteMutation.mutate({
                                symbol: sym.symbol,
                                from_date: bounds.from_date,
                                to_date: bounds.to_date,
                              })
                            }}
                            className="inline-flex items-center gap-1 text-xs text-(--e-loss) hover:underline"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                            <span>Delete</span>
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ))
        )}
      </section>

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

function DownloadJobModal({
  sources,
  onClose,
  onCreated,
}: {
  sources: MarketDataSource[]
  onClose: () => void
  onCreated: () => void
}) {
  const configuredSources = sources.filter((s) => s.configured)
  const [provider, setProvider] = useState(configuredSources[0]?.provider ?? '')
  const [symbolsText, setSymbolsText] = useState('SPY')
  const [fromDate, setFromDate] = useState('2026-11-01')
  const [toDate, setToDate] = useState('2026-11-30')
  const [preset, setPreset] = useState<DtePreset>('0dte')
  const [force, setForce] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const effectiveProvider = configuredSources.some((s) => s.provider === provider)
    ? provider
    : (configuredSources[0]?.provider ?? '')

  const createMutation = useMutation({
    mutationFn: (payload: CreateMarketDataJobPayload) => api.createMarketDataJob(payload),
    onSuccess: () => onCreated(),
    onError: (err: Error) => setError(err.message),
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    if (!effectiveProvider) {
      setError(
        'No market data source is configured. Configure one in Settings → Market Data first.',
      )
      return
    }
    const symbols = symbolsText
      .split(/[\s,]+/)
      .map((s) => s.trim().toUpperCase())
      .filter(Boolean)
    if (symbols.length === 0) {
      setError('Enter at least one ticker symbol.')
      return
    }

    let minDte = 0
    let maxDte = 0
    if (preset === 'weekly') {
      minDte = 0
      maxDte = 7
    } else if (preset === 'monthly') {
      minDte = 0
      maxDte = 45
    } else if (preset === 'full') {
      minDte = 0
      maxDte = -1
    }

    createMutation.mutate({
      provider: effectiveProvider,
      symbols,
      from_date: fromDate,
      to_date: toDate,
      min_dte: minDte,
      max_dte: maxDte,
      force,
    })
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div className="w-full max-w-lg rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-6 py-4 border-b border-(--e-hairline) flex items-center justify-between">
          <div>
            <h3 className="font-serif-editorial text-xl text-(--e-ink)">Download Market Data</h3>
            <p className="text-xs text-(--e-muted) mt-0.5">
              Concurrent, singleflight-deduplicated, Zstd-compressed Parquet partitions.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle)"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="p-6 space-y-4">
          <div className="space-y-1.5">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Data Source</span>
              <select
                value={effectiveProvider}
                onChange={(e) => setProvider(e.target.value)}
                disabled={configuredSources.length === 0}
                className={`${INPUT_CLASS} disabled:opacity-50 disabled:cursor-not-allowed`}
              >
                {configuredSources.length === 0 ? (
                  <option value="">No market data source configured</option>
                ) : (
                  configuredSources.map((src) => (
                    <option key={src.provider} value={src.provider}>
                      {src.label} ({src.key_set ? 'SQLite' : src.env_var})
                    </option>
                  ))
                )}
              </select>
            </label>
            {configuredSources.length === 0 && (
              <div className="rounded-(--r-sm) border border-(--e-caution)/40 bg-(--e-caution-fill) px-3.5 py-2.5 text-xs text-(--e-caution)">
                No historical market data source is configured yet. Open{' '}
                <strong>Settings → Market Data</strong> to add a data source before downloading.
              </div>
            )}
          </div>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Symbols (comma-separated)</span>
            <input
              type="text"
              value={symbolsText}
              onChange={(e) => setSymbolsText(e.target.value)}
              placeholder="SPY, QQQ"
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </label>

          <div className="grid grid-cols-2 gap-3">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">From Date</span>
              <input
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">To Date</span>
              <input
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
          </div>

          <div className="space-y-1.5">
            <span className="inline-flex items-center gap-1 text-sm text-(--e-secondary) font-medium">
              Expiration DTE Scope <InfoTip term="dte_scope" />
            </span>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              {(
                [
                  { id: '0dte', label: '0DTE Only' },
                  { id: 'weekly', label: '0–7 DTE' },
                  { id: 'monthly', label: '0–45 DTE' },
                  { id: 'full', label: 'Full Chain' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setPreset(opt.id)}
                  className={`px-3 py-2 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                    preset === opt.id
                      ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                      : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:border-(--e-hairline-strong)'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
            <p className="text-xs text-(--e-muted)">
              0DTE Only fetches only same-day expirations (~0.36 MB/day Zstd, ~95% lower Databento
              cost).
            </p>
          </div>

          <label className="flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer">
            <input
              type="checkbox"
              checked={force}
              onChange={(e) => setForce(e.target.checked)}
              className="accent-(--e-ink)"
            />
            <span>Force re-download existing partitions</span>
          </label>

          {error && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
              {error}
            </div>
          )}

          <div className="pt-3 border-t border-(--e-hairline) flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) hover:border-(--e-hairline-strong)"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createMutation.isPending || configuredSources.length === 0}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50"
            >
              {createMutation.isPending && <Loader2 className="w-4 h-4 animate-spin" />}
              <span>Start Download</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
