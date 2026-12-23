import { RefreshCw } from 'lucide-react'
import type { BrokerAccountOrder, TradeOrder } from '../../lib/api'
import { InfoTip } from '../ui/InfoTip'
import { ORDER_STATUS_OPTIONS, type OrderSubTab } from './accountUtils'
import { BrokerOrdersTable, OrderTableBody } from './OrderTables'

export interface AccountOrdersTabProps {
  ordSubTab: OrderSubTab
  onOrdSubTabChange: (tab: OrderSubTab) => void
  statusFilter: string
  onStatusFilterChange: (status: string) => void

  orders: TradeOrder[]
  allOrders?: TradeOrder[]
  ordersLoading: boolean
  ordersError: boolean
  ordersErrorObj: unknown
  onRetryOrders: () => void
  onRequestCancelOrder: (order: TradeOrder) => void
  cancelingOrderId: number | null

  brokerOrders: BrokerAccountOrder[] | undefined
  brokerOrdersLoading: boolean
  brokerOrdersFetching: boolean
  brokerOrdersError: string | null
  onRefreshBrokerOrders: () => void
  onRequestCancelBrokerOrder: (brokerOrderId: string) => void
  cancelingBrokerOrderId: string | null
}

export function AccountOrdersTab({
  ordSubTab,
  onOrdSubTabChange,
  statusFilter,
  onStatusFilterChange,
  orders,
  allOrders,
  ordersLoading,
  ordersError,
  ordersErrorObj,
  onRetryOrders,
  onRequestCancelOrder,
  cancelingOrderId,
  brokerOrders,
  brokerOrdersLoading,
  brokerOrdersFetching,
  brokerOrdersError,
  onRefreshBrokerOrders,
  onRequestCancelBrokerOrder,
  cancelingBrokerOrderId,
}: AccountOrdersTabProps) {
  return (
    <>
      <div className="px-4 py-2.5 border-b border-(--e-hairline) bg-(--e-canvas)/40 flex flex-wrap items-center justify-between gap-3">
        <div role="tablist" aria-label="Order views" className="flex items-center gap-1.5">
          <button
            type="button"
            role="tab"
            aria-selected={ordSubTab === 'strategy'}
            onClick={() => onOrdSubTabChange('strategy')}
            className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors ${
              ordSubTab === 'strategy'
                ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
            }`}
          >
            Strategy Orders
            <span className="ml-1.5 font-mono-num">({orders.length})</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={ordSubTab === 'broker'}
            onClick={() => onOrdSubTabChange('broker')}
            className={`inline-flex items-center gap-1 px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors ${
              ordSubTab === 'broker'
                ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
            }`}
          >
            <span>Broker Orders (Live)</span>
            <InfoTip term="broker_orders" />
            {brokerOrders && <span className="ml-0.5 font-mono-num">({brokerOrders.length})</span>}
          </button>
        </div>

        {ordSubTab === 'strategy' ? (
          <select
            value={statusFilter}
            onChange={(e) => onStatusFilterChange(e.target.value)}
            aria-label="Filter by status"
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          >
            {ORDER_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        ) : (
          <button
            type="button"
            onClick={onRefreshBrokerOrders}
            disabled={brokerOrdersFetching}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) disabled:opacity-50 transition-colors"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${brokerOrdersFetching ? 'animate-spin' : ''}`} />
            Refresh Live Orders
          </button>
        )}
      </div>

      {ordSubTab === 'strategy' ? (
        <OrderTableBody
          orders={orders}
          allOrders={allOrders ?? orders}
          isLoading={ordersLoading}
          isError={ordersError}
          error={ordersErrorObj}
          onRetry={onRetryOrders}
          showAccountColumn={false}
          onCancelOrder={onRequestCancelOrder}
          cancelingOrderId={cancelingOrderId}
        />
      ) : (
        <BrokerOrdersTable
          orders={brokerOrders ?? []}
          isLoading={brokerOrdersLoading}
          error={brokerOrdersError}
          onRetry={onRefreshBrokerOrders}
          cancelingBrokerOrderId={cancelingBrokerOrderId}
          onCancelBrokerOrder={onRequestCancelBrokerOrder}
        />
      )}
    </>
  )
}
