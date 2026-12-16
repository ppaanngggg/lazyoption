import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import {
  type AllocationMode,
  api,
  type DateAlignment,
  type PortfolioDetail,
  type WeightingMode,
} from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { Modal } from '../ui/Modal'

export interface NewPortfolioInitialValues {
  name?: string
  notes?: string
  experimentIds?: number[]
  weights?: Record<number, string>
  allocationMode?: AllocationMode
  lotMultipliers?: Record<number, string>
  weightingMode?: WeightingMode
  dateAlignment?: DateAlignment
  benchmarkSymbol?: string
  capital?: number
}

interface NewPortfolioModalProps {
  initial?: NewPortfolioInitialValues
  onClose: () => void
  onCreated: (portfolio: PortfolioDetail) => void
}

export function NewPortfolioModal({ initial, onClose, onCreated }: NewPortfolioModalProps) {
  const queryClient = useQueryClient()
  const experimentsQuery = useQuery({
    queryKey: queryKeys.experimentsList({ status: 'completed', limit: 200 }),
    queryFn: () => api.getExperiments({ status: 'completed', limit: 200 }),
  })

  const completedExperiments = useMemo(
    () => (experimentsQuery.data ?? []).filter((e) => e.status === 'completed'),
    [experimentsQuery.data],
  )

  const [name, setName] = useState(initial?.name ?? '')
  const [notes, setNotes] = useState(initial?.notes ?? '')
  const [selectedIds, setSelectedIds] = useState<number[]>(initial?.experimentIds ?? [])
  const [weightingMode, setWeightingMode] = useState<WeightingMode>(
    initial?.weightingMode ?? 'equal',
  )
  const [dateAlignment, setDateAlignment] = useState<DateAlignment>(
    initial?.dateAlignment ?? 'overlap',
  )
  const [benchmarkSymbol, setBenchmarkSymbol] = useState(initial?.benchmarkSymbol ?? 'SPY')
  const [capitalInput, setCapitalInput] = useState(String(initial?.capital ?? 100000))
  const [weightInputs, setWeightInputs] = useState<Record<number, string>>(initial?.weights ?? {})
  const [allocationMode, setAllocationMode] = useState<AllocationMode | 'auto'>(
    initial?.allocationMode ?? 'auto',
  )
  const [lotInputs, setLotInputs] = useState<Record<number, string>>(initial?.lotMultipliers ?? {})
  const lotsMode = allocationMode === 'lot_multipliers'
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const toggleExperiment = (id: number) => {
    setSelectedIds((prev) => {
      if (prev.includes(id)) {
        return prev.filter((x) => x !== id)
      }
      if (prev.length >= 10) return prev
      return [...prev, id]
    })
  }

  const createMutation = useMutation({
    mutationFn: () => {
      const trimmedName = name.trim()
      if (!trimmedName) {
        throw new Error('Portfolio name is required')
      }
      if (selectedIds.length < 2) {
        throw new Error('Select at least 2 completed experiments')
      }
      const cap = Number(capitalInput)
      const weights =
        !lotsMode && weightingMode === 'manual'
          ? selectedIds.map((id) => {
              const v = Number(weightInputs[id])
              return Number.isFinite(v) && v >= 0 ? v : 1
            })
          : undefined
      return api.createPortfolio({
        name: trimmedName,
        notes: notes.trim() || undefined,
        experiment_ids: selectedIds,
        weights,
        weighting_mode: lotsMode ? undefined : weightingMode,
        allocation_mode: allocationMode === 'auto' ? undefined : allocationMode,
        lot_multipliers: lotsMode
          ? selectedIds.map((id) => {
              const v = Number(lotInputs[id])
              return Number.isFinite(v) && v >= 0 ? v : 1
            })
          : undefined,
        date_alignment: dateAlignment,
        benchmark_symbol: benchmarkSymbol.trim().toUpperCase() || 'SPY',
        capital: Number.isFinite(cap) && cap > 0 ? cap : 100000,
      })
    },
    onSuccess: (created) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
      onCreated(created)
    },
    onError: (err) => {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to create portfolio')
    },
  })

  return (
    <Modal
      title="New Saved Portfolio"
      subtitle="Immutable snapshot of 2–10 completed experiments with benchmark Beta/Alpha"
      onClose={onClose}
      maxWidthClass="max-w-2xl"
    >
      <div className="space-y-5">
        {errorMsg && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/40 bg-(--e-loss)/10 px-3 py-2 text-sm text-(--e-loss)">
            {errorMsg}
          </div>
        )}

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div className="sm:col-span-2">
            <label
              htmlFor="portfolio-name"
              className="block text-sm font-medium text-(--e-ink) mb-1"
            >
              Portfolio Name
            </label>
            <input
              id="portfolio-name"
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Core 60/40 Iron Condor + Trend"
              className="w-full px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
            />
          </div>

          <div className="sm:col-span-2">
            <label
              htmlFor="portfolio-notes"
              className="block text-sm font-medium text-(--e-ink) mb-1"
            >
              Research Notes <span className="text-(--e-muted) font-normal">(optional)</span>
            </label>
            <input
              id="portfolio-notes"
              type="text"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="Hypothesis, regime assumptions, or allocation rationale"
              className="w-full px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
            />
          </div>

          <div className="sm:col-span-2">
            <div className="flex items-center gap-1 text-sm font-medium text-(--e-ink) mb-1">
              <span>Allocation Mode</span>
              <InfoTip term="allocation_mode" />
            </div>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
              {(
                [
                  ['auto', 'Auto'],
                  ['margin_normalized', 'Margin-Normalized'],
                  ['lot_multipliers', 'Lot Multipliers'],
                  ['account_equity', 'Account Equity'],
                ] as const
              ).map(([mode, label]) => (
                <button
                  key={mode}
                  type="button"
                  onClick={() => setAllocationMode(mode)}
                  className={`px-2 py-1.5 rounded-(--r-sm) border text-sm transition-colors ${
                    allocationMode === mode
                      ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink) font-medium'
                      : 'border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink)'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
            <p className="text-xs text-(--e-muted) mt-1">
              Auto uses Margin-Normalized when every run has a recorded Peak Margin, otherwise
              Account Equity.
            </p>
          </div>

          <div>
            <div className="flex items-center gap-1 text-sm font-medium text-(--e-ink) mb-1">
              <span>Date Alignment</span>
              <InfoTip term="date_alignment" />
            </div>
            <div className="grid grid-cols-2 gap-1.5">
              {(['overlap', 'union'] as const).map((mode) => (
                <button
                  key={mode}
                  type="button"
                  onClick={() => setDateAlignment(mode)}
                  className={`px-3 py-1.5 rounded-(--r-sm) border text-sm transition-colors ${
                    dateAlignment === mode
                      ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink) font-medium'
                      : 'border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink)'
                  }`}
                >
                  {mode === 'overlap' ? 'Overlap (Strict)' : 'Union (Zero-Fill)'}
                </button>
              ))}
            </div>
          </div>

          <div className={lotsMode ? 'hidden' : ''}>
            <div className="flex items-center gap-1 text-sm font-medium text-(--e-ink) mb-1">
              <span>Weighting Mode</span>
              <InfoTip term="inverse_vol" />
            </div>
            <div className="grid grid-cols-3 gap-1.5">
              {(
                [
                  ['equal', 'Equal'],
                  ['inverse_vol', 'Inv-Vol'],
                  ['manual', 'Manual'],
                ] as const
              ).map(([mode, label]) => (
                <button
                  key={mode}
                  type="button"
                  onClick={() => setWeightingMode(mode)}
                  className={`px-2 py-1.5 rounded-(--r-sm) border text-sm transition-colors ${
                    weightingMode === mode
                      ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink) font-medium'
                      : 'border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink)'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          <div>
            <label
              htmlFor="portfolio-capital"
              className="block text-sm font-medium text-(--e-ink) mb-1"
            >
              Initial Capital (USD)
            </label>
            <input
              id="portfolio-capital"
              type="number"
              min={1000}
              step={5000}
              value={capitalInput}
              onChange={(e) => setCapitalInput(e.target.value)}
              className="w-full px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
            />
          </div>

          <div>
            <div className="flex items-center gap-1 text-sm font-medium text-(--e-ink) mb-1">
              <label htmlFor="portfolio-benchmark">Benchmark Symbol</label>
              <InfoTip term="beta" />
            </div>
            <input
              id="portfolio-benchmark"
              type="text"
              value={benchmarkSymbol}
              onChange={(e) => setBenchmarkSymbol(e.target.value.toUpperCase())}
              placeholder="SPY"
              className="w-full px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num uppercase text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
            />
          </div>
        </div>

        {/* Constituent Experiments Selector */}
        <div>
          <div className="flex items-center justify-between mb-1.5">
            <span className="text-sm font-medium text-(--e-ink)">
              Constituent Experiments ({selectedIds.length}/10 selected)
            </span>
            <span className="text-xs text-(--e-muted)">Select 2 to 10 completed runs</span>
          </div>

          <div className="max-h-60 overflow-y-auto rounded-(--r-sm) border border-(--e-hairline) divide-y divide-(--e-hairline)">
            {experimentsQuery.isLoading ? (
              <div className="p-4 text-sm text-(--e-muted) flex items-center gap-2">
                <Loader2 className="w-4 h-4 animate-spin" /> Loading experiments…
              </div>
            ) : completedExperiments.length === 0 ? (
              <div className="p-4 text-sm text-(--e-muted)">
                No completed experiments available. Run at least 2 backtests first.
              </div>
            ) : (
              completedExperiments.map((exp) => {
                const checked = selectedIds.includes(exp.id)
                return (
                  <div
                    key={exp.id}
                    className={`flex items-center justify-between gap-3 px-3 py-2 text-sm transition-colors ${
                      checked ? 'bg-(--e-row-active)' : 'hover:bg-(--e-subtle)/50'
                    }`}
                  >
                    <label className="flex items-center gap-2.5 min-w-0 flex-1 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleExperiment(exp.id)}
                        className="rounded-(--r-sm) accent-(--e-ink)"
                      />
                      <div className="min-w-0">
                        <div className="text-(--e-ink) truncate">
                          <span className="font-mono-num text-(--e-muted) mr-1">#{exp.id}</span>
                          {exp.name}
                        </div>
                        <div className="text-xs font-mono-num text-(--e-muted)">
                          {exp.from_date} → {exp.to_date} ·{' '}
                          <span
                            className={
                              exp.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                            }
                          >
                            {exp.total_return_pct >= 0 ? '+' : ''}
                            {exp.total_return_pct.toFixed(2)}%
                          </span>{' '}
                          · DD −{exp.max_drawdown_pct.toFixed(2)}%
                          {(exp.peak_collateral ?? 0) > 0 ? (
                            <> · Peak {formatCurrency(exp.peak_collateral ?? 0)}</>
                          ) : (
                            <span className="text-(--e-caution)"> · no Peak Margin</span>
                          )}
                        </div>
                      </div>
                    </label>
                    {checked && lotsMode && (
                      <div className="flex items-center gap-1 shrink-0">
                        <input
                          type="number"
                          min={0}
                          step={1}
                          value={lotInputs[exp.id] ?? '1'}
                          onChange={(e) =>
                            setLotInputs((prev) => ({ ...prev, [exp.id]: e.target.value }))
                          }
                          aria-label={`Lots for experiment ${exp.id}`}
                          className="w-16 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num text-right text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
                        />
                        <span className="text-xs text-(--e-muted)">× lots</span>
                      </div>
                    )}
                    {checked && !lotsMode && weightingMode === 'manual' && (
                      <div className="flex items-center gap-1 shrink-0">
                        <input
                          type="number"
                          min={0}
                          step={5}
                          value={weightInputs[exp.id] ?? '50'}
                          onChange={(e) =>
                            setWeightInputs((prev) => ({ ...prev, [exp.id]: e.target.value }))
                          }
                          aria-label={`Weight for experiment ${exp.id}`}
                          className="w-16 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num text-right text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
                        />
                        <span className="text-xs text-(--e-muted)">wt</span>
                      </div>
                    )}
                  </div>
                )
              })
            )}
          </div>
        </div>

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
          <button
            type="button"
            onClick={onClose}
            className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={createMutation.isPending || selectedIds.length < 2 || !name.trim()}
            onClick={() => {
              setErrorMsg(null)
              createMutation.mutate()
            }}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-45 transition-opacity"
          >
            {createMutation.isPending && <Loader2 className="w-4 h-4 animate-spin" />}
            Save Portfolio
          </button>
        </div>
      </div>
    </Modal>
  )
}
