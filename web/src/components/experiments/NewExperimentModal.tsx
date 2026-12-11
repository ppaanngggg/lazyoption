import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Copy, Loader2, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import {
  api,
  type CreateExperimentPayload,
  type Experiment,
  type MarketDataStatus,
  type Strategy,
  type StrategyPayload,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from '../signals/StrategyDrawer'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface NewExperimentModalProps {
  marketStatus: MarketDataStatus | undefined
  initialExperiment?: Experiment | null
  onCreated: (exp: Experiment) => void
  onClose: () => void
}

function formatScheduleBadge(st: Strategy): string {
  if (st.schedule_mode === 'fixed_times' && st.schedule_fixed_times?.length > 0) {
    return `${st.schedule_fixed_times.join(', ')} ET`
  }
  if (st.schedule_mode === 'interval') {
    return `Every ${st.schedule_interval_min || 15}m`
  }
  return 'Manual (10:00 ET)'
}

function payloadToSnapshotStrategy(id: number, payload: StrategyPayload): Strategy {
  return {
    id,
    name: payload.name,
    broker_account_id: null,
    structure: payload.structure,
    symbols: payload.symbols,
    min_dte: payload.min_dte,
    max_dte: payload.max_dte,
    min_delta: payload.min_delta,
    max_delta: payload.max_delta,
    min_annual_return: payload.min_annual_return,
    pricing_mode: payload.pricing_mode,
    max_spread_pct: payload.max_spread_pct,
    wing_mode: payload.wing_mode,
    wing_width: payload.wing_width,
    long_min_delta: payload.long_min_delta,
    long_max_delta: payload.long_max_delta,
    auto_cc_positions: payload.auto_cc_positions,
    filter_by_bp: payload.filter_by_bp,
    rank_by: payload.rank_by,
    enabled: true,
    auto_execute: payload.auto_execute,
    order_quantity: payload.order_quantity,
    max_open_positions: payload.max_open_positions,
    max_orders_per_run: payload.max_orders_per_run,
    max_positions_per_symbol: payload.max_positions_per_symbol,
    order_type: payload.order_type,
    order_duration: payload.order_duration,
    reprice_enabled: payload.reprice_enabled,
    reprice_interval_sec: payload.reprice_interval_sec,
    reprice_step: payload.reprice_step,
    reprice_max_attempts: payload.reprice_max_attempts,
    reprice_max_concession: payload.reprice_max_concession,
    cancel_after_min: payload.cancel_after_min,
    exit_enabled: payload.exit_enabled,
    take_profit_pct: payload.take_profit_pct,
    stop_loss_pct: payload.stop_loss_pct,
    exit_dte: payload.exit_dte,
    exit_minutes_before_close: payload.exit_minutes_before_close,
    exit_order_type: payload.exit_order_type,
    orb_filter: payload.orb_filter,
    orb_window_min: payload.orb_window_min,
    schedule_mode: payload.schedule_mode,
    schedule_interval_min: payload.schedule_interval_min,
    schedule_fixed_times: payload.schedule_fixed_times,
    market_open_offset_min: payload.market_open_offset_min,
    market_close_offset_min: payload.market_close_offset_min,
    created_at: '',
    updated_at: '',
  }
}

export function NewExperimentModal({
  marketStatus,
  initialExperiment,
  onCreated,
  onClose,
}: NewExperimentModalProps) {
  const queryClient = useQueryClient()
  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })
  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })
  const savedStrategies = strategiesQuery.data ?? []

  const nextLocalIdRef = useRef(-1)
  const allocLocalId = () => {
    const id = nextLocalIdRef.current
    nextLocalIdRef.current -= 1
    return id
  }

  const [name, setName] = useState(initialExperiment ? `${initialExperiment.name} (Copy)` : '')
  const [fromDate, setFromDate] = useState(
    initialExperiment?.from_date || marketStatus?.min_date || '2025-01-01',
  )
  const [toDate, setToDate] = useState(
    initialExperiment?.to_date || marketStatus?.max_date || '2025-01-31',
  )
  const [initialCash, setInitialCash] = useState(String(initialExperiment?.initial_cash ?? 100000))
  const [commission, setCommission] = useState(String(initialExperiment?.commission ?? 0.65))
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
  const [snapshotStrategies, setSnapshotStrategies] = useState<Strategy[]>(() => {
    const init = initialExperiment?.strategies_snapshot ?? []
    let minNeg = 0
    for (const st of init) {
      if (st.id < minNeg) minNeg = st.id
    }
    nextLocalIdRef.current = minNeg - 1
    return init.map((st) => ({ ...st, enabled: true }))
  })
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingIndex, setEditingIndex] = useState<number | null>(null)
  const [autoDownload, setAutoDownload] = useState(false)
  const [apiKey, setApiKey] = useState('')
  const [useCustomKey, setUseCustomKey] = useState(false)

  const toggleSavedStrategy = (st: Strategy) => {
    setSnapshotStrategies((prev) => {
      const idx = prev.findIndex((item) => item.id === st.id)
      if (idx >= 0) {
        return prev.filter((_, i) => i !== idx)
      }
      return [...prev, { ...st, enabled: true }]
    })
  }

  const duplicateSnapshotStrategy = (idx: number) => {
    setSnapshotStrategies((prev) => {
      const src = prev[idx]
      if (!src) return prev
      const copy: Strategy = {
        ...src,
        id: allocLocalId(),
        name: `${src.name} (Copy)`,
        enabled: true,
      }
      return [...prev.slice(0, idx + 1), copy, ...prev.slice(idx + 1)]
    })
  }

  const removeSnapshotStrategy = (idx: number) => {
    setSnapshotStrategies((prev) => prev.filter((_, i) => i !== idx))
  }

  const handleSaveDrawerStrategy = (payload: StrategyPayload) => {
    setSnapshotStrategies((prev) => {
      if (editingIndex !== null && editingIndex >= 0 && editingIndex < prev.length) {
        const next = [...prev]
        // Tweaked snapshot becomes a backtest-only copy if it was edited, preserving uniqueness.
        const current = next[editingIndex]
        const nextId = current.id > 0 ? allocLocalId() : current.id
        next[editingIndex] = payloadToSnapshotStrategy(nextId, payload)
        return next
      }
      return [...prev, payloadToSnapshotStrategy(allocLocalId(), payload)]
    })
    setDrawerOpen(false)
    setEditingIndex(null)
  }

  const createMutation = useMutation({
    mutationFn: (payload: CreateExperimentPayload) => api.createExperiment(payload),
    onSuccess: (exp) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      onCreated(exp)
      onClose()
    },
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (snapshotStrategies.length === 0) return
    const ratePct = parseFloat(riskFreePct)
    createMutation.mutate({
      name: name.trim() || undefined,
      from_date: fromDate,
      to_date: toDate,
      initial_cash: parseFloat(initialCash) || 100000,
      commission: parseFloat(commission) || 0,
      slippage: parseFloat(slippage) || 0,
      fill_model: fillModel,
      risk_free_rate: Number.isFinite(ratePct) ? ratePct / 100 : 0.045,
      step_mode: stepMode,
      strategies_snapshot: snapshotStrategies,
      auto_download: autoDownload,
      api_key: apiKey.trim() || undefined,
    })
  }

  const inputClass = INPUT_CLASS
  const editingStrategy =
    editingIndex !== null && editingIndex >= 0 && editingIndex < snapshotStrategies.length
      ? snapshotStrategies[editingIndex]
      : null

  return (
    <>
      <Modal
        title="New Replay Experiment"
        subtitle="Runs your strategy scanner & executor over offline Databento data using each strategy's own schedule."
        onClose={onClose}
      >
        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-5">
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Experiment Name</span>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={`Replay ${fromDate} → ${toDate}`}
              className={inputClass}
            />
          </label>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">From Date (NY)</span>
              <input
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">To Date (NY)</span>
              <input
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
                className={`${inputClass} font-mono-num`}
                required
              />
            </label>
          </div>

          {/* Required Strategy Snapshot Selection */}
          <div className="space-y-2.5">
            <div className="flex items-center justify-between gap-2 text-sm">
              <span className="text-(--e-secondary) font-medium">
                Strategies to Replay <span className="text-(--e-loss)">*</span>
              </span>
              <button
                type="button"
                onClick={() => {
                  setEditingIndex(null)
                  setDrawerOpen(true)
                }}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>New Backtest Strategy</span>
              </button>
            </div>

            {/* Active snapshot list */}
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline)">
              {snapshotStrategies.length === 0 ? (
                <div className="px-3 py-3 text-sm text-(--e-muted)">
                  Select at least one strategy below or click{' '}
                  <strong className="text-(--e-ink) font-medium">+ New Backtest Strategy</strong> to
                  create one scoped only to this replay.
                </div>
              ) : (
                snapshotStrategies.map((st, idx) => (
                  <div
                    key={st.id}
                    className="flex items-center justify-between gap-3 px-3 py-2.5 text-sm"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="text-(--e-ink) font-medium truncate">{st.name}</span>
                        {st.id <= 0 && (
                          <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-secondary) shrink-0">
                            Backtest-only
                          </span>
                        )}
                        <span className="font-mono-num text-xs text-(--e-muted) uppercase shrink-0">
                          {st.structure}
                        </span>
                      </div>
                      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 font-mono-num text-xs text-(--e-muted)">
                        <span>{st.symbols.join(', ') || 'Auto CC'}</span>
                        <span>·</span>
                        <span>{formatScheduleBadge(st)}</span>
                        <span>·</span>
                        <span
                          className={st.auto_execute ? 'text-(--e-profit)' : 'text-(--e-caution)'}
                        >
                          {st.auto_execute ? 'Auto-Exec' : 'Scan-only'}
                        </span>
                      </div>
                    </div>

                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        title="Edit strategy for this backtest"
                        onClick={() => {
                          setEditingIndex(idx)
                          setDrawerOpen(true)
                        }}
                        className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        title="Duplicate & tweak in this backtest"
                        onClick={() => duplicateSnapshotStrategy(idx)}
                        className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                      >
                        <Copy className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        title="Remove from backtest"
                        onClick={() => removeSnapshotStrategy(idx)}
                        className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-subtle) transition-colors"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                ))
              )}
            </div>

            {/* Saved global strategies quick picker */}
            {savedStrategies.length > 0 && (
              <div className="space-y-1.5">
                <div className="text-xs text-(--e-muted)">
                  Add from saved strategies (copied into this experiment snapshot):
                </div>
                <div className="max-h-32 overflow-y-auto rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline)">
                  {savedStrategies.map((st) => {
                    const added = snapshotStrategies.some((item) => item.id === st.id)
                    return (
                      <label
                        key={st.id}
                        className="flex items-center justify-between gap-3 px-3 py-2 text-sm cursor-pointer hover:bg-(--e-row-active)"
                      >
                        <span className="flex items-center gap-2.5 min-w-0">
                          <input
                            type="checkbox"
                            checked={added}
                            onChange={() => toggleSavedStrategy(st)}
                            className="accent-(--e-ink)"
                          />
                          <span className="text-(--e-ink) truncate">{st.name}</span>
                          <span className="font-mono-num text-xs text-(--e-muted) uppercase">
                            {st.structure}
                          </span>
                        </span>
                        <span className="font-mono-num text-xs text-(--e-secondary) shrink-0">
                          {st.symbols.join(', ') || 'Auto CC'}
                        </span>
                      </label>
                    )
                  })}
                </div>
              </div>
            )}
          </div>

          {/* Simulation Parameters */}
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-4">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Initial Cash ($)</span>
              <input
                type="number"
                step="100"
                min="100"
                value={initialCash}
                onChange={(e) => setInitialCash(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Fill Model</span>
              <select
                value={fillModel}
                onChange={(e) => setFillModel(e.target.value as 'mid' | 'natural')}
                className={inputClass}
              >
                <option value="mid">Mid Price</option>
                <option value="natural">Natural (Bid/Ask)</option>
              </select>
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Risk-Free Rate (%)</span>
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
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Commission ($/contract)</span>
              <input
                type="number"
                step="0.05"
                min="0"
                value={commission}
                onChange={(e) => setCommission(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Slippage ($/sh/leg)</span>
              <input
                type="number"
                step="0.01"
                min="0"
                value={slippage}
                onChange={(e) => setSlippage(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Clock Step Mode</span>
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

          {/* Optional auto-download */}
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2.5">
            <label className="flex items-center gap-2 text-sm text-(--e-ink) cursor-pointer">
              <input
                type="checkbox"
                checked={autoDownload}
                onChange={(e) => setAutoDownload(e.target.checked)}
                className="accent-(--e-ink)"
              />
              <span>Auto-download missing Databento dates before running</span>
            </label>
            {autoDownload &&
              (() => {
                const dbSrc = settingsQuery.data?.market_data?.sources?.find(
                  (s) => s.provider === 'databento',
                )
                const hasSavedKey = Boolean(dbSrc?.configured)
                if (hasSavedKey && !useCustomKey) {
                  return (
                    <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-3 py-2 flex items-center justify-between gap-3 text-xs">
                      <span className="inline-flex items-center gap-1.5 text-(--e-ink) min-w-0">
                        <CheckCircle2 className="w-3.5 h-3.5 text-(--e-profit) shrink-0" />
                        <span className="truncate">
                          {dbSrc?.key_set
                            ? `Using ${dbSrc.label} API key from Settings`
                            : `Using ${dbSrc?.env_var ?? 'DATABENTO_API_KEY'} from environment`}
                        </span>
                      </span>
                      <button
                        type="button"
                        onClick={() => setUseCustomKey(true)}
                        className="text-(--e-muted) hover:text-(--e-ink) transition-colors shrink-0"
                      >
                        Use another key
                      </button>
                    </div>
                  )
                }
                return (
                  <div className="space-y-1.5">
                    {hasSavedKey && (
                      <div className="flex justify-end">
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
                      </div>
                    )}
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
          </div>

          {createMutation.isError && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {(createMutation.error as Error).message}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createMutation.isPending || snapshotStrategies.length === 0}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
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
      </Modal>

      <StrategyDrawer
        open={drawerOpen}
        strategy={editingStrategy}
        mode="backtest"
        isSaving={false}
        onClose={() => {
          setDrawerOpen(false)
          setEditingIndex(null)
        }}
        onSave={handleSaveDrawerStrategy}
      />
    </>
  )
}
