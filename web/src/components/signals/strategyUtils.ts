import type { Signal, StrategySpec, TradeGroup, TradeOrder } from '../../lib/api'
import { isCancelableOrderStatus } from '../../lib/format'
import {
  formatExitChip,
  formatFilterChip,
  formatSpecDTE,
  formatSpecShortDelta,
  WEEKDAYS,
} from '../../lib/strategyMeta'

export {
  formatExitChip,
  formatFilterChip,
  formatSpecDTE,
  formatSpecShortDelta,
  isCancelableOrderStatus,
}

export interface SignalExecutionLink {
  openOrders: TradeOrder[]
  closeOrders: TradeOrder[]
  orders: TradeOrder[]
  tradeGroups: TradeGroup[]
}

const WEEKDAY_LABEL_BY_ID: Record<number, string> = Object.fromEntries(
  WEEKDAYS.map((w) => [w.id, w.label]),
)

export function formatSpecSchedule(spec: StrategySpec | undefined): string {
  const sched = spec?.schedule
  if (!sched) return 'Fixed Times'
  let base = 'Fixed Times'
  if (sched.mode === 'interval') {
    base = `Every ${sched.interval_min || 15}m`
    if (sched.entry_window?.start || sched.entry_window?.end) {
      base += ` (${sched.entry_window.start || '09:30'}–${sched.entry_window.end || '16:00'})`
    }
  } else if (sched.mode === 'fixed_times') {
    const times = sched.fixed_times ?? []
    base = times.length > 0 ? times.join(', ') : 'Fixed Times'
  }
  if (sched.weekdays && sched.weekdays.length > 0 && sched.weekdays.length < 5) {
    const days = sched.weekdays.map((d) => WEEKDAY_LABEL_BY_ID[d] || String(d)).join('/')
    base += ` · ${days}`
  }
  if (sched.blackout_events && sched.blackout_events.length > 0) {
    base += ` · Excl. ${sched.blackout_events.join(', ')}`
  }
  return base
}

export function formatSpecSizing(spec: StrategySpec | undefined): string {
  const s = spec?.sizing
  if (!s) return '1x'
  if (s.mode === 'risk_pct') {
    const pct = ((s.risk_pct ?? 0) * 100).toFixed(1)
    return `${pct}% Risk`
  }
  return `${s.quantity || 1}x`
}

export function createDefaultStrategySpec(): StrategySpec {
  return {
    symbols: ['SPY'],
    schedule: {
      mode: 'fixed_times',
      fixed_times: ['10:00'],
    },
    filters: [],
    legs: [
      {
        id: 'short_put',
        side: 'sell',
        right: 'put',
        qty_ratio: 1,
        dte: { min: 0, max: 0 },
        selector: { mode: 'delta', min_delta: 0.1, max_delta: 0.2 },
        liquidity: { max_spread_pct: 0.25 },
      },
      {
        id: 'long_put',
        side: 'buy',
        right: 'put',
        qty_ratio: 1,
        dte: { min: 0, max: 0 },
        selector: { mode: 'offset_from', anchor_leg_id: 'short_put', strike_offset: -5 },
        liquidity: { max_spread_pct: 0.35 },
      },
    ],
    constraints: {
      rank_by: 'risk_adjusted',
    },
    sizing: {
      mode: 'fixed',
      quantity: 1,
    },
    entry: {
      order_type: 'limit',
      valuation_mode: 'mid',
      cancel_after_min: 5,
    },
    exits: [
      { name: 'Take Profit', trigger: { type: 'profit_pct', value: 0.5 }, order_type: 'limit' },
      { name: 'Stop Loss', trigger: { type: 'loss_pct', value: 2.0 }, order_type: 'market' },
      {
        name: 'EOD Close',
        trigger: { type: 'time_before_close', value: 15 },
        order_type: 'market',
      },
    ],
    max_open_positions: 1,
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
