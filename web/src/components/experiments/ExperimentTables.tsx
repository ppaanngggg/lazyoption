import { useMutation, useQueryClient } from '@tanstack/react-query'
import { BookmarkPlus, Check, ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import {
  api,
  type Experiment,
  type LedgerEvent,
  type Signal,
  type Strategy,
  type TradeOrder,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  STRATEGY_META,
  statusBadgeClass,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from '../signals/StrategyDrawer'
import { InfoTip } from '../ui/InfoTip'

function QueryErrorBanner({
  label,
  error,
  onRetry,
}: {
  label: string
  error: unknown
  onRetry?: () => void
}) {
  const message = error instanceof Error ? error.message : String(error)
  return (
    <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm text-(--e-loss)">
      <span className="min-w-0 break-words">
        Failed to load {label}: {message || 'Unknown error'}
      </span>
      {onRetry && (
        <button
          type="button"
          onClick={onRetry}
          className="shrink-0 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-xs font-medium text-(--e-loss) hover:bg-(--e-loss)/10 transition-colors"
        >
          Retry
        </button>
      )}
    </div>
  )
}

export function PaginationBar({
  total,
  limit,
  offset,
  hasMore,
  itemLabel = 'items',
  onOffsetChange,
}: {
  total: number
  limit: number
  offset: number
  hasMore: boolean
  itemLabel?: string
  onOffsetChange: (nextOffset: number) => void
}) {
  if (total <= limit && offset === 0) return null
  const pageSize = Math.max(1, limit)
  const currentPage = Math.floor(offset / pageSize) + 1
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const start = total === 0 ? 0 : offset + 1
  const end = Math.min(total, offset + pageSize)

  return (
    <div className="mt-4 pt-3 border-t border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
      <span className="font-mono-num text-xs text-(--e-muted)">
        Showing {start}–{end} of {total} {itemLabel}
      </span>
      <div className="inline-flex items-center gap-1.5">
        <button
          type="button"
          disabled={offset <= 0}
          onClick={() => onOffsetChange(Math.max(0, offset - pageSize))}
          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
        >
          <ChevronLeft className="w-3.5 h-3.5" />
          <span>Prev</span>
        </button>
        <span className="font-mono-num text-xs text-(--e-secondary) px-2">
          Page {currentPage} / {totalPages}
        </span>
        <button
          type="button"
          disabled={!hasMore}
          onClick={() => onOffsetChange(offset + pageSize)}
          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
        >
          <span>Next</span>
          <ChevronRight className="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  )
}

export function ExperimentOrdersTable({
  loading,
  error,
  onRetry,
  orders,
  total,
  limit,
  offset,
  hasMore,
  statusFilter,
  sortDir,
  onStatusFilterChange,
  onSortDirChange,
  onOffsetChange,
}: {
  loading: boolean
  error?: unknown
  onRetry?: () => void
  orders: TradeOrder[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
  statusFilter: string
  sortDir: 'asc' | 'desc'
  onStatusFilterChange: (status: string) => void
  onSortDirChange: (dir: 'asc' | 'desc') => void
  onOffsetChange: (offset: number) => void
}) {
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex flex-wrap items-center gap-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
          {(
            [
              ['all', 'All'],
              ['filled', 'Filled'],
              ['canceled', 'Canceled'],
              ['expired', 'Expired'],
              ['rejected', 'Rejected'],
            ] as [string, string][]
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => onStatusFilterChange(val)}
              className={`px-2.5 py-1 rounded-(--r-sm) text-xs transition-colors ${
                statusFilter === val
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="inline-flex items-center gap-2">
          <button
            type="button"
            onClick={() => onSortDirChange(sortDir === 'desc' ? 'asc' : 'desc')}
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
          >
            Time: {sortDir === 'desc' ? 'Newest ↓' : 'Oldest ↑'}
          </button>
        </div>
      </div>

      {loading ? (
        <div className="text-sm text-(--e-muted) py-4">Loading orders...</div>
      ) : error ? (
        <QueryErrorBanner label="orders" error={error} onRetry={onRetry} />
      ) : orders.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">No orders match this filter.</div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (UTC)</th>
                <th className="py-2 pr-3 font-medium">Strategy</th>
                <th className="py-2 pr-3 font-medium">Symbol / Legs</th>
                <th className="py-2 pr-3 font-medium">Exp</th>
                <th className="py-2 pr-3 font-medium text-right">Price / Fill</th>
                <th className="py-2 pr-3 font-medium text-right">Collateral</th>
                <th className="py-2 font-medium">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {orders.map((o) => (
                <tr key={o.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {o.created_at}
                  </td>
                  <td className="py-2 pr-3 text-(--e-ink)">{o.strategy_name || '—'}</td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {o.symbol} · {formatLegsSummary(o.legs)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">{o.expiration}</td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink) whitespace-nowrap">
                    {(() => {
                      const cfTag =
                        o.order_intent === 'close' || o.order_type?.toLowerCase() === 'debit'
                          ? 'DB'
                          : 'CR'
                      const isMarket = o.order_type?.toLowerCase() === 'market'
                      return (
                        <>
                          <span>
                            {isMarket ? 'Market' : `$${o.limit_price.toFixed(2)} ${cfTag}`}
                          </span>
                          {o.avg_fill_price > 0 && (
                            <span className="text-(--e-profit) ml-1.5">
                              / ${o.avg_fill_price.toFixed(2)} {cfTag}
                            </span>
                          )}
                        </>
                      )
                    })()}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
                    {formatCurrency(o.collateral)}
                  </td>
                  <td className="py-2">
                    <span
                      className={`inline-block px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                        o.status,
                      )}`}
                    >
                      {o.status}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={offset}
            hasMore={hasMore}
            itemLabel="orders"
            onOffsetChange={onOffsetChange}
          />
        </>
      )}
    </div>
  )
}

export function ExperimentSignalsTable({
  loading,
  error,
  onRetry,
  signals,
  total,
  limit,
  offset,
  hasMore,
  sortBy,
  sortDir,
  onSortByChange,
  onSortDirChange,
  onOffsetChange,
}: {
  loading: boolean
  error?: unknown
  onRetry?: () => void
  signals: Signal[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
  sortBy: 'time' | 'annual_return' | 'net_credit'
  sortDir: 'asc' | 'desc'
  onSortByChange: (sortBy: 'time' | 'annual_return' | 'net_credit') => void
  onSortDirChange: (dir: 'asc' | 'desc') => void
  onOffsetChange: (offset: number) => void
}) {
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex items-center gap-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
          {(
            [
              ['time', 'Time'],
              ['net_credit', 'Credit'],
              ['annual_return', 'Ann. Return'],
            ] as ['time' | 'annual_return' | 'net_credit', string][]
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => onSortByChange(val)}
              className={`px-2.5 py-1 rounded-(--r-sm) text-xs transition-colors ${
                sortBy === val
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              {label}
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={() => onSortDirChange(sortDir === 'desc' ? 'asc' : 'desc')}
          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          {sortDir === 'desc' ? 'Desc ↓' : 'Asc ↑'}
        </button>
      </div>

      {loading ? (
        <div className="text-sm text-(--e-muted) py-4">Loading signals...</div>
      ) : error ? (
        <QueryErrorBanner label="signals" error={error} onRetry={onRetry} />
      ) : signals.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">
          No signals generated in this experiment.
        </div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (UTC)</th>
                <th className="py-2 pr-3 font-medium">Symbol</th>
                <th className="py-2 pr-3 font-medium">Structure</th>
                <th className="py-2 pr-3 font-medium">Legs</th>
                <th className="py-2 pr-3 font-medium">Exp (DTE)</th>
                <th className="py-2 pr-3 font-medium text-right">Credit</th>
                <th className="py-2 font-medium text-right">Ann. Return</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {signals.map((sig) => (
                <tr key={sig.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {sig.created_at}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {sig.symbol}{' '}
                    <span className="text-(--e-muted)">@ ${sig.underlying_price.toFixed(2)}</span>
                  </td>
                  <td className="py-2 pr-3 text-(--e-secondary)">
                    {STRATEGY_META[sig.structure]?.label ?? sig.structure}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {formatLegsSummary(sig.legs)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">
                    {sig.expiration} ({sig.dte}d)
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
                    ${sig.net_credit.toFixed(2)}
                  </td>
                  <td className="py-2 font-mono-num text-right text-(--e-profit)">
                    {formatPct(sig.annual_return)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={offset}
            hasMore={hasMore}
            itemLabel="signals"
            onOffsetChange={onOffsetChange}
          />
        </>
      )}
    </div>
  )
}

function formatStrategySchedule(st: Strategy): string {
  if (st.schedule_mode === 'fixed_times' && st.schedule_fixed_times?.length > 0) {
    return `${st.schedule_fixed_times.join(', ')} ET`
  }
  if (st.schedule_mode === 'interval') {
    return `Every ${st.schedule_interval_min || 15}m`
  }
  return '10:00 ET (default)'
}

function formatStrategyWing(st: Strategy): string {
  if (st.structure === 'csp' || st.structure === 'cc') return 'Single-leg'
  if (st.wing_mode === 'delta') {
    return `Long Δ ${st.long_min_delta.toFixed(2)}–${st.long_max_delta.toFixed(2)}`
  }
  return `$${st.wing_width} wide`
}

function formatStrategyExits(st: Strategy): string {
  if (!st.exit_enabled) return 'Manual'
  const parts = [
    st.take_profit_pct > 0 ? `TP ${Math.round(st.take_profit_pct * 100)}%` : null,
    st.stop_loss_pct > 0 ? `SL ${Math.round(st.stop_loss_pct * 100)}%` : null,
    st.exit_dte > 0 ? `≤${st.exit_dte}d` : null,
    st.exit_minutes_before_close > 0 ? `-${st.exit_minutes_before_close}m close` : null,
  ].filter(Boolean)
  return parts.length > 0 ? parts.join(' · ') : 'Enabled (no thresholds)'
}

export function ExperimentConfigSnapshot({ exp }: { exp: Experiment }) {
  const queryClient = useQueryClient()
  const [savedKeys, setSavedKeys] = useState<Record<string, boolean>>({})
  const [inspectingKey, setInspectingKey] = useState<string | null>(null)

  const promoteMutation = useMutation({
    mutationFn: async ({ key, st }: { key: string; st: Strategy }) => {
      await api.createStrategy({
        name: st.name,
        broker_account_id: null,
        structure: st.structure,
        symbols: st.symbols,
        min_dte: st.min_dte,
        max_dte: st.max_dte,
        min_delta: st.min_delta,
        max_delta: st.max_delta,
        min_annual_return: st.min_annual_return,
        pricing_mode: st.pricing_mode,
        max_spread_pct: st.max_spread_pct,
        wing_mode: st.wing_mode,
        wing_width: st.wing_width,
        long_min_delta: st.long_min_delta,
        long_max_delta: st.long_max_delta,
        auto_cc_positions: st.auto_cc_positions,
        filter_by_bp: st.filter_by_bp,
        rank_by: st.rank_by,
        enabled: false,
        auto_execute: false,
        order_quantity: st.order_quantity,
        max_open_positions: st.max_open_positions,
        max_orders_per_run: st.max_orders_per_run,
        max_positions_per_symbol: st.max_positions_per_symbol,
        order_type: st.order_type,
        cancel_after_min: st.cancel_after_min,
        exit_enabled: st.exit_enabled,
        take_profit_pct: st.take_profit_pct,
        stop_loss_pct: st.stop_loss_pct,
        exit_dte: st.exit_dte,
        exit_minutes_before_close: st.exit_minutes_before_close,
        exit_order_type: st.exit_order_type,
        orb_filter: st.orb_filter,
        orb_window_min: st.orb_window_min,
        schedule_mode: st.schedule_mode,
        schedule_interval_min: st.schedule_interval_min,
        schedule_fixed_times: st.schedule_fixed_times,
      })
      return key
    },
    onSuccess: (key) => {
      setSavedKeys((prev) => ({ ...prev, [key]: true }))
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
  })

  const inspectingStrategy = inspectingKey
    ? (exp.strategies_snapshot.find(
        (st) => `${st.id}-${st.name}-${st.structure}` === inspectingKey,
      ) ?? null)
    : null

  return (
    <>
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <span className="text-sm font-medium text-(--e-ink)">
              Setup &amp; Frozen Strategies
            </span>
            <span className="font-mono-num text-xs text-(--e-muted)">
              ({exp.strategies_snapshot.length})
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono-num text-xs text-(--e-secondary)">
            <span className="inline-flex items-center gap-1">
              <span>Initial Cash</span>
              <strong className="text-(--e-ink) font-medium">
                {formatCurrency(exp.initial_cash)}
              </strong>
              <InfoTip term="initial_cash" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Commission</span>
              <strong className="text-(--e-ink) font-medium">${exp.commission.toFixed(2)}</strong>
              <InfoTip term="commission" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Slippage</span>
              <strong className="text-(--e-ink) font-medium">
                {(exp.slippage ?? 0).toFixed(2)}
              </strong>
              <InfoTip term="slippage" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Risk-Free Rate</span>
              <strong className="text-(--e-ink) font-medium">
                {(exp.risk_free_rate * 100).toFixed(2)}%
              </strong>
              <InfoTip term="risk_free_rate" />
            </span>
          </div>
        </div>

        <div className="divide-y divide-(--e-hairline)">
          {exp.strategies_snapshot.map((st) => {
            const rowKey = `${st.id}-${st.name}-${st.structure}`
            const saved = Boolean(savedKeys[rowKey])
            return (
              <div
                key={rowKey}
                className="px-4 py-3 flex flex-wrap items-center justify-between gap-3 hover:bg-(--e-row-active) transition-colors"
              >
                <button
                  type="button"
                  onClick={() => setInspectingKey(rowKey)}
                  className="flex-1 min-w-0 text-left space-y-1 cursor-pointer"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium text-(--e-ink)">{st.name}</span>
                    {st.id < 0 && (
                      <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-muted)">
                        Backtest-only
                      </span>
                    )}
                    <span className="font-mono-num text-xs uppercase text-(--e-secondary)">
                      {STRATEGY_META[st.structure]?.label ?? st.structure}
                    </span>
                    <span className="font-mono-num text-xs text-(--e-ink)">
                      {st.symbols.join(', ') || 'Auto CC'}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono-num text-xs text-(--e-muted)">
                    <span>
                      DTE {st.min_dte}–{st.max_dte}d
                    </span>
                    <span>
                      Δ {st.min_delta.toFixed(2)}–{st.max_delta.toFixed(2)}
                    </span>
                    <span>{formatStrategyWing(st)}</span>
                    <span>{formatStrategySchedule(st)}</span>
                    {st.orb_filter && <span>ORB {st.orb_filter}</span>}
                    <span>Exit: {formatStrategyExits(st)}</span>
                  </div>
                </button>

                <div className="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    disabled={saved || promoteMutation.isPending}
                    onClick={() => promoteMutation.mutate({ key: rowKey, st })}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs text-(--e-ink) disabled:opacity-60 transition-colors"
                    title="Save a copy to global Strategies (disabled & manual by default for safety)"
                  >
                    {saved ? (
                      <>
                        <Check className="w-3.5 h-3.5 text-(--e-profit)" />
                        <span>Saved</span>
                      </>
                    ) : (
                      <>
                        <BookmarkPlus className="w-3.5 h-3.5 text-(--e-secondary)" />
                        <span>Save to Strategies</span>
                      </>
                    )}
                  </button>

                  <button
                    type="button"
                    onClick={() => setInspectingKey(rowKey)}
                    className="inline-flex items-center gap-0.5 px-2 py-1.5 rounded-(--r-sm) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                  >
                    <span>Details</span>
                    <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>

        {exp.final_positions.length > 0 && (
          <div className="px-4 py-3 border-t border-(--e-hairline) bg-(--e-canvas) space-y-2">
            <div className="text-xs font-medium text-(--e-muted)">
              Ending Positions ({exp.final_positions.length})
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono-num text-xs">
              {exp.final_positions.map((pos) => (
                <div
                  key={pos.symbol}
                  className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) flex items-center justify-between"
                >
                  <span className="text-(--e-ink)">{pos.symbol}</span>
                  <span className="text-(--e-secondary)">
                    Qty {pos.quantity} · Basis {formatCurrency(pos.cost_basis)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

      <StrategyDrawer
        open={Boolean(inspectingStrategy && inspectingKey)}
        strategy={inspectingStrategy}
        mode="backtest"
        readOnly
        onClose={() => setInspectingKey(null)}
        footerLeft={
          inspectingStrategy && inspectingKey ? (
            <button
              type="button"
              disabled={Boolean(savedKeys[inspectingKey]) || promoteMutation.isPending}
              onClick={() => promoteMutation.mutate({ key: inspectingKey, st: inspectingStrategy })}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) disabled:opacity-60 transition-colors"
            >
              {savedKeys[inspectingKey] ? (
                <>
                  <Check className="w-4 h-4 text-(--e-profit)" />
                  <span>Saved to Strategies</span>
                </>
              ) : (
                <>
                  <BookmarkPlus className="w-4 h-4 text-(--e-secondary)" />
                  <span>Save to Strategies</span>
                </>
              )}
            </button>
          ) : null
        }
      />
    </>
  )
}

export function ExperimentLedgerTable({
  loading,
  error,
  onRetry,
  events,
  total,
  limit,
  offset,
  hasMore,
  eventTypeFilter,
  sortDir,
  onEventTypeFilterChange,
  onSortDirChange,
  onOffsetChange,
}: {
  loading: boolean
  error?: unknown
  onRetry?: () => void
  events: LedgerEvent[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
  eventTypeFilter: string
  sortDir: 'asc' | 'desc'
  onEventTypeFilterChange: (eventType: string) => void
  onSortDirChange: (dir: 'asc' | 'desc') => void
  onOffsetChange: (offset: number) => void
}) {
  const eventPill = (eventType: string) => {
    switch (eventType) {
      case 'expire_otm':
        return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
      case 'assign_put':
      case 'assign_call':
      case 'spread_settle':
        return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
      default:
        return 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
    }
  }

  const formatSignedCurrency = (val: number) => {
    if (Math.abs(val) < 0.005) return '—'
    return `${val > 0 ? '+' : '-'}${formatCurrency(Math.abs(val))}`
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="inline-flex flex-wrap items-center gap-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
          {(
            [
              ['all', 'All'],
              ['fill', 'Fill'],
              ['spread_settle', 'Spread Settle'],
              ['expire_otm', 'Expire OTM'],
              ['assign_put', 'Assign Put'],
              ['assign_call', 'Assign Call'],
            ] as [string, string][]
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => onEventTypeFilterChange(val)}
              className={`px-2.5 py-1 rounded-(--r-sm) text-xs transition-colors ${
                eventTypeFilter === val
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <button
          type="button"
          onClick={() => onSortDirChange(sortDir === 'desc' ? 'asc' : 'desc')}
          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          Time: {sortDir === 'desc' ? 'Newest ↓' : 'Oldest ↑'}
        </button>
      </div>

      {loading ? (
        <div className="text-sm text-(--e-muted) py-4">Loading ledger...</div>
      ) : error ? (
        <QueryErrorBanner label="ledger" error={error} onRetry={onRetry} />
      ) : events.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">
          No settlement or cashflow events match this filter.
        </div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (UTC)</th>
                <th className="py-2 pr-3 font-medium">Event</th>
                <th className="py-2 pr-3 font-medium">Contract</th>
                <th className="py-2 pr-3 font-medium text-right">Spot</th>
                <th className="py-2 pr-3 font-medium text-right">Cash Δ</th>
                <th className="py-2 pr-3 font-medium text-right">Realized P&amp;L Δ</th>
                <th className="py-2 pr-3 font-medium text-right">Cash After</th>
                <th className="py-2 font-medium">Note</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {events.map((ev) => (
                <tr key={ev.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {ev.timestamp}
                  </td>
                  <td className="py-2.5 pr-3">
                    <span
                      className={`inline-block px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${eventPill(
                        ev.event_type,
                      )}`}
                    >
                      {ev.event_type}
                    </span>
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink) whitespace-nowrap">
                    {ev.contract_symbol || ev.symbol}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
                    {ev.underlying_price > 0 ? `$${ev.underlying_price.toFixed(2)}` : '—'}
                  </td>
                  <td
                    className={`py-2 pr-3 font-mono-num text-right ${
                      ev.cash_delta > 0
                        ? 'text-(--e-profit)'
                        : ev.cash_delta < 0
                          ? 'text-(--e-loss)'
                          : 'text-(--e-muted)'
                    }`}
                  >
                    {formatSignedCurrency(ev.cash_delta)}
                  </td>
                  <td
                    className={`py-2 pr-3 font-mono-num text-right ${
                      ev.realized_pl_delta > 0
                        ? 'text-(--e-profit)'
                        : ev.realized_pl_delta < 0
                          ? 'text-(--e-loss)'
                          : 'text-(--e-muted)'
                    }`}
                  >
                    {formatSignedCurrency(ev.realized_pl_delta)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
                    {formatCurrency(ev.cash_after)}
                  </td>
                  <td className="py-2.5 text-xs text-(--e-secondary)">{ev.note}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={offset}
            hasMore={hasMore}
            itemLabel="events"
            onOffsetChange={onOffsetChange}
          />
        </>
      )}
    </div>
  )
}
