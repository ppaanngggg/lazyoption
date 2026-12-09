import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Download, Loader2, Trash2, X } from 'lucide-react'
import { api, type MarketDataStatus } from '../../lib/api'

interface MarketDataModalProps {
  status: MarketDataStatus | undefined
  onClose: () => void
}

export function MarketDataModal({ status, onClose }: MarketDataModalProps) {
  const queryClient = useQueryClient()
  const [symbolsInput, setSymbolsInput] = useState(
    status?.symbols && status.symbols.length > 0 ? status.symbols.join(', ') : 'SPY',
  )
  const [fromDate, setFromDate] = useState(status?.min_date || '2025-01-01')
  const [toDate, setToDate] = useState(status?.max_date || '2025-01-31')
  const [apiKey, setApiKey] = useState('')
  const [force, setForce] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)

  const downloadMutation = useMutation({
    mutationFn: () => {
      const symbols = symbolsInput
        .split(',')
        .map((s) => s.trim().toUpperCase())
        .filter(Boolean)
      return api.downloadMarketData({
        api_key: apiKey.trim() || undefined,
        symbols,
        from_date: fromDate,
        to_date: toDate,
        force,
      })
    },
    onSuccess: (res) => {
      queryClient.invalidateQueries({ queryKey: ['market-data-status'] })
      setNotice(
        `Synced: ${res.summary.DownloadedFiles} downloaded, ${res.summary.SkippedFiles} cached, ${res.summary.RowsWritten.toLocaleString()} rows written.`,
      )
    },
  })

  const clearMutation = useMutation({
    mutationFn: api.clearMarketData,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['market-data-status'] })
      setNotice('Local Parquet market lake cleared.')
    },
  })

  const inputClass =
    'mt-1.5 w-full rounded-[var(--r-sm)] bg-[var(--e-canvas)] border border-[var(--e-hairline)] px-3 py-2 text-xs text-[var(--e-ink)] placeholder:text-[var(--e-muted)] focus:outline-none focus:border-[var(--e-hairline-strong)]'

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/55"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl max-h-[88vh] flex flex-col rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-6 py-4 border-b border-[var(--e-hairline)] flex items-start justify-between gap-4">
          <div>
            <h2 className="font-serif-editorial text-xl font-normal tracking-tight text-[var(--e-ink)]">
              Databento Offline Market Lake
            </h2>
            <p className="text-xs text-[var(--e-secondary)] mt-1">
              Download 1-minute OPRA option quotes, open interest, and equity bars into partitioned local Parquet files.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
            title="Close"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-6 overflow-y-auto space-y-5">
          {/* Current Status */}
          <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-3.5 space-y-2 text-xs">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-[var(--e-ink)]">Local Cache Status</span>
              {status?.exists && (
                <button
                  type="button"
                  onClick={() => {
                    setNotice(null)
                    clearMutation.mutate()
                  }}
                  disabled={clearMutation.isPending}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded-[var(--r-sm)] border border-[var(--e-hairline)] text-[11px] text-[var(--e-loss)] hover:bg-[var(--e-loss-fill)] transition-colors"
                >
                  <Trash2 className="w-3 h-3" />
                  Clear Cache
                </button>
              )}
            </div>
            {status?.exists ? (
              <div className="grid grid-cols-2 gap-2 font-mono-num text-[11px] text-[var(--e-secondary)]">
                <div>Symbols: {status.symbols.join(', ') || '—'}</div>
                <div>
                  Window: {status.min_date} → {status.max_date}
                </div>
                <div>Option Quote Files: {status.option_quote_files}</div>
                <div>
                  Underlying / OI Files: {status.underlying_files} / {status.oi_files}
                </div>
              </div>
            ) : (
              <p className="text-[var(--e-muted)]">
                No offline Parquet files cached yet at <code className="font-mono-num">{status?.root_dir || './data/market'}</code>.
              </p>
            )}
          </div>

          <form
            onSubmit={(e) => {
              e.preventDefault()
              setNotice(null)
              downloadMutation.mutate()
            }}
            className="space-y-4"
          >
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                Symbols (comma-separated)
              </span>
              <input
                type="text"
                value={symbolsInput}
                onChange={(e) => setSymbolsInput(e.target.value)}
                placeholder="SPY, QQQ, AAPL"
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>

            <div className="grid grid-cols-2 gap-4">
              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">From Date</span>
                <input
                  type="date"
                  value={fromDate}
                  onChange={(e) => setFromDate(e.target.value)}
                  className={`${inputClass} font-mono-num`}
                  required
                />
              </label>
              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">To Date</span>
                <input
                  type="date"
                  value={toDate}
                  onChange={(e) => setToDate(e.target.value)}
                  className={`${inputClass} font-mono-num`}
                  required
                />
              </label>
            </div>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                Databento API Key (optional if DATABENTO_API_KEY env is set)
              </span>
              <input
                type="password"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder="db-..."
                className={`${inputClass} font-mono-num`}
              />
            </label>

            <label className="flex items-center gap-2 text-xs text-[var(--e-secondary)] cursor-pointer">
              <input
                type="checkbox"
                checked={force}
                onChange={(e) => setForce(e.target.checked)}
                className="accent-[var(--e-ink)]"
              />
              <span>Force re-download existing cached dates</span>
            </label>

            {notice && (
              <div className="rounded-[var(--r-sm)] border border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] px-3 py-2 text-xs text-[var(--e-profit)]">
                {notice}
              </div>
            )}
            {downloadMutation.isError && (
              <div className="rounded-[var(--r-sm)] border border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] px-3 py-2 text-xs text-[var(--e-loss)]">
                {(downloadMutation.error as Error).message}
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-2 border-t border-[var(--e-hairline)]">
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-2 rounded-[var(--r-sm)] border border-[var(--e-hairline)] text-xs text-[var(--e-secondary)] hover:text-[var(--e-ink)] transition-colors"
              >
                Close
              </button>
              <button
                type="submit"
                disabled={downloadMutation.isPending}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
              >
                {downloadMutation.isPending ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Download className="w-3.5 h-3.5" />
                )}
                {downloadMutation.isPending ? 'Downloading...' : 'Download & Cache'}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  )
}
