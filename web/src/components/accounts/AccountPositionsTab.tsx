import { Loader2, Trash2 } from 'lucide-react'
import type {
  AccountPortfolio,
  AccountReconciliation,
  ReconciliationItem,
  TradeGroup,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatSignedCurrency,
  formatSignedPct,
  getStrategyMeta,
  pnlToneClass,
  statusBadgeClass,
} from '../../lib/format'
import { calcExpirationDTE } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import {
  formatEntryPerShare,
  isOptionSymbol,
  type PositionSubTab,
  reconciliationBadgeClass,
} from './accountUtils'

export interface AccountPositionsTabProps {
  posSubTab: PositionSubTab
  onPosSubTabChange: (tab: PositionSubTab) => void
  groupStatusFilter: string
  onGroupStatusFilterChange: (status: string) => void

  tradeGroups: TradeGroup[]
  tradeGroupsLoading: boolean
  tradeGroupsError: boolean
  tradeGroupsErrorObj: unknown
  onRetryTradeGroups: () => void

  portfolio: AccountPortfolio | undefined
  portfolioLoading: boolean
  portfolioError: boolean
  portfolioErrorObj: unknown
  onRetryPortfolio: () => void

  reconciliation: AccountReconciliation | undefined
  reconciliationLoading: boolean
  reconciliationError: boolean
  reconciliationErrorObj: unknown
  onRetryReconciliation: () => void
  activeDriftCount: number

  highlightedGroupIds: number[]
  onClearHighlight: () => void
  deletingGroupId: number | null
  onOpenCloseGroup: (tg: TradeGroup) => void
  onOpenMarkGroup: (tg: TradeGroup) => void
  onRequestDeleteGroup: (tg: TradeGroup) => void
  onOpenClaimItem: (contractSymbol: string, deltaQty: number) => void
  onMarkReconciliationItem: (item: ReconciliationItem) => void
}

export function AccountPositionsTab({
  posSubTab,
  onPosSubTabChange,
  groupStatusFilter,
  onGroupStatusFilterChange,
  tradeGroups,
  tradeGroupsLoading,
  tradeGroupsError,
  tradeGroupsErrorObj,
  onRetryTradeGroups,
  portfolio,
  portfolioLoading,
  portfolioError,
  portfolioErrorObj,
  onRetryPortfolio,
  reconciliation,
  reconciliationLoading,
  reconciliationError,
  reconciliationErrorObj,
  onRetryReconciliation,
  activeDriftCount,
  highlightedGroupIds,
  onClearHighlight,
  deletingGroupId,
  onOpenCloseGroup,
  onOpenMarkGroup,
  onRequestDeleteGroup,
  onOpenClaimItem,
  onMarkReconciliationItem,
}: AccountPositionsTabProps) {
  const highlightedSet = new Set(highlightedGroupIds)
  const driftBadgeCount = reconciliation?.drift_count ?? activeDriftCount

  return (
    <>
      {/* Positions Sub-Tab Strip */}
      <div className="px-4 py-2.5 border-b border-(--e-hairline) bg-(--e-canvas)/40 flex flex-wrap items-center justify-between gap-3">
        <div
          role="tablist"
          aria-label="Position views"
          className="flex items-center gap-1.5 overflow-x-auto"
        >
          <button
            type="button"
            role="tab"
            aria-selected={posSubTab === 'strategy'}
            onClick={() => onPosSubTabChange('strategy')}
            className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
              posSubTab === 'strategy'
                ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
            }`}
          >
            Strategy Positions
            <span className="ml-1.5 font-mono-num">({tradeGroups.length})</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={posSubTab === 'broker'}
            onClick={() => onPosSubTabChange('broker')}
            className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
              posSubTab === 'broker'
                ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
            }`}
          >
            Broker Positions (Live)
            <span className="ml-1.5 font-mono-num">({portfolio?.positions.length ?? 0})</span>
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={posSubTab === 'reconciliation'}
            onClick={() => onPosSubTabChange('reconciliation')}
            className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
              posSubTab === 'reconciliation'
                ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
            }`}
          >
            <span>Reconciliation</span>
            {driftBadgeCount > 0 ? (
              <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                {driftBadgeCount} Drift
              </span>
            ) : reconciliation ? (
              <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                Synced
              </span>
            ) : null}
          </button>
        </div>

        {posSubTab === 'strategy' && (
          <div className="flex items-center gap-2">
            {highlightedGroupIds.length > 0 && (
              <button
                type="button"
                onClick={onClearHighlight}
                className="text-xs text-(--e-caution) hover:underline"
              >
                Clear highlight ({highlightedGroupIds.length})
              </button>
            )}
            <select
              value={groupStatusFilter}
              onChange={(e) => onGroupStatusFilterChange(e.target.value)}
              aria-label="Filter trade groups by status"
              className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
            >
              <option value="open">Open Lots</option>
              <option value="closed">Closed</option>
              <option value="expired">Expired</option>
              <option value="assigned">Assigned</option>
              <option value="all">All Lots</option>
            </select>
          </div>
        )}
      </div>

      {/* Sub-Tab 1a: Strategy Positions */}
      {posSubTab === 'strategy' &&
        (tradeGroupsLoading ? (
          <StatePanel kind="loading" compact message="Loading strategy positions…" />
        ) : tradeGroupsError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Failed to load strategy positions"
              error={tradeGroupsErrorObj}
              onRetry={onRetryTradeGroups}
            />
          </div>
        ) : tradeGroups.length === 0 ? (
          <div className="p-4">
            <StatePanel
              kind="empty"
              compact
              message={`No ${groupStatusFilter === 'all' ? '' : `${groupStatusFilter} `}strategy positions in this account. Filled opening orders automatically create tracked lots here.`}
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Structure</th>
                  <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
                  <th className="px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Exp / DTE <InfoTip term="dte" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                  <th className="px-3 py-2.5 font-medium text-right">Entry ($/sh)</th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center gap-1">
                      Collateral <InfoTip term="collateral" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center gap-1">
                      Realized P&amp;L <InfoTip term="realized_pl" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {tradeGroups.map((tg) => {
                  const meta = getStrategyMeta(tg.structure)
                  const isOpen = tg.status.toLowerCase() === 'open'
                  const isDeleting = deletingGroupId === tg.id
                  const isHighlighted = highlightedSet.has(tg.id)
                  return (
                    <tr
                      key={tg.id}
                      className={`border-b last:border-b-0 border-(--e-hairline) transition-colors ${
                        isHighlighted
                          ? 'bg-(--e-caution-fill) border-l-2 border-l-(--e-caution)'
                          : 'hover:bg-(--e-row-active)'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-2.5 text-(--e-ink) font-medium whitespace-nowrap">
                        <span>{tg.strategy_name || 'Manual'}</span>
                        {tg.source === 'claimed' && (
                          <span className="ml-1.5 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-normal text-(--e-muted)">
                            Claimed
                          </span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                        {meta.shortLabel}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span className="font-semibold text-(--e-ink)">{tg.symbol}</span>{' '}
                        <span className="font-mono-num text-(--e-muted)">
                          {formatLegsSummary(tg.legs)}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {tg.expiration || '—'}
                        {tg.expiration && (
                          <span className="text-(--e-muted) ml-1.5">
                            ({calcExpirationDTE(tg.expiration)})
                          </span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                        {tg.remaining_quantity} / {tg.open_quantity}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {formatEntryPerShare(tg.entry_credit)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {formatCurrency(tg.collateral, 0)}
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${pnlToneClass(
                          tg.realized_pl,
                        )}`}
                      >
                        {formatSignedCurrency(tg.realized_pl)}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                            tg.status,
                          )}`}
                          title={tg.notes || tg.close_reason || undefined}
                        >
                          {tg.status}
                        </span>
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                        <div className="inline-flex items-center gap-1.5">
                          {isOpen && tg.remaining_quantity > 0 && (
                            <>
                              <button
                                type="button"
                                onClick={() => onOpenCloseGroup(tg)}
                                className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                              >
                                Close
                              </button>
                              <button
                                type="button"
                                onClick={() => onOpenMarkGroup(tg)}
                                className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                              >
                                Mark
                              </button>
                            </>
                          )}
                          <button
                            type="button"
                            disabled={isDeleting}
                            onClick={() => onRequestDeleteGroup(tg)}
                            aria-label={`Delete trade group #${tg.id} (${tg.symbol})`}
                            className="p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors"
                            title="Delete local trade group"
                          >
                            {isDeleting ? (
                              <Loader2 className="w-3.5 h-3.5 animate-spin" />
                            ) : (
                              <Trash2 className="w-3.5 h-3.5" />
                            )}
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        ))}

      {/* Sub-Tab 1b: Broker Positions (Live) */}
      {posSubTab === 'broker' &&
        (portfolioLoading ? (
          <StatePanel kind="loading" compact message="Loading live positions…" />
        ) : portfolioError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Live positions unavailable"
              error={portfolioErrorObj}
              onRetry={onRetryPortfolio}
            />
          </div>
        ) : (portfolio?.positions.length ?? 0) === 0 ? (
          <div className="p-4">
            <StatePanel kind="empty" compact message="No open positions in this account." />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Symbol</th>
                  <th className="px-3 py-2.5 font-medium">Type / Side</th>
                  <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                  <th className="px-3 py-2.5 font-medium text-right">Avg Entry</th>
                  <th className="px-3 py-2.5 font-medium text-right">Current Price</th>
                  <th className="px-3 py-2.5 font-medium text-right">Market Value</th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center gap-1">
                      Unrealized P&amp;L <InfoTip term="unrealized_pl" />
                    </span>
                  </th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Cost Basis</th>
                </tr>
              </thead>
              <tbody>
                {(portfolio?.positions ?? []).map((pos) => {
                  const opt = isOptionSymbol(pos.symbol)
                  const sideLabel = pos.side || (pos.quantity < 0 ? 'short' : 'long')
                  const plVal = pos.unrealized_pl ?? 0
                  const plPctVal = pos.unrealized_pl_pct ?? 0
                  const mktVal = pos.market_value ?? 0

                  return (
                    <tr
                      key={`${pos.symbol}-${sideLabel}-${pos.date_acquired || 'na'}-${pos.quantity}-${pos.cost_basis}`}
                      className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                    >
                      <td className="pl-4 pr-3 py-2.5 font-mono-num font-medium text-(--e-ink) whitespace-nowrap">
                        {pos.symbol}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <div className="inline-flex items-center gap-1.5">
                          <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)">
                            {opt ? 'OPT' : 'STK'}
                          </span>
                          <span
                            className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                              sideLabel === 'short'
                                ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                            }`}
                          >
                            {sideLabel}
                          </span>
                        </div>
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${
                          pos.quantity > 0
                            ? 'text-(--e-profit)'
                            : pos.quantity < 0
                              ? 'text-(--e-caution)'
                              : 'text-(--e-ink)'
                        }`}
                      >
                        {pos.quantity > 0 ? `+${pos.quantity}` : pos.quantity}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {pos.avg_entry_price != null
                          ? formatCurrency(Math.abs(pos.avg_entry_price))
                          : '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                        {pos.current_price != null
                          ? formatCurrency(Math.abs(pos.current_price))
                          : '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                        {formatCurrency(mktVal)}
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${pnlToneClass(
                          plVal,
                        )}`}
                      >
                        <div>
                          <div className="font-medium">{formatSignedCurrency(plVal)}</div>
                          <div className="text-xs opacity-85">{formatSignedPct(plPctVal, 2)}</div>
                        </div>
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {formatCurrency(pos.cost_basis)}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        ))}

      {/* Sub-Tab 1c: Reconciliation */}
      {posSubTab === 'reconciliation' &&
        (reconciliationLoading ? (
          <StatePanel
            kind="loading"
            compact
            message="Reconciling sub-ledger with broker positions…"
          />
        ) : reconciliationError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Reconciliation unavailable"
              error={reconciliationErrorObj}
              onRetry={onRetryReconciliation}
            />
          </div>
        ) : (reconciliation?.items.length ?? 0) === 0 ? (
          <div className="p-4">
            <StatePanel
              kind="empty"
              compact
              message="No open option contracts in either local Strategy Positions or Broker Positions."
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">OCC Contract</th>
                  <th className="px-3 py-2.5 font-medium text-right">Local Net</th>
                  <th className="px-3 py-2.5 font-medium text-right">Broker Net</th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center gap-1">
                      Diff <InfoTip term="reconciliation_diff" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="px-3 py-2.5 font-medium">Contributing Groups</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Resolve</th>
                </tr>
              </thead>
              <tbody>
                {(reconciliation?.items ?? []).map((item) => (
                  <tr
                    key={item.contract_symbol}
                    className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                  >
                    <td className="pl-4 pr-3 py-2.5 font-mono-num font-medium text-(--e-ink) whitespace-nowrap">
                      {item.contract_symbol}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                      {item.local_qty > 0 ? `+${item.local_qty}` : item.local_qty}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                      {item.broker_qty > 0 ? `+${item.broker_qty}` : item.broker_qty}
                    </td>
                    <td
                      className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${
                        item.delta === 0 ? 'text-(--e-muted)' : 'text-(--e-caution)'
                      }`}
                    >
                      {item.delta > 0 ? `+${item.delta}` : item.delta}
                    </td>
                    <td className="px-3 py-2.5 whitespace-nowrap">
                      <span
                        className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${reconciliationBadgeClass(
                          item.status,
                        )}`}
                      >
                        {item.status.replace('_', ' ')}
                      </span>
                    </td>
                    <td className="px-3 py-2.5 text-(--e-secondary)">
                      {item.trade_groups.length === 0 ? (
                        <span className="text-(--e-muted)">None (Unattributed)</span>
                      ) : (
                        <div className="flex flex-wrap gap-1.5">
                          {item.trade_groups.map((ref) => (
                            <span
                              key={`${ref.trade_group_id}-${ref.signed_leg_qty}`}
                              className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs"
                            >
                              #{ref.trade_group_id} {ref.strategy_name} (
                              {ref.signed_leg_qty > 0
                                ? `+${ref.signed_leg_qty}`
                                : ref.signed_leg_qty}
                              )
                            </span>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                      {item.status === 'broker_excess' ? (
                        <button
                          type="button"
                          onClick={() => onOpenClaimItem(item.contract_symbol, item.delta)}
                          className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                        >
                          Claim
                        </button>
                      ) : item.status === 'local_excess' || item.status === 'mismatch' ? (
                        <button
                          type="button"
                          onClick={() => onMarkReconciliationItem(item)}
                          className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                        >
                          Mark Lot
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
        ))}
    </>
  )
}
