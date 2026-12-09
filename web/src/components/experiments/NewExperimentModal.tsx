import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Play, X } from 'lucide-react'
import { api, type CreateExperimentPayload, type Experiment, type MarketDataStatus } from '../../lib/api'

interface NewExperimentModalProps {
  marketStatus: MarketDataStatus | undefined
  initialExperiment?: Experiment | null
  onCreated: (exp: Experiment) => void
  onClose: () => void
}

export function NewExperimentModal({
  marketStatus,
  initialExperiment,
  onCreated,
  onClose,
}: NewExperimentModalProps) {
  const queryClient = useQueryClient()
  const strategiesQuery = useQuery({
    queryKey: ['strategies'],
    queryFn: api.getStrategies,
  })
  const strategies = strategiesQuery.data ?? []

  const [name, setName] = useState(
    initialExperiment ? `${initialExperiment.name} (Copy)` : '',
  )
  const [fromDate, setFromDate] = useState(
    initialExperiment?.from_date || marketStatus?.min_date || '2025-01-01',
  )
  const [toDate, setToDate] = useState(
    initialExperiment?.to_date || marketStatus?.max_date || '2025-01-31',
  )
  const [cronSpec, setCronSpec] = useState(initialExperiment?.cron_spec || '0 10 * * 1-5')
  const [initialCash, setInitialCash] = useState(
    String(initialExperiment?.initial_cash ?? 100000),
  )
  const [commission, setCommission] = useState(
    String(initialExperiment?.commission ?? 0.65),
  )
  const [slippage, setSlippage] = useState(String(initialExperiment?.slippage ?? 0.01))
  const [fillModel, setFillModel] = useState<'mid' | 'natural'>(
    initialExperiment?.fill_model || 'mid',
  )
  const [riskFreePct, setRiskFreePct] = useState(
    ((initialExperiment?.risk_free_rate ?? 0.045) * 100).toFixed(2),
  )
  const [stepMode, setStepMode] = useState<'auto' | 'every_bar'>(
    initialExperiment?.step_mode || 'auto',
  )
  const [selectedIds, setSelectedIds] = useState<number[]>(
    initialExperiment?.strategy_ids ?? [],
  )
  const [autoDownload, setAutoDownload] = useState(false)
  const [apiKey, setApiKey] = useState('')

  const toggleStrategy = (id: number) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    )
  }

  const createMutation = useMutation({
    mutationFn: (payload: CreateExperimentPayload) => api.createExperiment(payload),
    onSuccess: (exp) => {
      queryClient.invalidateQueries({ queryKey: ['experiments'] })
      onCreated(exp)
      onClose()
    },
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const ratePct = parseFloat(riskFreePct)
    createMutation.mutate({
      name: name.trim() || undefined,
      from_date: fromDate,
      to_date: toDate,
      cron_spec: cronSpec.trim() || '0 10 * * 1-5',
      initial_cash: parseFloat(initialCash) || 100000,
      commission: parseFloat(commission) || 0,
      slippage: parseFloat(slippage) || 0,
      fill_model: fillModel,
      risk_free_rate: Number.isFinite(ratePct) ? ratePct / 100 : 0.045,
      step_mode: stepMode,
      strategy_ids: selectedIds.length > 0 ? selectedIds : undefined,
      auto_download: autoDownload,
      api_key: apiKey.trim() || undefined,
    })
  }

  const inputClass =
    'mt-1.5 w-full rounded-[var(--r-sm)] bg-[var(--e-canvas)] border border-[var(--e-hairline)] px-3 py-2 text-xs text-[var(--e-ink)] placeholder:text-[var(--e-muted)] focus:outline-none focus:border-[var(--e-hairline-strong)]'

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/55"
      onClick={onClose}
    >
      <div
        className="w-full max-w-2xl max-h-[90vh] flex flex-col rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-6 py-4 border-b border-[var(--e-hairline)] flex items-start justify-between gap-4 shrink-0">
          <div>
            <h2 className="font-serif-editorial text-xl font-normal tracking-tight text-[var(--e-ink)]">
              New Replay Experiment
            </h2>
            <p className="text-xs text-[var(--e-secondary)] mt-1">
              Runs your real strategy scanner &amp; executor over offline Databento data with a virtual clock.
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

        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-5">
          <label className="block text-xs">
            <span className="text-[var(--e-secondary)] font-medium">Experiment Name</span>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={`Replay ${fromDate} → ${toDate}`}
              className={inputClass}
            />
          </label>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">From Date (NY)</span>
              <input
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">To Date (NY)</span>
              <input
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
          </div>

          {/* Strategy Selection */}
          <div className="space-y-2">
            <div className="flex items-center justify-between text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                Strategies to Replay (leave unchecked to run all enabled strategies)
              </span>
              {selectedIds.length > 0 && (
                <button
                  type="button"
                  onClick={() => setSelectedIds([])}
                  className="text-[11px] text-[var(--e-muted)] hover:text-[var(--e-ink)]"
                >
                  Reset to all enabled
                </button>
              )}
            </div>
            <div className="max-h-36 overflow-y-auto rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] divide-y divide-[var(--e-hairline)]">
              {strategies.length === 0 ? (
                <div className="px-3 py-2.5 text-xs text-[var(--e-muted)]">
                  No strategies configured yet.
                </div>
              ) : (
                strategies.map((st) => {
                  const checked = selectedIds.includes(st.id)
                  return (
                    <label
                      key={st.id}
                      className="flex items-center justify-between gap-3 px-3 py-2 text-xs cursor-pointer hover:bg-[var(--e-row-active)]"
                    >
                      <span className="flex items-center gap-2.5 min-w-0">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleStrategy(st.id)}
                          className="accent-[var(--e-ink)]"
                        />
                        <span className="text-[var(--e-ink)] truncate">{st.name}</span>
                        <span className="font-mono-num text-[11px] text-[var(--e-muted)] uppercase">
                          {st.structure}
                        </span>
                      </span>
                      <span className="font-mono-num text-[11px] text-[var(--e-secondary)] shrink-0">
                        {st.symbols.join(', ') || 'Auto CC'}
                      </span>
                    </label>
                  )
                })
              )}
            </div>
          </div>

          {/* Simulation Parameters */}
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-4">
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Initial Cash ($)</span>
              <input
                type="number"
                step="100"
                min="100"
                value={initialCash}
                onChange={(e) => setInitialCash(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Fill Model</span>
              <select
                value={fillModel}
                onChange={(e) => setFillModel(e.target.value as 'mid' | 'natural')}
                className={inputClass}
              >
                <option value="mid">Mid Price</option>
                <option value="natural">Natural (Bid/Ask)</option>
              </select>
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Risk-Free Rate (%)</span>
              <input
                type="number"
                step="0.05"
                min="0"
                max="50"
                value={riskFreePct}
                onChange={(e) => setRiskFreePct(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Commission ($/contract)</span>
              <input
                type="number"
                step="0.05"
                min="0"
                value={commission}
                onChange={(e) => setCommission(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Slippage ($/sh/leg)</span>
              <input
                type="number"
                step="0.01"
                min="0"
                value={slippage}
                onChange={(e) => setSlippage(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Clock Step Mode</span>
              <select
                value={stepMode}
                onChange={(e) => setStepMode(e.target.value as 'auto' | 'every_bar')}
                className={inputClass}
              >
                <option value="auto">Auto (Accelerated)</option>
                <option value="every_bar">Every 1-min Bar</option>
              </select>
            </label>
          </div>

          <label className="block text-xs">
            <span className="text-[var(--e-secondary)] font-medium">Scan Cron (US Eastern)</span>
            <input
              type="text"
              value={cronSpec}
              onChange={(e) => setCronSpec(e.target.value)}
              className={`${inputClass} font-mono-num`}
            />
          </label>

          {/* Optional auto-download */}
          <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-3 space-y-2.5">
            <label className="flex items-center gap-2 text-xs text-[var(--e-ink)] cursor-pointer">
              <input
                type="checkbox"
                checked={autoDownload}
                onChange={(e) => setAutoDownload(e.target.checked)}
                className="accent-[var(--e-ink)]"
              />
              <span>Auto-download missing Databento dates before running</span>
            </label>
            {autoDownload && (
              <input
                type="password"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder="Databento API Key (optional if DATABENTO_API_KEY env is set)"
                className={`${inputClass} font-mono-num`}
              />
            )}
          </div>

          {createMutation.isError && (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] px-3 py-2 text-xs text-[var(--e-loss)]">
              {(createMutation.error as Error).message}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2 border-t border-[var(--e-hairline)]">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-2 rounded-[var(--r-sm)] border border-[var(--e-hairline)] text-xs text-[var(--e-secondary)] hover:text-[var(--e-ink)] transition-colors"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createMutation.isPending}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {createMutation.isPending ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : (
                <Play className="w-3.5 h-3.5" />
              )}
              {createMutation.isPending ? 'Starting...' : 'Run Experiment'}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
