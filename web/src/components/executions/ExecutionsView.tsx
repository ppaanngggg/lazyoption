import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, RefreshCw, XCircle } from 'lucide-react'
import { api, type SignalLeg, type TradeOrder } from '../../lib/api'
import { formatCurrency, formatPct, STRATEGY_META } from '../signals/constants'

function formatLegsSummary(legs: SignalLeg[]): string {
  if (!legs || legs.length === 0) return '—'
  return legs
    .map((leg) => {
      const action = leg.action === 'sell' ? 'Sell' : 'Buy'
      const typeChar = leg.option_type === 'put' ? 'P' : 'C'
      const strikeStr = Number.isInteger(leg.strike) ? String(leg.strike) : leg.strike.toFixed(1)
      return `${action} ${strikeStr}${typeChar}`
    })
    .join(' / ')
}

function statusBadgeClass(status: string): string {
  const s = status.toLowerCase()
  if (s === 'filled') {
    return 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
  }
  if (s === 'open' || s === 'pending' || s === 'partially_filled') {
    return 'border-[var(--e-caution)]/35 bg-[var(--e-caution-fill)] text-[var(--e-caution)]'
  }
  if (s === 'rejected' || s === 'error') {
    return 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
  }
  return 'border-[var(--e-hairline)] bg-[var(--e-subtle)] text-[var(--e-muted)]'
}

function isCancelableStatus(status: string): boolean {
  const s = status.toLowerCase()
  return s === 'open' || s === 'pending' || s === 'partially_filled'
}

export function ExecutionsView() {
  const queryClient = useQueryClient()
  const [selectedStrategyId, setSelectedStrategyId] = useState<number | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const perfQuery = useQuery({
    queryKey: ['strategy-performance'],
    queryFn: api.getStrategyPerformance,
  })

  const ordersQuery = useQuery({
    queryKey: ['orders', selectedStrategyId],
    queryFn: () => api.getOrders({ strategy_id: selectedStrategyId }),
  })

  const syncMutation = useMutation({
    mutationFn: api.syncOrders,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['orders'] })
      queryClient.invalidateQueries({ queryKey: ['strategy-performance'] })
      setBanner({ type: 'ok', text: 'Order statuses synced with Tradier.' })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to sync orders.' })
    },
  })

  const cancelMutation = useMutation({
    mutationFn: (id: number) => api.cancelOrder(id),
    onSuccess: (ord) => {
      queryClient.invalidateQueries({ queryKey: ['orders'] })
      queryClient.invalidateQueries({ queryKey: ['strategy-performance'] })
      setBanner({
        type: 'ok',
        text: `Order #${ord.broker_order_id} canceled.`,
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to cancel order.' })
    },
  })

  const perfList = perfQuery.data ?? []
  const orders = ordersQuery.data ?? []

  const summary = useMemo(() => {
    let autoCount = 0
    let filledCount = 0
    let totalCount = 0
    let totalCredit = 0
    let totalCollateral = 0
    for (const p of perfList) {
      if (p.auto_execute) autoCount++
      filledCount += p.filled_orders
      totalCount += p.total_orders
      totalCredit += p.credit_collected
      totalCollateral += p.collateral_deployed
    }
    return { autoCount, filledCount, totalCount, totalCredit, totalCollateral }
  }, [perfList])

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-[var(--e-ink)]">
            Strategy Executions
          </h2>
          <p className="text-xs text-[var(--e-secondary)] mt-1">
            Automated &amp; manual Tradier Sandbox order history and per-strategy performance.
          </p>
        </div>

        <button
          type="button"
          onClick={() => {
            setBanner(null)
            syncMutation.mutate()
          }}
          disabled={syncMutation.isPending}
          className="inline-flex items-center gap-2 px-3.5 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${syncMutation.isPending ? 'animate-spin' : ''}`} />
          Sync Tradier Orders
        </button>
      </div>

      {banner && (
        <div
          className={`rounded-[var(--r-sm)] border px-4 py-2.5 text-xs flex items-center justify-between ${
            banner.type === 'ok'
              ? 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
              : 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
          }`}
        >
          <span>{banner.text}</span>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="text-[var(--e-secondary)] hover:text-[var(--e-ink)] ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* 4-Column Architectural KPI Ledger */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-surface)]">
        <div className="p-4 border-[var(--e-hairline)]">
          <p className="text-xs font-medium text-[var(--e-muted)]">Auto Strategies</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-[var(--e-ink)]">
            {summary.autoCount}
          </p>
          <p className="text-xs text-[var(--e-secondary)] mt-0.5">
            {perfList.length} total configured
          </p>
        </div>

        <div className="p-4 border-l border-[var(--e-hairline)]">
          <p className="text-xs font-medium text-[var(--e-muted)]">Filled / Total Orders</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-[var(--e-ink)]">
            {summary.filledCount} / {summary.totalCount}
          </p>
          <p className="text-xs text-[var(--e-secondary)] mt-0.5">Sandbox executions</p>
        </div>

        <div className="p-4 border-t lg:border-t-0 lg:border-l border-[var(--e-hairline)]">
          <p className="text-xs font-medium text-[var(--e-muted)]">Credit Collected</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-[var(--e-profit)]">
            {formatCurrency(summary.totalCredit)}
          </p>
          <p className="text-xs text-[var(--e-secondary)] mt-0.5">From filled orders</p>
        </div>

        <div className="p-4 border-t lg:border-t-0 border-l border-[var(--e-hairline)]">
          <p className="text-xs font-medium text-[var(--e-muted)]">Collateral Deployed</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-[var(--e-ink)]">
            {formatCurrency(summary.totalCollateral, 0)}
          </p>
          <p className="text-xs text-[var(--e-secondary)] mt-0.5">Active &amp; filled margin</p>
        </div>
      </div>

      {/* Strategy Performance Table */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
        <div className="px-4 py-3 border-b border-[var(--e-hairline)] flex items-center justify-between">
          <div>
            <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
              Strategy Performance
            </h3>
            <p className="text-xs text-[var(--e-muted)] mt-0.5">
              Click a strategy row to filter the order history below.
            </p>
          </div>
          {selectedStrategyId !== null && (
            <button
              type="button"
              onClick={() => setSelectedStrategyId(null)}
              className="text-xs text-[var(--e-secondary)] hover:text-[var(--e-ink)] underline"
            >
              Show All Strategies
            </button>
          )}
        </div>

        {perfQuery.isLoading ? (
          <div className="p-8 text-center text-xs text-[var(--e-muted)] flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            Loading performance...
          </div>
        ) : perfList.length === 0 ? (
          <div className="p-8 text-center text-xs text-[var(--e-muted)]">
            No strategies configured yet.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left border-collapse">
              <thead>
                <tr className="border-b border-[var(--e-hairline)] text-[var(--e-muted)]">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Structure</th>
                  <th className="px-3 py-2.5 font-medium">Auto</th>
                  <th className="px-3 py-2.5 font-medium text-right">Orders</th>
                  <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                  <th className="px-3 py-2.5 font-medium text-right">Open</th>
                  <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                  <th className="px-3 py-2.5 font-medium text-right">Collateral</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Est. ROC</th>
                </tr>
              </thead>
              <tbody>
                {perfList.map((p) => {
                  const active = selectedStrategyId === p.strategy_id
                  const meta = STRATEGY_META[p.structure]
                  return (
                    <tr
                      key={p.strategy_id}
                      onClick={() =>
                        setSelectedStrategyId(active ? null : p.strategy_id)
                      }
                      className={`cursor-pointer border-b last:border-b-0 border-[var(--e-hairline)] transition-colors ${
                        active
                          ? 'bg-[var(--e-row-active)] shadow-[inset_2px_0_0_var(--e-ink)]'
                          : 'hover:bg-[var(--e-row-active)]'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-2.5 font-medium text-[var(--e-ink)]">
                        {p.strategy_name}
                      </td>
                      <td className="px-3 py-2.5 text-[var(--e-secondary)]">
                        {meta ? meta.shortLabel : p.structure}
                      </td>
                      <td className="px-3 py-2.5 font-mono-num">
                        {p.auto_execute ? (
                          <span className="text-[var(--e-profit)]">ON</span>
                        ) : (
                          <span className="text-[var(--e-muted)]">OFF</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-ink)]">
                        {p.total_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-profit)]">
                        {p.filled_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-caution)]">
                        {p.open_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-profit)]">
                        {formatCurrency(p.credit_collected)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-secondary)]">
                        {formatCurrency(p.collateral_deployed, 0)}
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-[var(--e-ink)]">
                        {formatPct(p.estimated_roc)}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Order History Table */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
        <div className="px-4 py-3 border-b border-[var(--e-hairline)] flex items-center justify-between">
          <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
            Order History
          </h3>
          <span className="text-xs font-mono-num text-[var(--e-muted)]">
            {orders.length} order{orders.length === 1 ? '' : 's'}
          </span>
        </div>

        {ordersQuery.isLoading ? (
          <div className="p-8 text-center text-xs text-[var(--e-muted)] flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            Loading orders...
          </div>
        ) : orders.length === 0 ? (
          <div className="p-8 text-center text-xs text-[var(--e-muted)]">
            No orders recorded yet. Enable Auto-Execution on a strategy or click Execute on Sandbox
            in a signal detail panel.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left border-collapse">
              <thead>
                <tr className="border-b border-[var(--e-hairline)] text-[var(--e-muted)]">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID</th>
                  <th className="px-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Ticker / Legs</th>
                  <th className="px-3 py-2.5 font-medium">Exp</th>
                  <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                  <th className="px-3 py-2.5 font-medium text-right">Limit / Fill</th>
                  <th className="px-3 py-2.5 font-medium">Source</th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Action</th>
                </tr>
              </thead>
              <tbody>
                {orders.map((ord: TradeOrder) => (
                  <tr
                    key={ord.id}
                    className="border-b last:border-b-0 border-[var(--e-hairline)] hover:bg-[var(--e-row-active)] transition-colors"
                  >
                    <td className="pl-4 pr-3 py-2.5 font-mono-num text-[var(--e-ink)] whitespace-nowrap">
                      {ord.broker_order_id || '—'}
                    </td>
                    <td className="px-3 py-2.5 text-[var(--e-secondary)] whitespace-nowrap">
                      {ord.strategy_name || 'Manual'}
                    </td>
                    <td className="px-3 py-2.5 whitespace-nowrap">
                      <span className="font-semibold text-[var(--e-ink)]">{ord.symbol}</span>{' '}
                      <span className="font-mono-num text-[var(--e-muted)]">
                        {formatLegsSummary(ord.legs)}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 font-mono-num text-[var(--e-secondary)] whitespace-nowrap">
                      {ord.expiration || '—'}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-ink)]">
                      {ord.quantity}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                      <span className="text-[var(--e-secondary)]">
                        ${ord.limit_price.toFixed(2)}
                      </span>
                      {ord.avg_fill_price > 0 && (
                        <span className="text-[var(--e-profit)] ml-1.5">
                          / ${ord.avg_fill_price.toFixed(2)}
                        </span>
                      )}
                    </td>
                    <td className="px-3 py-2.5 capitalize text-[var(--e-muted)]">
                      {ord.trigger_source}
                    </td>
                    <td className="px-3 py-2.5 whitespace-nowrap">
                      <span
                        className={`inline-flex px-2 py-0.5 rounded-[var(--r-sm)] text-[11px] font-mono-num uppercase border ${statusBadgeClass(
                          ord.status,
                        )}`}
                        title={ord.error_msg || undefined}
                      >
                        {ord.status}
                      </span>
                    </td>
                    <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                      {isCancelableStatus(ord.status) && ord.broker_order_id ? (
                        <button
                          type="button"
                          onClick={() => cancelMutation.mutate(ord.id)}
                          disabled={cancelMutation.isPending}
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] text-[var(--e-secondary)] hover:text-[var(--e-loss)] hover:border-[var(--e-loss)]/40 transition-colors"
                        >
                          <XCircle className="w-3 h-3" />
                          Cancel
                        </button>
                      ) : (
                        <span className="text-[var(--e-muted)]">—</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
