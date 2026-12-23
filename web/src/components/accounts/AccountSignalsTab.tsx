import type { ScanRun, Signal, TradeGroup } from '../../lib/api'
import {
  formatCurrency,
  formatETShortDateTime,
  formatLegsSummary,
  formatOptionPrice,
  formatPct,
  formatSignedCurrency,
  pnlToneClass,
  statusBadgeClass,
} from '../../lib/format'
import { SignalDetailPanel } from '../signals/SignalDetailPanel'
import type { SignalExecutionLink } from '../signals/strategyUtils'
import { BACKDROP_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'
import { useBodyScrollLock, useEscapeOverlay } from '../ui/overlayStack'
import { StatePanel } from '../ui/StatePanel'
import { ScanRunDiagnosticDetail } from './ScanRunsPanel'

export interface AccountSignalsTabProps {
  signals: Signal[]
  isLoading: boolean
  isError: boolean
  error: unknown
  onRetry: () => void
  selectedRunId: string
  onClearRunFilter: () => void
  runById: Map<number, ScanRun>
  signalExecMap: Map<number, SignalExecutionLink>
  selectedSignalId: number | null
  selectedSignal: Signal | null
  onSelectSignal: (id: number | null) => void
  onCloseGroup: (tg: TradeGroup) => void
  onMarkGroup: (tg: TradeGroup) => void
  onRequestCancelOrderById: (orderId: number) => void
  cancelingOrderId: number | null
}

export function AccountSignalsTab({
  signals,
  isLoading,
  isError,
  error,
  onRetry,
  selectedRunId,
  onClearRunFilter,
  runById,
  signalExecMap,
  selectedSignalId,
  selectedSignal,
  onSelectSignal,
  onCloseGroup,
  onMarkGroup,
  onRequestCancelOrderById,
  cancelingOrderId,
}: AccountSignalsTabProps) {
  useBodyScrollLock(selectedSignal !== null)
  useEscapeOverlay(selectedSignal !== null, () => onSelectSignal(null))

  const selectedRun = selectedRunId !== 'all' ? (runById.get(Number(selectedRunId)) ?? null) : null

  return (
    <>
      <div className="min-w-0">
        {isLoading ? (
          <StatePanel kind="loading" compact message="Loading signals…" />
        ) : isError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Failed to load signals"
              error={error}
              onRetry={onRetry}
            />
          </div>
        ) : signals.length === 0 ? (
          selectedRun ? (
            <div className="p-4 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) px-3.5 py-2.5 text-sm text-(--e-caution)">
                <span>
                  Run <span className="font-mono-num font-semibold">#{selectedRun.id}</span>
                  {selectedRun.strategy_name ? ` (${selectedRun.strategy_name})` : ''} produced 0
                  signals. See diagnostics below.
                </span>
                <button
                  type="button"
                  onClick={onClearRunFilter}
                  className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-surface) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                >
                  Show All Runs
                </button>
              </div>
              <ScanRunDiagnosticDetail run={selectedRun} />
            </div>
          ) : (
            <div className="p-4">
              <StatePanel
                kind="empty"
                title="No signals yet"
                message="Signals delivered to this account during scheduled scans will appear here. Check the Scan Runs tab to see why any scheduled runs produced 0 signals."
              />
            </div>
          )
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Time (ET) / Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Ticker</th>
                  <th className="px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Exp / Legs <InfoTip term="dte" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                  <th className="px-3 py-2.5 font-medium text-right">Risk</th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center gap-1">
                      POP / Yield <InfoTip term="pop" />
                    </span>
                  </th>
                  <th className="pl-3 pr-4 py-2.5 font-medium">Outcome</th>
                </tr>
              </thead>
              <tbody>
                {signals.map((sig) => {
                  const active = sig.id === selectedSignalId
                  const link = signalExecMap.get(sig.id)
                  const primaryGroup = link?.tradeGroups[0] ?? null
                  const primaryOrder = link?.openOrders[0] ?? null
                  const runInfo = runById.get(sig.run_id)
                  const stratLabel =
                    sig.strategy_name ||
                    runInfo?.strategy_name ||
                    (sig.strategy_id != null ? `Strategy #${sig.strategy_id}` : '')
                  return (
                    <tr
                      key={sig.id}
                      tabIndex={0}
                      onClick={() => onSelectSignal(sig.id)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          onSelectSignal(sig.id)
                        }
                      }}
                      className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors ${
                        active
                          ? 'bg-(--e-row-active) border-l-2 border-l-(--e-ink)'
                          : 'hover:bg-(--e-row-active)'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                        <div className="text-(--e-ink) font-mono-num text-xs">
                          {formatETShortDateTime(sig.created_at || runInfo?.started_at)}
                        </div>
                        <div className="text-xs text-(--e-muted) flex items-center gap-1.5">
                          <span className="font-mono-num">Run #{sig.run_id}</span>
                          {stratLabel && (
                            <span className="truncate max-w-[165px]" title={stratLabel}>
                              · {stratLabel}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <div className="font-semibold text-(--e-ink)">{sig.symbol}</div>
                        <div className="text-xs text-(--e-muted) font-mono-num">
                          ${sig.underlying_price.toFixed(2)}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 max-w-[260px]">
                        <div className="flex items-center gap-1.5 text-xs font-mono-num">
                          <span className="text-(--e-ink)">{sig.expiration}</span>
                          {sig.dte === 0 ? (
                            <span className="text-(--e-caution) font-semibold">0DTE</span>
                          ) : (
                            <span className="text-(--e-muted)">{sig.dte}d</span>
                          )}
                        </div>
                        <div
                          className="font-mono-num text-xs text-(--e-muted) truncate"
                          title={formatLegsSummary(sig.legs)}
                        >
                          {formatLegsSummary(sig.legs)}
                        </div>
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num font-medium whitespace-nowrap ${
                          sig.net_credit < 0 ? 'text-(--e-secondary)' : 'text-(--e-profit)'
                        }`}
                      >
                        {formatOptionPrice(sig.net_credit)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                        {formatCurrency(sig.max_loss || sig.collateral, 0)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                        <div className="font-semibold text-(--e-ink)">
                          {formatPct(sig.annual_return)}
                        </div>
                        <div className="text-xs text-(--e-muted)">
                          POP {formatPct(sig.pop ?? 0)}
                        </div>
                      </td>
                      <td className="pl-3 pr-4 py-2.5 whitespace-nowrap">
                        {primaryGroup ? (
                          <div className="space-y-0.5">
                            <span
                              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(
                                primaryGroup.status,
                              )}`}
                            >
                              {primaryGroup.status} · {primaryGroup.remaining_quantity}/
                              {primaryGroup.open_quantity}x
                            </span>
                            <div className="text-xs font-mono-num">
                              {primaryGroup.status === 'open' ? (
                                <span className="text-(--e-muted)">
                                  Entry {formatCurrency(primaryGroup.entry_credit)}
                                </span>
                              ) : (
                                <span className={pnlToneClass(primaryGroup.realized_pl)}>
                                  P&amp;L {formatSignedCurrency(primaryGroup.realized_pl)}
                                </span>
                              )}
                            </div>
                          </div>
                        ) : primaryOrder ? (
                          <div className="space-y-0.5">
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(
                                primaryOrder.status,
                              )}`}
                            >
                              Order {primaryOrder.status}
                            </span>
                            <div className="text-xs font-mono-num text-(--e-muted)">
                              {primaryOrder.quantity}x @{' '}
                              {formatCurrency(
                                primaryOrder.avg_fill_price || primaryOrder.limit_price,
                              )}
                            </div>
                          </div>
                        ) : (
                          <span className="text-xs text-(--e-muted)">Not executed</span>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Slide-over Signal Inspector Drawer (works at every viewport width) */}
      {selectedSignal && (
        <div className="fixed inset-0 z-40 flex justify-end">
          <button
            type="button"
            tabIndex={-1}
            aria-label="Close signal details"
            className={BACKDROP_CLASS}
            onClick={() => onSelectSignal(null)}
          />
          <aside className="relative z-10 w-full max-w-xl h-full overflow-y-auto bg-(--e-surface) border-l border-(--e-hairline)">
            <SignalDetailPanel
              signal={selectedSignal}
              executionLink={signalExecMap.get(selectedSignal.id)}
              onCloseGroup={onCloseGroup}
              onMarkGroup={onMarkGroup}
              onCancelOrder={onRequestCancelOrderById}
              cancelingOrderId={cancelingOrderId}
              onClose={() => onSelectSignal(null)}
            />
          </aside>
        </div>
      )}
    </>
  )
}
