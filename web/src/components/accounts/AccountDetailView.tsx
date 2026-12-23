import { AlertTriangle, Loader2, Pause, Play, Plus, Trash2, Zap, ZapOff } from 'lucide-react'
import { Link } from 'react-router'
import type {
  AccountEquitySnapshot,
  AccountPortfolio,
  AccountReconciliation,
  AccountStrategy,
  AccountStrategyMode,
  BrokerAccount,
  BrokerAccountOrder,
  ReconciliationItem,
  ScanRun,
  Signal,
  Strategy,
  TradeGroup,
  TradeOrder,
} from '../../lib/api'
import {
  formatCurrency,
  formatETShortDateTime,
  formatPct,
  formatSignedCurrency,
  getStrategyMeta,
  pnlToneClass,
} from '../../lib/format'
import { summarizeScanRunOutcome } from '../../lib/liveDebug'
import { formatSpecSchedule, type SignalExecutionLink } from '../signals/strategyUtils'
import { CopyButton } from '../ui/CopyButton'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import { AccountEquityChart } from './AccountEquityChart'
import { AccountOrdersTab } from './AccountOrdersTab'
import { AccountPositionsTab } from './AccountPositionsTab'
import { AccountSignalsTab } from './AccountSignalsTab'
import {
  type AccountStrategyStats,
  formatFetchedTime,
  formatRunLabel,
  type OrderSubTab,
  type PositionSubTab,
  type SignalSortBy,
  type WorkspaceTab,
} from './accountUtils'
import { EnvBadge } from './EnvBadge'
import { ScanRunsPanel } from './ScanRunsPanel'

export interface AccountDetailViewProps {
  account: BrokerAccount
  selectedStrategyId: number | null
  onSelectStrategyId: (id: number | null) => void

  workspaceTab: WorkspaceTab
  onWorkspaceTabChange: (tab: WorkspaceTab) => void
  posSubTab: PositionSubTab
  onPosSubTabChange: (tab: PositionSubTab) => void
  ordSubTab: OrderSubTab
  onOrdSubTabChange: (tab: OrderSubTab) => void

  // Portfolio
  portfolio: AccountPortfolio | undefined
  portfolioLoading: boolean
  portfolioFetching: boolean
  portfolioError: boolean
  portfolioErrorObj: unknown
  onRetryPortfolio: () => void

  // Attached strategies
  accountBindings: AccountStrategy[]
  accountStrategiesLoading: boolean
  accountStrategiesError: boolean
  accountStrategiesErrorObj: unknown
  onRetryAccountStrategies: () => void
  strategyById: Map<number, Strategy>
  accountStrategyStatsById: Map<number, AccountStrategyStats>
  mutatingBindingKey: string | null
  detachingBindingKey: string | null
  onOpenAttachModal: () => void
  onToggleBindingMode: (
    binding: AccountStrategy,
    nextMode: AccountStrategyMode,
    stratName: string,
  ) => void
  onToggleBindingEnabled: (binding: AccountStrategy) => void
  onRequestDetachBinding: (binding: AccountStrategy, stratName: string) => void

  // Positions
  openGroupsCount: number
  totalTradeGroupsCount: number
  totalRealizedPL: number
  totalCollateralDeployed: number
  groupStatusFilter: string
  onGroupStatusFilterChange: (status: string) => void
  tradeGroups: TradeGroup[]
  allOrders: TradeOrder[]
  tradeGroupsLoading: boolean
  tradeGroupsError: boolean
  tradeGroupsErrorObj: unknown
  onRetryTradeGroups: () => void
  highlightedGroupIds: number[]
  onClearHighlight: () => void
  deletingGroupId: number | null
  onOpenCloseGroup: (tg: TradeGroup) => void
  onOpenMarkGroup: (tg: TradeGroup) => void
  onRequestDeleteGroup: (tg: TradeGroup) => void

  // Scan Runs
  scanRuns: ScanRun[]
  filteredScanRuns: ScanRun[]
  scanRunsLoading: boolean
  scanRunsError: boolean
  scanRunsErrorObj: unknown
  onRetryScanRuns: () => void
  onInspectStrategyRuns: (strategyId: number) => void
  onInspectRunSignals: (runId: number) => void

  // Reconciliation
  activeDriftCount: number
  reconciliation: AccountReconciliation | undefined
  reconciliationLoading: boolean
  reconciliationError: boolean
  reconciliationErrorObj: unknown
  onRetryReconciliation: () => void
  onOpenClaimItem: (contractSymbol: string, deltaQty: number) => void
  onMarkReconciliationItem: (item: ReconciliationItem) => void

  // Signals
  signalsLoaded: boolean
  filteredSignals: Signal[]
  signalsLoading: boolean
  signalsError: boolean
  signalsErrorObj: unknown
  onRetrySignals: () => void
  accountRuns: ScanRun[]
  runById: Map<number, ScanRun>
  signalExecMap: Map<number, SignalExecutionLink>
  onlyExecuted: boolean
  onOnlyExecutedChange: (checked: boolean) => void
  onlyAffordable: boolean
  onOnlyAffordableChange: (checked: boolean) => void
  signalSortBy: SignalSortBy
  onSignalSortByChange: (sort: SignalSortBy) => void
  selectedRunId: string
  onSelectedRunIdChange: (runId: string) => void
  selectedSignalId: number | null
  selectedSignal: Signal | null
  onSelectSignal: (id: number | null) => void

  // Orders
  statusFilter: string
  onStatusFilterChange: (status: string) => void
  orders: TradeOrder[]
  ordersLoading: boolean
  ordersError: boolean
  ordersErrorObj: unknown
  onRetryOrders: () => void
  onRequestCancelOrder: (order: TradeOrder) => void
  onRequestCancelOrderById: (orderId: number) => void
  cancelingOrderId: number | null

  brokerOrders: BrokerAccountOrder[] | undefined
  brokerOrdersLoading: boolean
  brokerOrdersFetching: boolean
  brokerOrdersError: string | null
  onRefreshBrokerOrders: () => void
  onRequestCancelBrokerOrder: (brokerOrderId: string) => void
  cancelingBrokerOrderId: string | null

  // Equity
  equitySnapshots: AccountEquitySnapshot[]
  equityLoading: boolean
  equityError: boolean
  equityErrorObj: unknown
  onRetryEquity: () => void
}

export function AccountDetailView({
  account,
  selectedStrategyId,
  onSelectStrategyId,
  workspaceTab,
  onWorkspaceTabChange,
  posSubTab,
  onPosSubTabChange,
  ordSubTab,
  onOrdSubTabChange,
  portfolio,
  portfolioLoading,
  portfolioFetching,
  portfolioError,
  portfolioErrorObj,
  onRetryPortfolio,
  accountBindings,
  accountStrategiesLoading,
  accountStrategiesError,
  accountStrategiesErrorObj,
  onRetryAccountStrategies,
  strategyById,
  accountStrategyStatsById,
  mutatingBindingKey,
  detachingBindingKey,
  onOpenAttachModal,
  onToggleBindingMode,
  onToggleBindingEnabled,
  onRequestDetachBinding,
  openGroupsCount,
  totalTradeGroupsCount,
  totalRealizedPL,
  totalCollateralDeployed,
  groupStatusFilter,
  onGroupStatusFilterChange,
  tradeGroups,
  allOrders,
  tradeGroupsLoading,
  tradeGroupsError,
  tradeGroupsErrorObj,
  onRetryTradeGroups,
  highlightedGroupIds,
  onClearHighlight,
  deletingGroupId,
  onOpenCloseGroup,
  onOpenMarkGroup,
  onRequestDeleteGroup,
  scanRuns,
  filteredScanRuns,
  scanRunsLoading,
  scanRunsError,
  scanRunsErrorObj,
  onRetryScanRuns,
  onInspectStrategyRuns,
  onInspectRunSignals,
  activeDriftCount,
  reconciliation,
  reconciliationLoading,
  reconciliationError,
  reconciliationErrorObj,
  onRetryReconciliation,
  onOpenClaimItem,
  onMarkReconciliationItem,
  signalsLoaded,
  filteredSignals,
  signalsLoading,
  signalsError,
  signalsErrorObj,
  onRetrySignals,
  accountRuns,
  runById,
  signalExecMap,
  onlyExecuted,
  onOnlyExecutedChange,
  onlyAffordable,
  onOnlyAffordableChange,
  signalSortBy,
  onSignalSortByChange,
  selectedRunId,
  onSelectedRunIdChange,
  selectedSignalId,
  selectedSignal,
  onSelectSignal,
  statusFilter,
  onStatusFilterChange,
  orders,
  ordersLoading,
  ordersError,
  ordersErrorObj,
  onRetryOrders,
  onRequestCancelOrder,
  onRequestCancelOrderById,
  cancelingOrderId,
  brokerOrders,
  brokerOrdersLoading,
  brokerOrdersFetching,
  brokerOrdersError,
  onRefreshBrokerOrders,
  onRequestCancelBrokerOrder,
  cancelingBrokerOrderId,
  equitySnapshots,
  equityLoading,
  equityError,
  equityErrorObj,
  onRetryEquity,
}: AccountDetailViewProps) {
  const ordersBadgeCount =
    workspaceTab === 'orders' && ordSubTab === 'broker' && brokerOrders != null
      ? brokerOrders.length
      : orders.length

  const latestRunByStrategyId = new Map<number, ScanRun>()
  for (const r of scanRuns) {
    if (r.strategy_id != null && !latestRunByStrategyId.has(r.strategy_id)) {
      latestRunByStrategyId.set(r.strategy_id, r)
    }
  }

  const recentRunIssuesCount = filteredScanRuns.filter(
    (r) => summarizeScanRunOutcome(r).hasIssue,
  ).length

  const selectedStrategyName =
    selectedStrategyId !== null
      ? accountBindings.find((b) => b.strategy_id === selectedStrategyId)?.strategy_name ||
        strategyById.get(selectedStrategyId)?.name ||
        `Strategy #${selectedStrategyId}`
      : null

  return (
    <div className="space-y-6">
      {/* Account Identity Strip */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-4 py-3 text-sm">
        <div className="flex items-center gap-2.5 flex-wrap">
          <span className="font-medium text-(--e-ink)">{account.name}</span>
          <EnvBadge env={account.env} provider={account.provider} />
          <span className="inline-flex items-center gap-1 font-mono-num text-xs text-(--e-muted)">
            <span>ID: {account.account_id}</span>
            <CopyButton value={account.account_id} title="Copy account ID" />
          </span>
          {(account.risk_policy?.max_open_positions ?? 0) > 0 && (
            <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)">
              Max Open: {account.risk_policy?.max_open_positions}
            </span>
          )}
          {(account.risk_policy?.max_trades_per_day ?? 0) > 0 && (
            <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)">
              Max/Day: {account.risk_policy?.max_trades_per_day}
            </span>
          )}
        </div>

        <div className="font-mono-num text-xs text-(--e-muted)">
          {portfolioFetching ? (
            <span className="inline-flex items-center gap-1.5">
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
              Fetching live portfolio...
            </span>
          ) : portfolio?.fetched_at ? (
            <span>Updated {formatFetchedTime(portfolio.fetched_at)}</span>
          ) : null}
        </div>
      </div>

      {/* Prominent Drift Alert Banner */}
      {activeDriftCount > 0 && (
        <div className="rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-caution-fill) px-4 py-3 text-sm text-(--e-caution) flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <AlertTriangle className="w-4 h-4 shrink-0" />
            <span>
              <strong className="font-semibold">
                Reconciliation Drift Detected ({activeDriftCount}{' '}
                {activeDriftCount === 1 ? 'contract' : 'contracts'}):
              </strong>{' '}
              Local strategy positions do not match live broker holdings. Automated close orders for
              mismatched contracts are paused until resolved.
            </span>
          </div>
          <button
            type="button"
            onClick={() => onPosSubTabChange('reconciliation')}
            className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-surface) text-(--e-ink) hover:border-(--e-hairline-strong) text-xs font-medium whitespace-nowrap transition-colors"
          >
            Inspect Reconciliation
          </button>
        </div>
      )}

      {/* Portfolio Fetch Error Banner (non-blocking) */}
      {portfolioError && (
        <StatePanel
          kind="error"
          title="Unable to load live balances/positions"
          error={portfolioErrorObj}
          onRetry={onRetryPortfolio}
        />
      )}

      {/* 1. Live Balance KPIs */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-(--e-hairline) rounded-(--r-md) bg-(--e-surface)">
        <div className="p-4 border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Total Equity</p>
          <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
            {portfolio ? formatCurrency(portfolio.balance.total_equity) : '—'}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">Live account equity</p>
        </div>

        <div className="p-4 border-l border-(--e-hairline)">
          <p className="inline-flex items-center gap-1 text-xs font-medium text-(--e-muted)">
            Option Buying Power <InfoTip term="option_bp" />
          </p>
          <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
            {portfolio ? formatCurrency(portfolio.balance.option_buying_power) : '—'}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5 font-mono-num">
            Collateral deployed: {formatCurrency(totalCollateralDeployed, 0)}
          </p>
        </div>

        <div className="p-4 border-t lg:border-t-0 lg:border-l border-(--e-hairline)">
          <p className="text-xs font-medium text-(--e-muted)">Total Cash</p>
          <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
            {portfolio ? formatCurrency(portfolio.balance.total_cash) : '—'}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5">Settled &amp; cash balance</p>
        </div>

        <div className="p-4 border-t lg:border-t-0 border-l border-(--e-hairline)">
          <p className="inline-flex items-center gap-1 text-xs font-medium text-(--e-muted)">
            Unrealized / Realized P&amp;L <InfoTip term="unrealized_pl" />
          </p>
          <p
            className={`font-mono-num text-2xl font-semibold mt-1 ${
              !portfolio ? 'text-(--e-ink)' : pnlToneClass(portfolio.balance.unrealized_pl)
            }`}
          >
            {portfolio ? formatSignedCurrency(portfolio.balance.unrealized_pl) : '—'}
          </p>
          <p className="text-xs text-(--e-secondary) mt-0.5 font-mono-num">
            <span className={pnlToneClass(totalRealizedPL)}>
              Realized: {formatSignedCurrency(totalRealizedPL)}
            </span>
            {portfolio ? ` · Mkt ${formatCurrency(portfolio.balance.market_value, 0)}` : ''}
          </p>
        </div>
      </div>

      {/* 2. Attached Strategies Section */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="font-serif-editorial text-lg text-(--e-ink) inline-flex items-center gap-1.5">
              Attached Strategies <InfoTip term="account_strategy" />
            </h3>
            <p className="text-sm text-(--e-muted) mt-0.5">
              Strategies running on {account.name}. Click a row to filter positions, signals, and
              orders below.
            </p>
          </div>
          <div className="flex items-center gap-2">
            {selectedStrategyId !== null && (
              <button
                type="button"
                onClick={() => onSelectStrategyId(null)}
                className="text-sm text-(--e-secondary) hover:text-(--e-ink) underline"
              >
                Show All Strategies
              </button>
            )}
            <button
              type="button"
              onClick={onOpenAttachModal}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
            >
              <Plus className="w-3.5 h-3.5" />
              Attach Strategy
            </button>
          </div>
        </div>

        {accountStrategiesLoading ? (
          <StatePanel kind="loading" compact message="Loading attached strategies…" />
        ) : accountStrategiesError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              title="Failed to load attached strategies"
              error={accountStrategiesErrorObj}
              onRetry={onRetryAccountStrategies}
            />
          </div>
        ) : accountBindings.length === 0 ? (
          <div className="p-4">
            <StatePanel
              kind="empty"
              compact
              message={
                <>
                  No strategies attached to this account yet. Click{' '}
                  <span className="text-(--e-ink) font-medium">Attach Strategy</span> to start
                  scanning or auto-trading.
                </>
              }
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm text-left border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Mode / Status <InfoTip term="execution_mode" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Last Run (ET) <InfoTip term="scan_diagnostics" />
                    </span>
                  </th>
                  <th className="px-3 py-2.5 font-medium text-right">Open</th>
                  <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                  <th className="px-3 py-2.5 font-medium text-right">Credit / P&amp;L</th>
                  <th className="px-3 py-2.5 font-medium text-right">
                    <span className="inline-flex items-center justify-end gap-1">
                      Est. ROC <InfoTip term="est_roc" />
                    </span>
                  </th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {accountBindings.map((binding) => {
                  const rowKey = `${binding.broker_account_id}-${binding.strategy_id}`
                  const active = selectedStrategyId === binding.strategy_id
                  const strat = strategyById.get(binding.strategy_id)
                  const stats = accountStrategyStatsById.get(binding.strategy_id)
                  const structKey = binding.strategy_structure ?? strat?.structure ?? 'custom'
                  const structLabel = getStrategyMeta(structKey).shortLabel
                  const stratName =
                    binding.strategy_name || strat?.name || `Strategy #${binding.strategy_id}`
                  const nextMode: AccountStrategyMode =
                    binding.mode === 'auto' ? 'signal_only' : 'auto'
                  const isRowMutating = mutatingBindingKey === rowKey
                  const isRowDetaching = detachingBindingKey === rowKey
                  const lastRun = latestRunByStrategyId.get(binding.strategy_id)
                  const lastRunSummary = lastRun ? summarizeScanRunOutcome(lastRun) : null

                  return (
                    <tr
                      key={rowKey}
                      tabIndex={0}
                      onClick={() => onSelectStrategyId(active ? null : binding.strategy_id)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          onSelectStrategyId(active ? null : binding.strategy_id)
                        }
                      }}
                      className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors ${
                        active
                          ? 'bg-(--e-row-active) border-l-2 border-l-(--e-ink)'
                          : 'hover:bg-(--e-row-active)'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-2.5 max-w-[290px]">
                        <Link
                          to={`/strategies/${binding.strategy_id}`}
                          onClick={(e) => e.stopPropagation()}
                          title={stratName}
                          className="block truncate font-medium text-(--e-ink) hover:underline"
                        >
                          {stratName}
                        </Link>
                        <div className="font-mono-num text-xs text-(--e-muted) truncate">
                          {structLabel} ·{' '}
                          {strat ? formatSpecSchedule(strat.spec, { includeTZ: true }) : '—'}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <div className="inline-flex items-center gap-1.5">
                          <span
                            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border ${
                              binding.mode === 'auto'
                                ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
                            }`}
                          >
                            {binding.mode === 'auto' ? 'Auto' : 'Signal Only'}
                          </span>
                          <span
                            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${
                              binding.enabled
                                ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                                : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                            }`}
                          >
                            {binding.enabled ? 'Running' : 'Paused'}
                          </span>
                        </div>
                      </td>
                      <td
                        className="px-3 py-2.5 whitespace-nowrap"
                        onClick={(e) => {
                          if (!lastRun) return
                          e.stopPropagation()
                          onInspectStrategyRuns(binding.strategy_id)
                        }}
                        onKeyDown={(e) => e.stopPropagation()}
                      >
                        {lastRun && lastRunSummary ? (
                          <button
                            type="button"
                            title={lastRunSummary.detail}
                            className="text-left group"
                          >
                            <div className="font-mono-num text-xs text-(--e-secondary) group-hover:text-(--e-ink)">
                              {formatETShortDateTime(lastRun.started_at)}
                            </div>
                            <div
                              className={`font-mono-num text-xs font-medium group-hover:underline ${
                                lastRunSummary.tone === 'profit'
                                  ? 'text-(--e-profit)'
                                  : lastRunSummary.tone === 'caution'
                                    ? 'text-(--e-caution)'
                                    : lastRunSummary.tone === 'loss'
                                      ? 'text-(--e-loss)'
                                      : 'text-(--e-muted)'
                              }`}
                            >
                              {lastRunSummary.label}
                            </div>
                          </button>
                        ) : (
                          <span className="text-xs text-(--e-muted)">No runs yet</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                        {stats?.openPositions ?? 0}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                        {stats?.filledOrders ?? 0}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                        <div className="text-xs text-(--e-profit)">
                          {formatCurrency(stats?.creditCollected ?? 0)}
                        </div>
                        <div
                          className={`text-xs ${pnlToneClass(stats?.realizedPL ?? 0)}`}
                          title="Realized P&L across tracked lots"
                        >
                          {formatSignedCurrency(stats?.realizedPL ?? 0)}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                        {stats && stats.collateralDeployed > 0
                          ? formatPct(stats.estimatedROC)
                          : '—'}
                      </td>
                      <td
                        className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap"
                        onClick={(e) => e.stopPropagation()}
                        onKeyDown={(e) => e.stopPropagation()}
                      >
                        <div className="inline-flex items-center justify-end gap-1">
                          <button
                            type="button"
                            disabled={isRowMutating || isRowDetaching}
                            onClick={() => onToggleBindingMode(binding, nextMode, stratName)}
                            title={`Switch to ${nextMode === 'auto' ? 'Auto' : 'Signal Only'} mode`}
                            aria-label={`Switch ${stratName} to ${nextMode === 'auto' ? 'Auto' : 'Signal Only'} mode`}
                            className={`p-1.5 rounded-(--r-sm) text-(--e-muted) disabled:opacity-50 transition-colors ${
                              nextMode === 'auto'
                                ? 'hover:text-(--e-caution) hover:bg-(--e-caution-fill)'
                                : 'hover:text-(--e-ink) hover:bg-(--e-subtle)'
                            }`}
                          >
                            {nextMode === 'auto' ? (
                              <Zap className="w-4 h-4" />
                            ) : (
                              <ZapOff className="w-4 h-4" />
                            )}
                          </button>
                          <button
                            type="button"
                            disabled={isRowMutating || isRowDetaching}
                            onClick={() => onToggleBindingEnabled(binding)}
                            title={binding.enabled ? 'Pause strategy' : 'Resume strategy'}
                            aria-label={`${binding.enabled ? 'Pause' : 'Resume'} ${stratName} on ${account.name}`}
                            className={`p-1.5 rounded-(--r-sm) text-(--e-muted) disabled:opacity-50 transition-colors ${
                              binding.enabled
                                ? 'hover:text-(--e-ink) hover:bg-(--e-subtle)'
                                : 'hover:text-(--e-profit) hover:bg-(--e-profit-fill)'
                            }`}
                          >
                            {binding.enabled ? (
                              <Pause className="w-4 h-4" />
                            ) : (
                              <Play className="w-4 h-4" />
                            )}
                          </button>
                          <button
                            type="button"
                            disabled={isRowMutating || isRowDetaching}
                            onClick={() => onRequestDetachBinding(binding, stratName)}
                            aria-label={`Detach ${stratName} from ${account.name}`}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors"
                            title="Detach strategy"
                          >
                            {isRowDetaching ? (
                              <Loader2 className="w-4 h-4 animate-spin" />
                            ) : (
                              <Trash2 className="w-4 h-4" />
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
        )}
      </div>

      {/* Active Strategy Filter Bar */}
      {selectedStrategyName && (
        <div className="rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) px-4 py-2 flex flex-wrap items-center justify-between gap-2 text-xs">
          <span className="text-(--e-secondary)">
            Filtering workspace by:{' '}
            <strong className="text-(--e-ink) font-medium">{selectedStrategyName}</strong>
          </span>
          <button
            type="button"
            onClick={() => onSelectStrategyId(null)}
            className="text-(--e-ink) underline hover:opacity-80"
          >
            Clear filter
          </button>
        </div>
      )}

      {/* 3. Main 5-Tab Workspace: Positions | Scan Runs | Signals | Orders | Equity */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        {/* Workspace Primary Tab Bar */}
        <div className="px-4 pt-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div
            role="tablist"
            aria-label="Account workspace sections"
            className="flex items-center gap-6 overflow-x-auto whitespace-nowrap"
          >
            <button
              type="button"
              role="tab"
              aria-selected={workspaceTab === 'positions'}
              onClick={() => onWorkspaceTabChange('positions')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors inline-flex items-center gap-1.5 ${
                workspaceTab === 'positions'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              <span>Positions</span>
              <span className="font-mono-num text-xs text-(--e-muted)">({openGroupsCount})</span>
              {activeDriftCount > 0 && (
                <span className="w-1.5 h-1.5 rounded-full bg-(--e-caution)" />
              )}
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={workspaceTab === 'runs'}
              onClick={() => onWorkspaceTabChange('runs')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors inline-flex items-center gap-1.5 ${
                workspaceTab === 'runs'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              <span>Scan Runs</span>
              <span className="font-mono-num text-xs text-(--e-muted)">
                ({filteredScanRuns.length})
              </span>
              {recentRunIssuesCount > 0 && (
                <span
                  className="w-1.5 h-1.5 rounded-full bg-(--e-loss)"
                  title={`${recentRunIssuesCount} run(s) with errors or warnings`}
                />
              )}
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={workspaceTab === 'signals'}
              onClick={() => onWorkspaceTabChange('signals')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                workspaceTab === 'signals'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Signals
              {signalsLoaded && (
                <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                  ({filteredSignals.length})
                </span>
              )}
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={workspaceTab === 'orders'}
              onClick={() => onWorkspaceTabChange('orders')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                workspaceTab === 'orders'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Orders{' '}
              <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                ({ordersBadgeCount})
              </span>
            </button>

            <button
              type="button"
              role="tab"
              aria-selected={workspaceTab === 'equity'}
              onClick={() => onWorkspaceTabChange('equity')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                workspaceTab === 'equity'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Equity
            </button>
          </div>

          {/* Contextual Controls per Primary Tab */}
          {workspaceTab === 'signals' && (
            <div className="flex flex-wrap items-center gap-3 pb-2.5">
              <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={onlyExecuted}
                  onChange={(e) => onOnlyExecutedChange(e.target.checked)}
                  className="accent-(--e-ink)"
                />
                Executed Only
              </label>

              <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={onlyAffordable}
                  onChange={(e) => onOnlyAffordableChange(e.target.checked)}
                  className="accent-(--e-ink)"
                />
                Affordable Only
              </label>

              <select
                value={signalSortBy}
                onChange={(e) => onSignalSortByChange(e.target.value as SignalSortBy)}
                aria-label="Sort signals"
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                title="Sort signals"
              >
                <option value="newest">Sort: Newest Runs</option>
                <option value="strategy">Sort: Strategy Rank</option>
                <option value="risk_adjusted">Sort: Risk-Adj (AR × POP)</option>
                <option value="pop">Sort: POP</option>
                <option value="annual_return">Sort: Ann. Yield</option>
              </select>

              <select
                value={selectedRunId}
                onChange={(e) => onSelectedRunIdChange(e.target.value)}
                aria-label="Filter by scan run"
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                title="Filter by scan run"
              >
                <option value="all">All Runs</option>
                {accountRuns.map((run) => (
                  <option key={run.id} value={String(run.id)}>
                    {formatRunLabel(run)}
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>

        {/* WORKSPACE TAB 1: POSITIONS */}
        {workspaceTab === 'positions' && (
          <AccountPositionsTab
            posSubTab={posSubTab}
            onPosSubTabChange={onPosSubTabChange}
            groupStatusFilter={groupStatusFilter}
            onGroupStatusFilterChange={onGroupStatusFilterChange}
            tradeGroups={tradeGroups}
            totalTradeGroupsCount={totalTradeGroupsCount}
            allOrders={allOrders}
            tradeGroupsLoading={tradeGroupsLoading}
            tradeGroupsError={tradeGroupsError}
            tradeGroupsErrorObj={tradeGroupsErrorObj}
            onRetryTradeGroups={onRetryTradeGroups}
            portfolio={portfolio}
            portfolioLoading={portfolioLoading}
            portfolioError={portfolioError}
            portfolioErrorObj={portfolioErrorObj}
            onRetryPortfolio={onRetryPortfolio}
            reconciliation={reconciliation}
            reconciliationLoading={reconciliationLoading}
            reconciliationError={reconciliationError}
            reconciliationErrorObj={reconciliationErrorObj}
            onRetryReconciliation={onRetryReconciliation}
            activeDriftCount={activeDriftCount}
            highlightedGroupIds={highlightedGroupIds}
            onClearHighlight={onClearHighlight}
            deletingGroupId={deletingGroupId}
            onOpenCloseGroup={onOpenCloseGroup}
            onOpenMarkGroup={onOpenMarkGroup}
            onRequestDeleteGroup={onRequestDeleteGroup}
            onOpenClaimItem={onOpenClaimItem}
            onMarkReconciliationItem={onMarkReconciliationItem}
          />
        )}

        {/* WORKSPACE TAB 2: SCAN RUNS & DIAGNOSTICS */}
        {workspaceTab === 'runs' && (
          <ScanRunsPanel
            runs={filteredScanRuns}
            isLoading={scanRunsLoading}
            isError={scanRunsError}
            error={scanRunsErrorObj}
            onRetry={onRetryScanRuns}
            showStrategyColumn
            onInspectRunSignals={onInspectRunSignals}
            emptyMessage="No scheduled scan runs delivered to this account yet."
          />
        )}

        {/* WORKSPACE TAB 3: SIGNALS */}
        {workspaceTab === 'signals' && (
          <AccountSignalsTab
            signals={filteredSignals}
            isLoading={signalsLoading}
            isError={signalsError}
            error={signalsErrorObj}
            onRetry={onRetrySignals}
            selectedRunId={selectedRunId}
            onClearRunFilter={() => onSelectedRunIdChange('all')}
            runById={runById}
            signalExecMap={signalExecMap}
            selectedSignalId={selectedSignalId}
            selectedSignal={selectedSignal}
            onSelectSignal={onSelectSignal}
            onCloseGroup={onOpenCloseGroup}
            onMarkGroup={onOpenMarkGroup}
            onRequestCancelOrderById={onRequestCancelOrderById}
            cancelingOrderId={cancelingOrderId}
          />
        )}

        {/* WORKSPACE TAB 4: ORDERS */}
        {workspaceTab === 'orders' && (
          <AccountOrdersTab
            ordSubTab={ordSubTab}
            onOrdSubTabChange={onOrdSubTabChange}
            statusFilter={statusFilter}
            onStatusFilterChange={onStatusFilterChange}
            orders={orders}
            allOrders={allOrders}
            ordersLoading={ordersLoading}
            ordersError={ordersError}
            ordersErrorObj={ordersErrorObj}
            onRetryOrders={onRetryOrders}
            onRequestCancelOrder={onRequestCancelOrder}
            cancelingOrderId={cancelingOrderId}
            brokerOrders={brokerOrders}
            brokerOrdersLoading={brokerOrdersLoading}
            brokerOrdersFetching={brokerOrdersFetching}
            brokerOrdersError={brokerOrdersError}
            onRefreshBrokerOrders={onRefreshBrokerOrders}
            onRequestCancelBrokerOrder={onRequestCancelBrokerOrder}
            cancelingBrokerOrderId={cancelingBrokerOrderId}
          />
        )}

        {/* WORKSPACE TAB 4: EQUITY */}
        {workspaceTab === 'equity' &&
          (equityLoading ? (
            <StatePanel kind="loading" compact message="Loading account equity history…" />
          ) : equityError ? (
            <div className="p-4">
              <StatePanel
                kind="error"
                title="Failed to load equity snapshots"
                error={equityErrorObj}
                onRetry={onRetryEquity}
              />
            </div>
          ) : (
            <AccountEquityChart snapshots={equitySnapshots} />
          ))}
      </div>
    </div>
  )
}
