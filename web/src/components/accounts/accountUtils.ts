import type { QueryClient } from '@tanstack/react-query'
import type { BrokerAccount, ScanRun, TradeOrder } from '../../lib/api'
import { formatETShortDateTime, formatETTimeSeconds, OCC_OPTION_RE } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'

export const WORKSPACE_TABS = ['positions', 'runs', 'signals', 'orders', 'equity'] as const
export type WorkspaceTab = (typeof WORKSPACE_TABS)[number]

export const POSITION_SUB_TABS = ['strategy', 'broker', 'reconciliation'] as const
export type PositionSubTab = (typeof POSITION_SUB_TABS)[number]

export const ORDER_SUB_TABS = ['strategy', 'broker'] as const
export type OrderSubTab = (typeof ORDER_SUB_TABS)[number]

export const ORDER_STATUS_OPTIONS = [
  { value: '', label: 'All Statuses' },
  { value: 'open', label: 'Open' },
  { value: 'filled', label: 'Filled' },
  { value: 'canceled', label: 'Canceled' },
  { value: 'rejected', label: 'Rejected' },
] as const

export const ORDER_STATUS_VALUES = ['', 'open', 'filled', 'canceled', 'rejected'] as const
export const GROUP_STATUS_VALUES = ['open', 'closed', 'expired', 'assigned', 'all'] as const
export const SIGNAL_SORT_OPTIONS = [
  'newest',
  'strategy',
  'risk_adjusted',
  'pop',
  'annual_return',
] as const
export type SignalSortBy = (typeof SIGNAL_SORT_OPTIONS)[number]

const WORKING_ORDER_STATUSES = new Set([
  'open',
  'partially_filled',
  'pending',
  'pending_new',
  'pending_cancel',
  'submitting',
  'accepted',
  'new',
  'held',
])

const DEBIT_STRUCTURES = new Set([
  'long_call',
  'long_put',
  'bull_call_spread',
  'bear_put_spread',
  'long_strangle',
  'long_straddle',
])

export interface AccountOverviewRow {
  account: BrokerAccount
  strategyCount: number
  runningCount: number
  autoCount: number
  driftCount: number
  openPositions: number
  totalOrders: number
  filledOrders: number
  openOrders: number
  creditCollected: number
  collateralDeployed: number
}

export interface AccountStrategyStats {
  openPositions: number
  filledOrders: number
  creditCollected: number
  realizedPL: number
  collateralDeployed: number
  estimatedROC: number
}

export function isOptionSymbol(symbol: string): boolean {
  return OCC_OPTION_RE.test(symbol.trim().toUpperCase())
}

export function isWorkingOrderStatus(status: string): boolean {
  return WORKING_ORDER_STATUSES.has(status.trim().toLowerCase())
}

export function isOpeningCreditOrder(ord: TradeOrder): boolean {
  if ((ord.order_intent || 'open').trim().toLowerCase() === 'close') {
    return false
  }
  const ot = (ord.order_type || '').trim().toLowerCase()
  if (ot === 'debit') return false
  if (ot === 'credit') return true
  if (DEBIT_STRUCTURES.has((ord.structure || '').trim().toLowerCase())) {
    return false
  }
  if (ord.legs && ord.legs.length === 1) {
    const act = (ord.legs[0].action || '').trim().toLowerCase()
    return act === 'sell' || act === 'sell_to_open'
  }
  if (ord.legs && ord.legs.length > 1) {
    let netMid = 0
    for (const leg of ord.legs) {
      const sign = (leg.action || '').trim().toLowerCase().startsWith('sell') ? 1 : -1
      const mid = leg.mid > 0 ? leg.mid : (leg.bid + leg.ask) / 2
      netMid += sign * mid * Math.max(1, leg.quantity || 1)
    }
    if (Math.abs(netMid) > 1e-9) {
      return netMid > 0
    }
  }
  return true
}

export function openingOrderCreditCollected(ord: TradeOrder): number {
  if (!isOpeningCreditOrder(ord)) return 0
  const status = ord.status.trim().toLowerCase()
  const filledQty =
    (ord.filled_quantity ?? 0) > 0
      ? (ord.filled_quantity as number)
      : status === 'filled'
        ? ord.quantity
        : 0
  if (filledQty <= 0) return 0
  const ot = (ord.order_type || '').trim().toLowerCase()
  const price = ord.avg_fill_price > 0 ? ord.avg_fill_price : ot !== 'market' ? ord.limit_price : 0
  if (price <= 0) return 0
  return price * 100 * filledQty
}

export function inferOrderCashflowTag(ord: TradeOrder): 'CR' | 'DB' {
  const ot = (ord.order_type || '').trim().toLowerCase()
  if (ot === 'debit') return 'DB'
  if (ot === 'credit') return 'CR'
  if (ord.legs && ord.legs.length === 1) {
    const act = (ord.legs[0].action || '').trim().toLowerCase()
    return act.startsWith('buy') ? 'DB' : 'CR'
  }
  const isDebitStruct = DEBIT_STRUCTURES.has((ord.structure || '').trim().toLowerCase())
  if ((ord.order_intent || 'open').trim().toLowerCase() === 'close') {
    return isDebitStruct ? 'CR' : 'DB'
  }
  return isDebitStruct ? 'DB' : 'CR'
}

export function formatEntryPerShare(entryCredit: number): string {
  const absVal = Math.abs(entryCredit)
  if (absVal < 1e-9) return '$0.00/sh'
  const tag = entryCredit < 0 ? 'DB' : 'CR'
  return `$${absVal.toFixed(2)}/sh ${tag}`
}

export function formatFetchedTime(iso: string): string {
  if (!iso) return ''
  return formatETTimeSeconds(iso)
}

export function reconciliationBadgeClass(status: string): string {
  switch (status) {
    case 'matched':
      return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
    case 'local_excess':
    case 'broker_excess':
      return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
    default:
      return 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
  }
}

export function formatRunLabel(run: ScanRun): string {
  const time = formatETShortDateTime(run.started_at)
  const rawStrat = run.strategy_name?.trim() ?? ''
  const strat = rawStrat
    ? `${rawStrat.length > 26 ? `${rawStrat.slice(0, 26)}…` : rawStrat} · `
    : ''
  const outcome =
    run.status.toLowerCase() === 'failed'
      ? 'failed'
      : run.error_msg
        ? 'warn'
        : `${run.signal_count} sig`
  return `#${run.id} · ${time} · ${strat}${outcome}`
}

// ---------------------------------------------------------------------------
// Centralized React Query invalidation helpers
// ---------------------------------------------------------------------------

export function invalidateAfterSync(queryClient: QueryClient) {
  queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
  queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
  queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
  queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
}

export function invalidateAfterBindingChange(
  queryClient: QueryClient,
  includeBrokerAccounts = false,
) {
  queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
  queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
  queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
  if (includeBrokerAccounts) {
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
  }
}

export function invalidateAfterTradeGroupChange(
  queryClient: QueryClient,
  accountId: number | null,
  options: { includeOrders?: boolean; includePortfolio?: boolean } = {},
) {
  queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
  queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
  queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
  if (options.includeOrders) {
    queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
  }
  if (accountId !== null) {
    queryClient.invalidateQueries({ queryKey: queryKeys.accountReconciliation(accountId) })
    if (options.includePortfolio) {
      queryClient.invalidateQueries({ queryKey: queryKeys.accountPortfolio(accountId) })
    }
    if (options.includeOrders) {
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrders(accountId) })
    }
  }
}

export function invalidateAfterOrderChange(queryClient: QueryClient, accountId: number | null) {
  queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
  queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
  if (accountId !== null) {
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrders(accountId) })
  }
}
