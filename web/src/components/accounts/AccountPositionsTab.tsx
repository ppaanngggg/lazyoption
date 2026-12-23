import { ChevronDown, ChevronRight, Loader2, Trash2 } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { Link } from 'react-router'
import type {
  AccountPortfolio,
  AccountReconciliation,
  ReconciliationItem,
  TradeGroup,
  TradeOrder,
} from '../../lib/api'
import {
  calcExpirationDTE,
  formatCurrency,
  formatETDateTimeSeconds,
  formatETShortDateTime,
  formatETTimeSeconds,
  formatHoldDuration,
  formatLegsSummary,
  formatPct,
  formatShortId,
  formatSignedCurrency,
  formatSignedPct,
  getStrategyMeta,
  humanizeEnum,
  parseOCCSymbol,
  pnlToneClass,
  statusBadgeClass,
} from '../../lib/format'
import { formatTriggerSourceLabel } from '../../lib/glossary'
import { parseExitSnapshot } from '../../lib/liveDebug'
import { formatExitReason } from '../../lib/strategyMeta'
import { CopyButton } from '../ui/CopyButton'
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
  totalTradeGroupsCount: number
  allOrders?: TradeOrder[]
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

function formatOCCSubtitle(sym: string): string | null {
  const parsed = parseOCCSymbol(sym)
  if (!parsed) return null
  const strike = Number.isInteger(parsed.strike) ? String(parsed.strike) : parsed.strike.toFixed(1)
  return `${parsed.underlying} ${parsed.expiration} ${strike}${parsed.optionType === 'put' ? 'P' : 'C'}`
}

function TradeGroupAuditDetail({
  tg,
  linkedOrders,
}: {
  tg: TradeGroup
  linkedOrders: TradeOrder[]
}) {
  const exitSnap = useMemo(() => parseExitSnapshot(tg.exit_snapshot_json), [tg.exit_snapshot_json])
  const externalFills = exitSnap?.external_fills ?? []
  const hasExitTelemetry = Boolean(
    exitSnap &&
      (exitSnap.rule_name ||
        exitSnap.triggered_at ||
        exitSnap.spot_source ||
        (exitSnap.spot ?? 0) > 0 ||
        externalFills.length > 0),
  )

  return (
    <div className="space-y-3 text-xs">
      {/* Lifecycle metadata strip */}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 font-mono-num text-(--e-muted)">
        <span>
          Group <span className="text-(--e-ink)">#{tg.id}</span>
        </span>
        <span>
          Opened <span className="text-(--e-ink)">{formatETDateTimeSeconds(tg.opened_at)}</span>
        </span>
        {tg.closed_at && (
          <span>
            Closed <span className="text-(--e-ink)">{formatETDateTimeSeconds(tg.closed_at)}</span>
          </span>
        )}
        <span>
          Hold{' '}
          <span className="text-(--e-ink)">
            {formatHoldDuration(tg.opened_at, tg.closed_at || new Date().toISOString())}
          </span>
        </span>
        <span>
          Source <span className="text-(--e-secondary)">{humanizeEnum(tg.source)}</span>
        </span>
        {(tg.peak_profit_frac ?? 0) > 0 && (
          <span>
            Peak Profit{' '}
            <span className="text-(--e-profit)">{formatPct(tg.peak_profit_frac ?? 0)}</span>
          </span>
        )}
        {tg.close_reason && (
          <span>
            Reason <span className="text-(--e-secondary)">{formatExitReason(tg.close_reason)}</span>
          </span>
        )}
      </div>

      {tg.notes && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-3 py-2 text-(--e-secondary)">
          <span className="text-(--e-muted) mr-1.5">Notes:</span>
          {tg.notes}
        </div>
      )}

      {/* Exit & Settlement Snapshot */}
      {hasExitTelemetry && exitSnap && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1 font-medium text-(--e-ink)">
              Exit / Settlement Telemetry <InfoTip term="exit_snapshot" />
            </span>
            {exitSnap.triggered_at && (
              <span className="font-mono-num text-(--e-muted)">
                Triggered {formatETDateTimeSeconds(exitSnap.triggered_at)}
              </span>
            )}
          </div>

          <div className="flex flex-wrap gap-1.5 font-mono-num">
            {exitSnap.rule_name && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
                <span className="text-(--e-muted)">Rule:</span>{' '}
                <span className="text-(--e-ink)">{exitSnap.rule_name}</span>
              </span>
            )}
            {exitSnap.order_type && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) uppercase">
                <span className="text-(--e-muted) normal-case">Order:</span>{' '}
                <span className="text-(--e-ink)">{exitSnap.order_type}</span>
              </span>
            )}
            {(exitSnap.spot ?? 0) > 0 && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
                <span className="text-(--e-muted)">Spot:</span>{' '}
                <span className="text-(--e-ink)">${(exitSnap.spot ?? 0).toFixed(2)}</span>
                {exitSnap.spot_source && (
                  <span className="text-(--e-muted)"> ({exitSnap.spot_source})</span>
                )}
              </span>
            )}
            {exitSnap.close_cost != null && exitSnap.close_cost !== 0 && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
                <span className="text-(--e-muted)">Close Cost:</span>{' '}
                <span className="text-(--e-ink)">${exitSnap.close_cost.toFixed(2)}/sh</span>
              </span>
            )}
            {(exitSnap.max_short_abs_delta ?? 0) > 0 && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
                <span className="text-(--e-muted)">Max Short |Δ|:</span>{' '}
                <span className="text-(--e-ink)">
                  {(exitSnap.max_short_abs_delta ?? 0).toFixed(2)}
                </span>
              </span>
            )}
            {exitSnap.minutes_to_close != null && exitSnap.minutes_to_close > 0 && (
              <span className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
                <span className="text-(--e-muted)">Min to Close:</span>{' '}
                <span className="text-(--e-ink)">{exitSnap.minutes_to_close}m</span>
              </span>
            )}
          </div>

          {externalFills.length > 0 && (
            <div className="space-y-1 pt-1">
              <p className="text-(--e-caution) font-medium">
                Attributed External / Manual Broker Fills ({externalFills.length})
              </p>
              <div className="rounded-(--r-sm) border border-(--e-hairline) overflow-x-auto">
                <table className="w-full text-xs text-left border-collapse font-mono-num">
                  <thead>
                    <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                      <th className="px-2.5 py-1.5 font-medium">Broker Order</th>
                      <th className="px-2.5 py-1.5 font-medium">Contract</th>
                      <th className="px-2.5 py-1.5 font-medium">Action</th>
                      <th className="px-2.5 py-1.5 font-medium text-right">Qty</th>
                      <th className="px-2.5 py-1.5 font-medium text-right">Fill Price</th>
                      <th className="px-2.5 py-1.5 font-medium">Filled (ET)</th>
                    </tr>
                  </thead>
                  <tbody>
                    {externalFills.map((ef, idx) => (
                      <tr
                        key={`${ef.broker_order_id ?? idx}-${ef.contract_symbol ?? idx}`}
                        className="border-b last:border-b-0 border-(--e-hairline)"
                      >
                        <td className="px-2.5 py-1.5 whitespace-nowrap">
                          <span className="inline-flex items-center gap-1 text-(--e-ink)">
                            <span title={ef.broker_order_id}>
                              {formatShortId(ef.broker_order_id)}
                            </span>
                            {ef.broker_order_id && (
                              <CopyButton value={ef.broker_order_id} title="Copy broker order ID" />
                            )}
                          </span>
                        </td>
                        <td className="px-2.5 py-1.5 text-(--e-ink)">
                          {ef.contract_symbol || '—'}
                        </td>
                        <td className="px-2.5 py-1.5 uppercase text-(--e-secondary)">
                          {ef.action || '—'}
                        </td>
                        <td className="px-2.5 py-1.5 text-right text-(--e-ink)">
                          {ef.quantity ?? '—'}
                        </td>
                        <td className="px-2.5 py-1.5 text-right text-(--e-profit)">
                          {ef.avg_fill_price != null ? `$${ef.avg_fill_price.toFixed(2)}` : '—'}
                        </td>
                        <td className="px-2.5 py-1.5 text-(--e-muted) whitespace-nowrap">
                          {ef.filled_at ? formatETShortDateTime(ef.filled_at) : '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      )}

      {/* Entry legs */}
      {tg.legs && tg.legs.length > 0 && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
          <table className="w-full text-xs text-left border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                <th className="px-3 py-1.5 font-medium">Entry Leg OCC</th>
                <th className="px-3 py-1.5 font-medium">Side</th>
                <th className="px-3 py-1.5 font-medium text-right">Strike</th>
                <th className="px-3 py-1.5 font-medium text-right">Bid / Ask / Mid</th>
                <th className="px-3 py-1.5 font-medium text-right">Delta</th>
                <th className="px-3 py-1.5 font-medium text-right">IV</th>
                <th className="px-3 py-1.5 font-medium text-right">OI</th>
                <th className="px-3 py-1.5 font-medium text-right">Spread</th>
              </tr>
            </thead>
            <tbody>
              {tg.legs.map((leg, idx) => (
                <tr
                  key={`${tg.id}-leg-${leg.contract_symbol || idx}`}
                  className="border-b last:border-b-0 border-(--e-hairline) font-mono-num"
                >
                  <td className="px-3 py-1.5 text-(--e-ink)">{leg.contract_symbol || '—'}</td>
                  <td className="px-3 py-1.5 uppercase">
                    <span
                      className={
                        leg.action === 'sell' ? 'text-(--e-profit)' : 'text-(--e-secondary)'
                      }
                    >
                      {leg.action}
                    </span>{' '}
                    {leg.quantity}x
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-ink)">
                    ${leg.strike.toFixed(2)} {leg.option_type === 'put' ? 'P' : 'C'}
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-muted) whitespace-nowrap">
                    {leg.bid.toFixed(2)} / {leg.ask.toFixed(2)} /{' '}
                    <span className="text-(--e-ink)">{leg.mid.toFixed(2)}</span>
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-secondary)">
                    {leg.delta.toFixed(2)}
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-secondary)">
                    {leg.iv > 0 ? formatPct(leg.iv, 1) : '—'}
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-secondary)">
                    {leg.open_interest}
                  </td>
                  <td className="px-3 py-1.5 text-right text-(--e-secondary)">
                    {leg.spread_pct > 0 ? formatPct(leg.spread_pct, 1) : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Linked Strategy Orders */}
      {linkedOrders.length > 0 && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
          <div className="px-3 py-1.5 border-b border-(--e-hairline) text-(--e-muted) font-medium">
            Linked Strategy Orders ({linkedOrders.length})
          </div>
          <table className="w-full text-xs text-left border-collapse font-mono-num">
            <thead>
              <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                <th className="px-3 py-1.5 font-medium">Order</th>
                <th className="px-3 py-1.5 font-medium">Intent / Trigger</th>
                <th className="px-3 py-1.5 font-medium">Time (ET)</th>
                <th className="px-3 py-1.5 font-medium text-right">Limit / Fill</th>
                <th className="px-3 py-1.5 font-medium">Status</th>
                <th className="px-3 py-1.5 font-medium">Error</th>
              </tr>
            </thead>
            <tbody>
              {linkedOrders.map((ord) => (
                <tr key={ord.id} className="border-b last:border-b-0 border-(--e-hairline)">
                  <td className="px-3 py-1.5 text-(--e-ink)">
                    #{ord.id}
                    {ord.broker_order_id ? ` · ${formatShortId(ord.broker_order_id)}` : ''}
                  </td>
                  <td className="px-3 py-1.5 font-sans text-(--e-secondary)">
                    {humanizeEnum(ord.order_intent || 'open')} ·{' '}
                    {formatTriggerSourceLabel(ord.trigger_source)}
                  </td>
                  <td className="px-3 py-1.5 text-(--e-muted) whitespace-nowrap">
                    {formatETShortDateTime(ord.filled_at || ord.created_at)}
                  </td>
                  <td className="px-3 py-1.5 text-right whitespace-nowrap">
                    <span className="text-(--e-secondary)">
                      {ord.order_type?.toLowerCase() === 'market'
                        ? 'Market'
                        : `$${ord.limit_price.toFixed(2)}`}
                    </span>
                    {ord.avg_fill_price > 0 && (
                      <span className="text-(--e-profit) ml-1">
                        / ${ord.avg_fill_price.toFixed(2)}
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-1.5 whitespace-nowrap">
                    <span
                      className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border uppercase ${statusBadgeClass(
                        ord.status,
                      )}`}
                    >
                      {ord.status}
                    </span>
                  </td>
                  <td
                    className="px-3 py-1.5 text-(--e-loss) max-w-[220px] truncate"
                    title={ord.error_msg}
                  >
                    {ord.error_msg || '—'}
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

export function AccountPositionsTab({
  posSubTab,
  onPosSubTabChange,
  groupStatusFilter,
  onGroupStatusFilterChange,
  tradeGroups,
  totalTradeGroupsCount,
  allOrders,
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
  const [expandedGroupId, setExpandedGroupId] = useState<number | null>(null)
  const highlightedSet = new Set(highlightedGroupIds)
  const driftBadgeCount = reconciliation?.drift_count ?? activeDriftCount

  const linkedOrdersByGroupId = useMemo(() => {
    const map = new Map<number, TradeOrder[]>()
    const orders = allOrders ?? []
    for (const tg of tradeGroups) {
      const list = orders.filter(
        (o) =>
          o.trade_group_id === tg.id || (tg.open_order_id != null && o.id === tg.open_order_id),
      )
      if (list.length > 0) map.set(tg.id, list)
    }
    return map
  }, [tradeGroups, allOrders])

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

        {posSubTab === 'reconciliation' && reconciliation?.fetched_at && (
          <span className="font-mono-num text-xs text-(--e-muted)">
            Reconciled {formatETTimeSeconds(reconciliation.fetched_at)}
          </span>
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
              message={
                groupStatusFilter === 'open' && totalTradeGroupsCount > 0
                  ? 'No open strategy positions right now.'
                  : `No ${groupStatusFilter === 'all' ? '' : `${groupStatusFilter} `}strategy positions in this account. Filled opening orders automatically create tracked lots here.`
              }
              action={
                groupStatusFilter === 'open' && totalTradeGroupsCount > 0 ? (
                  <button
                    type="button"
                    onClick={() => onGroupStatusFilterChange('all')}
                    className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                  >
                    View All Lots ({totalTradeGroupsCount})
                  </button>
                ) : undefined
              }
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-1 py-2.5 w-8 font-medium" aria-label="Expand" />
                  <th className="px-2 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Symbol / Legs / Exp</th>
                  <th className="px-3 py-2.5 font-medium">Opened (ET)</th>
                  <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                  <th className="px-3 py-2.5 font-medium text-right">Entry</th>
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
                  const expanded = expandedGroupId === tg.id
                  return (
                    <Fragment key={tg.id}>
                      <tr
                        tabIndex={0}
                        onClick={() => setExpandedGroupId(expanded ? null : tg.id)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' || e.key === ' ') {
                            e.preventDefault()
                            setExpandedGroupId(expanded ? null : tg.id)
                          }
                        }}
                        className={`cursor-pointer border-b border-(--e-hairline) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors ${
                          isHighlighted
                            ? 'bg-(--e-caution-fill) border-l-2 border-l-(--e-caution)'
                            : expanded
                              ? 'bg-(--e-row-active)'
                              : 'hover:bg-(--e-row-active)'
                        }`}
                      >
                        <td className="pl-4 pr-1 py-2.5 text-(--e-muted)">
                          {expanded ? (
                            <ChevronDown className="w-4 h-4" />
                          ) : (
                            <ChevronRight className="w-4 h-4" />
                          )}
                        </td>
                        <td
                          className="px-2 py-2.5 max-w-[210px]"
                          onClick={(e) => e.stopPropagation()}
                          onKeyDown={(e) => e.stopPropagation()}
                        >
                          <div className="flex items-center gap-1.5 min-w-0">
                            {tg.strategy_id != null ? (
                              <Link
                                to={`/strategies/${tg.strategy_id}`}
                                title={tg.strategy_name || `Strategy #${tg.strategy_id}`}
                                className="truncate font-medium text-(--e-ink) hover:underline"
                              >
                                {tg.strategy_name || `Strategy #${tg.strategy_id}`}
                              </Link>
                            ) : (
                              <span className="truncate font-medium text-(--e-ink)">
                                {tg.strategy_name || 'Manual'}
                              </span>
                            )}
                            {tg.source === 'claimed' && (
                              <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-normal text-(--e-muted) shrink-0">
                                Claimed
                              </span>
                            )}
                          </div>
                          <div className="text-xs text-(--e-muted)">
                            {meta.shortLabel} · Lot #{tg.id}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 max-w-[240px]">
                          <div className="flex items-center gap-1.5 flex-wrap">
                            <span className="font-semibold text-(--e-ink)">{tg.symbol}</span>
                            {tg.expiration && (
                              <span className="font-mono-num text-xs text-(--e-secondary)">
                                {tg.expiration}{' '}
                                <span className="text-(--e-muted)">
                                  ({calcExpirationDTE(tg.expiration)})
                                </span>
                              </span>
                            )}
                          </div>
                          <div
                            className="font-mono-num text-xs text-(--e-muted) truncate"
                            title={formatLegsSummary(tg.legs)}
                          >
                            {formatLegsSummary(tg.legs)}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-xs whitespace-nowrap">
                          <div className="text-(--e-ink)">
                            {formatETShortDateTime(tg.opened_at)}
                          </div>
                          {tg.closed_at && (
                            <div className="text-(--e-muted)">
                              → {formatETShortDateTime(tg.closed_at)}
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                          {tg.remaining_quantity}/{tg.open_quantity}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-xs text-(--e-secondary) whitespace-nowrap">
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
                          <div className="space-y-0.5">
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                                tg.status,
                              )}`}
                              title={tg.notes || tg.close_reason || undefined}
                            >
                              {tg.status}
                            </span>
                            {tg.close_reason &&
                              tg.close_reason.toLowerCase() !== tg.status.toLowerCase() && (
                                <div className="text-xs text-(--e-muted)">
                                  {formatExitReason(tg.close_reason)}
                                </div>
                              )}
                          </div>
                        </td>
                        <td
                          className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap"
                          onClick={(e) => e.stopPropagation()}
                          onKeyDown={(e) => e.stopPropagation()}
                        >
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
                      {expanded && (
                        <tr className="border-b border-(--e-hairline) bg-(--e-canvas)/50">
                          <td colSpan={10} className="px-4 py-3">
                            <TradeGroupAuditDetail
                              tg={tg}
                              linkedOrders={linkedOrdersByGroupId.get(tg.id) ?? []}
                            />
                          </td>
                        </tr>
                      )}
                    </Fragment>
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
                  const occSub = opt ? formatOCCSubtitle(pos.symbol) : null
                  const sideLabel = pos.side || (pos.quantity < 0 ? 'short' : 'long')
                  const plVal = pos.unrealized_pl ?? 0
                  const plPctVal = pos.unrealized_pl_pct ?? 0
                  const mktVal = pos.market_value ?? 0

                  return (
                    <tr
                      key={`${pos.symbol}-${sideLabel}-${pos.date_acquired || 'na'}-${pos.quantity}-${pos.cost_basis}`}
                      className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                    >
                      <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                        <div className="font-mono-num font-medium text-(--e-ink)">{pos.symbol}</div>
                        {occSub && (
                          <div className="font-mono-num text-xs text-(--e-muted)">{occSub}</div>
                        )}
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
                {(reconciliation?.items ?? []).map((item) => {
                  const occSub = formatOCCSubtitle(item.contract_symbol)
                  return (
                    <tr
                      key={item.contract_symbol}
                      className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                    >
                      <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                        <div className="font-mono-num font-medium text-(--e-ink)">
                          {item.contract_symbol}
                        </div>
                        {occSub && (
                          <div className="font-mono-num text-xs text-(--e-muted)">{occSub}</div>
                        )}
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
                  )
                })}
              </tbody>
            </table>
          </div>
        ))}
    </>
  )
}
