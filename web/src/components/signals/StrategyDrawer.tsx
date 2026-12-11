import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import {
  api,
  type ORBFilter,
  type OrderType,
  type PricingMode,
  type RankBy,
  type ScheduleMode,
  type Strategy,
  type StrategyPayload,
  type StrategyType,
  type WingMode,
} from '../../lib/api'
import {
  DEFAULT_RANK_BY_BY_STRUCTURE,
  isSpreadStrategy,
  RANK_BY_META,
  RANK_BY_OPTIONS,
  STRATEGY_META,
  STRATEGY_OPTIONS,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { INPUT_CLASS } from '../ui/Modal'

interface StrategyDrawerProps {
  open: boolean
  strategy: Strategy | null
  mode?: 'global' | 'backtest'
  isSaving: boolean
  errorMessage?: string | null
  onClose: () => void
  onSave: (payload: StrategyPayload) => void
}

interface StrategyFormState {
  name: string
  broker_account_id: string
  structure: StrategyType
  symbolsText: string
  min_dte: string
  max_dte: string
  min_delta: string
  max_delta: string
  min_annual_return_pct: string
  pricing_mode: PricingMode
  min_open_interest: string
  max_spread_pct: string
  wing_mode: WingMode
  wing_width: string
  long_min_delta: string
  long_max_delta: string
  auto_cc_positions: boolean
  filter_by_bp: boolean
  rank_by: RankBy
  enabled: boolean
  auto_execute: boolean
  order_quantity: string
  max_open_positions: string
  max_orders_per_run: string
  max_positions_per_symbol: string
  order_type: OrderType
  reprice_enabled: boolean
  reprice_interval_sec: string
  reprice_step: string
  reprice_max_attempts: string
  reprice_max_concession: string
  cancel_after_min: string
  exit_enabled: boolean
  take_profit_pct: string
  stop_loss_pct: string
  exit_dte: string
  exit_time_et: string
  exit_order_type: OrderType
  orb_filter: ORBFilter
  orb_window_min: string
  schedule_mode: ScheduleMode
  schedule_interval_min: string
  schedule_fixed_times_text: string
  market_open_offset_min: string
  market_close_offset_min: string
}

function buildInitialState(
  strategy: Strategy | null,
  mode: 'global' | 'backtest' = 'global',
): StrategyFormState {
  if (!strategy) {
    const isBacktest = mode === 'backtest'
    return {
      name: '',
      broker_account_id: '',
      structure: 'csp',
      symbolsText: isBacktest ? 'SPY' : 'SPY, QQQ, AAPL, MSFT',
      min_dte: '21',
      max_dte: '45',
      min_delta: '0.15',
      max_delta: '0.35',
      min_annual_return_pct: '12',
      pricing_mode: 'mid',
      min_open_interest: '50',
      max_spread_pct: '15',
      wing_mode: 'width',
      wing_width: '5',
      long_min_delta: '0.05',
      long_max_delta: '0.15',
      auto_cc_positions: false,
      filter_by_bp: false,
      rank_by: DEFAULT_RANK_BY_BY_STRUCTURE.csp,
      enabled: true,
      auto_execute: isBacktest,
      order_quantity: '1',
      max_open_positions: '1',
      max_orders_per_run: '1',
      max_positions_per_symbol: '1',
      order_type: 'limit',
      reprice_enabled: false,
      reprice_interval_sec: '30',
      reprice_step: '0.01',
      reprice_max_attempts: '3',
      reprice_max_concession: '0.05',
      cancel_after_min: '0',
      exit_enabled: false,
      take_profit_pct: '50',
      stop_loss_pct: '100',
      exit_dte: '21',
      exit_time_et: '',
      exit_order_type: 'limit',
      orb_filter: '',
      orb_window_min: '30',
      schedule_mode: isBacktest ? 'fixed_times' : 'manual',
      schedule_interval_min: '15',
      schedule_fixed_times_text: isBacktest ? '10:00' : '10:00, 14:30',
      market_open_offset_min: '15',
      market_close_offset_min: '15',
    }
  }

  return {
    name: strategy.name,
    broker_account_id: strategy.broker_account_id != null ? String(strategy.broker_account_id) : '',
    structure: strategy.structure,
    symbolsText: strategy.symbols.join(', '),
    min_dte: String(strategy.min_dte),
    max_dte: String(strategy.max_dte),
    min_delta: String(strategy.min_delta),
    max_delta: String(strategy.max_delta),
    min_annual_return_pct: String(Number((strategy.min_annual_return * 100).toFixed(2))),
    pricing_mode: strategy.pricing_mode,
    min_open_interest: String(strategy.min_open_interest),
    max_spread_pct: String(Number((strategy.max_spread_pct * 100).toFixed(2))),
    wing_mode: strategy.wing_mode || 'width',
    wing_width: String(strategy.wing_width || 5),
    long_min_delta: String(strategy.long_min_delta || 0.05),
    long_max_delta: String(strategy.long_max_delta || 0.15),
    auto_cc_positions: strategy.auto_cc_positions,
    filter_by_bp: strategy.filter_by_bp,
    rank_by: strategy.rank_by || DEFAULT_RANK_BY_BY_STRUCTURE[strategy.structure],
    enabled: strategy.enabled,
    auto_execute: Boolean(strategy.auto_execute),
    order_quantity: String(strategy.order_quantity || 1),
    max_open_positions: String(strategy.max_open_positions || 1),
    max_orders_per_run: String(strategy.max_orders_per_run || 1),
    max_positions_per_symbol: String(strategy.max_positions_per_symbol ?? 0),
    order_type: strategy.order_type || 'limit',
    reprice_enabled: Boolean(strategy.reprice_enabled),
    reprice_interval_sec: String(strategy.reprice_interval_sec || 30),
    reprice_step: String(strategy.reprice_step || 0.01),
    reprice_max_attempts: String(strategy.reprice_max_attempts || 3),
    reprice_max_concession: String(strategy.reprice_max_concession ?? 0.05),
    cancel_after_min: String(strategy.cancel_after_min || 0),
    exit_enabled: Boolean(strategy.exit_enabled),
    take_profit_pct: String(Number(((strategy.take_profit_pct ?? 0) * 100).toFixed(2))),
    stop_loss_pct: String(Number(((strategy.stop_loss_pct ?? 0) * 100).toFixed(2))),
    exit_dte: String(strategy.exit_dte ?? 0),
    exit_time_et: strategy.exit_time_et ?? '',
    exit_order_type: strategy.exit_order_type === 'market' ? 'market' : 'limit',
    orb_filter: strategy.orb_filter ?? '',
    orb_window_min: String(strategy.orb_window_min || 30),
    schedule_mode: strategy.schedule_mode || 'manual',
    schedule_interval_min: String(strategy.schedule_interval_min || 15),
    schedule_fixed_times_text: (strategy.schedule_fixed_times ?? []).join(', '),
    market_open_offset_min: String(strategy.market_open_offset_min ?? 15),
    market_close_offset_min: String(strategy.market_close_offset_min ?? 15),
  }
}

export function StrategyDrawer({
  open,
  strategy,
  mode = 'global',
  isSaving,
  errorMessage,
  onClose,
  onSave,
}: StrategyDrawerProps) {
  const isBacktest = mode === 'backtest'
  const [form, setForm] = useState<StrategyFormState>(() => buildInitialState(strategy, mode))
  const [rankByTouched, setRankByTouched] = useState(false)
  const [validationError, setValidationError] = useState<string | null>(null)

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
    enabled: open && !isBacktest,
  })
  const brokerAccounts = accountsQuery.data ?? []
  const defaultAccount = brokerAccounts.find((a) => a.is_default) ?? brokerAccounts[0]

  useEffect(() => {
    if (open) {
      setForm(buildInitialState(strategy, mode))
      setRankByTouched(false)
      setValidationError(null)
    }
  }, [open, strategy, mode])

  if (!open) return null

  const showWings = isSpreadStrategy(form.structure)
  const showAutoCC = form.structure === 'cc'

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setValidationError(null)

    const symbols = form.symbolsText
      .split(/[\s,]+/)
      .map((s) => s.trim().toUpperCase())
      .filter(Boolean)

    if (!form.name.trim()) {
      setValidationError('Strategy name is required.')
      return
    }
    if (symbols.length === 0 && !(showAutoCC && form.auto_cc_positions)) {
      setValidationError('Enter at least one ticker symbol (e.g. SPY, AAPL).')
      return
    }

    const minDte = Number(form.min_dte)
    const maxDte = Number(form.max_dte)
    const minDelta = Number(form.min_delta)
    const maxDelta = Number(form.max_delta)
    const minAnnualPct = Number(form.min_annual_return_pct)
    const minOi = Number(form.min_open_interest)
    const maxSpreadPct = Number(form.max_spread_pct)
    const wingWidth = Number(form.wing_width)
    const longMinDelta = Number(form.long_min_delta)
    const longMaxDelta = Number(form.long_max_delta)

    const orderQty = Math.max(1, Math.floor(Number(form.order_quantity) || 1))
    const maxOpenPos = Math.max(1, Math.floor(Number(form.max_open_positions) || 1))
    const maxOrdersRun = Math.max(1, Math.floor(Number(form.max_orders_per_run) || 1))
    const maxPosPerSym = Math.max(0, Math.floor(Number(form.max_positions_per_symbol) || 0))
    const repriceIntervalSec = Math.max(5, Math.floor(Number(form.reprice_interval_sec) || 30))
    const repriceStep = Math.max(0.01, Number(form.reprice_step) || 0.01)
    const repriceMaxAttempts = Math.max(1, Math.floor(Number(form.reprice_max_attempts) || 3))
    const repriceMaxConcession = Math.max(0, Number(form.reprice_max_concession) || 0)
    const cancelAfterMin = Math.max(0, Math.floor(Number(form.cancel_after_min) || 0))

    if (Number.isNaN(minDte) || Number.isNaN(maxDte) || minDte < 0 || maxDte < minDte) {
      setValidationError('DTE range is invalid (Max DTE must be >= Min DTE).')
      return
    }
    if (Number.isNaN(minDelta) || Number.isNaN(maxDelta) || maxDelta < minDelta) {
      setValidationError('Delta range is invalid (Max Delta must be >= Min Delta).')
      return
    }

    const trimmedExitTime = form.exit_time_et.trim()
    if (trimmedExitTime && !/^([01]?\d|2[0-3]):[0-5]\d$/.test(trimmedExitTime)) {
      setValidationError('Forced Close Time (ET) must be HH:MM in 24h format (e.g. 15:45).')
      return
    }

    const orbWindowMin = Math.min(390, Math.max(1, Math.floor(Number(form.orb_window_min) || 30)))
    const scheduleIntervalMin = Math.min(
      390,
      Math.max(1, Math.floor(Number(form.schedule_interval_min) || 15)),
    )
    const fixedTimes = form.schedule_fixed_times_text
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    if (form.schedule_mode === 'fixed_times') {
      if (fixedTimes.length === 0) {
        setValidationError('Enter at least one ET time (e.g. 10:00, 14:30) for Fixed Times mode.')
        return
      }
      for (const t of fixedTimes) {
        if (!/^([01]?\d|2[0-3]):[0-5]\d$/.test(t)) {
          setValidationError(`Invalid fixed time "${t}" (expected HH:MM in 24h ET, e.g. 10:00).`)
          return
        }
      }
    }
    const marketOpenOffsetMin = Math.min(
      240,
      Math.max(0, Math.floor(Number(form.market_open_offset_min) || 0)),
    )
    const marketCloseOffsetMin = Math.min(
      240,
      Math.max(0, Math.floor(Number(form.market_close_offset_min) || 0)),
    )

    const parsedBrokerAccountId = form.broker_account_id ? Number(form.broker_account_id) : null

    const payload: StrategyPayload = {
      name: form.name.trim(),
      broker_account_id: isBacktest
        ? null
        : parsedBrokerAccountId && Number.isFinite(parsedBrokerAccountId)
          ? parsedBrokerAccountId
          : null,
      structure: form.structure,
      symbols,
      min_dte: minDte,
      max_dte: maxDte,
      min_delta: minDelta,
      max_delta: maxDelta,
      min_annual_return: Number.isNaN(minAnnualPct) ? 0 : minAnnualPct / 100,
      pricing_mode: form.pricing_mode,
      min_open_interest: Number.isNaN(minOi) ? 0 : minOi,
      max_spread_pct: Number.isNaN(maxSpreadPct) ? 0.15 : maxSpreadPct / 100,
      wing_mode: form.wing_mode,
      wing_width: Number.isNaN(wingWidth) ? 5 : wingWidth,
      long_min_delta: Number.isNaN(longMinDelta) ? 0.05 : longMinDelta,
      long_max_delta: Number.isNaN(longMaxDelta) ? 0.15 : longMaxDelta,
      auto_cc_positions: showAutoCC ? form.auto_cc_positions : false,
      filter_by_bp: form.filter_by_bp,
      rank_by: form.rank_by,
      enabled: form.enabled,
      auto_execute: form.auto_execute,
      order_quantity: orderQty,
      max_open_positions: maxOpenPos,
      max_orders_per_run: maxOrdersRun,
      max_positions_per_symbol: maxPosPerSym,
      order_type: form.order_type,
      order_duration: 'day',
      reprice_enabled: form.order_type === 'limit' ? form.reprice_enabled : false,
      reprice_interval_sec: repriceIntervalSec,
      reprice_step: repriceStep,
      reprice_max_attempts: repriceMaxAttempts,
      reprice_max_concession: repriceMaxConcession,
      cancel_after_min: cancelAfterMin,
      exit_enabled: form.exit_enabled,
      take_profit_pct: Math.min(1, Math.max(0, (Number(form.take_profit_pct) || 0) / 100)),
      stop_loss_pct: Math.max(0, (Number(form.stop_loss_pct) || 0) / 100),
      exit_dte: Math.max(0, Math.floor(Number(form.exit_dte) || 0)),
      exit_time_et: trimmedExitTime,
      exit_order_type: form.exit_order_type,
      orb_filter: form.orb_filter,
      orb_window_min: orbWindowMin,
      schedule_mode: form.schedule_mode,
      schedule_interval_min: scheduleIntervalMin,
      schedule_fixed_times: fixedTimes,
      market_open_offset_min: marketOpenOffsetMin,
      market_close_offset_min: marketCloseOffsetMin,
    }

    onSave(payload)
  }

  const inputClass = INPUT_CLASS

  return (
    <div className={`fixed inset-0 ${isBacktest ? 'z-60' : 'z-50'} flex justify-end bg-black/55`}>
      <div className="w-full max-w-xl bg-(--e-surface) border-l border-(--e-hairline) h-full flex flex-col">
        {/* Header */}
        <div className="px-6 py-4 border-b border-(--e-hairline) flex items-center justify-between">
          <div>
            <h3 className="font-serif-editorial text-2xl font-normal text-(--e-ink)">
              {isBacktest
                ? strategy
                  ? 'Edit Backtest Strategy'
                  : 'New Backtest Strategy'
                : strategy
                  ? 'Edit Strategy'
                  : 'New Strategy'}
            </h3>
            <p className="text-sm text-(--e-muted) mt-0.5">
              {isBacktest
                ? 'Scoped only to this replay experiment snapshot — will not modify your global strategies.'
                : 'Define deterministic option chain filters and optional Tradier Sandbox auto-execution.'}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Form Body */}
        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-sm sm:col-span-2">
              <span className="text-(--e-secondary) font-medium">Strategy Name</span>
              <input
                type="text"
                value={form.name}
                onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
                placeholder="e.g. Blue-Chip 30-45 DTE CSP"
                className={inputClass}
              />
            </label>

            {!isBacktest && (
              <label className="block text-sm sm:col-span-2">
                <span className="text-(--e-secondary) font-medium">Broker Account</span>
                <select
                  value={form.broker_account_id}
                  onChange={(e) => setForm((f) => ({ ...f, broker_account_id: e.target.value }))}
                  className={inputClass}
                >
                  <option value="">
                    {defaultAccount
                      ? `Default Account (${defaultAccount.name} · ${defaultAccount.env === 'production' ? 'Live' : 'Sandbox'})`
                      : 'Default Account (Not Configured)'}
                  </option>
                  {brokerAccounts.map((acc) => (
                    <option key={acc.id} value={String(acc.id)}>
                      {acc.name} ({acc.provider} · {acc.env === 'production' ? 'Live' : 'Sandbox'} ·{' '}
                      {acc.account_id})
                    </option>
                  ))}
                </select>
              </label>
            )}

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Structure</span>
              <select
                value={form.structure}
                onChange={(e) => {
                  const nextStructure = e.target.value as StrategyType
                  setForm((f) => ({
                    ...f,
                    structure: nextStructure,
                    rank_by:
                      !strategy && !rankByTouched
                        ? DEFAULT_RANK_BY_BY_STRUCTURE[nextStructure]
                        : f.rank_by,
                  }))
                }}
                className={inputClass}
              >
                {STRATEGY_OPTIONS.map((s) => (
                  <option key={s} value={s}>
                    {STRATEGY_META[s].label} ({STRATEGY_META[s].shortLabel})
                  </option>
                ))}
              </select>
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Pricing Mode</span>
              <select
                value={form.pricing_mode}
                onChange={(e) =>
                  setForm((f) => ({ ...f, pricing_mode: e.target.value as PricingMode }))
                }
                className={inputClass}
              >
                <option value="mid">Mid ((Bid + Ask) / 2)</option>
                <option value="natural">Natural (Sell Bid / Buy Ask)</option>
              </select>
            </label>

            <label className="block text-sm sm:col-span-2">
              <span className="text-(--e-secondary) font-medium">Rank Signals By</span>
              <select
                value={form.rank_by}
                onChange={(e) => {
                  setRankByTouched(true)
                  setForm((f) => ({ ...f, rank_by: e.target.value as RankBy }))
                }}
                className={inputClass}
              >
                {RANK_BY_OPTIONS.map((opt) => {
                  const isRec = DEFAULT_RANK_BY_BY_STRUCTURE[form.structure] === opt
                  return (
                    <option key={opt} value={opt}>
                      {RANK_BY_META[opt].label}
                      {isRec ? ' (Recommended)' : ''}
                    </option>
                  )
                })}
              </select>
              <span className="text-xs text-(--e-muted) mt-1 block">
                {RANK_BY_META[form.rank_by].description}
              </span>
            </label>
          </div>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Symbols (comma-separated)</span>
            <input
              type="text"
              value={form.symbolsText}
              onChange={(e) => setForm((f) => ({ ...f, symbolsText: e.target.value }))}
              placeholder="SPY, QQQ, AAPL, MSFT"
              className={`${inputClass} font-mono-num`}
            />
          </label>

          {showAutoCC && (
            <label className="flex items-start gap-3 p-3 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) cursor-pointer">
              <input
                type="checkbox"
                checked={form.auto_cc_positions}
                onChange={(e) => setForm((f) => ({ ...f, auto_cc_positions: e.target.checked }))}
                className="mt-0.5 accent-(--e-ink)"
              />
              <div>
                <span className="text-sm font-medium text-(--e-ink)">
                  Auto-detect Covered Call positions
                </span>
                <p className="text-xs text-(--e-muted) mt-0.5">
                  Automatically scan stocks where you hold 100+ shares in your Tradier account.
                </p>
              </div>
            </label>
          )}

          {/* DTE & Delta */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-sm font-medium text-(--e-secondary)">
                Expiration &amp; Delta Bounds
              </span>
              <button
                type="button"
                onClick={() => setForm((f) => ({ ...f, min_dte: '0', max_dte: '0' }))}
                className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-mono-num text-(--e-secondary) hover:text-(--e-ink) transition-colors"
                title="Set Min DTE = 0 and Max DTE = 0 for intraday 0DTE scanning"
              >
                Preset: 0DTE
              </button>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Min DTE</span>
                <input
                  type="number"
                  min={0}
                  value={form.min_dte}
                  onChange={(e) => setForm((f) => ({ ...f, min_dte: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>

              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Max DTE</span>
                <input
                  type="number"
                  min={0}
                  value={form.max_dte}
                  onChange={(e) => setForm((f) => ({ ...f, max_dte: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>

              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Min Delta</span>
                <input
                  type="number"
                  step="0.01"
                  min={0}
                  max={1}
                  value={form.min_delta}
                  onChange={(e) => setForm((f) => ({ ...f, min_delta: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>

              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Max Delta</span>
                <input
                  type="number"
                  step="0.01"
                  min={0}
                  max={1}
                  value={form.max_delta}
                  onChange={(e) => setForm((f) => ({ ...f, max_delta: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>
            </div>

            {form.max_dte === '0' && (
              <p className="text-xs text-(--e-caution)">
                0DTE mode uses intraday time remaining until 16:00 ET close for Black-Scholes Greeks
                and 1-day effective DTE for annualized yield.
              </p>
            )}
          </div>

          {/* Return & Liquidity */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Min Annual Return (%)</span>
              <input
                type="number"
                step="0.5"
                min={0}
                value={form.min_annual_return_pct}
                onChange={(e) => setForm((f) => ({ ...f, min_annual_return_pct: e.target.value }))}
                className={`${inputClass} font-mono-num`}
              />
              <span className="text-xs text-(--e-muted) mt-1 block">e.g. 12 = 12% annualized</span>
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Min Open Interest</span>
              <input
                type="number"
                min={0}
                value={form.min_open_interest}
                onChange={(e) => setForm((f) => ({ ...f, min_open_interest: e.target.value }))}
                className={`${inputClass} font-mono-num`}
              />
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Max Spread (%)</span>
              <input
                type="number"
                step="0.5"
                min={0}
                value={form.max_spread_pct}
                onChange={(e) => setForm((f) => ({ ...f, max_spread_pct: e.target.value }))}
                className={`${inputClass} font-mono-num`}
              />
              <span className="text-xs text-(--e-muted) mt-1 block">e.g. 15 = 15% of mid</span>
            </label>
          </div>

          {/* Wing Configuration for Spreads & Iron Condor */}
          {showWings && (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 space-y-3">
              <div className="flex items-center justify-between">
                <span className="font-serif-editorial text-base text-(--e-ink)">
                  Long Wing Configuration
                </span>
                <div className="inline-flex rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) p-0.5 text-sm">
                  <button
                    type="button"
                    onClick={() => setForm((f) => ({ ...f, wing_mode: 'width' }))}
                    className={`px-2.5 py-1 rounded-(--r-sm) font-medium transition-colors ${
                      form.wing_mode === 'width'
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                        : 'text-(--e-muted) hover:text-(--e-ink)'
                    }`}
                  >
                    Width ($)
                  </button>
                  <button
                    type="button"
                    onClick={() => setForm((f) => ({ ...f, wing_mode: 'delta' }))}
                    className={`px-2.5 py-1 rounded-(--r-sm) font-medium transition-colors ${
                      form.wing_mode === 'delta'
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                        : 'text-(--e-muted) hover:text-(--e-ink)'
                    }`}
                  >
                    Delta Range
                  </button>
                </div>
              </div>

              {form.wing_mode === 'width' ? (
                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Wing Width ($)</span>
                  <input
                    type="number"
                    step="0.5"
                    min={0.5}
                    value={form.wing_width}
                    onChange={(e) => setForm((f) => ({ ...f, wing_width: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                </label>
              ) : (
                <div className="grid grid-cols-2 gap-3">
                  <label className="block text-sm">
                    <span className="text-(--e-secondary) font-medium">Long Min Delta</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={form.long_min_delta}
                      onChange={(e) => setForm((f) => ({ ...f, long_min_delta: e.target.value }))}
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="text-(--e-secondary) font-medium">Long Max Delta</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={form.long_max_delta}
                      onChange={(e) => setForm((f) => ({ ...f, long_max_delta: e.target.value }))}
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>
                </div>
              )}
            </div>
          )}

          {/* Auto-Execution (Tradier Sandbox) */}
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 space-y-3">
            <label className="flex items-start gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.auto_execute}
                onChange={(e) => setForm((f) => ({ ...f, auto_execute: e.target.checked }))}
                className="mt-0.5 accent-(--e-ink)"
              />
              <div>
                <span className="text-sm font-medium text-(--e-ink)">
                  Enable Auto-Execution on Sandbox
                </span>
                <p className="text-xs text-(--e-muted) mt-0.5">
                  Automatically submit top-ranked signals as orders on Tradier Sandbox after each
                  scan. Blocked in production mode.
                </p>
              </div>
            </label>

            {form.auto_execute && (
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 pt-2 border-t border-(--e-hairline)">
                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Contracts / Order</span>
                  <input
                    type="number"
                    min={1}
                    value={form.order_quantity}
                    onChange={(e) => setForm((f) => ({ ...f, order_quantity: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Max Open Positions</span>
                  <input
                    type="number"
                    min={1}
                    value={form.max_open_positions}
                    onChange={(e) => setForm((f) => ({ ...f, max_open_positions: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Max Orders / Scan</span>
                  <input
                    type="number"
                    min={1}
                    value={form.max_orders_per_run}
                    onChange={(e) => setForm((f) => ({ ...f, max_orders_per_run: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Max / Symbol</span>
                  <input
                    type="number"
                    min={0}
                    value={form.max_positions_per_symbol}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, max_positions_per_symbol: e.target.value }))
                    }
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">0 = Unlimited</span>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Order Type</span>
                  <select
                    value={form.order_type}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, order_type: e.target.value as OrderType }))
                    }
                    className={inputClass}
                  >
                    <option value="limit">Limit</option>
                    <option value="market">Market</option>
                  </select>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Cancel After (min)</span>
                  <input
                    type="number"
                    min={0}
                    value={form.cancel_after_min}
                    onChange={(e) => setForm((f) => ({ ...f, cancel_after_min: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">0 = End of Day</span>
                </label>

                {form.order_type === 'limit' && (
                  <div className="col-span-2 sm:col-span-3 pt-2 border-t border-(--e-hairline) space-y-3">
                    <label className="flex items-start gap-2.5 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={form.reprice_enabled}
                        onChange={(e) =>
                          setForm((f) => ({ ...f, reprice_enabled: e.target.checked }))
                        }
                        className="mt-0.5 accent-(--e-ink)"
                      />
                      <div>
                        <span className="text-sm font-medium text-(--e-ink)">
                          Auto-Reprice Unfilled Limit Orders (Price Walk)
                        </span>
                        <p className="text-xs text-(--e-muted) mt-0.5">
                          Automatically step down credit limit price on unfilled Day orders up to
                          your max concession.
                        </p>
                      </div>
                    </label>

                    {form.reprice_enabled && (
                      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                        <label className="block text-sm">
                          <span className="text-(--e-secondary) font-medium">Interval (sec)</span>
                          <input
                            type="number"
                            min={5}
                            value={form.reprice_interval_sec}
                            onChange={(e) =>
                              setForm((f) => ({ ...f, reprice_interval_sec: e.target.value }))
                            }
                            className={`${inputClass} font-mono-num`}
                          />
                        </label>

                        <label className="block text-sm">
                          <span className="text-(--e-secondary) font-medium">Step ($)</span>
                          <input
                            type="number"
                            step="0.01"
                            min={0.01}
                            value={form.reprice_step}
                            onChange={(e) =>
                              setForm((f) => ({ ...f, reprice_step: e.target.value }))
                            }
                            className={`${inputClass} font-mono-num`}
                          />
                        </label>

                        <label className="block text-sm">
                          <span className="text-(--e-secondary) font-medium">Max Attempts</span>
                          <input
                            type="number"
                            min={1}
                            value={form.reprice_max_attempts}
                            onChange={(e) =>
                              setForm((f) => ({ ...f, reprice_max_attempts: e.target.value }))
                            }
                            className={`${inputClass} font-mono-num`}
                          />
                        </label>

                        <label className="block text-sm">
                          <span className="text-(--e-secondary) font-medium">
                            Max Concession ($)
                          </span>
                          <input
                            type="number"
                            step="0.01"
                            min={0}
                            value={form.reprice_max_concession}
                            onChange={(e) =>
                              setForm((f) => ({ ...f, reprice_max_concession: e.target.value }))
                            }
                            className={`${inputClass} font-mono-num`}
                          />
                        </label>
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Auto-Exit Rules (Sandbox / Replay) */}
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 space-y-3">
            <label className="flex items-start gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.exit_enabled}
                onChange={(e) => setForm((f) => ({ ...f, exit_enabled: e.target.checked }))}
                className="mt-0.5 accent-(--e-ink)"
              />
              <div>
                <span className="text-sm font-medium text-(--e-ink)">
                  Enable Auto-Exit Rules (Sandbox / Replay)
                </span>
                <p className="text-xs text-(--e-muted) mt-0.5">
                  Automatically close open Trade Groups when Take-Profit, Stop-Loss, DTE, or
                  intraday forced-close time thresholds are reached.
                </p>
              </div>
            </label>

            {form.exit_enabled && (
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 pt-2 border-t border-(--e-hairline)">
                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Take Profit (%)</span>
                  <input
                    type="number"
                    step="1"
                    min={0}
                    max={100}
                    value={form.take_profit_pct}
                    onChange={(e) => setForm((f) => ({ ...f, take_profit_pct: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">
                    0 = Off · e.g. 50 = +50%
                  </span>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Stop Loss (%)</span>
                  <input
                    type="number"
                    step="5"
                    min={0}
                    value={form.stop_loss_pct}
                    onChange={(e) => setForm((f) => ({ ...f, stop_loss_pct: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">
                    0 = Off · 100 = 2x credit
                  </span>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Close at DTE (&le;)</span>
                  <input
                    type="number"
                    min={0}
                    value={form.exit_dte}
                    onChange={(e) => setForm((f) => ({ ...f, exit_dte: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">0 = Off</span>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Force Close (ET)</span>
                  <input
                    type="text"
                    placeholder="15:45"
                    value={form.exit_time_et}
                    onChange={(e) => setForm((f) => ({ ...f, exit_time_et: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">
                    Blank = Off · 24h HH:MM
                  </span>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Exit Order Type</span>
                  <select
                    value={form.exit_order_type}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, exit_order_type: e.target.value as OrderType }))
                    }
                    className={inputClass}
                  >
                    <option value="limit">Limit</option>
                    <option value="market">Market</option>
                  </select>
                </label>
              </div>
            )}
          </div>

          {/* Intraday ORB Directional Filter (1m Bars) */}
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 space-y-3">
            <div>
              <span className="text-sm font-medium text-(--e-ink)">
                Opening Range Breakout (ORB) Filter
              </span>
              <p className="text-xs text-(--e-muted) mt-0.5">
                Gate entries using the opening range from 09:30 ET built from 1-minute underlying
                bars.
              </p>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Direction Gate</span>
                <select
                  value={form.orb_filter}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, orb_filter: e.target.value as ORBFilter }))
                  }
                  className={inputClass}
                >
                  <option value="">Off (No ORB Filter)</option>
                  <option value="breakout_up">Breakout Up (&gt; ORB High)</option>
                  <option value="breakout_down">Breakout Down (&lt; ORB Low)</option>
                  <option value="inside_range">Inside Range (ORB Low–High)</option>
                </select>
              </label>

              {form.orb_filter !== '' && (
                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">ORB Window (min)</span>
                  <input
                    type="number"
                    min={1}
                    max={390}
                    value={form.orb_window_min}
                    onChange={(e) => setForm((f) => ({ ...f, orb_window_min: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">
                    Minutes from 09:30 ET (e.g. 30 = 09:30–10:00)
                  </span>
                </label>
              )}
            </div>
          </div>

          {/* Schedule & Market Window (US Eastern) */}
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <span className="font-serif-editorial text-base text-(--e-ink)">
                  Schedule &amp; Market Window
                </span>
                <p className="text-xs text-(--e-muted) mt-0.5">
                  Runs in its own worker goroutine anchored to US Eastern (NYSE) trading hours.
                </p>
              </div>
              <div className="inline-flex rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) p-0.5 text-sm">
                {(
                  [
                    ['manual', 'Manual'],
                    ['interval', 'Interval'],
                    ['fixed_times', 'Fixed Times'],
                  ] as [ScheduleMode, string][]
                ).map(([mode, label]) => (
                  <button
                    key={mode}
                    type="button"
                    onClick={() => setForm((f) => ({ ...f, schedule_mode: mode }))}
                    className={`px-2.5 py-1 rounded-(--r-sm) font-medium transition-colors ${
                      form.schedule_mode === mode
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                        : 'text-(--e-muted) hover:text-(--e-ink)'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            {form.schedule_mode !== 'manual' && (
              <div className="space-y-3 pt-2 border-t border-(--e-hairline)">
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  {form.schedule_mode === 'interval' ? (
                    <label className="block text-sm">
                      <span className="text-(--e-secondary) font-medium">Interval (min)</span>
                      <input
                        type="number"
                        min={1}
                        max={390}
                        value={form.schedule_interval_min}
                        onChange={(e) =>
                          setForm((f) => ({ ...f, schedule_interval_min: e.target.value }))
                        }
                        className={`${inputClass} font-mono-num`}
                      />
                    </label>
                  ) : (
                    <label className="block text-sm sm:col-span-3">
                      <span className="text-(--e-secondary) font-medium">
                        Fixed Times (ET, comma-separated)
                      </span>
                      <input
                        type="text"
                        value={form.schedule_fixed_times_text}
                        onChange={(e) =>
                          setForm((f) => ({ ...f, schedule_fixed_times_text: e.target.value }))
                        }
                        placeholder="10:00, 14:30"
                        className={`${inputClass} font-mono-num`}
                      />
                    </label>
                  )}

                  <label className="block text-sm">
                    <span className="text-(--e-secondary) font-medium">Open Offset (min)</span>
                    <input
                      type="number"
                      min={0}
                      max={240}
                      value={form.market_open_offset_min}
                      onChange={(e) =>
                        setForm((f) => ({ ...f, market_open_offset_min: e.target.value }))
                      }
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>

                  <label className="block text-sm">
                    <span className="text-(--e-secondary) font-medium">Close Offset (min)</span>
                    <input
                      type="number"
                      min={0}
                      max={240}
                      value={form.market_close_offset_min}
                      onChange={(e) =>
                        setForm((f) => ({ ...f, market_close_offset_min: e.target.value }))
                      }
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>
                </div>

                {(() => {
                  const boundAcc =
                    (form.broker_account_id
                      ? brokerAccounts.find((a) => String(a.id) === form.broker_account_id)
                      : defaultAccount) ?? null
                  const delayMin = boundAcc ? boundAcc.quote_delay_min : boundAcc === null ? 15 : 0
                  const openOff = Math.max(0, Math.floor(Number(form.market_open_offset_min) || 0))
                  const closeOff = Math.max(
                    0,
                    Math.floor(Number(form.market_close_offset_min) || 0),
                  )
                  const fmtMin = (total: number) => {
                    const h = Math.floor(total / 60)
                    const m = total % 60
                    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`
                  }
                  const effStart = 9 * 60 + 30 + openOff
                  const effEnd = 16 * 60 - closeOff
                  const wallStart = effStart + delayMin
                  const wallEnd = effEnd + delayMin
                  return (
                    <p className="text-xs text-(--e-muted) font-mono-num">
                      Effective ET window: {fmtMin(effStart)}–{fmtMin(effEnd)}
                      {delayMin > 0
                        ? ` · ${delayMin}m quote delay → runs ${fmtMin(wallStart)}–${fmtMin(wallEnd)} ET wall time`
                        : ' · Real-time feed'}
                    </p>
                  )
                })()}
              </div>
            )}
          </div>

          {/* Flags */}
          <div className="space-y-2.5 pt-1">
            <label className="flex items-center gap-2.5 text-sm text-(--e-secondary) cursor-pointer">
              <input
                type="checkbox"
                checked={form.filter_by_bp}
                onChange={(e) => setForm((f) => ({ ...f, filter_by_bp: e.target.checked }))}
                className="accent-(--e-ink)"
              />
              <span>Filter by Buying Power (exclude unaffordable trades)</span>
            </label>

            {!isBacktest && (
              <label className="flex items-center gap-2.5 text-sm text-(--e-secondary) cursor-pointer">
                <input
                  type="checkbox"
                  checked={form.enabled}
                  onChange={(e) => setForm((f) => ({ ...f, enabled: e.target.checked }))}
                  className="accent-(--e-ink)"
                />
                <span>Strategy Enabled (include in Scan All &amp; scheduled scans)</span>
              </label>
            )}
          </div>

          {(validationError || errorMessage) && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
              {validationError || errorMessage}
            </div>
          )}

          {/* Footer */}
          <div className="pt-4 border-t border-(--e-hairline) flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={isSaving}
              className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {isSaving
                ? 'Saving...'
                : isBacktest
                  ? strategy
                    ? 'Update Strategy'
                    : 'Add to Backtest'
                  : strategy
                    ? 'Save Changes'
                    : 'Create Strategy'}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
