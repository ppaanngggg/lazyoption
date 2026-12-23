import { useQuery } from '@tanstack/react-query'
import { Loader2, X, XCircle } from 'lucide-react'
import { api, type Signal, type TradeGroup } from '../../lib/api'
import {
  formatCurrency,
  formatETDateTime,
  formatPct,
  formatSignedCurrency,
  formatSignedOptionPrice,
  getStrategyMeta,
  humanizeEnum,
  isCancelableOrderStatus,
  pnlToneClass,
  statusBadgeClass,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { formatExitReason } from '../../lib/strategyMeta'
import { PayoffChart } from '../charts/PayoffChart'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import type { SignalExecutionLink } from './strategyUtils'

interface SignalDetailPanelProps {
  signal: Signal
  executionLink?: SignalExecutionLink
  onCloseGroup?: (group: TradeGroup) => void
  onMarkGroup?: (group: TradeGroup) => void
  onCancelOrder?: (orderId: number) => void
  cancelingOrderId?: number | null
  onClose: () => void
}

export function SignalDetailPanel({
  signal,
  executionLink,
  onCloseGroup,
  onMarkGroup,
  onCancelOrder,
  cancelingOrderId,
  onClose,
}: SignalDetailPanelProps) {
  const payoffQuery = useQuery({
    queryKey: queryKeys.signalPayoff(signal.id),
    queryFn: () => api.getSignalPayoff(signal.id),
  })

  const strategyMeta = getStrategyMeta(signal.structure)
  const breakevensList = payoffQuery.data?.breakevens ?? signal.breakevens ?? []
  const spotPrice = payoffQuery.data?.underlying_price ?? signal.underlying_price

  return (
    <div className="flex flex-col">
      {/* Header */}
      <div className="px-5 py-4 border-b border-(--e-hairline) flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-baseline gap-2.5">
            <h3 className="font-serif-editorial text-2xl font-normal text-(--e-ink)">
              {signal.symbol}
            </h3>
            <span className="text-sm text-(--e-secondary) font-mono-num">
              ${signal.underlying_price.toFixed(2)}
            </span>
            <span
              className={`inline-flex items-center px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${strategyMeta.badgeClass}`}
            >
              {strategyMeta.shortLabel}
            </span>
            {!signal.sufficient_bp && (
              <span className="text-xs font-mono-num font-medium text-(--e-loss)">
                Insufficient BP
              </span>
            )}
          </div>
          <p className="text-xs text-(--e-muted) font-mono-num mt-1">
            Exp {signal.expiration} ({signal.dte} DTE) · Valuation:{' '}
            <span className="text-(--e-secondary)">{humanizeEnum(signal.valuation_mode)}</span>
          </p>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
            title="Close detail panel"
            aria-label="Close detail panel"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </div>

      <div className="p-5 space-y-5">
        {/* Compact 2x3 Key-Value Ledger */}
        <div className="grid grid-cols-2 border border-(--e-hairline) rounded-(--r-sm)">
          <div className="p-3 border-b border-r border-(--e-hairline)">
            <p className="text-xs text-(--e-muted)">
              {signal.net_credit < 0 ? 'Net Debit' : 'Net Credit'}
            </p>
            <p
              className={`font-mono-num text-base font-semibold mt-0.5 ${
                signal.net_credit < 0 ? 'text-(--e-ink)' : 'text-(--e-profit)'
              }`}
            >
              {formatSignedOptionPrice(signal.net_credit)}
            </p>
          </div>
          <div className="p-3 border-b border-(--e-hairline)">
            <p className="text-xs text-(--e-muted)">Ann. Yield</p>
            <p className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
              {formatPct(signal.annual_return)}
            </p>
          </div>
          <div className="p-3 border-b border-r border-(--e-hairline)">
            <p className="inline-flex items-center gap-1 text-xs text-(--e-muted)">
              POP <InfoTip term="pop" />
            </p>
            <p className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
              {formatPct(signal.pop ?? 0)}
            </p>
          </div>
          <div className="p-3 border-b border-(--e-hairline)">
            <p className="text-xs text-(--e-muted)">Max Loss</p>
            <p className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
              {formatCurrency(signal.max_loss || signal.collateral, 0)}
            </p>
          </div>
          <div className="p-3 border-r border-(--e-hairline)">
            <p className="inline-flex items-center gap-1 text-xs text-(--e-muted)">
              AR × POP <InfoTip term="rank_by" />
            </p>
            <p className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
              {formatPct(signal.annual_return * (signal.pop ?? 0))}
            </p>
          </div>
          <div className="p-3">
            <p className="text-xs text-(--e-muted)">Delta / Theta</p>
            <p className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
              {signal.net_delta.toFixed(2)}Δ · {signal.net_theta >= 0 ? '+' : ''}
              {signal.net_theta.toFixed(2)}θ
            </p>
          </div>
        </div>

        {/* Linked Positions & Orders for this Signal */}
        {executionLink &&
          (executionLink.tradeGroups.length > 0 || executionLink.orders.length > 0) && (
            <div className="space-y-3">
              {executionLink.tradeGroups.length > 0 && (
                <div className="space-y-2">
                  <h4 className="text-sm font-medium text-(--e-secondary)">
                    Linked Position{executionLink.tradeGroups.length > 1 ? 's' : ''} (
                    {executionLink.tradeGroups.length})
                  </h4>
                  <div className="space-y-2">
                    {executionLink.tradeGroups.map((tg) => (
                      <div
                        key={tg.id}
                        className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3 space-y-2"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2 min-w-0">
                            <span className="font-mono-num text-sm font-semibold text-(--e-ink)">
                              Group #{tg.id}
                            </span>
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${statusBadgeClass(tg.status)}`}
                            >
                              {humanizeEnum(tg.status)}
                            </span>
                            <span className="text-xs font-mono-num text-(--e-muted)">
                              Qty {tg.remaining_quantity}/{tg.open_quantity}
                            </span>
                          </div>
                          {tg.status === 'open' && (onCloseGroup || onMarkGroup) && (
                            <div className="flex items-center gap-1.5 shrink-0">
                              {onCloseGroup && (
                                <button
                                  type="button"
                                  onClick={() => onCloseGroup(tg)}
                                  className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
                                >
                                  Close
                                </button>
                              )}
                              {onMarkGroup && (
                                <button
                                  type="button"
                                  onClick={() => onMarkGroup(tg)}
                                  className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-secondary) hover:text-(--e-ink) transition-colors"
                                >
                                  Mark
                                </button>
                              )}
                            </div>
                          )}
                        </div>

                        <div className="grid grid-cols-3 gap-2 text-xs font-mono-num">
                          <div>
                            <span className="text-(--e-muted) block">
                              {tg.entry_credit < 0 ? 'Entry Debit' : 'Entry Credit'}
                            </span>
                            <span
                              className={
                                tg.entry_credit < 0
                                  ? 'text-(--e-ink) font-medium'
                                  : 'text-(--e-profit) font-medium'
                              }
                            >
                              {formatSignedCurrency(tg.entry_credit)}
                            </span>
                          </div>
                          <div>
                            <span className="inline-flex items-center gap-1 text-(--e-muted)">
                              Collateral <InfoTip term="collateral" />
                            </span>
                            <span className="text-(--e-ink) block">
                              {formatCurrency(tg.collateral, 0)}
                            </span>
                          </div>
                          <div>
                            <span className="text-(--e-muted) block">Realized P&amp;L</span>
                            <span className={`font-medium ${pnlToneClass(tg.realized_pl)}`}>
                              {formatSignedCurrency(tg.realized_pl)}
                            </span>
                          </div>
                        </div>

                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-(--e-muted) font-mono-num">
                          <span>Opened {formatETDateTime(tg.opened_at)}</span>
                          {tg.closed_at && (
                            <span>
                              Closed {formatETDateTime(tg.closed_at)}
                              {tg.close_reason ? ` · ${formatExitReason(tg.close_reason)}` : ''}
                            </span>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {executionLink.orders.length > 0 && (
                <div className="space-y-2">
                  <h4 className="text-sm font-medium text-(--e-secondary)">
                    Linked Order{executionLink.orders.length > 1 ? 's' : ''} (
                    {executionLink.orders.length})
                  </h4>
                  <div className="rounded-(--r-sm) border border-(--e-hairline) divide-y divide-(--e-hairline) bg-(--e-canvas)">
                    {executionLink.orders.map((ord) => (
                      <div key={ord.id} className="px-3 py-2.5 text-sm space-y-1">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2 min-w-0 flex-wrap">
                            <span className="font-mono-num text-xs text-(--e-ink) font-medium">
                              #{ord.broker_order_id || ord.id}
                            </span>
                            <span className="text-xs font-mono-num text-(--e-muted)">
                              {humanizeEnum(ord.order_intent || 'open')}
                            </span>
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${statusBadgeClass(ord.status)}`}
                            >
                              {humanizeEnum(ord.status)}
                            </span>
                            <span className="text-xs font-mono-num text-(--e-secondary)">
                              {ord.filled_quantity ?? 0}/{ord.quantity}x
                            </span>
                          </div>
                          {onCancelOrder && isCancelableOrderStatus(ord.status) && (
                            <button
                              type="button"
                              onClick={() => onCancelOrder(ord.id)}
                              disabled={cancelingOrderId === ord.id}
                              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-loss)/35 text-xs text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors shrink-0"
                            >
                              {cancelingOrderId === ord.id ? (
                                <Loader2 className="w-3 h-3 animate-spin" />
                              ) : (
                                <XCircle className="w-3 h-3" />
                              )}
                              Cancel
                            </button>
                          )}
                        </div>
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-mono-num text-(--e-muted)">
                          <span>
                            Limit {formatCurrency(ord.limit_price)}
                            {ord.avg_fill_price > 0
                              ? ` · Fill ${formatCurrency(ord.avg_fill_price)}`
                              : ''}
                          </span>
                          <span>{formatETDateTime(ord.created_at)}</span>
                        </div>
                        {ord.error_msg && (
                          <p className="text-xs text-(--e-loss)">{ord.error_msg}</p>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

        {/* Expiration Payoff Curve */}
        <div className="space-y-1.5">
          <div className="flex items-center justify-between text-sm">
            <span className="font-medium text-(--e-secondary)">Payoff</span>
            <span className="font-mono-num text-xs text-(--e-muted)">
              BE{breakevensList.length > 1 ? 's' : ''}{' '}
              {breakevensList.length > 0
                ? breakevensList.map((b) => `$${b.toFixed(2)}`).join(' / ')
                : '—'}
            </span>
          </div>

          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-2">
            {payoffQuery.isLoading ? (
              <StatePanel kind="loading" compact message="Loading payoff curve…" />
            ) : payoffQuery.isError ? (
              <StatePanel
                kind="error"
                compact
                error={payoffQuery.error}
                onRetry={() => payoffQuery.refetch()}
              />
            ) : (
              <PayoffChart
                points={payoffQuery.data?.series ?? []}
                spot={spotPrice}
                breakevens={breakevensList}
                height={230}
                showZoomControls
              />
            )}
          </div>
        </div>

        {/* Multi-Leg Breakdown Table */}
        <div className="space-y-2">
          <h4 className="text-sm font-medium text-(--e-secondary)">Legs ({signal.legs.length})</h4>
          <div className="rounded-(--r-sm) border border-(--e-hairline) overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="px-3 py-2 font-medium">Side</th>
                  <th className="px-3 py-2 font-medium">Type</th>
                  <th className="px-3 py-2 font-medium text-right">Strike</th>
                  <th className="px-3 py-2 font-medium text-right">Bid / Ask / Mid</th>
                  <th className="px-3 py-2 font-medium text-right">Delta</th>
                  <th className="px-3 py-2 font-medium text-right">OI</th>
                  <th className="px-3 py-2 font-medium text-right">Spread</th>
                </tr>
              </thead>
              <tbody>
                {signal.legs.map((leg) => (
                  <tr
                    key={leg.leg_index}
                    className="border-b last:border-b-0 border-(--e-hairline)"
                  >
                    <td className="px-3 py-2 font-mono-num uppercase">
                      <span
                        className={
                          leg.action === 'sell'
                            ? 'text-(--e-profit) font-semibold'
                            : 'text-(--e-secondary) font-semibold'
                        }
                      >
                        {leg.action}
                      </span>
                    </td>
                    <td className="px-3 py-2 uppercase text-(--e-secondary) font-mono-num">
                      {leg.option_type}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-(--e-ink)">
                      ${leg.strike.toFixed(2)}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-(--e-muted) whitespace-nowrap">
                      {leg.bid.toFixed(2)} / {leg.ask.toFixed(2)} /{' '}
                      <span className="text-(--e-ink)">{leg.mid.toFixed(2)}</span>
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-(--e-secondary)">
                      {leg.delta.toFixed(2)}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-(--e-secondary)">
                      {leg.open_interest.toLocaleString()}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-(--e-secondary)">
                      {formatPct(leg.spread_pct, 1)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  )
}
