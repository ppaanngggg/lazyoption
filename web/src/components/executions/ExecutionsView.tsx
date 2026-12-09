import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, RefreshCw, XCircle } from 'lucide-react'
import { api, type TradeOrder } from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  statusBadgeClass,
  STRATEGY_META,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'

function isCancelableStatus(status: string): boolean {
  const s = status.toLowerCase()
  return s === 'open' || s === 'pending' || s === 'partially_filled'
}

export function ExecutionsView() {
  const queryClient = useQueryClient()
  const [selectedStrategyId, setSelectedStrategyId] = useState<number | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const perfQuery = useQuery({
    queryKey: queryKeys.strategyPerformance,
    queryFn: api.getStrategyPerformance,
  })

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(selectedStrategyId),
    queryFn: () => api.getOrders({ strategy_id: selectedStrategyId }),
  })

  const syncMutation = useMutation({
    mutationFn: api.syncOrders,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setBanner({ type: 'ok', text: 'Order statuses synced with Tradier.' })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to sync orders.' })
    },
  })

  const cancelMutation = useMutation({
    mutationFn: (id: number) => api.cancelOrder(id),
    onSuccess: (ord) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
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
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Strategy Executions
          </h2>
          <p className="text-xs text-(--e-secondary) mt-1">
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
          className="inline-flex items-center gap-2 px-3.5 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${syncMutation.isPending ? 'animate-spin' : ''}`} />
          Sync Tradier Orders
        </button>
      </div>

      {banner && (
        <div
          className={`rounded-(--r-sm) border px-4 py-2.5 text-xs flex items-center justify-between ${
            banner.type === 'ok'
              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
              : 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
          }`}
        >
          <span>{banner.text}</span>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="text-(--e-secondary) hover:text-(--e-ink) ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* 4-Column Architectural KPI Ledger */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-(--e-hairline) rounded-(--r-md) bg-(--e-surface)">
        <div className="p-4 border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Auto Strategies</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-(--e-ink)">
            {summary.autoCount}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">
            {perfList.length} total configured
          </p>
        </div>

        <div className="p-4 border-l border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Filled / Total Orders</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-(--e-ink)">
            {summary.filledCount} / {summary.totalCount}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">Sandbox executions</p>
        </div>

        <div className="p-4 border-t lg:border-t-0 lg:border-l border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Credit Collected</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-(--e-profit)">
            {formatCurrency(summary.totalCredit)}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">From filled orders</p>
        </div>

        <div className="p-4 border-t lg:border-t-0 border-l border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Collateral Deployed</p>
          <p className="font-mono-num text-xl font-semibold mt-1 text-(--e-ink)">
            {formatCurrency(summary.totalCollateral, 0)}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">Active &amp; filled margin</p>
        </div>
      </div>

      {/* Strategy Performance Table */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between">
          <div>
            <h3 className="font-serif-editorial text-base text-(--e-ink)">
              Strategy Performance
            </h3>
            <p className="text-xs text-(--e-muted) mt-0.5">
              Click a strategy row to filter the order history below.
            </p>
          </div>
          {selectedStrategyId !== null && (
            <button
              type="button"
              onClick={() => setSelectedStrategyId(null)}
              className="text-xs text-(--e-secondary) hover:text-(--e-ink) underline"
            >
              Show All Strategies
            </button>
          )}
        </div>

        {perfQuery.isLoading ? (
          <div className="p-8 text-center text-xs text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            Loading performance...
          </div>
        ) : perfList.length === 0 ? (
          <div className="p-8 text-center text-xs text-(--e-muted)">
            No strategies configured yet.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-(--e-muted)">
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
                      className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) transition-colors ${
                        active
                          ? 'bg-(--e-row-active) shadow-[inset_2px_0_0_var(--e-ink)]'
                          : 'hover:bg-(--e-row-active)'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-2.5 font-medium text-(--e-ink)">
                        {p.strategy_name}
                      </td>
                      <td className="px-3 py-2.5 text-(--e-secondary)">
                        {meta ? meta.shortLabel : p.structure}
                      </td>
                      <td className="px-3 py-2.5 font-mono-num">
                        {p.auto_execute ? (
                          <span className="text-(--e-profit)">ON</span>
                        ) : (
                          <span className="text-(--e-muted)">OFF</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                        {p.total_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                        {p.filled_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-caution)">
                        {p.open_orders}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                        {formatCurrency(p.credit_collected)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                        {formatCurrency(p.collateral_deployed, 0)}
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-ink)">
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
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between">
          <h3 className="font-serif-editorial text-base text-(--e-ink)">
            Order History
          </h3>
          <span className="text-xs font-mono-num text-(--e-muted)">
            {orders.length} order{orders.length === 1 ? '' : 's'}
          </span>
        </div>

        {ordersQuery.isLoading ? (
          <div className="p-8 text-center text-xs text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            Loading orders...
          </div>
        ) : orders.length === 0 ? (
          <div className="p-8 text-center text-xs text-(--e-muted)">
            No orders recorded yet. Enable Auto-Execution on a strategy or click Execute on Sandbox
            in a signal detail panel.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID</th>
                  <th className="px-3 py-2.5 font-medium">Account</th>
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
                    className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                  >
                    <td className="pl-4 pr-3 py-2.5 font-mono-num text-(--e-ink) whitespace-nowrap">
                      {ord.broker_order_id || '—'}
                    </td>
                    <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                      {ord.broker_account_name || '—'}
                    </td>
                    <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                      {ord.strategy_name || 'Manual'}
                    </td>
                    <td className="px-3 py-2.5 whitespace-nowrap">
                      <span className="font-semibold text-(--e-ink)">{ord.symbol}</span>{' '}
                      <span className="font-mono-num text-(--e-muted)">
                        {formatLegsSummary(ord.legs)}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                      {ord.expiration || '—'}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                      {ord.quantity}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                      <span className="text-(--e-secondary)">
                        ${ord.limit_price.toFixed(2)}
                      </span>
                      {ord.avg_fill_price > 0 && (
                        <span className="text-(--e-profit) ml-1.5">
                          / ${ord.avg_fill_price.toFixed(2)}
                        </span>
                      )}
                    </td>
                    <td className="px-3 py-2.5 capitalize text-(--e-muted)">
                      {ord.trigger_source}
                    </td>
                    <td className="px-3 py-2.5 whitespace-nowrap">
                      <span
                        className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-[11px] font-mono-num uppercase border ${statusBadgeClass(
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
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 transition-colors"
                        >
                          <XCircle className="w-3 h-3" />
                          Cancel
                        </button>
                      ) : (
                        <span className="text-(--e-muted)">—</span>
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
