import { useMutation } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { api, type CreateMarketDataJobPayload, type MarketDataSource } from '../../lib/api'
import { BTN_PRIMARY_CLASS, BTN_SECONDARY_CLASS, INPUT_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'
import { Modal, ModalBody, ModalFooter } from '../ui/Modal'

type DtePreset = '0dte' | 'weekly' | 'monthly' | 'full'

const DTE_PRESET_OPTIONS: ReadonlyArray<{
  id: DtePreset
  label: string
  helper: string
}> = [
  {
    id: '0dte',
    label: '0DTE Only',
    helper:
      '0DTE Only fetches only same-day expirations (~0.36 MB/day Zstd, lowest bandwidth and provider cost).',
  },
  {
    id: 'weekly',
    label: '0–7 DTE',
    helper:
      '0–7 DTE fetches same-day through weekly expirations (balanced footprint for short-DTE strategies).',
  },
  {
    id: 'monthly',
    label: '0–45 DTE',
    helper:
      '0–45 DTE fetches expirations up to 45 DTE (covers standard monthly income and spread strategies).',
  },
  {
    id: 'full',
    label: 'Full Chain',
    helper:
      'Full Chain fetches all available expirations per trading day (largest cache footprint and provider cost).',
  },
]

function toIsoDate(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function defaultDateRange(): { from: string; to: string } {
  const end = new Date()
  end.setDate(end.getDate() - 1)
  const start = new Date(end)
  start.setDate(start.getDate() - 29)
  return { from: toIsoDate(start), to: toIsoDate(end) }
}

export interface DownloadJobModalProps {
  sources: MarketDataSource[]
  onClose: () => void
  onCreated: () => void
}

export function DownloadJobModal({ sources, onClose, onCreated }: DownloadJobModalProps) {
  const configuredSources = sources.filter((s) => s.configured)
  const [defaultRange] = useState(defaultDateRange)
  const [provider, setProvider] = useState(configuredSources[0]?.provider ?? '')
  const [symbolsText, setSymbolsText] = useState('SPY')
  const [fromDate, setFromDate] = useState(defaultRange.from)
  const [toDate, setToDate] = useState(defaultRange.to)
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

  const activePresetMeta =
    DTE_PRESET_OPTIONS.find((opt) => opt.id === preset) ?? DTE_PRESET_OPTIONS[0]

  const handleSubmit = (e: FormEvent) => {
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
    if (!fromDate || !toDate) {
      setError('Select both From Date and To Date.')
      return
    }
    if (fromDate > toDate) {
      setError('From Date must be on or before To Date.')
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
    <Modal
      title="Download Market Data"
      subtitle="Concurrent, singleflight-deduplicated, Zstd-compressed Parquet partitions."
      maxWidthClass="max-w-lg"
      preventClose={createMutation.isPending}
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="flex flex-col flex-1 min-h-0">
        <ModalBody className="space-y-4">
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

          <div className="space-y-1.5">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Symbols (comma-separated)</span>
              <input
                type="text"
                value={symbolsText}
                onChange={(e) => setSymbolsText(e.target.value)}
                placeholder="SPY, XSP, QQQ"
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
            <p className="text-xs text-(--e-muted)">
              Index symbols such as <span className="font-mono-num">XSP</span> download 1m index
              bars from Databento <span className="font-mono-num">DBIX.CORE</span> and OPRA options
              from <span className="font-mono-num">OPRA.PILLAR</span>.
            </p>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">From Date</span>
              <input
                type="date"
                value={fromDate}
                max={toDate || undefined}
                onChange={(e) => {
                  setFromDate(e.target.value)
                  if (error) setError(null)
                }}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">To Date</span>
              <input
                type="date"
                value={toDate}
                min={fromDate || undefined}
                onChange={(e) => {
                  setToDate(e.target.value)
                  if (error) setError(null)
                }}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
          </div>

          <div className="space-y-1.5">
            <span className="inline-flex items-center gap-1 text-sm text-(--e-secondary) font-medium">
              Expiration DTE Scope <InfoTip term="dte_scope" />
            </span>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              {DTE_PRESET_OPTIONS.map((opt) => (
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
            <p className="text-xs text-(--e-muted)">{activePresetMeta.helper}</p>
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
            <div
              role="alert"
              className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)"
            >
              {error}
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <button
            type="button"
            disabled={createMutation.isPending}
            onClick={onClose}
            className={BTN_SECONDARY_CLASS}
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={createMutation.isPending || configuredSources.length === 0}
            className={BTN_PRIMARY_CLASS}
          >
            {createMutation.isPending && <Loader2 className="w-4 h-4 animate-spin" />}
            <span>Start Download</span>
          </button>
        </ModalFooter>
      </form>
    </Modal>
  )
}
