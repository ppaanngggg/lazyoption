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
import { type SelectOption, SelectWithHints } from '../ui/SelectWithHints'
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

const SCHEDULE_MODE_OPTIONS: readonly SelectOption<ScheduleMode>[] = [
  {
    value: 'fixed_times',
    label: 'Fixed Times (ET)',
    description:
      'Scans at specific US Eastern HH:MM timestamps each allowed trading day (e.g. 09:45, 10:30).',
  },
  {
    value: 'interval',
    label: 'Interval (Minutes)',
    description:
      'Scans repeatedly every N minutes during regular market hours, optionally restricted by Window Start / End (ET).',
  },
]

const FILTER_TYPE_OPTIONS: readonly SelectOption<FilterType>[] = [
  {
    value: 'orb',
    label: 'Opening Range (ORB)',
    description:
      'Compares spot price against the high/low established during the first N minutes after the 09:30 ET open.',
  },
  {
    value: 'trend',
    label: 'VWAP Trend',
    description:
      'Checks whether the underlying spot price is strictly above or below today’s cumulative intraday VWAP.',
  },
  {
    value: 'gap',
    label: 'Overnight Gap %',
    description:
      'Filters by the session opening gap percentage: (Session Open − Prior Close) / Prior Close.',
  },
  {
    value: 'vol_regime',
    label: 'Volatility Regime',
    description:
      'Filters by nearest-expiration ATM Implied Volatility or ATM Straddle Expected Move %.',
  },
]

const ORB_MODE_OPTIONS: readonly SelectOption<'breakout_up' | 'breakout_down' | 'inside_range'>[] =
  [
    {
      value: 'breakout_up',
      label: 'Breakout Up',
      description: 'Passes only when spot price is strictly above the Opening Range High.',
    },
    {
      value: 'breakout_down',
      label: 'Breakout Down',
      description: 'Passes only when spot price is strictly below the Opening Range Low.',
    },
    {
      value: 'inside_range',
      label: 'Inside Range',
      description: 'Passes only when spot price stays within [ORB Low, ORB High].',
    },
  ]

const VWAP_RELATION_OPTIONS: readonly SelectOption<'above' | 'below'>[] = [
  {
    value: 'above',
    label: 'Spot Above VWAP',
    description:
      'Passes only when underlying spot price is strictly above today’s cumulative VWAP (bullish intraday bias).',
  },
  {
    value: 'below',
    label: 'Spot Below VWAP',
    description:
      'Passes only when underlying spot price is strictly below today’s cumulative VWAP (bearish intraday bias).',
  },
]

const VOL_METRIC_OPTIONS: readonly SelectOption<'atm_iv' | 'expected_move_pct'>[] = [
  {
    value: 'atm_iv',
    label: 'ATM IV',
    description:
      'Nearest-expiration at-the-money implied volatility as a decimal (e.g. 0.20 = 20% IV).',
  },
  {
    value: 'expected_move_pct',
    label: 'Expected Move %',
    description:
      'Nearest-expiration ATM straddle mid-price divided by spot (e.g. 0.015 = 1.5% implied move).',
  },
]

const LEG_SIDE_OPTIONS: readonly SelectOption<'sell' | 'buy'>[] = [
  {
    value: 'sell',
    label: 'Sell',
    description:
      'Short option leg: collects premium upfront (credit) and carries assignment obligation.',
  },
  {
    value: 'buy',
    label: 'Buy',
    description:
      'Long option leg: pays premium upfront (debit) for directional exposure or defined-risk wing protection.',
  },
]

const LEG_RIGHT_OPTIONS: readonly SelectOption<'put' | 'call'>[] = [
  {
    value: 'put',
    label: 'Put',
    description: 'Put option contract (gains value when the underlying falls below the strike).',
  },
  {
    value: 'call',
    label: 'Call',
    description: 'Call option contract (gains value when the underlying rises above the strike).',
  },
]

const LEG_SELECTOR_OPTIONS: readonly SelectOption<LegSelectorMode>[] = [
  {
    value: 'delta',
    label: 'Target Delta Range',
    description:
      'Selects contracts whose absolute Black-Scholes |Delta| falls within [Min |Delta|, Max |Delta|].',
  },
  {
    value: 'atm',
    label: 'At-The-Money (ATM)',
    description: 'Selects the strike closest to the current underlying spot price.',
  },
  {
    value: 'offset_from',
    label: 'Strike Offset From Leg',
    description:
      'Anchors this leg’s strike at Anchor Strike + Offset ($) within Max Tolerance (e.g. −$5 wing for a bull put spread).',
  },
  {
    value: 'delta_from',
    label: 'Delta Range From Leg',
    description:
      'Matches the anchor leg’s expiration and selects a strike within [Min |Delta|, Max |Delta|].',
  },
]

const RANK_BY_SELECT_OPTIONS: readonly SelectOption<RankBy>[] = RANK_BY_OPTIONS.map((r) => ({
  value: r,
  label: RANK_BY_META[r].shortLabel,
  description: `${RANK_BY_META[r].label}: ${RANK_BY_META[r].description}`,
}))

const ENTRY_ORDER_OPTIONS: readonly SelectOption<OrderType>[] = [
  {
    value: 'limit',
    label: 'Limit',
    description:
      'Submits a limit order at the chosen Pricing Mode price (Mid or Natural); will not fill worse than the limit.',
  },
  {
    value: 'market',
    label: 'Market',
    description: 'Submits a market order for immediate execution at prevailing market prices.',
  },
]

const PRICING_MODE_OPTIONS: readonly SelectOption<PricingMode>[] = [
  {
    value: 'mid',
    label: 'Mid',
    description:
      'Prices the signal and limit order at the bid/ask midpoint for better execution price.',
  },
  {
    value: 'natural',
    label: 'Natural',
    description:
      'Prices at the natural side of the quote (sell at bid, buy at ask) for higher fill probability.',
  },
]

const SIZING_MODE_OPTIONS: readonly SelectOption<'fixed' | 'risk_pct'>[] = [
  {
    value: 'fixed',
    label: 'Fixed Contracts',
    description: 'Always trades a fixed number of option contracts per signal.',
  },
  {
    value: 'risk_pct',
    label: 'Risk % of Equity',
    description:
      'Computes contract count from account equity × Risk Fraction divided by max loss per contract, clamped to [Min Qty, Max Qty].',
  },
]

const EXIT_TRIGGER_OPTIONS: readonly SelectOption<ExitTriggerType>[] = [
  {
    value: 'profit_pct',
    label: 'Take Profit (% of Credit)',
    description:
      'Closes the group when unrealized profit reaches this fraction of entry credit (e.g. 0.50 = 50% of max profit).',
  },
  {
    value: 'loss_pct',
    label: 'Stop Loss (% of Credit)',
    description:
      'Closes the group when unrealized loss reaches this multiple of entry credit (e.g. 2.0 = 200% of credit).',
  },
  {
    value: 'trailing_stop',
    label: 'Trailing Stop (Giveback %)',
    description:
      'Arms once profit reaches Arm At, then closes if profit pulls back by this fraction from peak profit.',
  },
  {
    value: 'breakeven',
    label: 'Breakeven Stop',
    description: 'Arms once profit reaches Arm At, then closes if unrealized P&L drops back to $0.',
  },
  {
    value: 'underlying_breach',
    label: 'Underlying Strike Breach',
    description:
      'Closes if the underlying crosses any short strike (adjusted by optional Strike Buffer in $).',
  },
  {
    value: 'short_delta_gte',
    label: 'Short Delta ≥',
    description: 'Closes if any short leg’s live |Delta| rises to or above this threshold (0..1).',
  },
  {
    value: 'time_before_close',
    label: 'Minutes Before Close',
    description:
      'Unconditionally closes N minutes before NYSE session close on expiration day (1–389 min).',
  },
  {
    value: 'dte_lte',
    label: 'DTE ≤',
    description:
      'Closes once remaining calendar days to expiration drops to or below this threshold.',
  },
]

const EXIT_ORDER_OPTIONS: readonly SelectOption<OrderType>[] = [
  {
    value: 'limit',
    label: 'Limit Exit',
    description: 'Submits a limit order to close the position at the current mid price.',
  },
  {
    value: 'market',
    label: 'Market Exit',
    description:
      'Submits a market order to guarantee immediate exit fill (recommended for stop-loss and EOD exits).',
  },
]

function exitThresholdMeta(type: ExitTriggerType): { label: string; step: string } {
  switch (type) {
    case 'profit_pct':
      return { label: 'Take Profit (0.50 = 50%)', step: '0.05' }
    case 'loss_pct':
      return { label: 'Stop Loss (2.0 = 200%)', step: '0.1' }
    case 'trailing_stop':
      return { label: 'Drawdown (0.20 = 20%)', step: '0.05' }
    case 'short_delta_gte':
      return { label: 'Max Short |Delta| (0..1)', step: '0.05' }
    case 'time_before_close':
      return { label: 'Minutes Before Close', step: '1' }
    case 'dte_lte':
      return { label: 'Max DTE (days)', step: '1' }
    default:
      return { label: 'Threshold Value', step: '0.05' }
  }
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
  const [spec, setSpec] = useState<StrategySpec>(() => createDefaultStrategySpec())
  const [symbolsText, setSymbolsText] = useState('SPY')
  const [fixedTimesText, setFixedTimesText] = useState('10:00')
  const [selectedPreset, setSelectedPreset] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'visual' | 'json'>('visual')
  const [jsonText, setJsonText] = useState('')
  const [localError, setLocalError] = useState<string | null>(null)

  const presetsQuery = useQuery({
    queryKey: queryKeys.strategyPresets,
    queryFn: api.getStrategyPresets,
    enabled: open && !readOnly,
  })

  const presets = presetsQuery.data ?? []

  useEffect(() => {
    if (!open) return
    setLocalError(null)
    setEditorMode('visual')
    if (strategy) {
      const nextSpec = cloneSpec(strategy.spec ?? createDefaultStrategySpec())
      if (nextSpec.schedule?.mode !== 'interval') {
        nextSpec.schedule = {
          ...nextSpec.schedule,
          mode: 'fixed_times',
          fixed_times: nextSpec.schedule?.fixed_times?.length
            ? nextSpec.schedule.fixed_times
            : ['10:00'],
        }
      }
      setName(strategy.name)
      setSpec(nextSpec)
      setSymbolsText((nextSpec.symbols ?? []).join(', '))
      setFixedTimesText((nextSpec.schedule?.fixed_times ?? []).join(', '))
      setSelectedPreset(strategy.structure || '')
      setJsonText(JSON.stringify(nextSpec, null, 2))
    } else {
      const nextSpec = createDefaultStrategySpec()
      setName('')
      setSpec(nextSpec)
      setSymbolsText((nextSpec.symbols ?? []).join(', '))
      setFixedTimesText((nextSpec.schedule?.fixed_times ?? []).join(', '))
      setSelectedPreset('bull_put_spread')
      setJsonText(JSON.stringify(nextSpec, null, 2))
    }
  }, [open, strategy])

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

    onSave({
      name: trimmedName,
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

            {/* Identity */}
            <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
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
                      <SelectWithHints
                        value={spec.schedule.mode}
                        options={SCHEDULE_MODE_OPTIONS}
                        disabled={readOnly}
                        ariaLabel="Schedule Mode"
                        onChange={(nextMode) =>
                          setSpec((prev) => ({
                            ...prev,
                            schedule: {
                              ...prev.schedule,
                              mode: nextMode,
                              interval_min:
                                nextMode === 'interval'
                                  ? prev.schedule.interval_min || 15
                                  : prev.schedule.interval_min,
                            },
                          }))
                        }
                      />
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
                            <SelectWithHints
                              value={f.type}
                              options={FILTER_TYPE_OPTIONS}
                              disabled={readOnly}
                              ariaLabel="Filter Type"
                              className="w-full max-w-xs"
                              onChange={(nextType) => {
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
                            />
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
                                <SelectWithHints
                                  value={
                                    (f.mode as 'breakout_up' | 'breakout_down' | 'inside_range') ??
                                    'breakout_up'
                                  }
                                  options={ORB_MODE_OPTIONS}
                                  disabled={readOnly}
                                  ariaLabel="ORB Mode"
                                  onChange={(nextMode) =>
                                    updateFilter(idx, { ...f, mode: nextMode })
                                  }
                                />
                              </div>
                            </div>
                          )}

                          {f.type === 'trend' && (
                            <div className="max-w-xs">
                              <span className="block text-xs text-(--e-muted) mb-1">Condition</span>
                              <SelectWithHints
                                value={(f.relation as 'above' | 'below') ?? 'above'}
                                options={VWAP_RELATION_OPTIONS}
                                disabled={readOnly}
                                ariaLabel="VWAP Condition"
                                onChange={(nextRel) =>
                                  updateFilter(idx, {
                                    ...f,
                                    indicator: 'vwap',
                                    relation: nextRel,
                                  })
                                }
                              />
                            </div>
                          )}

                          {(f.type === 'gap' || f.type === 'vol_regime') && (
                            <div className="grid grid-cols-3 gap-3">
                              {f.type === 'vol_regime' && (
                                <div>
                                  <span className="block text-xs text-(--e-muted) mb-1">
                                    Metric
                                  </span>
                                  <SelectWithHints
                                    value={(f.metric as 'atm_iv' | 'expected_move_pct') ?? 'atm_iv'}
                                    options={VOL_METRIC_OPTIONS}
                                    disabled={readOnly}
                                    ariaLabel="Volatility Metric"
                                    onChange={(nextMetric) =>
                                      updateFilter(idx, { ...f, metric: nextMetric })
                                    }
                                  />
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
                              <SelectWithHints
                                value={leg.side}
                                options={LEG_SIDE_OPTIONS}
                                disabled={readOnly}
                                ariaLabel="Leg Side"
                                onChange={(nextSide) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    side: nextSide,
                                  }))
                                }
                              />
                            </div>
                            <div>
                              <span className="block text-xs text-(--e-muted) mb-1">Right</span>
                              <SelectWithHints
                                value={leg.right}
                                options={LEG_RIGHT_OPTIONS}
                                disabled={readOnly}
                                ariaLabel="Leg Right"
                                onChange={(nextRight) =>
                                  updateLeg(idx, (l) => ({
                                    ...l,
                                    right: nextRight,
                                  }))
                                }
                              />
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
                            <SelectWithHints
                              value={leg.selector.mode}
                              options={LEG_SELECTOR_OPTIONS}
                              disabled={readOnly}
                              ariaLabel="Strike Selector"
                              onChange={(m) => {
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
                            />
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
                      <SelectWithHints
                        value={spec.constraints.rank_by ?? 'risk_adjusted'}
                        options={RANK_BY_SELECT_OPTIONS}
                        disabled={readOnly}
                        ariaLabel="Rank By"
                        onChange={(nextRank) =>
                          setSpec((prev) => ({
                            ...prev,
                            constraints: { ...prev.constraints, rank_by: nextRank },
                          }))
                        }
                      />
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
                      <SelectWithHints
                        value={spec.entry.order_type}
                        options={ENTRY_ORDER_OPTIONS}
                        disabled={readOnly}
                        ariaLabel="Entry Order"
                        onChange={(nextOrderType) =>
                          setSpec((prev) => ({
                            ...prev,
                            entry: { ...prev.entry, order_type: nextOrderType },
                          }))
                        }
                      />
                    </div>
                    <div>
                      <span className="block text-xs text-(--e-muted) mb-1">
                        Pricing Mode <InfoTip term="pricing_mode" />
                      </span>
                      <SelectWithHints
                        value={spec.entry.pricing_mode}
                        options={PRICING_MODE_OPTIONS}
                        disabled={readOnly}
                        ariaLabel="Pricing Mode"
                        onChange={(nextPricing) =>
                          setSpec((prev) => ({
                            ...prev,
                            entry: { ...prev.entry, pricing_mode: nextPricing },
                          }))
                        }
                      />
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
                        onChange={(e) => {
                          const ttl = intOrZero(e.target.value)
                          setSpec((prev) => ({
                            ...prev,
                            entry: {
                              ...prev.entry,
                              cancel_after_min: ttl,
                              fallback_to_market: ttl > 0 ? prev.entry.fallback_to_market : false,
                            },
                          }))
                        }}
                        className={`${INPUT_CLASS} font-mono-num`}
                      />
                    </div>
                    {spec.entry.order_type === 'limit' && spec.entry.pricing_mode === 'mid' && (
                      <div>
                        <span className="block text-xs text-(--e-muted) mb-1">
                          Concession (%) <InfoTip term="price_concession" />
                        </span>
                        <input
                          type="number"
                          min={0}
                          max={100}
                          step={5}
                          value={Math.round((spec.entry.price_concession ?? 0) * 100)}
                          disabled={readOnly}
                          onChange={(e) => {
                            const pct = Math.max(0, Math.min(100, Number(e.target.value) || 0))
                            setSpec((prev) => ({
                              ...prev,
                              entry: {
                                ...prev.entry,
                                price_concession: pct > 0 ? pct / 100 : undefined,
                              },
                            }))
                          }}
                          className={`${INPUT_CLASS} font-mono-num`}
                        />
                      </div>
                    )}
                    {spec.entry.order_type === 'limit' &&
                      (spec.entry.cancel_after_min ?? 0) > 0 && (
                        <div className="flex items-end pb-1.5">
                          <label className="inline-flex items-center gap-2 text-xs text-(--e-ink) cursor-pointer select-none">
                            <input
                              type="checkbox"
                              checked={Boolean(spec.entry.fallback_to_market)}
                              disabled={readOnly}
                              onChange={(e) =>
                                setSpec((prev) => ({
                                  ...prev,
                                  entry: {
                                    ...prev.entry,
                                    fallback_to_market: e.target.checked || undefined,
                                  },
                                }))
                              }
                              className="accent-(--e-ink)"
                            />
                            <span>
                              TTL Fallback to Market <InfoTip term="fallback_to_market" />
                            </span>
                          </label>
                        </div>
                      )}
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
                      <SelectWithHints
                        value={spec.sizing.mode}
                        options={SIZING_MODE_OPTIONS}
                        disabled={readOnly}
                        ariaLabel="Sizing Mode"
                        onChange={(m) => {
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
                      />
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
                              <SelectWithHints
                                value={rule.trigger.type}
                                options={EXIT_TRIGGER_OPTIONS}
                                disabled={readOnly}
                                ariaLabel="Exit Trigger"
                                onChange={(t) => {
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
                                      only_within_min_of_close:
                                        t === 'time_before_close'
                                          ? undefined
                                          : rule.trigger.only_within_min_of_close,
                                    },
                                  })
                                }}
                              />
                              <SelectWithHints
                                value={rule.order_type}
                                options={EXIT_ORDER_OPTIONS}
                                disabled={readOnly}
                                ariaLabel="Exit Order Type"
                                onChange={(nextOrderType) =>
                                  updateExitRule(idx, {
                                    ...rule,
                                    order_type: nextOrderType,
                                  })
                                }
                              />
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
                              rule.trigger.type !== 'underlying_breach' &&
                              (() => {
                                const meta = exitThresholdMeta(rule.trigger.type)
                                return (
                                  <div>
                                    <span className="block text-xs text-(--e-muted) mb-1">
                                      {meta.label}
                                    </span>
                                    <input
                                      type="number"
                                      step={meta.step}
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
                                )
                              })()}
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
                            {rule.trigger.type !== 'time_before_close' && (
                              <div>
                                <span className="inline-flex items-center gap-1 text-xs text-(--e-muted) mb-1">
                                  Only within last (min) <InfoTip term="only_within_min_of_close" />
                                </span>
                                <input
                                  type="number"
                                  step="1"
                                  min={0}
                                  max={389}
                                  placeholder="Anytime"
                                  value={rule.trigger.only_within_min_of_close ?? ''}
                                  disabled={readOnly}
                                  onChange={(e) => {
                                    const raw = e.target.value.trim()
                                    const parsed = raw === '' ? undefined : Number(raw)
                                    updateExitRule(idx, {
                                      ...rule,
                                      trigger: {
                                        ...rule.trigger,
                                        only_within_min_of_close:
                                          parsed != null && Number.isFinite(parsed) && parsed > 0
                                            ? parsed
                                            : undefined,
                                      },
                                    })
                                  }}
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
