import { useQuery } from '@tanstack/react-query'
import { Code2, Plus, SlidersHorizontal, Trash2, X } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'
import {
  api,
  type ExitRuleSpec,
  type ExitTriggerType,
  type FilterSpec,
  type FilterType,
  type LegSelectorMode,
  type LegSpec,
  type OrderType,
  type PricingMode,
  type RankBy,
  type ScheduleMode,
  type Strategy,
  type StrategyPayload,
  type StrategyPreset,
  type StrategySpec,
} from '../../lib/api'
import { getStrategyMeta, RANK_BY_META, RANK_BY_OPTIONS } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS } from '../ui/Modal'
import { createDefaultStrategySpec } from './strategyUtils'

interface StrategyDrawerProps {
  open: boolean
  strategy: Strategy | null
  mode?: 'global' | 'backtest'
  readOnly?: boolean
  footerLeft?: ReactNode
  isSaving?: boolean
  errorMessage?: string | null
  onClose: () => void
  onSave?: (payload: StrategyPayload) => void
}

const WEEKDAYS = [
  { id: 1, label: 'Mon' },
  { id: 2, label: 'Tue' },
  { id: 3, label: 'Wed' },
  { id: 4, label: 'Thu' },
  { id: 5, label: 'Fri' },
]

const FILTER_TYPE_LABELS: Record<FilterType, string> = {
  orb: 'Opening Range (ORB)',
  trend: 'Trend (VWAP / EMA)',
  gap: 'Overnight Gap %',
  vol_regime: 'Volatility Regime',
}

const EXIT_TRIGGER_LABELS: Record<ExitTriggerType, string> = {
  profit_pct: 'Take Profit (% of Credit)',
  loss_pct: 'Stop Loss (% of Credit)',
  trailing_stop: 'Trailing Stop (Giveback %)',
  breakeven: 'Breakeven Stop',
  underlying_breach: 'Underlying Strike Breach',
  short_delta_gte: 'Short Delta ≥',
  time_before_close: 'Minutes Before Close',
  dte_lte: 'DTE ≤',
}

const LEG_SELECTOR_LABELS: Record<LegSelectorMode, string> = {
  delta: 'Target Delta Range',
  atm: 'At-The-Money (ATM)',
  offset_from: 'Strike Offset From Leg',
  delta_from: 'Delta Range From Leg',
}

function cloneSpec(spec: StrategySpec): StrategySpec {
  return JSON.parse(JSON.stringify(spec)) as StrategySpec
}

function parseSymbols(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((s) => s.trim().toUpperCase())
    .filter(Boolean)
}

function parseFixedTimes(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function numOrZero(val: string): number {
  const n = Number(val)
  return Number.isFinite(n) ? n : 0
}

function intOrZero(val: string): number {
  const n = Number.parseInt(val, 10)
  return Number.isFinite(n) ? n : 0
}

export function StrategyDrawer({
  open,
  strategy,
  mode = 'global',
  readOnly = false,
  footerLeft,
  isSaving = false,
  errorMessage,
  onClose,
  onSave,
}: StrategyDrawerProps) {
  const isBacktest = mode === 'backtest'

  const [name, setName] = useState('')
  const [brokerAccountId, setBrokerAccountId] = useState('')
  const [enabled, setEnabled] = useState(true)
  const [autoExecute, setAutoExecute] = useState(isBacktest)
  const [autoCcPositions, setAutoCcPositions] = useState(false)
  const [spec, setSpec] = useState<StrategySpec>(() => createDefaultStrategySpec())
  const [symbolsText, setSymbolsText] = useState('SPY')
  const [fixedTimesText, setFixedTimesText] = useState('10:00')
  const [selectedPreset, setSelectedPreset] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'visual' | 'json'>('visual')
  const [jsonText, setJsonText] = useState('')
  const [localError, setLocalError] = useState<string | null>(null)

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
    enabled: open && !isBacktest,
  })
  const presetsQuery = useQuery({
    queryKey: queryKeys.strategyPresets,
    queryFn: api.getStrategyPresets,
    enabled: open && !readOnly,
  })

  const accounts = accountsQuery.data ?? []
  const presets = presetsQuery.data ?? []

  useEffect(() => {
    if (!open) return
    setLocalError(null)
    setEditorMode('visual')
    if (strategy) {
      const nextSpec = cloneSpec(strategy.spec ?? createDefaultStrategySpec())
      setName(strategy.name)
      setBrokerAccountId(
        strategy.broker_account_id != null ? String(strategy.broker_account_id) : '',
      )
      setEnabled(strategy.enabled)
      setAutoExecute(strategy.auto_execute)
      setAutoCcPositions(Boolean(strategy.auto_cc_positions))
      setSpec(nextSpec)
      setSymbolsText((nextSpec.symbols ?? []).join(', '))
      setFixedTimesText((nextSpec.schedule?.fixed_times ?? []).join(', '))
      setSelectedPreset(strategy.structure || '')
      setJsonText(JSON.stringify(nextSpec, null, 2))
    } else {
      const nextSpec = createDefaultStrategySpec()
      if (!isBacktest) {
        nextSpec.schedule = { mode: 'manual' }
      }
      setName('')
      setBrokerAccountId('')
      setEnabled(true)
      setAutoExecute(isBacktest)
      setAutoCcPositions(false)
      setSpec(nextSpec)
      setSymbolsText((nextSpec.symbols ?? []).join(', '))
      setFixedTimesText((nextSpec.schedule?.fixed_times ?? []).join(', '))
      setSelectedPreset('bull_put_spread')
      setJsonText(JSON.stringify(nextSpec, null, 2))
    }
  }, [open, strategy, isBacktest])

  if (!open) return null

  const applyPreset = (preset: StrategyPreset) => {
    const next = cloneSpec(preset.default_spec)
    const curSymbols = parseSymbols(symbolsText)
    if (curSymbols.length > 0) {
      next.symbols = curSymbols
    }
    setSpec(next)
    setSymbolsText((next.symbols ?? []).join(', '))
    setFixedTimesText((next.schedule?.fixed_times ?? []).join(', '))
    setSelectedPreset(preset.name)
    setJsonText(JSON.stringify(next, null, 2))
    setLocalError(null)
  }

  const switchEditorMode = (nextMode: 'visual' | 'json') => {
    if (nextMode === editorMode) return
    if (nextMode === 'json') {
      const synced = syncTextFieldsIntoSpec(spec)
      setSpec(synced)
      setJsonText(JSON.stringify(synced, null, 2))
      setLocalError(null)
      setEditorMode('json')
    } else {
      try {
        const parsed = JSON.parse(jsonText) as StrategySpec
        setSpec(parsed)
        setSymbolsText((parsed.symbols ?? []).join(', '))
        setFixedTimesText((parsed.schedule?.fixed_times ?? []).join(', '))
        setLocalError(null)
        setEditorMode('visual')
      } catch (err) {
        setLocalError(err instanceof Error ? `Invalid JSON: ${err.message}` : 'Invalid JSON')
      }
    }
  }

  const syncTextFieldsIntoSpec = (current: StrategySpec): StrategySpec => {
    const out = cloneSpec(current)
    out.symbols = parseSymbols(symbolsText)
    if (out.schedule.mode === 'fixed_times') {
      out.schedule.fixed_times = parseFixedTimes(fixedTimesText)
    }
    return out
  }

  const updateLeg = (idx: number, updater: (leg: LegSpec) => LegSpec) => {
    setSpec((prev) => ({
      ...prev,
      legs: prev.legs.map((l, i) => (i === idx ? updater(l) : l)),
    }))
  }

  const addLeg = () => {
    setSpec((prev) => {
      const idx = prev.legs.length + 1
      return {
        ...prev,
        legs: [
          ...prev.legs,
          {
            id: `leg_${idx}`,
            side: 'buy',
            right: 'put',
            qty_ratio: 1,
            dte: prev.legs[0]?.dte ? { ...prev.legs[0].dte } : { min: 0, max: 0 },
            selector: { mode: 'delta', min_delta: 0.05, max_delta: 0.15 },
            liquidity: { max_spread_pct: 0.35 },
          },
        ],
      }
    })
  }

  const removeLeg = (idx: number) => {
    setSpec((prev) => ({
      ...prev,
      legs: prev.legs.filter((_, i) => i !== idx),
    }))
  }

  const addFilter = () => {
    setSpec((prev) => ({
      ...prev,
      filters: [
        ...(prev.filters ?? []),
        { type: 'orb', window_min: 15, mode: 'breakout_up' } as FilterSpec,
      ],
    }))
  }

  const updateFilter = (idx: number, next: FilterSpec) => {
    setSpec((prev) => ({
      ...prev,
      filters: (prev.filters ?? []).map((f, i) => (i === idx ? next : f)),
    }))
  }

  const removeFilter = (idx: number) => {
    setSpec((prev) => ({
      ...prev,
      filters: (prev.filters ?? []).filter((_, i) => i !== idx),
    }))
  }

  const addExitRule = () => {
    setSpec((prev) => ({
      ...prev,
      exits: [
        ...(prev.exits ?? []),
        {
          name: 'Take Profit',
          trigger: { type: 'profit_pct', value: 0.5 },
          order_type: 'limit',
        } as ExitRuleSpec,
      ],
    }))
  }

  const updateExitRule = (idx: number, next: ExitRuleSpec) => {
    setSpec((prev) => ({
      ...prev,
      exits: (prev.exits ?? []).map((r, i) => (i === idx ? next : r)),
    }))
  }

  const removeExitRule = (idx: number) => {
    setSpec((prev) => ({
      ...prev,
      exits: (prev.exits ?? []).filter((_, i) => i !== idx),
    }))
  }

  const toggleWeekday = (day: number) => {
    setSpec((prev) => {
      const cur = prev.schedule.weekdays ?? []
      const exists = cur.includes(day)
      const next = exists ? cur.filter((d) => d !== day) : [...cur, day].sort((a, b) => a - b)
      return {
        ...prev,
        schedule: {
          ...prev.schedule,
          weekdays: next.length === 5 ? [] : next,
        },
      }
    })
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (readOnly || !onSave) return
    setLocalError(null)

    const trimmedName = name.trim()
    if (!trimmedName) {
      setLocalError('Strategy name is required.')
      return
    }

    let finalSpec: StrategySpec
    if (editorMode === 'json') {
      try {
        finalSpec = JSON.parse(jsonText) as StrategySpec
      } catch (err) {
        setLocalError(err instanceof Error ? `Invalid JSON: ${err.message}` : 'Invalid JSON')
        return
      }
    } else {
      finalSpec = syncTextFieldsIntoSpec(spec)
    }

    if (!finalSpec.legs || finalSpec.legs.length === 0) {
      setLocalError('At least one option leg is required.')
      return
    }

    const parsedAccountId =
      !isBacktest && brokerAccountId.trim() !== '' ? Number.parseInt(brokerAccountId, 10) : null

    onSave({
      name: trimmedName,
      broker_account_id: parsedAccountId,
      enabled,
      auto_execute: autoExecute,
      auto_cc_positions: autoCcPositions,
      spec: finalSpec,
    })
  }

  const activeError = localError || errorMessage

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/50 backdrop-blur-[1px]">
      <div className="w-full max-w-3xl bg-(--e-canvas) border-l border-(--e-hairline) flex flex-col h-full">
        {/* Header */}
        <div className="px-6 py-4 border-b border-(--e-hairline) bg-(--e-surface) flex items-center justify-between gap-4 shrink-0">
          <div className="min-w-0">
            <h2 className="font-serif-editorial text-xl font-normal text-(--e-ink) truncate">
              {readOnly
                ? strategy?.name || 'Strategy Snapshot'
                : strategy
                  ? `Edit Strategy · ${strategy.name}`
                  : isBacktest
                    ? 'New Backtest Strategy'
                    : 'New Strategy'}
            </h2>
            {strategy && (
              <p className="text-xs text-(--e-muted) mt-0.5">
                {getStrategyMeta(strategy.structure).label}
              </p>
            )}
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
              <button
                type="button"
                onClick={() => switchEditorMode('visual')}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) text-xs font-medium transition-colors ${
                  editorMode === 'visual'
                    ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <SlidersHorizontal className="w-3.5 h-3.5" />
                Builder
              </button>
              <button
                type="button"
                onClick={() => switchEditorMode('json')}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) text-xs font-medium transition-colors ${
                  editorMode === 'json'
                    ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <Code2 className="w-3.5 h-3.5" />
                JSON
              </button>
            </div>
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
              aria-label="Close drawer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Body */}
        <form onSubmit={handleSubmit} className="flex-1 flex flex-col min-h-0">
          <div className="flex-1 overflow-y-auto px-6 py-5 space-y-6">
            {activeError && (
              <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss) px-3.5 py-2.5 text-sm">
                {activeError}
              </div>
            )}

            {/* Preset Template Selector (create / edit) */}
            {!readOnly && presets.length > 0 && (
              <section className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium uppercase tracking-wider text-(--e-muted)">
                    Start From Preset Template
                  </span>
                  <span className="text-xs text-(--e-muted)">Populates legs &amp; defaults</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {presets.map((p) => (
                    <button
                      key={p.name}
                      type="button"
                      onClick={() => applyPreset(p)}
                      title={p.description}
                      className={`px-2.5 py-1 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                        selectedPreset === p.name
                          ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                          : 'border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:border-(--e-hairline-strong) hover:text-(--e-ink)'
                      }`}
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </section>
            )}

            {/* Identity & Toggles */}
            <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-4">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <div>
                  <span className="block text-sm font-medium text-(--e-ink) mb-1">
                    Strategy Name
                  </span>
                  <input
                    type="text"
                    value={name}
                    disabled={readOnly}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="e.g. SPY 0DTE Bull Put"
                    className={INPUT_CLASS}
                    required
                  />
                </div>
                {!isBacktest && (
                  <div>
                    <span className="block text-sm font-medium text-(--e-ink) mb-1">
                      Broker Account
                    </span>
                    <select
                      value={brokerAccountId}
                      disabled={readOnly}
                      onChange={(e) => setBrokerAccountId(e.target.value)}
                      className={INPUT_CLASS}
                    >
                      <option value="">Default Account</option>
                      {accounts.map((acc) => (
                        <option key={acc.id} value={String(acc.id)}>
                          {acc.name} ({acc.env})
                        </option>
                      ))}
                    </select>
                  </div>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-5 pt-1 text-sm">
                <label className="inline-flex items-center gap-2 text-(--e-ink) cursor-pointer">
                  <input
                    type="checkbox"
                    checked={enabled}
                    disabled={readOnly}
                    onChange={(e) => setEnabled(e.target.checked)}
                    className="accent-(--e-ink)"
                  />
                  Enabled
                </label>
                <label className="inline-flex items-center gap-2 text-(--e-ink) cursor-pointer">
                  <input
                    type="checkbox"
                    checked={autoExecute}
                    disabled={readOnly}
                    onChange={(e) => setAutoExecute(e.target.checked)}
                    className="accent-(--e-ink)"
                  />
                  Auto Execute <InfoTip term="auto_execute" />
                </label>
                <label className="inline-flex items-center gap-2 text-(--e-ink) cursor-pointer">
                  <input
                    type="checkbox"
                    checked={autoCcPositions}
                    disabled={readOnly}
                    onChange={(e) => setAutoCcPositions(e.target.checked)}
                    className="accent-(--e-ink)"
                  />
                  Auto CC Positions <InfoTip term="auto_cc_positions" />
                </label>
              </div>
            </section>

            {editorMode === 'json' ? (
              <section className="space-y-2">
                <span className="block text-xs font-medium uppercase tracking-wider text-(--e-muted)">
                  Strategy Spec JSON
                </span>
                <textarea
                  value={jsonText}
                  readOnly={readOnly}
                  onChange={(e) => setJsonText(e.target.value)}
                  rows={24}
                  spellCheck={false}
                  className={`${INPUT_CLASS} font-mono-num text-xs leading-relaxed`}
                />
              </section>
            ) : (
              <>
                {/* Symbols & Schedule */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-4">
                  <h3 className="text-base font-medium text-(--e-ink)">Universe &amp; Schedule</h3>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                    <div>
                      <span className="block text-sm font-medium text-(--e-ink) mb-1">
                        Symbols (comma-separated)
                      </span>
                      <input
                        type="text"
                        value={symbolsText}
                        disabled={readOnly}
                        onChange={(e) => setSymbolsText(e.target.value)}
                        placeholder="SPY, QQQ, IWM"
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-sm font-medium text-(--e-ink) mb-1">
                        Schedule Mode <InfoTip term="schedule_mode" />
                      </span>
                      <select
                        value={spec.schedule.mode}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            schedule: {
                              ...prev.schedule,
                              mode: e.target.value as ScheduleMode,
                              interval_min:
                                e.target.value === 'interval'
                                  ? prev.schedule.interval_min || 15
                                  : prev.schedule.interval_min,
                            },
                          }))
                        }
                        className={INPUT_CLASS}
                      >
                        <option value="fixed_times">Fixed Times (ET)</option>
                        <option value="interval">Interval (Minutes)</option>
                        <option value="manual">Manual Only</option>
                      </select>
                    </div>
                  </div>

                  {spec.schedule.mode === 'fixed_times' && (
                    <div>
                      <span className="block text-sm font-medium text-(--e-ink) mb-1">
                        Fixed Scan Times (US Eastern HH:MM, comma-separated)
                      </span>
                      <input
                        type="text"
                        value={fixedTimesText}
                        disabled={readOnly}
                        onChange={(e) => setFixedTimesText(e.target.value)}
                        placeholder="09:45, 10:00, 14:30"
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                  )}

                  {spec.schedule.mode === 'interval' && (
                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                      <div>
                        <span className="block text-sm font-medium text-(--e-ink) mb-1">
                          Interval (min)
                        </span>
                        <input
                          type="number"
                          min={1}
                          value={spec.schedule.interval_min ?? 15}
                          disabled={readOnly}
                          onChange={(e) =>
                            setSpec((prev) => ({
                              ...prev,
                              schedule: {
                                ...prev.schedule,
                                interval_min: intOrZero(e.target.value),
                              },
                            }))
                          }
                          className={`${INPUT_CLASS} font-mono-num`}
                        />
                      </div>
                      <div>
                        <span className="block text-sm font-medium text-(--e-ink) mb-1">
                          Window Start (ET) <InfoTip term="entry_window" />
                        </span>
                        <input
                          type="text"
                          value={spec.schedule.entry_window?.start ?? ''}
                          disabled={readOnly}
                          placeholder="09:45"
                          onChange={(e) => {
                            const start = e.target.value
                            setSpec((prev) => ({
                              ...prev,
                              schedule: {
                                ...prev.schedule,
                                entry_window:
                                  start || prev.schedule.entry_window?.end
                                    ? { start, end: prev.schedule.entry_window?.end ?? '' }
                                    : null,
                              },
                            }))
                          }}
                          className={`${INPUT_CLASS} font-mono-num`}
                        />
                      </div>
                      <div>
                        <span className="block text-sm font-medium text-(--e-ink) mb-1">
                          Window End (ET)
                        </span>
                        <input
                          type="text"
                          value={spec.schedule.entry_window?.end ?? ''}
                          disabled={readOnly}
                          placeholder="15:00"
                          onChange={(e) => {
                            const end = e.target.value
                            setSpec((prev) => ({
                              ...prev,
                              schedule: {
                                ...prev.schedule,
                                entry_window:
                                  end || prev.schedule.entry_window?.start
                                    ? { start: prev.schedule.entry_window?.start ?? '', end }
                                    : null,
                              },
                            }))
                          }}
                          className={`${INPUT_CLASS} font-mono-num`}
                        />
                      </div>
                    </div>
                  )}

                  <div>
                    <span className="block text-xs font-medium text-(--e-muted) mb-1.5">
                      Allowed Weekdays (leave all unselected for Mon–Fri){' '}
                      <InfoTip term="weekdays" />
                    </span>
                    <div className="flex flex-wrap gap-1.5">
                      {WEEKDAYS.map((wd) => {
                        const active = (spec.schedule.weekdays ?? []).includes(wd.id)
                        return (
                          <button
                            key={wd.id}
                            type="button"
                            disabled={readOnly}
                            onClick={() => toggleWeekday(wd.id)}
                            className={`px-2.5 py-1 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                              active
                                ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                                : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-muted) hover:text-(--e-ink)'
                            }`}
                          >
                            {wd.label}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                </section>

                {/* Market Regime Filters */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
                  <div className="flex items-center justify-between">
                    <h3 className="text-base font-medium text-(--e-ink)">
                      Market Filters <InfoTip term="market_filters" />
                    </h3>
                    {!readOnly && (
                      <button
                        type="button"
                        onClick={addFilter}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
                      >
                        <Plus className="w-3.5 h-3.5" />
                        Add Filter
                      </button>
                    )}
                  </div>

                  {(spec.filters ?? []).length === 0 ? (
                    <p className="text-xs text-(--e-muted)">
                      No market filters configured (strategy scans on every scheduled slot).
                    </p>
                  ) : (
                    <div className="space-y-2.5">
                      {(spec.filters ?? []).map((f, idx) => (
                        <div
                          key={`filter-${f.type}-${f.window_min ?? ''}-${f.mode ?? ''}-${f.indicator ?? ''}-${f.metric ?? ''}-${f.min ?? ''}-${f.max ?? ''}`}
                          className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3 space-y-2.5"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <select
                              value={f.type}
                              disabled={readOnly}
                              onChange={(e) => {
                                const nextType = e.target.value as FilterType
                                if (nextType === 'orb') {
                                  updateFilter(idx, {
                                    type: 'orb',
                                    window_min: 15,
                                    mode: 'breakout_up',
                                  })
                                } else if (nextType === 'trend') {
                                  updateFilter(idx, {
                                    type: 'trend',
                                    indicator: 'vwap',
                                    relation: 'above',
                                  })
                                } else if (nextType === 'gap') {
                                  updateFilter(idx, {
                                    type: 'gap',
                                    has_min: true,
                                    min: -0.01,
                                    has_max: true,
                                    max: 0.01,
                                  })
                                } else {
                                  updateFilter(idx, {
                                    type: 'vol_regime',
                                    metric: 'atm_iv',
                                    has_min: true,
                                    min: 0.1,
                                    has_max: true,
                                    max: 0.35,
                                  })
                                }
                              }}
                              className={`${INPUT_CLASS} max-w-xs`}
                            >
                              {(Object.keys(FILTER_TYPE_LABELS) as FilterType[]).map((ft) => (
                                <option key={ft} value={ft}>
                                  {FILTER_TYPE_LABELS[ft]}
                                </option>
                              ))}
                            </select>
                            {!readOnly && (
                              <button
                                type="button"
                                onClick={() => removeFilter(idx)}
                                className="p-1 text-(--e-muted) hover:text-(--e-loss)"
                                title="Remove filter"
                              >
                                <Trash2 className="w-4 h-4" />
                              </button>
                            )}
                          </div>

                          {f.type === 'orb' && (
                            <div className="grid grid-cols-2 gap-3">
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Window (min)
                                </span>
                                <input
                                  type="number"
                                  min={1}
                                  value={f.window_min ?? 15}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateFilter(idx, {
                                      ...f,
                                      window_min: intOrZero(e.target.value),
                                    })
                                  }
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">Mode</span>
                                <select
                                  value={f.mode ?? 'breakout_up'}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateFilter(idx, { ...f, mode: e.target.value })
                                  }
                                  className={INPUT_CLASS}
                                >
                                  <option value="breakout_up">Breakout Up</option>
                                  <option value="breakout_down">Breakout Down</option>
                                  <option value="inside_range">Inside Range</option>
                                </select>
                              </div>
                            </div>
                          )}

                          {f.type === 'trend' && (
                            <div className="grid grid-cols-3 gap-3">
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Indicator
                                </span>
                                <select
                                  value={f.indicator ?? 'vwap'}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateFilter(idx, {
                                      ...f,
                                      indicator: e.target.value,
                                      period: e.target.value === 'ema' ? f.period || 20 : undefined,
                                    })
                                  }
                                  className={INPUT_CLASS}
                                >
                                  <option value="vwap">VWAP</option>
                                  <option value="ema">EMA</option>
                                </select>
                              </div>
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Relation
                                </span>
                                <select
                                  value={f.relation ?? 'above'}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateFilter(idx, { ...f, relation: e.target.value })
                                  }
                                  className={INPUT_CLASS}
                                >
                                  <option value="above">Spot Above</option>
                                  <option value="below">Spot Below</option>
                                </select>
                              </div>
                              {f.indicator === 'ema' && (
                                <div>
                                  <span className="block text-xs text-(--e-muted) mb-1">
                                    Period (bars)
                                  </span>
                                  <input
                                    type="number"
                                    min={2}
                                    value={f.period ?? 20}
                                    disabled={readOnly}
                                    onChange={(e) =>
                                      updateFilter(idx, {
                                        ...f,
                                        period: intOrZero(e.target.value),
                                      })
                                    }
                                    className={`${INPUT_CLASS} font-mono-num`}
                                  />
                                </div>
                              )}
                            </div>
                          )}

                          {(f.type === 'gap' || f.type === 'vol_regime') && (
                            <div className="grid grid-cols-3 gap-3">
                              {f.type === 'vol_regime' && (
                                <div>
                                  <span className="block text-xs text-(--e-muted) mb-1">
                                    Metric
                                  </span>
                                  <select
                                    value={f.metric ?? 'atm_iv'}
                                    disabled={readOnly}
                                    onChange={(e) =>
                                      updateFilter(idx, { ...f, metric: e.target.value })
                                    }
                                    className={INPUT_CLASS}
                                  >
                                    <option value="atm_iv">ATM IV</option>
                                    <option value="expected_move_pct">Expected Move %</option>
                                  </select>
                                </div>
                              )}
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Min (decimal, blank = none)
                                </span>
                                <input
                                  type="number"
                                  step="0.001"
                                  value={f.has_min ? (f.min ?? 0) : ''}
                                  disabled={readOnly}
                                  onChange={(e) => {
                                    const raw = e.target.value
                                    updateFilter(idx, {
                                      ...f,
                                      has_min: raw !== '',
                                      min: raw === '' ? 0 : numOrZero(raw),
                                    })
                                  }}
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Max (decimal, blank = none)
                                </span>
                                <input
                                  type="number"
                                  step="0.001"
                                  value={f.has_max ? (f.max ?? 0) : ''}
                                  disabled={readOnly}
                                  onChange={(e) => {
                                    const raw = e.target.value
                                    updateFilter(idx, {
                                      ...f,
                                      has_max: raw !== '',
                                      max: raw === '' ? 0 : numOrZero(raw),
                                    })
                                  }}
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                            </div>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </section>

                {/* Option Legs */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
                  <div className="flex items-center justify-between">
                    <h3 className="text-base font-medium text-(--e-ink)">
                      Option Legs ({spec.legs.length})
                    </h3>
                    {!readOnly && (
                      <button
                        type="button"
                        onClick={addLeg}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
                      >
                        <Plus className="w-3.5 h-3.5" />
                        Add Leg
                      </button>
                    )}
                  </div>

                  <div className="space-y-3">
                    {spec.legs.map((leg, idx) => (
                      <div
                        key={leg.id || `${leg.side}-${leg.right}-${leg.dte.min}-${leg.dte.max}`}
                        className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-3"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="grid grid-cols-4 gap-2 flex-1">
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">Leg ID</span>
                              <input
                                type="text"
                                value={leg.id}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({ ...l, id: e.target.value }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">Side</span>
                              <select
                                value={leg.side}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    side: e.target.value as 'sell' | 'buy',
                                  }))
                                }
                                className={INPUT_CLASS}
                              >
                                <option value="sell">Sell</option>
                                <option value="buy">Buy</option>
                              </select>
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">Right</span>
                              <select
                                value={leg.right}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    right: e.target.value as 'put' | 'call',
                                  }))
                                }
                                className={INPUT_CLASS}
                              >
                                <option value="put">Put</option>
                                <option value="call">Call</option>
                              </select>
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">Ratio</span>
                              <input
                                type="number"
                                min={1}
                                value={leg.qty_ratio ?? 1}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    qty_ratio: Math.max(1, intOrZero(e.target.value)),
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                          </div>
                          {!readOnly && spec.legs.length > 1 && (
                            <button
                              type="button"
                              onClick={() => removeLeg(idx)}
                              className="p-1 text-(--e-muted) hover:text-(--e-loss) self-end mb-1.5"
                              title="Remove leg"
                            >
                              <Trash2 className="w-4 h-4" />
                            </button>
                          )}
                        </div>

                        {/* Per-leg DTE & Selector */}
                        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                          <div>
                            <span className="block text-xs text-(--e-muted) mb-1">
                              Min DTE <InfoTip term="dte" />
                            </span>
                            <input
                              type="number"
                              min={0}
                              value={leg.dte?.min ?? 0}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  dte: { ...l.dte, min: intOrZero(e.target.value) },
                                }))
                              }
                              className={`${INPUT_CLASS} font-mono-num`}
                            />
                          </div>
                          <div>
                            <span className="block text-xs text-(--e-muted) mb-1">Max DTE</span>
                            <input
                              type="number"
                              min={0}
                              value={leg.dte?.max ?? 0}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  dte: { ...l.dte, max: intOrZero(e.target.value) },
                                }))
                              }
                              className={`${INPUT_CLASS} font-mono-num`}
                            />
                          </div>
                          <div className="col-span-2">
                            <span className="block text-xs text-(--e-muted) mb-1">
                              Strike Selector
                            </span>
                            <select
                              value={leg.selector.mode}
                              disabled={readOnly}
                              onChange={(e) => {
                                const m = e.target.value as LegSelectorMode
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  selector:
                                    m === 'delta'
                                      ? { mode: 'delta', min_delta: 0.1, max_delta: 0.25 }
                                      : m === 'atm'
                                        ? { mode: 'atm' }
                                        : m === 'offset_from'
                                          ? {
                                              mode: 'offset_from',
                                              anchor_leg_id: spec.legs[0]?.id || 'short_put',
                                              strike_offset: l.right === 'put' ? -5 : 5,
                                              max_tolerance: 0,
                                            }
                                          : {
                                              mode: 'delta_from',
                                              anchor_leg_id: spec.legs[0]?.id || 'short_put',
                                              min_delta: 0.03,
                                              max_delta: 0.1,
                                            },
                                }))
                              }}
                              className={INPUT_CLASS}
                            >
                              {(Object.keys(LEG_SELECTOR_LABELS) as LegSelectorMode[]).map((sm) => (
                                <option key={sm} value={sm}>
                                  {LEG_SELECTOR_LABELS[sm]}
                                </option>
                              ))}
                            </select>
                          </div>
                        </div>

                        {/* Selector-specific inputs */}
                        {(leg.selector.mode === 'delta' || leg.selector.mode === 'delta_from') && (
                          <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
                            {leg.selector.mode === 'delta_from' && (
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Anchor Leg ID
                                </span>
                                <input
                                  type="text"
                                  value={leg.selector.anchor_leg_id ?? ''}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateLeg(idx, (l) => ({
                                      ...l,
                                      selector: { ...l.selector, anchor_leg_id: e.target.value },
                                    }))
                                  }
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                            )}
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">
                                Min |Delta|
                              </span>
                              <input
                                type="number"
                                step="0.01"
                                min={0}
                                max={1}
                                value={leg.selector.min_delta ?? 0}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    selector: {
                                      ...l.selector,
                                      min_delta: numOrZero(e.target.value),
                                    },
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">
                                Max |Delta|
                              </span>
                              <input
                                type="number"
                                step="0.01"
                                min={0}
                                max={1}
                                value={leg.selector.max_delta ?? 0}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    selector: {
                                      ...l.selector,
                                      max_delta: numOrZero(e.target.value),
                                    },
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                          </div>
                        )}

                        {leg.selector.mode === 'offset_from' && (
                          <div className="grid grid-cols-3 gap-2.5">
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">
                                Anchor Leg ID
                              </span>
                              <input
                                type="text"
                                value={leg.selector.anchor_leg_id ?? ''}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    selector: { ...l.selector, anchor_leg_id: e.target.value },
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">
                                Strike Offset ($)
                              </span>
                              <input
                                type="number"
                                step="0.5"
                                value={leg.selector.strike_offset ?? 0}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    selector: {
                                      ...l.selector,
                                      strike_offset: numOrZero(e.target.value),
                                    },
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">
                                Max Tolerance ($) <InfoTip term="max_tolerance" />
                              </span>
                              <input
                                type="number"
                                step="0.5"
                                min={0}
                                value={leg.selector.max_tolerance ?? 0}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    selector: {
                                      ...l.selector,
                                      max_tolerance: numOrZero(e.target.value),
                                    },
                                  }))
                                }
                                className={`${INPUT_CLASS} font-mono-num`}
                              />
                            </div>
                          </div>
                        )}

                        {/* Per-leg Liquidity */}
                        <div className="grid grid-cols-3 gap-2.5 pt-1 border-t border-(--e-hairline)">
                          <div>
                            <span className="block text-xs text-(--e-muted) mb-1">
                              Max Spread (%) <InfoTip term="max_spread" />
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              value={leg.liquidity?.max_spread_pct ?? 0}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  liquidity: {
                                    ...l.liquidity,
                                    max_spread_pct: numOrZero(e.target.value),
                                  },
                                }))
                              }
                              className={`${INPUT_CLASS} font-mono-num`}
                            />
                          </div>
                          <div>
                            <span className="block text-xs text-(--e-muted) mb-1">
                              Max Spread ($) <InfoTip term="max_spread_abs" />
                            </span>
                            <input
                              type="number"
                              step="0.01"
                              min={0}
                              value={leg.liquidity?.max_spread_abs ?? 0}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  liquidity: {
                                    ...l.liquidity,
                                    max_spread_abs: numOrZero(e.target.value),
                                  },
                                }))
                              }
                              className={`${INPUT_CLASS} font-mono-num`}
                            />
                          </div>
                          <div>
                            <span className="block text-xs text-(--e-muted) mb-1">
                              Min Volume <InfoTip term="min_volume" />
                            </span>
                            <input
                              type="number"
                              min={0}
                              value={leg.liquidity?.min_volume ?? 0}
                              disabled={readOnly}
                              onChange={(e) =>
                                updateLeg(idx, (l) => ({
                                  ...l,
                                  liquidity: {
                                    ...l.liquidity,
                                    min_volume: intOrZero(e.target.value),
                                  },
                                }))
                              }
                              className={`${INPUT_CLASS} font-mono-num`}
                            />
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </section>

                {/* Candidate Constraints */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
                  <h3 className="text-base font-medium text-(--e-ink)">Candidate Constraints</h3>
                  <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Rank By <InfoTip term="rank_by" />
                      </span>
                      <select
                        value={spec.constraints.rank_by ?? 'risk_adjusted'}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: { ...prev.constraints, rank_by: e.target.value as RankBy },
                          }))
                        }
                        className={INPUT_CLASS}
                      >
                        {RANK_BY_OPTIONS.map((r) => (
                          <option key={r} value={r}>
                            {RANK_BY_META[r].shortLabel}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Min Credit ($/sh) <InfoTip term="min_net_credit" />
                      </span>
                      <input
                        type="number"
                        step="0.05"
                        min={0}
                        value={spec.constraints.min_net_credit ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: {
                              ...prev.constraints,
                              min_net_credit: numOrZero(e.target.value),
                            },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Max Debit ($/sh) <InfoTip term="max_net_debit" />
                      </span>
                      <input
                        type="number"
                        step="0.05"
                        min={0}
                        value={spec.constraints.max_net_debit ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: {
                              ...prev.constraints,
                              max_net_debit: numOrZero(e.target.value),
                            },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Min Credit/Width <InfoTip term="min_credit_to_width" />
                      </span>
                      <input
                        type="number"
                        step="0.01"
                        min={0}
                        max={1}
                        value={spec.constraints.min_credit_to_width ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: {
                              ...prev.constraints,
                              min_credit_to_width: numOrZero(e.target.value),
                            },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Min Ann. Yield <InfoTip term="min_annual_return" />
                      </span>
                      <input
                        type="number"
                        step="0.01"
                        min={0}
                        value={spec.constraints.min_annual_return ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: {
                              ...prev.constraints,
                              min_annual_return: numOrZero(e.target.value),
                            },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Min POP <InfoTip term="min_pop" />
                      </span>
                      <input
                        type="number"
                        step="0.01"
                        min={0}
                        max={1}
                        value={spec.constraints.min_pop ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: {
                              ...prev.constraints,
                              min_pop: numOrZero(e.target.value),
                            },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                  </div>
                </section>

                {/* Entry, Sizing & Strategy Cap */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-4">
                  <h3 className="text-base font-medium text-(--e-ink)">
                    Entry, Sizing &amp; Position Cap
                  </h3>
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Entry Order <InfoTip term="order_type" />
                      </span>
                      <select
                        value={spec.entry.order_type}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            entry: { ...prev.entry, order_type: e.target.value as OrderType },
                          }))
                        }
                        className={INPUT_CLASS}
                      >
                        <option value="limit">Limit</option>
                        <option value="market">Market</option>
                      </select>
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Pricing Mode <InfoTip term="pricing_mode" />
                      </span>
                      <select
                        value={spec.entry.pricing_mode}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            entry: { ...prev.entry, pricing_mode: e.target.value as PricingMode },
                          }))
                        }
                        className={INPUT_CLASS}
                      >
                        <option value="mid">Mid</option>
                        <option value="natural">Natural</option>
                      </select>
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Cancel TTL (m) <InfoTip term="cancel_after_min" />
                      </span>
                      <input
                        type="number"
                        min={0}
                        value={spec.entry.cancel_after_min ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            entry: { ...prev.entry, cancel_after_min: intOrZero(e.target.value) },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Max Open Pos <InfoTip term="max_open_positions" />
                      </span>
                      <input
                        type="number"
                        min={0}
                        value={spec.max_open_positions ?? 0}
                        disabled={readOnly}
                        onChange={(e) =>
                          setSpec((prev) => ({
                            ...prev,
                            max_open_positions: intOrZero(e.target.value),
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 pt-2 border-t border-(--e-hairline)">
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Sizing Mode <InfoTip term="sizing_mode" />
                      </span>
                      <select
                        value={spec.sizing.mode}
                        disabled={readOnly}
                        onChange={(e) => {
                          const m = e.target.value as 'fixed' | 'risk_pct'
                          setSpec((prev) => ({
                            ...prev,
                            sizing:
                              m === 'fixed'
                                ? { mode: 'fixed', quantity: prev.sizing.quantity || 1 }
                                : {
                                    mode: 'risk_pct',
                                    risk_pct: prev.sizing.risk_pct || 0.01,
                                    min_qty: prev.sizing.min_qty || 1,
                                    max_qty: prev.sizing.max_qty || 10,
                                  },
                          }))
                        }}
                        className={INPUT_CLASS}
                      >
                        <option value="fixed">Fixed Contracts</option>
                        <option value="risk_pct">Risk % of Equity</option>
                      </select>
                    </div>
                    {spec.sizing.mode === 'fixed' ? (
                      <div>
                        <span className="block text-xs text-(--e-muted) mb-1">Quantity</span>
                        <input
                          type="number"
                          min={1}
                          value={spec.sizing.quantity ?? 1}
                          disabled={readOnly}
                          onChange={(e) =>
                            setSpec((prev) => ({
                              ...prev,
                              sizing: { ...prev.sizing, quantity: intOrZero(e.target.value) },
                            }))
                          }
                          className={`${INPUT_CLASS} font-mono-num`}
                        />
                      </div>
                    ) : (
                      <>
                        <div>
                          <span className="block text-xs text-(--e-muted) mb-1">
                            Risk Fraction (0.01 = 1%)
                          </span>
                          <input
                            type="number"
                            step="0.002"
                            min={0.001}
                            max={1}
                            value={spec.sizing.risk_pct ?? 0.01}
                            disabled={readOnly}
                            onChange={(e) =>
                              setSpec((prev) => ({
                                ...prev,
                                sizing: { ...prev.sizing, risk_pct: numOrZero(e.target.value) },
                              }))
                            }
                            className={`${INPUT_CLASS} font-mono-num`}
                          />
                        </div>
                        <div>
                          <span className="block text-xs text-(--e-muted) mb-1">Min Qty</span>
                          <input
                            type="number"
                            min={0}
                            value={spec.sizing.min_qty ?? 1}
                            disabled={readOnly}
                            onChange={(e) =>
                              setSpec((prev) => ({
                                ...prev,
                                sizing: { ...prev.sizing, min_qty: intOrZero(e.target.value) },
                              }))
                            }
                            className={`${INPUT_CLASS} font-mono-num`}
                          />
                        </div>
                        <div>
                          <span className="block text-xs text-(--e-muted) mb-1">Max Qty</span>
                          <input
                            type="number"
                            min={0}
                            value={spec.sizing.max_qty ?? 10}
                            disabled={readOnly}
                            onChange={(e) =>
                              setSpec((prev) => ({
                                ...prev,
                                sizing: { ...prev.sizing, max_qty: intOrZero(e.target.value) },
                              }))
                            }
                            className={`${INPUT_CLASS} font-mono-num`}
                          />
                        </div>
                      </>
                    )}
                  </div>
                </section>

                {/* Exit Rules */}
                <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
                  <div className="flex items-center justify-between">
                    <h3 className="text-base font-medium text-(--e-ink)">
                      Exit Rules <InfoTip term="exit_rules" />
                    </h3>
                    {!readOnly && (
                      <button
                        type="button"
                        onClick={addExitRule}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
                      >
                        <Plus className="w-3.5 h-3.5" />
                        Add Exit Rule
                      </button>
                    )}
                  </div>

                  {(spec.exits ?? []).length === 0 ? (
                    <p className="text-xs text-(--e-muted)">
                      No automated exit rules (positions hold to expiration or manual close).
                    </p>
                  ) : (
                    <div className="space-y-2.5">
                      {(spec.exits ?? []).map((rule, idx) => (
                        <div
                          key={`${rule.trigger.type}-${rule.name ?? ''}-${rule.trigger.value}-${rule.order_type}`}
                          className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3 space-y-2.5"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <div className="grid grid-cols-3 gap-2 flex-1">
                              <input
                                type="text"
                                value={rule.name ?? ''}
                                disabled={readOnly}
                                placeholder="Rule name"
                                onChange={(e) =>
                                  updateExitRule(idx, { ...rule, name: e.target.value })
                                }
                                className={INPUT_CLASS}
                              />
                              <select
                                value={rule.trigger.type}
                                disabled={readOnly}
                                onChange={(e) => {
                                  const t = e.target.value as ExitTriggerType
                                  updateExitRule(idx, {
                                    ...rule,
                                    trigger: {
                                      type: t,
                                      value:
                                        t === 'profit_pct'
                                          ? 0.5
                                          : t === 'loss_pct'
                                            ? 2.0
                                            : t === 'time_before_close'
                                              ? 15
                                              : t === 'short_delta_gte'
                                                ? 0.4
                                                : t === 'dte_lte'
                                                  ? 7
                                                  : 0.2,
                                      arm_at:
                                        t === 'trailing_stop' || t === 'breakeven'
                                          ? 0.3
                                          : undefined,
                                      buffer: t === 'underlying_breach' ? 0 : undefined,
                                    },
                                  })
                                }}
                                className={INPUT_CLASS}
                              >
                                {(Object.keys(EXIT_TRIGGER_LABELS) as ExitTriggerType[]).map(
                                  (et) => (
                                    <option key={et} value={et}>
                                      {EXIT_TRIGGER_LABELS[et]}
                                    </option>
                                  ),
                                )}
                              </select>
                              <select
                                value={rule.order_type}
                                disabled={readOnly}
                                onChange={(e) =>
                                  updateExitRule(idx, {
                                    ...rule,
                                    order_type: e.target.value as OrderType,
                                  })
                                }
                                className={INPUT_CLASS}
                              >
                                <option value="limit">Limit Exit</option>
                                <option value="market">Market Exit</option>
                              </select>
                            </div>
                            {!readOnly && (
                              <button
                                type="button"
                                onClick={() => removeExitRule(idx)}
                                className="p-1 text-(--e-muted) hover:text-(--e-loss)"
                                title="Remove exit rule"
                              >
                                <Trash2 className="w-4 h-4" />
                              </button>
                            )}
                          </div>

                          <div className="grid grid-cols-3 gap-2.5">
                            {rule.trigger.type !== 'breakeven' &&
                              rule.trigger.type !== 'underlying_breach' && (
                                <div>
                                  <span className="block text-xs text-(--e-muted) mb-1">
                                    Threshold Value
                                  </span>
                                  <input
                                    type="number"
                                    step="0.05"
                                    value={rule.trigger.value}
                                    disabled={readOnly}
                                    onChange={(e) =>
                                      updateExitRule(idx, {
                                        ...rule,
                                        trigger: {
                                          ...rule.trigger,
                                          value: numOrZero(e.target.value),
                                        },
                                      })
                                    }
                                    className={`${INPUT_CLASS} font-mono-num`}
                                  />
                                </div>
                              )}
                            {(rule.trigger.type === 'trailing_stop' ||
                              rule.trigger.type === 'breakeven') && (
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Arm At Profit (decimal)
                                </span>
                                <input
                                  type="number"
                                  step="0.05"
                                  min={0}
                                  value={rule.trigger.arm_at ?? 0.3}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateExitRule(idx, {
                                      ...rule,
                                      trigger: {
                                        ...rule.trigger,
                                        arm_at: numOrZero(e.target.value),
                                      },
                                    })
                                  }
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                            )}
                            {rule.trigger.type === 'underlying_breach' && (
                              <div>
                                <span className="block text-xs text-(--e-muted) mb-1">
                                  Strike Buffer ($)
                                </span>
                                <input
                                  type="number"
                                  step="0.5"
                                  value={rule.trigger.buffer ?? 0}
                                  disabled={readOnly}
                                  onChange={(e) =>
                                    updateExitRule(idx, {
                                      ...rule,
                                      trigger: {
                                        ...rule.trigger,
                                        buffer: numOrZero(e.target.value),
                                      },
                                    })
                                  }
                                  className={`${INPUT_CLASS} font-mono-num`}
                                />
                              </div>
                            )}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </section>
              </>
            )}
          </div>

          {/* Footer */}
          <div className="px-6 py-3.5 border-t border-(--e-hairline) bg-(--e-surface) flex items-center justify-between gap-3 shrink-0">
            <div>{footerLeft}</div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink)"
              >
                {readOnly ? 'Close' : 'Cancel'}
              </button>
              {!readOnly && (
                <button
                  type="submit"
                  disabled={isSaving}
                  className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                >
                  {isSaving ? 'Saving...' : strategy ? 'Save Changes' : 'Create Strategy'}
                </button>
              )}
            </div>
          </div>
        </form>
      </div>
    </div>
  )
}
