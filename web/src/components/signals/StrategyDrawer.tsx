import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import {
  api,
  type OrderDuration,
  type OrderType,
  type PricingMode,
  type Strategy,
  type StrategyPayload,
  type StrategyType,
  type WingMode,
} from '../../lib/api'
import { isSpreadStrategy, STRATEGY_META, STRATEGY_OPTIONS } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { INPUT_CLASS } from '../ui/Modal'

interface StrategyDrawerProps {
  open: boolean
  strategy: Strategy | null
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
  enabled: boolean
  auto_execute: boolean
  order_quantity: string
  max_open_positions: string
  max_orders_per_run: string
  order_type: OrderType
  order_duration: OrderDuration
}

function buildInitialState(strategy: Strategy | null): StrategyFormState {
  if (!strategy) {
    return {
      name: '',
      broker_account_id: '',
      structure: 'csp',
      symbolsText: 'SPY, QQQ, AAPL, MSFT',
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
      enabled: true,
      auto_execute: false,
      order_quantity: '1',
      max_open_positions: '1',
      max_orders_per_run: '1',
      order_type: 'limit',
      order_duration: 'day',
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
    enabled: strategy.enabled,
    auto_execute: Boolean(strategy.auto_execute),
    order_quantity: String(strategy.order_quantity || 1),
    max_open_positions: String(strategy.max_open_positions || 1),
    max_orders_per_run: String(strategy.max_orders_per_run || 1),
    order_type: strategy.order_type || 'limit',
    order_duration: strategy.order_duration || 'day',
  }
}

export function StrategyDrawer({
  open,
  strategy,
  isSaving,
  errorMessage,
  onClose,
  onSave,
}: StrategyDrawerProps) {
  const [form, setForm] = useState<StrategyFormState>(() => buildInitialState(strategy))
  const [validationError, setValidationError] = useState<string | null>(null)

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
    enabled: open,
  })
  const brokerAccounts = accountsQuery.data ?? []
  const defaultAccount = brokerAccounts.find((a) => a.is_default) ?? brokerAccounts[0]

  useEffect(() => {
    if (open) {
      setForm(buildInitialState(strategy))
      setValidationError(null)
    }
  }, [open, strategy])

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

    if (Number.isNaN(minDte) || Number.isNaN(maxDte) || minDte < 0 || maxDte < minDte) {
      setValidationError('DTE range is invalid (Max DTE must be >= Min DTE).')
      return
    }
    if (Number.isNaN(minDelta) || Number.isNaN(maxDelta) || maxDelta < minDelta) {
      setValidationError('Delta range is invalid (Max Delta must be >= Min Delta).')
      return
    }

    const parsedBrokerAccountId = form.broker_account_id ? Number(form.broker_account_id) : null

    const payload: StrategyPayload = {
      name: form.name.trim(),
      broker_account_id:
        parsedBrokerAccountId && Number.isFinite(parsedBrokerAccountId)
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
      enabled: form.enabled,
      auto_execute: form.auto_execute,
      order_quantity: orderQty,
      max_open_positions: maxOpenPos,
      max_orders_per_run: maxOrdersRun,
      order_type: form.order_type,
      order_duration: form.order_duration,
    }

    onSave(payload)
  }

  const inputClass = INPUT_CLASS

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/55">
      <div className="w-full max-w-xl bg-[var(--e-surface)] border-l border-[var(--e-hairline)] h-full flex flex-col">
        {/* Header */}
        <div className="px-6 py-4 border-b border-[var(--e-hairline)] flex items-center justify-between">
          <div>
            <h3 className="font-serif-editorial text-xl font-normal text-[var(--e-ink)]">
              {strategy ? 'Edit Strategy' : 'New Strategy'}
            </h3>
            <p className="text-xs text-[var(--e-muted)] mt-0.5">
              Define deterministic option chain filters and optional Tradier Sandbox auto-execution.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Form Body */}
        <form onSubmit={handleSubmit} className="flex-1 overflow-y-auto p-6 space-y-5">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-xs sm:col-span-2">
              <span className="text-[var(--e-secondary)] font-medium">Strategy Name</span>
              <input
                type="text"
                value={form.name}
                onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
                placeholder="e.g. Blue-Chip 30-45 DTE CSP"
                className={inputClass}
              />
            </label>

            <label className="block text-xs sm:col-span-2">
              <span className="text-[var(--e-secondary)] font-medium">Broker Account</span>
              <select
                value={form.broker_account_id}
                onChange={(e) =>
                  setForm((f) => ({ ...f, broker_account_id: e.target.value }))
                }
                className={inputClass}
              >
                <option value="">
                  {defaultAccount
                    ? `Default Account (${defaultAccount.name} · ${defaultAccount.env === 'production' ? 'Live' : 'Sandbox'})`
                    : 'Default Account (Not Configured)'}
                </option>
                {brokerAccounts.map((acc) => (
                  <option key={acc.id} value={String(acc.id)}>
                    {acc.name} ({acc.provider} · {acc.env === 'production' ? 'Live' : 'Sandbox'} · {acc.account_id})
                  </option>
                ))}
              </select>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Structure</span>
              <select
                value={form.structure}
                onChange={(e) =>
                  setForm((f) => ({ ...f, structure: e.target.value as StrategyType }))
                }
                className={inputClass}
              >
                {STRATEGY_OPTIONS.map((s) => (
                  <option key={s} value={s}>
                    {STRATEGY_META[s].label} ({STRATEGY_META[s].shortLabel})
                  </option>
                ))}
              </select>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Pricing Mode</span>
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
          </div>

          <label className="block text-xs">
            <span className="text-[var(--e-secondary)] font-medium">
              Symbols (comma-separated)
            </span>
            <input
              type="text"
              value={form.symbolsText}
              onChange={(e) => setForm((f) => ({ ...f, symbolsText: e.target.value }))}
              placeholder="SPY, QQQ, AAPL, MSFT"
              className={`${inputClass} font-mono-num`}
            />
          </label>

          {showAutoCC && (
            <label className="flex items-start gap-3 p-3 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] cursor-pointer">
              <input
                type="checkbox"
                checked={form.auto_cc_positions}
                onChange={(e) =>
                  setForm((f) => ({ ...f, auto_cc_positions: e.target.checked }))
                }
                className="mt-0.5 accent-[var(--e-ink)]"
              />
              <div>
                <span className="text-xs font-medium text-[var(--e-ink)]">
                  Auto-detect Covered Call positions
                </span>
                <p className="text-xs text-[var(--e-muted)] mt-0.5">
                  Automatically scan stocks where you hold 100+ shares in your Tradier account.
                </p>
              </div>
            </label>
          )}

          {/* DTE & Delta */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium text-[var(--e-secondary)]">
                Expiration &amp; Delta Bounds
              </span>
              <button
                type="button"
                onClick={() => setForm((f) => ({ ...f, min_dte: '0', max_dte: '0' }))}
                className="px-2 py-0.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-[11px] font-mono-num text-[var(--e-secondary)] hover:text-[var(--e-ink)] transition-colors"
                title="Set Min DTE = 0 and Max DTE = 0 for intraday 0DTE scanning"
              >
                Preset: 0DTE
              </button>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">Min DTE</span>
                <input
                  type="number"
                  min={0}
                  value={form.min_dte}
                  onChange={(e) => setForm((f) => ({ ...f, min_dte: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>

              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">Max DTE</span>
                <input
                  type="number"
                  min={0}
                  value={form.max_dte}
                  onChange={(e) => setForm((f) => ({ ...f, max_dte: e.target.value }))}
                  className={`${inputClass} font-mono-num`}
                />
              </label>

              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">Min Delta</span>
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

              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">Max Delta</span>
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
              <p className="text-xs text-[var(--e-caution)]">
                0DTE mode uses intraday time remaining until 16:00 ET close for Black-Scholes Greeks
                and 1-day effective DTE for annualized yield.
              </p>
            )}
          </div>

          {/* Return & Liquidity */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Min Annual Return (%)</span>
              <input
                type="number"
                step="0.5"
                min={0}
                value={form.min_annual_return_pct}
                onChange={(e) =>
                  setForm((f) => ({ ...f, min_annual_return_pct: e.target.value }))
                }
                className={`${inputClass} font-mono-num`}
              />
              <span className="text-xs text-[var(--e-muted)] mt-1 block">
                e.g. 12 = 12% annualized
              </span>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Min Open Interest</span>
              <input
                type="number"
                min={0}
                value={form.min_open_interest}
                onChange={(e) =>
                  setForm((f) => ({ ...f, min_open_interest: e.target.value }))
                }
                className={`${inputClass} font-mono-num`}
              />
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Max Spread (%)</span>
              <input
                type="number"
                step="0.5"
                min={0}
                value={form.max_spread_pct}
                onChange={(e) => setForm((f) => ({ ...f, max_spread_pct: e.target.value }))}
                className={`${inputClass} font-mono-num`}
              />
              <span className="text-xs text-[var(--e-muted)] mt-1 block">
                e.g. 15 = 15% of mid
              </span>
            </label>
          </div>

          {/* Wing Configuration for Spreads & Iron Condor */}
          {showWings && (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-4 space-y-3">
              <div className="flex items-center justify-between">
                <span className="font-serif-editorial text-sm text-[var(--e-ink)]">
                  Long Wing Configuration
                </span>
                <div className="inline-flex rounded-[var(--r-sm)] bg-[var(--e-surface)] border border-[var(--e-hairline)] p-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => setForm((f) => ({ ...f, wing_mode: 'width' }))}
                    className={`px-2.5 py-1 rounded-[var(--r-sm)] font-medium transition-colors ${
                      form.wing_mode === 'width'
                        ? 'bg-[var(--e-btn-bg)] text-[var(--e-btn-text)]'
                        : 'text-[var(--e-muted)] hover:text-[var(--e-ink)]'
                    }`}
                  >
                    Width ($)
                  </button>
                  <button
                    type="button"
                    onClick={() => setForm((f) => ({ ...f, wing_mode: 'delta' }))}
                    className={`px-2.5 py-1 rounded-[var(--r-sm)] font-medium transition-colors ${
                      form.wing_mode === 'delta'
                        ? 'bg-[var(--e-btn-bg)] text-[var(--e-btn-text)]'
                        : 'text-[var(--e-muted)] hover:text-[var(--e-ink)]'
                    }`}
                  >
                    Delta Range
                  </button>
                </div>
              </div>

              {form.wing_mode === 'width' ? (
                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Wing Width ($)</span>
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
                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">Long Min Delta</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={form.long_min_delta}
                      onChange={(e) =>
                        setForm((f) => ({ ...f, long_min_delta: e.target.value }))
                      }
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>
                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">Long Max Delta</span>
                    <input
                      type="number"
                      step="0.01"
                      min={0}
                      max={1}
                      value={form.long_max_delta}
                      onChange={(e) =>
                        setForm((f) => ({ ...f, long_max_delta: e.target.value }))
                      }
                      className={`${inputClass} font-mono-num`}
                    />
                  </label>
                </div>
              )}
            </div>
          )}

          {/* Auto-Execution (Tradier Sandbox) */}
          <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-4 space-y-3">
            <label className="flex items-start gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.auto_execute}
                onChange={(e) => setForm((f) => ({ ...f, auto_execute: e.target.checked }))}
                className="mt-0.5 accent-[var(--e-ink)]"
              />
              <div>
                <span className="text-xs font-medium text-[var(--e-ink)]">
                  Enable Auto-Execution on Sandbox
                </span>
                <p className="text-xs text-[var(--e-muted)] mt-0.5">
                  Automatically submit top-ranked signals as orders on Tradier Sandbox after each
                  scan. Blocked in production mode.
                </p>
              </div>
            </label>

            {form.auto_execute && (
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 pt-2 border-t border-[var(--e-hairline)]">
                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Contracts / Order</span>
                  <input
                    type="number"
                    min={1}
                    value={form.order_quantity}
                    onChange={(e) => setForm((f) => ({ ...f, order_quantity: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Max Open Positions</span>
                  <input
                    type="number"
                    min={1}
                    value={form.max_open_positions}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, max_open_positions: e.target.value }))
                    }
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Max Orders / Scan</span>
                  <input
                    type="number"
                    min={1}
                    value={form.max_orders_per_run}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, max_orders_per_run: e.target.value }))
                    }
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Order Type</span>
                  <select
                    value={form.order_type}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, order_type: e.target.value as OrderType }))
                    }
                    className={inputClass}
                  >
                    <option value="limit">Limit Credit</option>
                    <option value="market">Market</option>
                  </select>
                </label>

                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">Duration</span>
                  <select
                    value={form.order_duration}
                    onChange={(e) =>
                      setForm((f) => ({ ...f, order_duration: e.target.value as OrderDuration }))
                    }
                    className={inputClass}
                  >
                    <option value="day">Day</option>
                    <option value="gtc">GTC</option>
                  </select>
                </label>
              </div>
            )}
          </div>

          {/* Flags */}
          <div className="space-y-2.5 pt-1">
            <label className="flex items-center gap-2.5 text-xs text-[var(--e-secondary)] cursor-pointer">
              <input
                type="checkbox"
                checked={form.filter_by_bp}
                onChange={(e) => setForm((f) => ({ ...f, filter_by_bp: e.target.checked }))}
                className="accent-[var(--e-ink)]"
              />
              <span>Filter by Buying Power (exclude unaffordable trades)</span>
            </label>

            <label className="flex items-center gap-2.5 text-xs text-[var(--e-secondary)] cursor-pointer">
              <input
                type="checkbox"
                checked={form.enabled}
                onChange={(e) => setForm((f) => ({ ...f, enabled: e.target.checked }))}
                className="accent-[var(--e-ink)]"
              />
              <span>Strategy Enabled (include in Scan All &amp; scheduled scans)</span>
            </label>
          </div>

          {(validationError || errorMessage) && (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] px-3.5 py-2.5 text-xs text-[var(--e-loss)]">
              {validationError || errorMessage}
            </div>
          )}

          {/* Footer */}
          <div className="pt-4 border-t border-[var(--e-hairline)] flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-2 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] transition-colors"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={isSaving}
              className="px-4 py-2 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {isSaving ? 'Saving...' : strategy ? 'Save Changes' : 'Create Strategy'}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
