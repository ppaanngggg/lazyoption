import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Loader2, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import {
  api,
  type CreateExperimentPayload,
  type Experiment,
  type Strategy,
  type StrategyPayload,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from '../signals/StrategyDrawer'
import { formatSpecSchedule } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS, Modal } from '../ui/Modal'
import { TagInput } from './TagInput'

interface NewExperimentModalProps {
  initialExperiment?: Experiment | null
  initialStrategy?: Strategy | null
  onCreated: (exp: Experiment) => void
  onClose: () => void
}

function payloadToSnapshotStrategy(id: number, payload: StrategyPayload): Strategy {
  return {
    id,
    name: payload.name,
    structure: payload.structure ?? 'custom',
    spec: payload.spec,
    created_at: '',
    updated_at: '',
  }
}

export function NewExperimentModal({
  initialExperiment,
  initialStrategy,
  onCreated,
  onClose,
}: NewExperimentModalProps) {
  const queryClient = useQueryClient()
  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })
  const savedStrategies = strategiesQuery.data ?? []
  const tagsQuery = useQuery({
    queryKey: queryKeys.experimentTags,
    queryFn: api.getExperimentTags,
  })
  const existingTags = tagsQuery.data ?? []

  const nextLocalIdRef = useRef(-1)
  const allocLocalId = () => {
    const id = nextLocalIdRef.current
    nextLocalIdRef.current -= 1
    return id
  }

  const [name, setName] = useState(
    initialExperiment
      ? `${initialExperiment.name} (Copy)`
      : initialStrategy
        ? `${initialStrategy.name} Backtest`
        : '',
  )
  const [tags, setTags] = useState<string[]>(() => [...(initialExperiment?.tags ?? [])])
  const [fromDate, setFromDate] = useState(initialExperiment?.from_date || '2026-11-02')
  const [toDate, setToDate] = useState(initialExperiment?.to_date || '2026-11-30')
  const [initialCash, setInitialCash] = useState(String(initialExperiment?.initial_cash ?? 100000))
  const [commission, setCommission] = useState(String(initialExperiment?.commission ?? 0.65))
  const [slippage, setSlippage] = useState(String(initialExperiment?.slippage ?? 0))
  const [riskFreePct, setRiskFreePct] = useState(
    ((initialExperiment?.risk_free_rate ?? 0.045) * 100).toFixed(2),
  )
  const [maxOpenPositions, setMaxOpenPositions] = useState(
    String(initialExperiment?.risk_policy?.max_open_positions ?? 0),
  )
  const [maxTradesPerDay, setMaxTradesPerDay] = useState(
    String(initialExperiment?.risk_policy?.max_trades_per_day ?? 0),
  )
  const [snapshotStrategies, setSnapshotStrategies] = useState<Strategy[]>(() => {
    const init =
      initialExperiment?.strategies_snapshot ?? (initialStrategy ? [initialStrategy] : [])
    let minNeg = 0
    for (const st of init) {
      if (st.id < minNeg) minNeg = st.id
    }
    nextLocalIdRef.current = minNeg - 1
    return init.map((st) => ({ ...st }))
  })
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingIndex, setEditingIndex] = useState<number | null>(null)

  const toggleSavedStrategy = (st: Strategy) => {
    setSnapshotStrategies((prev) => {
      const idx = prev.findIndex((item) => item.id === st.id)
      if (idx >= 0) {
        return prev.filter((_, i) => i !== idx)
      }
      return [...prev, { ...st }]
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
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
      onCreated(exp)
      onClose()
    },
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (snapshotStrategies.length === 0) return
    const ratePct = parseFloat(riskFreePct)
    const maxOpen = Math.max(0, Number.parseInt(maxOpenPositions, 10) || 0)
    const maxDaily = Math.max(0, Number.parseInt(maxTradesPerDay, 10) || 0)
    createMutation.mutate({
      name: name.trim() || undefined,
      tags: tags.length > 0 ? tags : undefined,
      from_date: fromDate,
      to_date: toDate,
      initial_cash: parseFloat(initialCash) || 100000,
      commission: parseFloat(commission) || 0,
      slippage: Number.isFinite(parseFloat(slippage)) ? parseFloat(slippage) : 0,
      risk_free_rate: Number.isFinite(ratePct) ? ratePct / 100 : 0.045,
      risk_policy:
        maxOpen > 0 || maxDaily > 0
          ? { max_open_positions: maxOpen, max_trades_per_day: maxDaily }
          : undefined,
      strategies_snapshot: snapshotStrategies,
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
        subtitle="Runs your strategies over locally cached historical market data."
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

          <div className="space-y-1.5 text-sm">
            <div className="flex items-center gap-1.5 text-(--e-secondary) font-medium">
              <span>Tags</span>
              <InfoTip term="experiment_tags" />
              <span className="text-xs font-normal text-(--e-muted)">Optional</span>
            </div>
            <TagInput
              tags={tags}
              onChange={setTags}
              suggestions={existingTags}
              placeholder="e.g. spy, 0dte, baseline (Enter or comma)..."
            />
          </div>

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
                        <span>{(st.spec?.symbols ?? []).join(', ') || 'No symbols'}</span>
                        <span>·</span>
                        <span>{formatSpecSchedule(st.spec)}</span>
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
                          {(st.spec?.symbols ?? []).join(', ') || 'No symbols'}
                        </span>
                      </label>
                    )
                  })}
                </div>
              </div>
            )}
          </div>

          {/* Simulation Parameters */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
            <label className="block text-sm">
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Initial Cash ($) <InfoTip term="initial_cash" />
              </span>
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
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Risk-Free Rate (%) <InfoTip term="risk_free_rate" />
              </span>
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
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Commission ($/contract) <InfoTip term="commission" />
              </span>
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
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Limit Slippage (0–1) <InfoTip term="slippage" />
              </span>
              <input
                type="number"
                step="0.1"
                min="0"
                max="1"
                value={slippage}
                onChange={(e) => setSlippage(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
          </div>

          {/* Portfolio Risk Caps */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-1 border-t border-(--e-hairline)">
            <label className="block text-sm">
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Portfolio Max Open Positions (0 = ∞) <InfoTip term="portfolio_risk" />
              </span>
              <input
                type="number"
                min="0"
                value={maxOpenPositions}
                onChange={(e) => setMaxOpenPositions(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
            <label className="block text-sm">
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Portfolio Max Trades / Day (0 = ∞)
              </span>
              <input
                type="number"
                min="0"
                value={maxTradesPerDay}
                onChange={(e) => setMaxTradesPerDay(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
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
