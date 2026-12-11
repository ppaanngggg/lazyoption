import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Download, Loader2, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api, type MarketDataStatus } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface MarketDataModalProps {
  status: MarketDataStatus | undefined
  onClose: () => void
}

export function MarketDataModal({ status, onClose }: MarketDataModalProps) {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })
  const [symbolsInput, setSymbolsInput] = useState(
    status?.symbols && status.symbols.length > 0 ? status.symbols.join(', ') : 'SPY',
  )
  const [fromDate, setFromDate] = useState(status?.min_date || '2025-01-01')
  const [toDate, setToDate] = useState(status?.max_date || '2025-01-31')
  const [apiKey, setApiKey] = useState('')
  const [useCustomKey, setUseCustomKey] = useState(false)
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
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
      setNotice(
        `Synced: ${res.summary.DownloadedFiles} downloaded, ${res.summary.SkippedFiles} cached, ${res.summary.RowsWritten.toLocaleString()} rows written.`,
      )
    },
  })

  const clearMutation = useMutation({
    mutationFn: api.clearMarketData,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
      setNotice('Local Parquet market lake cleared.')
    },
  })

  const inputClass = INPUT_CLASS

  return (
    <Modal
      title="Databento Offline Market Lake"
      subtitle="Download 1-minute OPRA option quotes, open interest, and equity bars into partitioned local Parquet files."
      maxWidthClass="max-w-xl"
      onClose={onClose}
    >
      <div className="p-6 overflow-y-auto space-y-5">
        {/* Current Status */}
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2 text-sm">
          <div className="flex items-center justify-between gap-2">
            <span className="font-medium text-(--e-ink)">Local Cache Status</span>
            {status?.exists && (
              <button
                type="button"
                onClick={() => {
                  setNotice(null)
                  clearMutation.mutate()
                }}
                disabled={clearMutation.isPending}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-xs text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
              >
                <Trash2 className="w-3.5 h-3.5" />
                Clear Cache
              </button>
            )}
          </div>
          {status?.exists ? (
            <div className="grid grid-cols-2 gap-2 font-mono-num text-xs text-(--e-secondary)">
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
            <p className="text-(--e-muted)">
              No offline Parquet files cached yet at{' '}
              <code className="font-mono-num">{status?.root_dir || './data/market'}</code>.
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
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Symbols (comma-separated)</span>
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
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">From Date</span>
              <input
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">To Date</span>
              <input
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
          </div>

          {(() => {
            const hasSavedKey = Boolean(
              settingsQuery.data?.databento_api_key_set || settingsQuery.data?.databento_env_set,
            )
            if (hasSavedKey && !useCustomKey) {
              return (
                <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm">
                  <span className="inline-flex items-center gap-2 text-(--e-ink) min-w-0">
                    <CheckCircle2 className="w-4 h-4 text-(--e-profit) shrink-0" />
                    <span className="truncate">
                      {settingsQuery.data?.databento_api_key_set
                        ? 'Using Databento API key from Settings'
                        : 'Using DATABENTO_API_KEY from environment'}
                    </span>
                  </span>
                  <button
                    type="button"
                    onClick={() => setUseCustomKey(true)}
                    className="text-xs text-(--e-muted) hover:text-(--e-ink) transition-colors shrink-0"
                  >
                    Use another key
                  </button>
                </div>
              )
            }
            return (
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-sm">
                  <span className="text-(--e-secondary) font-medium">Databento API Key</span>
                  {hasSavedKey && (
                    <button
                      type="button"
                      onClick={() => {
                        setUseCustomKey(false)
                        setApiKey('')
                      }}
                      className="text-xs text-(--e-muted) hover:text-(--e-ink) transition-colors"
                    >
                      Use saved key
                    </button>
                  )}
                </div>
                <input
                  type="password"
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  placeholder="Enter Databento API key (db-...)"
                  className={`${inputClass} mt-0 font-mono-num`}
                />
              </div>
            )
          })()}

          <label className="flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer">
            <input
              type="checkbox"
              checked={force}
              onChange={(e) => setForce(e.target.checked)}
              className="accent-(--e-ink)"
            />
            <span>Force re-download existing cached dates</span>
          </label>

          {notice && (
            <div className="rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) px-3 py-2 text-sm text-(--e-profit)">
              {notice}
            </div>
          )}
          {downloadMutation.isError && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {(downloadMutation.error as Error).message}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
            >
              Close
            </button>
            <button
              type="submit"
              disabled={downloadMutation.isPending}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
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
    </Modal>
  )
}
