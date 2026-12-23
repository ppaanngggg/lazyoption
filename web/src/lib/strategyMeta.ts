import type { ExitRuleSpec, ExitTriggerType, FilterSpec, FilterType, StrategySpec } from './api'

export const WEEKDAYS = [
  { id: 1, label: 'Mon' },
  { id: 2, label: 'Tue' },
  { id: 3, label: 'Wed' },
  { id: 4, label: 'Thu' },
  { id: 5, label: 'Fri' },
] as const

export interface FilterTypeMeta {
  label: string
  title: string
  description: string
}

export const FILTER_TYPE_META: Record<FilterType, FilterTypeMeta> = {
  orb: {
    label: 'Opening Range (ORB)',
    title: 'Opening Range Breakout (ORB)',
    description:
      'Compares spot price against the high/low established during the first N minutes after the 09:30 ET open.',
  },
  trend: {
    label: 'VWAP Trend',
    title: 'Intraday Trend',
    description:
      'Checks whether the underlying spot price is strictly above or below today’s cumulative intraday VWAP, with optional min/max distance bounds from VWAP.',
  },
  gap: {
    label: 'Overnight Gap %',
    title: 'Overnight Gap',
    description:
      'Filters by the session opening gap percentage: (Session Open − Prior Close) / Prior Close.',
  },
  vol_regime: {
    label: 'Volatility Regime',
    title: 'Volatility Regime',
    description:
      'Filters by nearest-expiration ATM Implied Volatility or ATM Straddle Expected Move %.',
  },
  intraday_momentum: {
    label: 'Intraday Momentum',
    title: 'Intraday Momentum',
    description:
      'Filters by today’s open-to-now move, recent N-minute return, or realized session range divided by the expected move.',
  },
}

export interface ExitTriggerMeta {
  label: string
  title: string
  description: string
  thresholdLabel: string
  thresholdStep: string
}

export const EXIT_TRIGGER_META: Record<ExitTriggerType, ExitTriggerMeta> = {
  profit_pct: {
    label: 'Take Profit (% of Credit)',
    title: 'Take Profit',
    description:
      'Closes the group when unrealized profit reaches this fraction of entry credit (e.g. 0.50 = 50% of max profit).',
    thresholdLabel: 'Take Profit (0.50 = 50%)',
    thresholdStep: '0.05',
  },
  loss_pct: {
    label: 'Stop Loss (% of Credit)',
    title: 'Stop Loss',
    description:
      'Closes the group when unrealized loss reaches this multiple of entry credit (e.g. 2.0 = 200% of credit).',
    thresholdLabel: 'Stop Loss (2.0 = 200%)',
    thresholdStep: '0.1',
  },
  trailing_stop: {
    label: 'Trailing Stop (Giveback %)',
    title: 'Trailing Stop',
    description:
      'Arms once profit reaches Arm At, then closes if profit pulls back by this fraction from peak profit.',
    thresholdLabel: 'Drawdown (0.20 = 20%)',
    thresholdStep: '0.05',
  },
  breakeven: {
    label: 'Breakeven Stop',
    title: 'Breakeven Stop',
    description: 'Arms once profit reaches Arm At, then closes if unrealized P&L drops back to $0.',
    thresholdLabel: 'Threshold Value',
    thresholdStep: '0.05',
  },
  underlying_breach: {
    label: 'Underlying Strike Breach',
    title: 'Underlying Breach',
    description:
      'Closes if the underlying crosses any short strike (adjusted by optional Strike Buffer in $).',
    thresholdLabel: 'Threshold Value',
    thresholdStep: '0.05',
  },
  short_delta_gte: {
    label: 'Short Delta ≥',
    title: 'Short Delta Limit',
    description: 'Closes if any short leg’s live |Delta| rises to or above this threshold (0..1).',
    thresholdLabel: 'Max Short |Delta| (0..1)',
    thresholdStep: '0.05',
  },
  time_before_close: {
    label: 'Minutes Before Close',
    title: 'Forced EOD Close',
    description:
      'Unconditionally closes N minutes before NYSE session close on expiration day (1–389 min).',
    thresholdLabel: 'Minutes Before Close',
    thresholdStep: '1',
  },
  dte_lte: {
    label: 'DTE ≤',
    title: 'DTE Exit',
    description:
      'Closes once remaining calendar days to expiration drops to or below this threshold.',
    thresholdLabel: 'Max DTE (days)',
    thresholdStep: '1',
  },
}

export function formatFilterTitle(f: FilterSpec): string {
  return FILTER_TYPE_META[f.type]?.title ?? f.type
}

function formatCleanPct(decimal: number): string {
  const pct = decimal * 100
  const twoDec = pct.toFixed(2)
  if (twoDec.endsWith('0')) {
    return `${pct.toFixed(1)}%`
  }
  return `${twoDec}%`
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
    const base = `${f.relation === 'below' ? 'Below' : 'Above'} VWAP`
    const dist: string[] = []
    if (f.has_min_distance) dist.push(`≥${((f.min_distance ?? 0) * 100).toFixed(2)}%`)
    if (f.has_max_distance) dist.push(`≤${((f.max_distance ?? 0) * 100).toFixed(2)}%`)
    return dist.length > 0 ? `${base} (dist ${dist.join(' & ')})` : base
  }
  if (f.type === 'intraday_momentum') {
    let label = 'Day Move'
    if (f.metric === 'rolling_return_pct') label = `Roll ${f.window_min || 30}m`
    else if (f.metric === 'range_to_em') label = 'Range/EM'
    const isRatio = f.metric === 'range_to_em'
    const fmt = (v: number) => (isRatio ? `${v.toFixed(2)}x` : `${(v * 100).toFixed(2)}%`)
    const parts: string[] = []
    if (f.has_min) parts.push(`≥${fmt(f.min ?? 0)}`)
    if (f.has_max) parts.push(`≤${fmt(f.max ?? 0)}`)
    return `${label} ${parts.join(' & ') || 'Any'}`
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
    if (f.has_min) parts.push(`≥${formatCleanPct(f.min ?? 0)}`)
    if (f.has_max) parts.push(`≤${formatCleanPct(f.max ?? 0)}`)
    return `${label} ${parts.join(' & ') || 'Any'}`
  }
  return f.type
}

export function formatExitTitle(rule: ExitRuleSpec): string {
  if (rule.name?.trim()) return rule.name.trim()
  return EXIT_TRIGGER_META[rule.trigger.type]?.title ?? rule.trigger.type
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

export function formatSpecDTE(spec: StrategySpec | undefined): string {
  const legs = spec?.legs ?? []
  if (legs.length === 0) return '—'
  const unique = new Set(legs.map((l) => `${l.dte?.min ?? 0}-${l.dte?.max ?? 0}`))
  if (unique.size > 1) {
    return legs
      .map((l) => (l.dte.min === l.dte.max ? `${l.dte.min}d` : `${l.dte.min}–${l.dte.max}d`))
      .join(' / ')
  }
  let min = legs[0].dte?.min ?? 0
  let max = legs[0].dte?.max ?? 0
  for (let i = 1; i < legs.length; i++) {
    const lmin = legs[i].dte?.min ?? 0
    const lmax = legs[i].dte?.max ?? 0
    if (lmin < min) min = lmin
    if (lmax > max) max = lmax
  }
  return min === max ? `${min}DTE` : `${min}–${max}d`
}

/**
 * Formats the primary short leg's target |Delta| range WITHOUT a leading `Δ` symbol
 * (e.g. `'0.10–0.20'`, `'ATM'`, or `'—'`). Callers that want a `Δ` prefix can add it
 * explicitly without ever producing `Δ Δ`.
 */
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
  return `${minD.toFixed(2)}–${maxD.toFixed(2)}`
}

const EXIT_REASON_LABELS: Record<string, string> = {
  take_profit: 'Take Profit',
  stop_loss: 'Stop Loss',
  trailing_stop: 'Trailing Stop',
  breakeven: 'Breakeven',
  underlying_breach: 'Underlying Breach',
  delta_exit: 'Delta Exit',
  time_exit: 'Time Exit',
  dte_exit: 'DTE Exit',
  expired: 'Expired',
  assigned: 'Assigned',
  external_close: 'External Close',
  auto_delta: 'Delta Exit',
  auto_breach: 'Strike Breach',
  auto_breakeven: 'Breakeven',
  auto_trailing: 'Trailing Stop',
  auto_tp: 'Take Profit',
  auto_sl: 'Stop Loss',
  auto_time: 'Time Exit',
  auto_dte: 'DTE Exit',
  manual: 'Manual',
  open: 'Still Open',
  closed: 'Closed',
}

export function formatExitReason(reason: string): string {
  const key = reason.trim().toLowerCase()
  return EXIT_REASON_LABELS[key] ?? (reason || 'Closed')
}

export function formatHoldMinutes(mins: number): string {
  if (!Number.isFinite(mins) || mins <= 0) return '—'
  if (mins < 60) return `${Math.round(mins)}m`
  const h = Math.floor(mins / 60)
  const m = Math.round(mins % 60)
  if (h < 24) return m > 0 ? `${h}h ${m}m` : `${h}h`
  const d = Math.floor(h / 24)
  const remH = h % 24
  return remH > 0 ? `${d}d ${remH}h` : `${d}d`
}
