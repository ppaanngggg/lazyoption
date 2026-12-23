import { AlertTriangle } from 'lucide-react'
import type { BrokerAccount, TradeOrder } from '../../lib/api'
import { formatCurrency, maskAccountId } from '../../lib/format'
import { InfoTip } from '../ui/InfoTip'
import type { AccountOverviewRow } from './accountUtils'
import { EnvBadge } from './EnvBadge'
import { OrderHistorySection } from './OrderTables'

export interface AccountsOverviewProps {
  accounts: BrokerAccount[]
  rows: AccountOverviewRow[]
  orders: TradeOrder[]
  allOrders?: TradeOrder[]
  ordersLoading: boolean
  ordersError: boolean
  ordersErrorObj: unknown
  onRetryOrders: () => void
  statusFilter: string
  onStatusFilterChange: (status: string) => void
  onSelectAccount: (accountId: number) => void
  onCancelOrder: (order: TradeOrder) => void
  cancelingOrderId: number | null
}

export function AccountsOverview({
  accounts,
  rows,
  orders,
  allOrders,
  ordersLoading,
  ordersError,
  ordersErrorObj,
  onRetryOrders,
  statusFilter,
  onStatusFilterChange,
  onSelectAccount,
  onCancelOrder,
  cancelingOrderId,
}: AccountsOverviewProps) {
  return (
    <div className="space-y-6">
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-2">
          <div>
            <h3 className="font-serif-editorial text-lg text-(--e-ink)">Accounts Overview</h3>
            <p className="text-sm text-(--e-muted) mt-0.5">
              Select an account to monitor live balances, positions, scan diagnostics, signals, and
              orders. All timestamps are in US Eastern (ET).
            </p>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="pl-4 pr-3 py-2.5 font-medium">Account</th>
                <th className="px-3 py-2.5 font-medium">Env</th>
                <th className="px-3 py-2.5 font-medium text-right">Strategies</th>
                <th className="px-3 py-2.5 font-medium text-right">
                  <span className="inline-flex items-center justify-end gap-1">
                    Open Lots / Collateral <InfoTip term="collateral" />
                  </span>
                </th>
                <th className="px-3 py-2.5 font-medium text-right">Orders (F / O / T)</th>
                <th className="pl-3 pr-4 py-2.5 font-medium text-right">Credit Collected</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr
                  key={row.account.id}
                  tabIndex={0}
                  onClick={() => onSelectAccount(row.account.id)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      onSelectAccount(row.account.id)
                    }
                  }}
                  className="cursor-pointer border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors"
                >
                  <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-(--e-ink)">{row.account.name}</span>
                      {row.driftCount > 0 ? (
                        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                          <AlertTriangle className="w-3 h-3" />
                          {row.driftCount} Drift
                        </span>
                      ) : (
                        <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                          Synced
                        </span>
                      )}
                    </div>
                    <div
                      className="font-mono-num text-xs text-(--e-muted)"
                      title={row.account.account_id}
                    >
                      {maskAccountId(row.account.account_id)}
                    </div>
                  </td>
                  <td className="px-3 py-2.5 whitespace-nowrap">
                    <EnvBadge env={row.account.env} provider={row.account.provider} />
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                    <span className="text-(--e-ink)">{row.strategyCount}</span>
                    {row.runningCount > 0 && (
                      <div className="text-xs text-(--e-profit)">
                        {row.runningCount} running
                        {row.autoCount > 0 ? ` · ${row.autoCount} auto` : ''}
                      </div>
                    )}
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                    <span className="text-(--e-ink)">{row.openPositions}</span>
                    <span className="text-(--e-muted)">
                      {' '}
                      · {formatCurrency(row.collateralDeployed, 0)}
                    </span>
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                    <span className="text-(--e-profit)">{row.filledOrders}</span>
                    <span className="text-(--e-muted)"> / </span>
                    <span className="text-(--e-caution)">{row.openOrders}</span>
                    <span className="text-(--e-muted)"> / {row.totalOrders}</span>
                  </td>
                  <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-profit) whitespace-nowrap">
                    {formatCurrency(row.creditCollected)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      {/* Global Order History */}
      <OrderHistorySection
        orders={orders}
        allOrders={allOrders ?? orders}
        isLoading={ordersLoading}
        isError={ordersError}
        error={ordersErrorObj}
        onRetry={onRetryOrders}
        showAccountColumn
        accounts={accounts}
        statusFilter={statusFilter}
        onStatusFilterChange={onStatusFilterChange}
        onJumpToAccount={onSelectAccount}
        onCancelOrder={onCancelOrder}
        cancelingOrderId={cancelingOrderId}
      />
    </div>
  )
}
