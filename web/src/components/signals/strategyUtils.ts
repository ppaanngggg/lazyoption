import type {
  ExitRuleSpec,
  FilterSpec,
  Signal,
  Strategy,
  StrategyPayload,
  StrategySpec,
  TradeGroup,
  TradeOrder,
} from '../../lib/api'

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
    structure: strat.structure,
    spec: strat.spec,
    ...overrides,
  }
}

export function getSpecDTEBounds(spec: StrategySpec | undefined): { min: number; max: number } {
  const legs = spec?.legs ?? []
  if (legs.length === 0) return { min: 0, max: 0 }
  let min = legs[0].dte?.min ?? 0
  let max = legs[0].dte?.max ?? 0
  for (let i = 1; i < legs.length; i++) {
    const lmin = legs[i].dte?.min ?? 0
    const lmax = legs[i].dte?.max ?? 0
    if (lmin < min) min = lmin
    if (lmax > max) max = lmax
  }
  return { min, max }
}

export function formatSpecDTE(spec: StrategySpec | undefined): string {
  const legs = spec?.legs ?? []
  if (legs.length === 0) return '—'
  const unique = new Set(legs.map((l) => `${l.dte?.min ?? 0}-${l.dte?.max ?? 0}`))
  if (unique.size > 1) {
    return legs
      .map((l) => (l.dte.min === l.dte.max ? `${l.dte.min}d` : `${l.dte.min}–${l.dte.max}d`))
      .join(' / ')
  }
  const { min, max } = getSpecDTEBounds(spec)
  return min === max ? `${min}DTE` : `${min}–${max}d`
}

export function formatSpecShortDelta(spec: StrategySpec | undefined): string {
  const legs = spec?.legs ?? []
  const deltaLeg =
    legs.find((l) => l.side === 'sell' && l.selector.mode === 'delta') ??
    legs.find((l) => l.selector.mode === 'delta')
  if (!deltaLeg) {
    const hasAtm = legs.some((l) => l.selector.mode === 'atm')
    return hasAtm ? 'ATM' : '—'
  }
  const minD = deltaLeg.selector.min_delta ?? 0
  const maxD = deltaLeg.selector.max_delta ?? 0
  return `Δ ${minD.toFixed(2)}–${maxD.toFixed(2)}`
}

const WEEKDAY_SHORT = ['', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri']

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
    const days = sched.weekdays.map((d) => WEEKDAY_SHORT[d] || String(d)).join('/')
    base += ` · ${days}`
  }
  return base
}

export function formatFilterChip(f: FilterSpec): string {
  if (f.type === 'orb') {
    const modeLabel =
      f.mode === 'breakout_up'
        ? 'Up'
        : f.mode === 'breakout_down'
          ? 'Down'
          : f.mode === 'inside_range'
            ? 'Inside'
            : f.mode || ''
    return `ORB ${f.window_min || 15}m ${modeLabel}`.trim()
  }
  if (f.type === 'trend') {
    return `${f.relation === 'below' ? 'Below' : 'Above'} VWAP`
  }
  if (f.type === 'gap') {
    const parts: string[] = []
    if (f.has_min) parts.push(`≥${((f.min ?? 0) * 100).toFixed(2)}%`)
    if (f.has_max) parts.push(`≤${((f.max ?? 0) * 100).toFixed(2)}%`)
    return `Gap ${parts.join(' & ') || 'Any'}`
  }
  if (f.type === 'vol_regime') {
    const label = f.metric === 'expected_move_pct' ? 'EM%' : 'ATM IV'
    const parts: string[] = []
    if (f.has_min) parts.push(`≥${((f.min ?? 0) * 100).toFixed(1)}%`)
    if (f.has_max) parts.push(`≤${((f.max ?? 0) * 100).toFixed(1)}%`)
    return `${label} ${parts.join(' & ') || 'Any'}`
  }
  return f.type
}

export function formatExitChip(rule: ExitRuleSpec): string {
  const t = rule.trigger
  const ord = rule.order_type === 'market' ? 'MKT' : 'LMT'
  const gate =
    t.only_within_min_of_close && t.only_within_min_of_close > 0
      ? ` last ${t.only_within_min_of_close}m`
      : ''
  switch (t.type) {
    case 'profit_pct':
      return `TP ${Math.round(t.value * 100)}% (${ord}${gate})`
    case 'loss_pct':
      return `SL ${Math.round(t.value * 100)}% (${ord}${gate})`
    case 'trailing_stop':
      return `Trail ${Math.round(t.value * 100)}%${t.arm_at ? ` @${Math.round(t.arm_at * 100)}%` : ''} (${ord}${gate})`
    case 'breakeven':
      return `BE @${Math.round((t.arm_at || t.value) * 100)}% (${ord}${gate})`
    case 'underlying_breach':
      return `Breach${t.buffer ? ` ±$${t.buffer}` : ''} (${ord}${gate})`
    case 'short_delta_gte':
      return `Δ≥${t.value.toFixed(2)} (${ord}${gate})`
    case 'dte_lte':
      return `DTE≤${t.value} (${ord}${gate})`
    case 'time_before_close':
      return `EOD -${t.value}m (${ord})`
    default:
      return `${t.type} (${ord}${gate})`
  }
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
      pricing_mode: 'mid',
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

export function isCancelableOrderStatus(status: string): boolean {
  const s = status.trim().toLowerCase()
  return (
    s === 'open' ||
    s === 'new' ||
    s === 'accepted' ||
    s === 'pending' ||
    s === 'pending_new' ||
    s === 'partially_filled' ||
    s === 'held'
  )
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
