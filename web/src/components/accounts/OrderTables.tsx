import { AlertTriangle, ChevronDown, ChevronRight, Loader2, XCircle } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { Link } from 'react-router'
import type { BrokerAccount, BrokerAccountOrder, TradeOrder } from '../../lib/api'
import {
  formatCurrency,
  formatETDateTimeSeconds,
  formatETShortDateTime,
  formatLegsSummary,
  formatShortId,
  formatSignedOptionPrice,
  humanizeEnum,
  isCancelableOrderStatus,
  parseOCCSymbol,
  statusBadgeClass,
} from '../../lib/format'
import { formatTriggerSourceLabel } from '../../lib/glossary'
import { CopyButton } from '../ui/CopyButton'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import { inferOrderCashflowTag, ORDER_STATUS_OPTIONS } from './accountUtils'

export interface OrderHistorySectionProps {
  orders: TradeOrder[]
  allOrders?: TradeOrder[]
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
  allOrders,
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
        allOrders={allOrders ?? orders}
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
  allOrders?: TradeOrder[]
  isLoading: boolean
  isError?: boolean
  error?: unknown
  onRetry?: () => void
  showAccountColumn: boolean
  onJumpToAccount?: (accountId: number) => void
  onCancelOrder: (order: TradeOrder) => void
  cancelingOrderId: number | null
}

function OrderAuditDetail({
  ord,
  relatedOrders,
}: {
  ord: TradeOrder
  relatedOrders: TradeOrder[]
}) {
  const cfTag = inferOrderCashflowTag(ord)
  const isMarket = ord.order_type?.toLowerCase() === 'market'
  const initLimit = ord.initial_limit_price ?? 0
  const hasSlippage =
    ord.avg_fill_price > 0 && initLimit > 0 && Math.abs(ord.avg_fill_price - initLimit) > 1e-6
  // For credit orders, higher fill than limit is favorable (+); for debit orders, lower fill is favorable (+).
  const slippage = hasSlippage
    ? cfTag === 'CR'
      ? ord.avg_fill_price - initLimit
      : initLimit - ord.avg_fill_price
    : 0

  return (
    <div className="space-y-3 text-xs">
      {/* Error / Cancel reason callout */}
      {ord.error_msg && (
        <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-(--e-loss) flex items-start gap-2">
          <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
          <span className="font-mono-num break-words">{ord.error_msg}</span>
        </div>
      )}

      {/* IDs & Timestamps */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-2.5">
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-2.5 space-y-1.5 font-mono-num">
          <p className="font-sans text-(--e-muted) font-medium">Identifiers</p>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Local ID</span>
            <span className="text-(--e-ink)">#{ord.id}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Broker ID</span>
            <span className="inline-flex items-center gap-1 text-(--e-ink) min-w-0">
              <span className="truncate max-w-[170px]" title={ord.broker_order_id}>
                {ord.broker_order_id || '—'}
              </span>
              {ord.broker_order_id && (
                <CopyButton value={ord.broker_order_id} title="Copy broker order ID" />
              )}
            </span>
          </div>
          {ord.client_tag && (
            <div className="flex items-center justify-between gap-2">
              <span className="text-(--e-muted)">Client Tag</span>
              <span className="text-(--e-secondary) truncate max-w-[170px]" title={ord.client_tag}>
                {ord.client_tag}
              </span>
            </div>
          )}
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Links</span>
            <span className="text-(--e-secondary)">
              {ord.run_id != null ? `Run #${ord.run_id}` : 'Run —'} ·{' '}
              {ord.signal_id != null ? `Sig #${ord.signal_id}` : 'Sig —'} ·{' '}
              {ord.trade_group_id != null ? `Lot #${ord.trade_group_id}` : 'Lot —'}
            </span>
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-2.5 space-y-1.5 font-mono-num">
          <p className="font-sans text-(--e-muted) font-medium">Lifecycle (US Eastern)</p>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Created</span>
            <span className="text-(--e-ink)">{formatETDateTimeSeconds(ord.created_at)}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Filled</span>
            <span className={ord.filled_at ? 'text-(--e-profit)' : 'text-(--e-muted)'}>
              {ord.filled_at ? formatETDateTimeSeconds(ord.filled_at) : '—'}
            </span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Updated</span>
            <span className="text-(--e-secondary)">{formatETDateTimeSeconds(ord.updated_at)}</span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Intent / Mode</span>
            <span className="text-(--e-secondary)">
              {humanizeEnum(ord.order_intent || 'open')} · {humanizeEnum(ord.mode || '—')}
            </span>
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-2.5 space-y-1.5 font-mono-num">
          <p className="font-sans text-(--e-muted) font-medium">Execution &amp; Risk Audit</p>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Type / TIF</span>
            <span className="text-(--e-ink) uppercase">
              {ord.order_type || '—'} · {ord.duration || 'day'}
            </span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Init / Curr Limit</span>
            <span className="text-(--e-secondary)">
              {isMarket
                ? 'Market'
                : `${initLimit > 0 ? `$${initLimit.toFixed(2)}` : '—'} / $${ord.limit_price.toFixed(2)} ${cfTag}`}
            </span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Avg Fill / Slip</span>
            <span className="text-(--e-ink)">
              {ord.avg_fill_price > 0 ? `$${ord.avg_fill_price.toFixed(2)} ${cfTag}` : '—'}
              {hasSlippage && (
                <span
                  className={`ml-1.5 ${slippage >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'}`}
                >
                  ({formatSignedOptionPrice(slippage)})
                </span>
              )}
            </span>
          </div>
          <div className="flex items-center justify-between gap-2">
            <span className="text-(--e-muted)">Risk / Chases</span>
            <span className="text-(--e-secondary)">
              Col {formatCurrency(ord.collateral, 0)} · MaxLoss {formatCurrency(ord.max_loss, 0)} ·{' '}
              {ord.chase_count ?? 0} chases
            </span>
          </div>
        </div>
      </div>

      {/* Related orders on same signal (e.g. canceled limit -> TTL fallback market) */}
      {relatedOrders.length > 0 && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-3 py-2 space-y-1.5">
          <p className="text-(--e-muted) font-medium">Related Orders on Signal #{ord.signal_id}</p>
          <div className="flex flex-wrap gap-2">
            {relatedOrders.map((rel) => (
              <span
                key={rel.id}
                className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs"
              >
                <span className="text-(--e-ink)">#{rel.id}</span>
                <span className="text-(--e-secondary)">
                  {formatTriggerSourceLabel(rel.trigger_source)}
                </span>
                <span
                  className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border uppercase ${statusBadgeClass(
                    rel.status,
                  )}`}
                >
                  {rel.status}
                </span>
                <span className="text-(--e-muted)">{formatETShortDateTime(rel.created_at)}</span>
              </span>
            ))}
          </div>
        </div>
      )}

      {/* Order legs */}
      {ord.legs && ord.legs.length > 0 && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
          <table className="w-full text-xs text-left border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                <th className="px-3 py-1.5 font-medium">OCC Contract</th>
                <th className="px-3 py-1.5 font-medium">Side</th>
                <th className="px-3 py-1.5 font-medium text-right">Strike</th>
                <th className="px-3 py-1.5 font-medium text-right">Bid / Ask / Mid</th>
                <th className="px-3 py-1.5 font-medium text-right">Delta</th>
              </tr>
            </thead>
            <tbody>
              {ord.legs.map((leg, idx) => (
                <tr
                  key={`${ord.id}-leg-${leg.contract_symbol || idx}`}
                  className="border-b last:border-b-0 border-(--e-hairline) font-mono-num"
                >
                  <td className="px-3 py-1.5 text-(--e-ink)">{leg.contract_symbol || '—'}</td>
                  <td className="px-3 py-1.5 uppercase text-(--e-secondary)">
                    {leg.action} {leg.quantity}x
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-ink)">
                    ${leg.strike.toFixed(2)} {leg.option_type === 'put' ? 'P' : 'C'}
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-muted)">
                    {leg.bid.toFixed(2)} / {leg.ask.toFixed(2)} /{' '}
                    <span className="text-(--e-ink)">{leg.mid.toFixed(2)}</span>
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-secondary)">
                    {leg.delta.toFixed(2)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

export function OrderTableBody({
  orders,
  allOrders,
  isLoading,
  isError = false,
  error,
  onRetry,
  showAccountColumn,
  onJumpToAccount,
  onCancelOrder,
  cancelingOrderId,
}: OrderTableBodyProps) {
  const [expandedOrderId, setExpandedOrderId] = useState<number | null>(null)

  const relatedBySignalId = useMemo(() => {
    const map = new Map<number, TradeOrder[]>()
    const source = allOrders ?? orders
    for (const o of source) {
      if (o.signal_id == null) continue
      const list = map.get(o.signal_id)
      if (list) list.push(o)
      else map.set(o.signal_id, [o])
    }
    return map
  }, [allOrders, orders])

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

  const colSpan = showAccountColumn ? 10 : 9

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm text-left border-collapse">
        <thead>
          <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
            <th className="pl-4 pr-1 py-2.5 w-8 font-medium" aria-label="Expand" />
            <th className="px-2 py-2.5 font-medium">Time (ET) / ID</th>
            {showAccountColumn && <th className="px-3 py-2.5 font-medium">Account</th>}
            <th className="px-3 py-2.5 font-medium">Strategy</th>
            <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
            <th className="px-3 py-2.5 font-medium text-right">Qty</th>
            <th className="px-3 py-2.5 font-medium text-right">Limit / Fill</th>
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
            const expanded = expandedOrderId === ord.id
            const isRowCanceling = cancelingOrderId === ord.id
            const cfTag = inferOrderCashflowTag(ord)
            const isMarket = ord.order_type?.toLowerCase() === 'market'
            const relatedOrders =
              ord.signal_id != null
                ? (relatedBySignalId.get(ord.signal_id) ?? []).filter((o) => o.id !== ord.id)
                : []
            return (
              <Fragment key={ord.id}>
                <tr
                  tabIndex={0}
                  onClick={() => setExpandedOrderId(expanded ? null : ord.id)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      setExpandedOrderId(expanded ? null : ord.id)
                    }
                  }}
                  className={`cursor-pointer border-b border-(--e-hairline) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors ${
                    expanded ? 'bg-(--e-row-active)' : 'hover:bg-(--e-row-active)'
                  }`}
                >
                  <td className="pl-4 pr-1 py-2.5 text-(--e-muted)">
                    {expanded ? (
                      <ChevronDown className="w-4 h-4" />
                    ) : (
                      <ChevronRight className="w-4 h-4" />
                    )}
                  </td>
                  <td className="px-2 py-2.5 whitespace-nowrap">
                    <div className="font-mono-num text-xs text-(--e-ink)">
                      {formatETShortDateTime(ord.filled_at || ord.created_at)}
                    </div>
                    <div
                      className="font-mono-num text-xs text-(--e-muted)"
                      title={ord.broker_order_id || undefined}
                    >
                      #{ord.id}
                      {ord.broker_order_id ? ` · ${formatShortId(ord.broker_order_id)}` : ''}
                    </div>
                  </td>
                  {showAccountColumn && (
                    <td
                      className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap"
                      onClick={(e) => e.stopPropagation()}
                      onKeyDown={(e) => e.stopPropagation()}
                    >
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
                  <td
                    className="px-3 py-2.5 max-w-[200px]"
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => e.stopPropagation()}
                  >
                    {ord.strategy_id != null ? (
                      <Link
                        to={`/strategies/${ord.strategy_id}`}
                        title={ord.strategy_name || `Strategy #${ord.strategy_id}`}
                        className="block truncate text-(--e-secondary) hover:text-(--e-ink) hover:underline"
                      >
                        {ord.strategy_name || `Strategy #${ord.strategy_id}`}
                      </Link>
                    ) : (
                      <span className="block truncate text-(--e-secondary)">
                        {ord.strategy_name || 'Manual'}
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2.5 max-w-[240px]">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <span className="font-semibold text-(--e-ink)">{ord.symbol}</span>
                      {ord.order_intent === 'close' && (
                        <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs uppercase text-(--e-caution)">
                          CLOSE
                        </span>
                      )}
                      {ord.expiration && (
                        <span className="font-mono-num text-xs text-(--e-muted)">
                          {ord.expiration}
                        </span>
                      )}
                    </div>
                    <div
                      className="font-mono-num text-xs text-(--e-muted) truncate"
                      title={formatLegsSummary(ord.legs)}
                    >
                      {formatLegsSummary(ord.legs)}
                    </div>
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                    {(ord.filled_quantity ?? 0) > 0 && (ord.filled_quantity ?? 0) < ord.quantity
                      ? `${ord.filled_quantity}/${ord.quantity}`
                      : ord.quantity}
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                    <div className="text-xs text-(--e-secondary)">
                      {isMarket ? 'Market' : `$${ord.limit_price.toFixed(2)} ${cfTag}`}
                    </div>
                    {ord.avg_fill_price > 0 && (
                      <div className="text-xs text-(--e-profit) font-medium">
                        Fill ${ord.avg_fill_price.toFixed(2)} {cfTag}
                      </div>
                    )}
                  </td>
                  <td className="px-3 py-2.5 text-xs text-(--e-secondary) whitespace-nowrap">
                    {formatTriggerSourceLabel(ord.trigger_source)}
                  </td>
                  <td className="px-3 py-2.5 whitespace-nowrap">
                    <div className="inline-flex items-center gap-1">
                      <span
                        className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                          ord.status,
                        )}`}
                        title={ord.error_msg || undefined}
                      >
                        {ord.status}
                      </span>
                      {ord.error_msg && (
                        <AlertTriangle
                          className="w-3.5 h-3.5 text-(--e-loss) shrink-0"
                          aria-label={ord.error_msg}
                        />
                      )}
                    </div>
                  </td>
                  <td
                    className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap"
                    onClick={(e) => e.stopPropagation()}
                    onKeyDown={(e) => e.stopPropagation()}
                  >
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
                {expanded && (
                  <tr className="border-b border-(--e-hairline) bg-(--e-canvas)/50">
                    <td colSpan={colSpan} className="px-4 py-3">
                      <OrderAuditDetail ord={ord} relatedOrders={relatedOrders} />
                    </td>
                  </tr>
                )}
              </Fragment>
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

function formatOCCCompact(sym: string): string {
  const parsed = parseOCCSymbol(sym)
  if (!parsed) return sym
  const strike = Number.isInteger(parsed.strike) ? String(parsed.strike) : parsed.strike.toFixed(1)
  return `${parsed.underlying} ${parsed.expiration} ${strike}${parsed.optionType === 'put' ? 'P' : 'C'}`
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
            <th className="pl-4 pr-3 py-2.5 font-medium">Time (ET) / ID</th>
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
            const rawSymbol = ord.option_symbol || ord.symbol || 'Multi-Leg'
            const displaySymbol = formatOCCCompact(rawSymbol)
            const isMarket = ord.type?.toLowerCase() === 'market'
            const ts = ord.filled_at || ord.create_date || ord.transaction_date
            return (
              <tr
                key={ord.id}
                className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors align-top"
              >
                <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                  <div className="font-mono-num text-xs text-(--e-ink)">
                    {formatETShortDateTime(ts)}
                  </div>
                  <div className="inline-flex items-center gap-1 font-mono-num text-xs text-(--e-muted)">
                    <span title={ord.id}>{formatShortId(ord.id)}</span>
                    <CopyButton value={ord.id} title="Copy broker order ID" />
                  </div>
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  {isLinked ? (
                    <div className="space-y-0.5">
                      <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                        LazyOption #{ord.local_order_id}
                      </span>
                      {ord.local_strategy_name && (
                        <div
                          className="text-xs text-(--e-secondary) truncate max-w-[160px]"
                          title={ord.local_strategy_name}
                        >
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
                    <span className="font-mono-num font-medium text-(--e-ink)" title={rawSymbol}>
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
                          title={leg.symbol}
                        >
                          <span className="uppercase">{leg.side}</span>
                          <span>{leg.quantity}x</span>
                          <span className="text-(--e-ink)">{formatOCCCompact(leg.symbol)}</span>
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
                    ? `${ord.exec_quantity}/${ord.quantity}`
                    : ord.quantity}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                  <div className="text-xs text-(--e-secondary)">
                    {ord.price > 0 ? `$${ord.price.toFixed(2)}` : isMarket ? 'Market' : '—'}
                  </div>
                  {ord.avg_fill_price > 0 && (
                    <div className="text-xs text-(--e-profit) font-medium">
                      Fill ${ord.avg_fill_price.toFixed(2)}
                    </div>
                  )}
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <div className="space-y-0.5">
                    <span
                      className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                        ord.status,
                      )}`}
                      title={ord.reason || undefined}
                    >
                      {ord.status}
                    </span>
                    {ord.reason && (
                      <div
                        className="text-xs font-mono-num text-(--e-loss) max-w-[160px] truncate"
                        title={ord.reason}
                      >
                        {ord.reason}
                      </div>
                    )}
                  </div>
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
