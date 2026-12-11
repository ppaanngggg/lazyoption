import type { Signal, Strategy, StrategyPayload, TradeGroup, TradeOrder } from '../../lib/api'

export interface SignalExecutionLink {
  openOrders: TradeOrder[]
  closeOrders: TradeOrder[]
  orders: TradeOrder[]
  tradeGroups: TradeGroup[]
}

export function strategyToPayload(
  strat: Strategy,
  overrides: Partial<StrategyPayload> = {},
): StrategyPayload {
  return {
    name: strat.name,
    broker_account_id: strat.broker_account_id ?? null,
    structure: strat.structure,
    symbols: strat.symbols,
    min_dte: strat.min_dte,
    max_dte: strat.max_dte,
    min_delta: strat.min_delta,
    max_delta: strat.max_delta,
    min_annual_return: strat.min_annual_return,
    pricing_mode: strat.pricing_mode,
    min_open_interest: strat.min_open_interest,
    max_spread_pct: strat.max_spread_pct,
    wing_mode: strat.wing_mode,
    wing_width: strat.wing_width,
    long_min_delta: strat.long_min_delta,
    long_max_delta: strat.long_max_delta,
    auto_cc_positions: strat.auto_cc_positions,
    filter_by_bp: strat.filter_by_bp,
    rank_by: strat.rank_by,
    enabled: strat.enabled,
    auto_execute: strat.auto_execute,
    order_quantity: strat.order_quantity,
    max_open_positions: strat.max_open_positions,
    max_orders_per_run: strat.max_orders_per_run,
    max_positions_per_symbol: strat.max_positions_per_symbol ?? 0,
    order_type: strat.order_type,
    order_duration: strat.order_duration || 'day',
    reprice_enabled: Boolean(strat.reprice_enabled),
    reprice_interval_sec: strat.reprice_interval_sec ?? 30,
    reprice_step: strat.reprice_step ?? 0.01,
    reprice_max_attempts: strat.reprice_max_attempts ?? 3,
    reprice_max_concession: strat.reprice_max_concession ?? 0.05,
    cancel_after_min: strat.cancel_after_min ?? 0,
    exit_enabled: Boolean(strat.exit_enabled),
    take_profit_pct: strat.take_profit_pct ?? 0,
    stop_loss_pct: strat.stop_loss_pct ?? 0,
    exit_dte: strat.exit_dte ?? 0,
    exit_time_et: strat.exit_time_et ?? '',
    exit_order_type: strat.exit_order_type === 'market' ? 'market' : 'limit',
    orb_filter: strat.orb_filter ?? '',
    orb_window_min: strat.orb_window_min ?? 30,
    schedule_mode: strat.schedule_mode ?? 'manual',
    schedule_interval_min: strat.schedule_interval_min ?? 15,
    schedule_fixed_times: strat.schedule_fixed_times ?? [],
    market_open_offset_min: strat.market_open_offset_min ?? 15,
    market_close_offset_min: strat.market_close_offset_min ?? 15,
    ...overrides,
  }
}

export function buildSignalExecutionMap(
  signals: Signal[],
  orders: TradeOrder[],
  tradeGroups: TradeGroup[],
): Map<number, SignalExecutionLink> {
  const groupById = new Map<number, TradeGroup>()
  const groupByOpenOrderId = new Map<number, TradeGroup>()
  for (const tg of tradeGroups) {
    groupById.set(tg.id, tg)
    if (tg.open_order_id != null) {
      groupByOpenOrderId.set(tg.open_order_id, tg)
    }
  }

  const ordersBySignalId = new Map<number, TradeOrder[]>()
  const ordersByGroupId = new Map<number, TradeOrder[]>()
  for (const ord of orders) {
    if (ord.signal_id != null) {
      const list = ordersBySignalId.get(ord.signal_id)
      if (list) list.push(ord)
      else ordersBySignalId.set(ord.signal_id, [ord])
    }
    if (ord.trade_group_id != null) {
      const list = ordersByGroupId.get(ord.trade_group_id)
      if (list) list.push(ord)
      else ordersByGroupId.set(ord.trade_group_id, [ord])
    }
  }

  const result = new Map<number, SignalExecutionLink>()
  for (const sig of signals) {
    const openOrders = ordersBySignalId.get(sig.id) ?? []
    const openOrderIds = new Set(openOrders.map((o) => o.id))
    const seenGroups = new Set<number>()
    const linkedGroups: TradeGroup[] = []

    for (const ord of openOrders) {
      if (ord.trade_group_id != null) {
        const tg = groupById.get(ord.trade_group_id)
        if (tg && !seenGroups.has(tg.id)) {
          seenGroups.add(tg.id)
          linkedGroups.push(tg)
        }
      }
      const tgByOpen = groupByOpenOrderId.get(ord.id)
      if (tgByOpen && !seenGroups.has(tgByOpen.id)) {
        seenGroups.add(tgByOpen.id)
        linkedGroups.push(tgByOpen)
      }
    }

    const closeOrders: TradeOrder[] = []
    const seenCloseOrders = new Set<number>()
    for (const tg of linkedGroups) {
      for (const ord of ordersByGroupId.get(tg.id) ?? []) {
        if (!openOrderIds.has(ord.id) && !seenCloseOrders.has(ord.id)) {
          seenCloseOrders.add(ord.id)
          closeOrders.push(ord)
        }
      }
    }

    result.set(sig.id, {
      openOrders,
      closeOrders,
      orders: [...openOrders, ...closeOrders],
      tradeGroups: linkedGroups,
    })
  }

  return result
}

export function isCancelableOrderStatus(status: string): boolean {
  const s = status.toLowerCase()
  return s === 'open' || s === 'pending' || s === 'partially_filled'
}

export function formatShortDateTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const dt = new Date(iso)
  if (Number.isNaN(dt.getTime())) return iso
  return dt.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function calcExpirationDTE(expiration: string): string {
  if (!expiration) return '—'
  const expMs = Date.parse(`${expiration}T16:00:00Z`)
  if (Number.isNaN(expMs)) return '—'
  const diffDays = Math.ceil((expMs - Date.now()) / (1000 * 60 * 60 * 24))
  return `${diffDays}d`
}
