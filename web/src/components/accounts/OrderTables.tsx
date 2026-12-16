import { Loader2, XCircle } from 'lucide-react'
import type { BrokerAccount, BrokerAccountOrder, TradeOrder } from '../../lib/api'
import { formatLegsSummary, isCancelableOrderStatus, statusBadgeClass } from '../../lib/format'
import { formatTriggerSourceLabel } from '../../lib/glossary'
import { formatShortDateTime } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import { inferOrderCashflowTag, ORDER_STATUS_OPTIONS } from './accountUtils'

export interface OrderHistorySectionProps {
  orders: TradeOrder[]
  isLoading: boolean
  isError?: boolean
  error?: unknown
  onRetry?: () => void
  showAccountColumn: boolean
  accounts?: BrokerAccount[]
  statusFilter: string
  onStatusFilterChange: (status: string) => void
  onJumpToAccount?: (accountId: number) => void
  onCancelOrder: (order: TradeOrder) => void
  cancelingOrderId: number | null
}

export function OrderHistorySection({
  orders,
  isLoading,
  isError = false,
  error,
  onRetry,
  showAccountColumn,
  accounts,
  statusFilter,
  onStatusFilterChange,
  onJumpToAccount,
  onCancelOrder,
  cancelingOrderId,
}: OrderHistorySectionProps) {
  return (
    <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
      <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <h3 className="font-serif-editorial text-lg text-(--e-ink)">Orders</h3>
          <span className="text-xs font-mono-num text-(--e-muted)">
            {orders.length} order{orders.length === 1 ? '' : 's'}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {showAccountColumn && accounts && accounts.length > 0 && onJumpToAccount && (
            <select
              value=""
              onChange={(e) => {
                const val = Number(e.target.value)
                if (val > 0) onJumpToAccount(val)
              }}
              aria-label="Jump to account"
              className="px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) focus:outline-none focus:border-(--e-hairline-strong)"
            >
              <option value="">Jump to Account...</option>
              {accounts.map((acc) => (
                <option key={acc.id} value={acc.id}>
                  {acc.name} ({acc.env === 'production' ? 'Live' : 'Sandbox'})
                </option>
              ))}
            </select>
          )}

          <select
            value={statusFilter}
            onChange={(e) => onStatusFilterChange(e.target.value)}
            aria-label="Filter by status"
            className="px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          >
            {ORDER_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      <OrderTableBody
        orders={orders}
        isLoading={isLoading}
        isError={isError}
        error={error}
        onRetry={onRetry}
        showAccountColumn={showAccountColumn}
        onJumpToAccount={onJumpToAccount}
        onCancelOrder={onCancelOrder}
        cancelingOrderId={cancelingOrderId}
      />
    </div>
  )
}

export interface OrderTableBodyProps {
  orders: TradeOrder[]
  isLoading: boolean
  isError?: boolean
  error?: unknown
  onRetry?: () => void
  showAccountColumn: boolean
  onJumpToAccount?: (accountId: number) => void
  onCancelOrder: (order: TradeOrder) => void
  cancelingOrderId: number | null
}

export function OrderTableBody({
  orders,
  isLoading,
  isError = false,
  error,
  onRetry,
  showAccountColumn,
  onJumpToAccount,
  onCancelOrder,
  cancelingOrderId,
}: OrderTableBodyProps) {
  if (isLoading) {
    return <StatePanel kind="loading" compact message="Loading orders…" />
  }

  if (isError) {
    return (
      <div className="p-4">
        <StatePanel kind="error" title="Failed to load orders" error={error} onRetry={onRetry} />
      </div>
    )
  }

  if (orders.length === 0) {
    return (
      <div className="p-4">
        <StatePanel kind="empty" compact message="No orders match the current filter." />
      </div>
    )
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm text-left border-collapse">
        <thead>
          <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
            <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID</th>
            {showAccountColumn && <th className="px-3 py-2.5 font-medium">Account</th>}
            <th className="px-3 py-2.5 font-medium">Strategy</th>
            <th className="px-3 py-2.5 font-medium">Ticker / Legs</th>
            <th className="px-3 py-2.5 font-medium">Exp</th>
            <th className="px-3 py-2.5 font-medium text-right">Qty</th>
            <th className="px-3 py-2.5 font-medium text-right">Price / Fill</th>
            <th className="px-3 py-2.5 font-medium">
              <span className="inline-flex items-center gap-1">
                Trigger <InfoTip term="order_trigger" />
              </span>
            </th>
            <th className="px-3 py-2.5 font-medium">Status</th>
            <th className="pl-3 pr-4 py-2.5 font-medium text-right">Action</th>
          </tr>
        </thead>
        <tbody>
          {orders.map((ord) => {
            const isRowCanceling = cancelingOrderId === ord.id
            const cfTag = inferOrderCashflowTag(ord)
            const isMarket = ord.order_type?.toLowerCase() === 'market'
            return (
              <tr
                key={ord.id}
                className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
              >
                <td className="pl-4 pr-3 py-2.5 font-mono-num text-(--e-ink) whitespace-nowrap">
                  {ord.broker_order_id || '—'}
                </td>
                {showAccountColumn && (
                  <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                    {ord.broker_account_id != null && onJumpToAccount ? (
                      <button
                        type="button"
                        onClick={() => onJumpToAccount(ord.broker_account_id as number)}
                        className="hover:text-(--e-ink) hover:underline text-left"
                      >
                        {ord.broker_account_name || `Account #${ord.broker_account_id}`}
                      </button>
                    ) : (
                      ord.broker_account_name || '—'
                    )}
                  </td>
                )}
                <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                  {ord.strategy_name || 'Manual'}
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <span className="font-semibold text-(--e-ink)">{ord.symbol}</span>{' '}
                  {ord.order_intent === 'close' && (
                    <span className="inline-flex px-1.5 py-0.5 mr-1 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs uppercase text-(--e-caution)">
                      CLOSE
                    </span>
                  )}
                  <span className="font-mono-num text-(--e-muted)">
                    {formatLegsSummary(ord.legs)}
                  </span>
                </td>
                <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                  {ord.expiration || '—'}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                  {(ord.filled_quantity ?? 0) > 0 && (ord.filled_quantity ?? 0) < ord.quantity
                    ? `${ord.filled_quantity} / ${ord.quantity}`
                    : ord.quantity}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                  <span className="text-(--e-secondary)">
                    {isMarket ? 'Market' : `$${ord.limit_price.toFixed(2)} ${cfTag}`}
                  </span>
                  {ord.avg_fill_price > 0 && (
                    <span className="text-(--e-profit) ml-1.5">
                      / ${ord.avg_fill_price.toFixed(2)} {cfTag}
                    </span>
                  )}
                </td>
                <td className="px-3 py-2.5 text-(--e-muted) whitespace-nowrap">
                  {formatTriggerSourceLabel(ord.trigger_source)}
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <span
                    className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                      ord.status,
                    )}`}
                    title={ord.error_msg || undefined}
                  >
                    {ord.status}
                  </span>
                </td>
                <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                  {isCancelableOrderStatus(ord.status) && ord.broker_order_id ? (
                    <button
                      type="button"
                      onClick={() => onCancelOrder(ord)}
                      disabled={isRowCanceling}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors"
                    >
                      {isRowCanceling ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <XCircle className="w-3.5 h-3.5" />
                      )}
                      Cancel
                    </button>
                  ) : (
                    <span className="text-(--e-muted)">—</span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export interface BrokerOrdersTableProps {
  orders: BrokerAccountOrder[]
  isLoading: boolean
  error: string | null
  onRetry?: () => void
  cancelingBrokerOrderId: string | null
  onCancelBrokerOrder: (brokerOrderId: string) => void
}

export function BrokerOrdersTable({
  orders,
  isLoading,
  error,
  onRetry,
  cancelingBrokerOrderId,
  onCancelBrokerOrder,
}: BrokerOrdersTableProps) {
  if (isLoading) {
    return <StatePanel kind="loading" compact message="Fetching live orders from brokerage…" />
  }

  if (error) {
    return (
      <div className="p-4">
        <StatePanel
          kind="error"
          title="Unable to load live broker orders"
          message={error}
          onRetry={onRetry}
        />
      </div>
    )
  }

  if (orders.length === 0) {
    return (
      <div className="p-4">
        <StatePanel
          kind="empty"
          compact
          message="No recent broker orders returned by the brokerage for this account."
        />
      </div>
    )
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm text-left border-collapse">
        <thead>
          <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
            <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID / Time</th>
            <th className="px-3 py-2.5 font-medium">Source</th>
            <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
            <th className="px-3 py-2.5 font-medium">Type / TIF</th>
            <th className="px-3 py-2.5 font-medium text-right">Qty</th>
            <th className="px-3 py-2.5 font-medium text-right">Limit / Fill</th>
            <th className="px-3 py-2.5 font-medium">Status</th>
            <th className="pl-3 pr-4 py-2.5 font-medium text-right">Action</th>
          </tr>
        </thead>
        <tbody>
          {orders.map((ord) => {
            const isLinked = ord.local_order_id != null && ord.local_order_id > 0
            const cancelable = isCancelableOrderStatus(ord.status)
            const displaySymbol = ord.option_symbol || ord.symbol || 'Multi-Leg'
            const isMarket = ord.type?.toLowerCase() === 'market'
            return (
              <tr
                key={ord.id}
                className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors align-top"
              >
                <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                  <div
                    className="font-mono-num text-xs text-(--e-ink) max-w-[140px] truncate"
                    title={ord.id}
                  >
                    {ord.id}
                  </div>
                  <div className="font-mono-num text-xs text-(--e-muted)">
                    {formatShortDateTime(ord.create_date || ord.transaction_date)}
                  </div>
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  {isLinked ? (
                    <div className="space-y-0.5">
                      <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                        LazyOption #{ord.local_order_id}
                      </span>
                      {ord.local_strategy_name && (
                        <div className="text-xs text-(--e-secondary) truncate max-w-[160px]">
                          {ord.local_strategy_name}
                        </div>
                      )}
                    </div>
                  ) : (
                    <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                      External / Manual
                    </span>
                  )}
                </td>
                <td className="px-3 py-2.5">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="font-mono-num font-medium text-(--e-ink)">
                      {displaySymbol}
                    </span>
                    {ord.side && (
                      <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs uppercase text-(--e-secondary)">
                        {ord.side}
                      </span>
                    )}
                    {ord.class && (
                      <span className="text-xs font-mono-num uppercase text-(--e-muted)">
                        {ord.class}
                      </span>
                    )}
                  </div>
                  {ord.legs && ord.legs.length > 0 && (
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {ord.legs.map((leg, idx) => (
                        <span
                          key={leg.id || `${leg.symbol}-${idx}`}
                          className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)"
                        >
                          <span className="uppercase">{leg.side}</span>
                          <span>{leg.quantity}x</span>
                          <span className="text-(--e-ink)">{leg.symbol}</span>
                          {leg.avg_fill_price != null && leg.avg_fill_price > 0 && (
                            <span className="text-(--e-profit)">
                              @${leg.avg_fill_price.toFixed(2)}
                            </span>
                          )}
                        </span>
                      ))}
                    </div>
                  )}
                </td>
                <td className="px-3 py-2.5 font-mono-num text-xs uppercase text-(--e-secondary) whitespace-nowrap">
                  {ord.type || '—'}
                  {ord.duration ? ` · ${ord.duration}` : ''}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                  {ord.exec_quantity > 0 && ord.exec_quantity < ord.quantity
                    ? `${ord.exec_quantity} / ${ord.quantity}`
                    : ord.quantity}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                  <span className="text-(--e-secondary)">
                    {ord.price > 0 ? `$${ord.price.toFixed(2)}` : isMarket ? 'Market' : '—'}
                  </span>
                  {ord.avg_fill_price > 0 && (
                    <span className="text-(--e-profit) ml-1.5">
                      / ${ord.avg_fill_price.toFixed(2)}
                    </span>
                  )}
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <span
                    className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                      ord.status,
                    )}`}
                    title={ord.reason || undefined}
                  >
                    {ord.status}
                  </span>
                </td>
                <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                  {cancelable ? (
                    <button
                      type="button"
                      disabled={cancelingBrokerOrderId === ord.id}
                      onClick={() => onCancelBrokerOrder(ord.id)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors"
                    >
                      {cancelingBrokerOrderId === ord.id ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <XCircle className="w-3.5 h-3.5" />
                      )}
                      Cancel
                    </button>
                  ) : (
                    <span className="text-(--e-muted)">—</span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
