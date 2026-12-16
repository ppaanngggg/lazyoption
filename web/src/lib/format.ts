import type { RankBy, SignalLeg, StrategyType } from './api'

const BADGE_CLASS = 'bg-(--e-subtle) text-(--e-secondary) border-(--e-hairline)'

export const STRATEGY_META: Record<
  string,
  { label: string; shortLabel: string; badgeClass: string }
> = {
  csp: { label: 'Cash-Secured Put', shortLabel: 'CSP', badgeClass: BADGE_CLASS },
  cc: { label: 'Covered Call', shortLabel: 'CC', badgeClass: BADGE_CLASS },
  long_call: { label: 'Long Call', shortLabel: 'Long Call', badgeClass: BADGE_CLASS },
  long_put: { label: 'Long Put', shortLabel: 'Long Put', badgeClass: BADGE_CLASS },
  bull_put_spread: { label: 'Bull Put Spread', shortLabel: 'Bull Put', badgeClass: BADGE_CLASS },
  bear_call_spread: { label: 'Bear Call Spread', shortLabel: 'Bear Call', badgeClass: BADGE_CLASS },
  iron_condor: { label: 'Iron Condor', shortLabel: 'Iron Condor', badgeClass: BADGE_CLASS },
  iron_butterfly: { label: 'Iron Butterfly', shortLabel: 'Iron Fly', badgeClass: BADGE_CLASS },
  bull_call_spread: { label: 'Bull Call Spread', shortLabel: 'Bull Call', badgeClass: BADGE_CLASS },
  bear_put_spread: { label: 'Bear Put Spread', shortLabel: 'Bear Put', badgeClass: BADGE_CLASS },
  strangle: { label: 'Short Strangle', shortLabel: 'Strangle', badgeClass: BADGE_CLASS },
  straddle: { label: 'Short Straddle', shortLabel: 'Straddle', badgeClass: BADGE_CLASS },
  long_strangle: { label: 'Long Strangle', shortLabel: 'Long Strangle', badgeClass: BADGE_CLASS },
  long_straddle: { label: 'Long Straddle', shortLabel: 'Long Straddle', badgeClass: BADGE_CLASS },
  ratio_spread: { label: 'Ratio Spread', shortLabel: 'Ratio', badgeClass: BADGE_CLASS },
  ratio_backspread: {
    label: 'Ratio Backspread',
    shortLabel: 'Backspread',
    badgeClass: BADGE_CLASS,
  },
  calendar_spread: { label: 'Calendar Spread', shortLabel: 'Calendar', badgeClass: BADGE_CLASS },
  custom: { label: 'Custom Structure', shortLabel: 'Custom', badgeClass: BADGE_CLASS },
}

function humanizeStructure(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return 'Custom'
  return trimmed.replace(/_/g, ' ').replace(/\b\w/g, (ch) => ch.toUpperCase())
}

export function getStrategyMeta(structure: string): {
  label: string
  shortLabel: string
  badgeClass: string
} {
  const hit = STRATEGY_META[structure]
  if (hit) return hit
  const fallback = humanizeStructure(structure)
  return {
    label: fallback,
    shortLabel: fallback,
    badgeClass: BADGE_CLASS,
  }
}

export const STRATEGY_OPTIONS: StrategyType[] = [
  'csp',
  'cc',
  'long_call',
  'long_put',
  'bull_put_spread',
  'bear_call_spread',
  'iron_condor',
  'iron_butterfly',
  'bull_call_spread',
  'bear_put_spread',
  'strangle',
  'straddle',
  'long_strangle',
  'long_straddle',
  'ratio_spread',
  'ratio_backspread',
  'calendar_spread',
]

export const DEFAULT_RANK_BY_BY_STRUCTURE: Record<StrategyType, RankBy> = {
  csp: 'risk_adjusted',
  cc: 'target_fit',
  bull_put_spread: 'risk_adjusted',
  bear_call_spread: 'risk_adjusted',
  iron_condor: 'target_fit',
}

export const RANK_BY_META: Record<
  RankBy,
  { label: string; shortLabel: string; description: string }
> = {
  risk_adjusted: {
    label: 'Risk-Adjusted (AR × POP)',
    shortLabel: 'AR × POP',
    description: 'Balances annualized yield against expiration probability of profit.',
  },
  target_fit: {
    label: 'Target Fit (Delta & DTE Midpoint)',
    shortLabel: 'Target Fit',
    description:
      'Prefers contracts closest to the midpoint of your configured Delta and DTE bounds.',
  },
  pop: {
    label: 'Probability of Profit (POP)',
    shortLabel: 'POP',
    description: 'Prioritizes highest expiration probability of profit, then annualized yield.',
  },
  annual_return: {
    label: 'Annualized Return (AR)',
    shortLabel: 'Ann. Yield',
    description: 'Ranks strictly by highest annualized yield on collateral.',
  },
}

export const RANK_BY_OPTIONS: RankBy[] = ['risk_adjusted', 'target_fit', 'pop', 'annual_return']

export function isSpreadStrategy(strategy: StrategyType): boolean {
  return (
    strategy === 'bull_put_spread' ||
    strategy === 'bear_call_spread' ||
    strategy === 'bull_call_spread' ||
    strategy === 'bear_put_spread' ||
    strategy === 'iron_condor' ||
    strategy === 'iron_butterfly' ||
    strategy === 'ratio_spread' ||
    strategy === 'ratio_backspread' ||
    strategy === 'calendar_spread'
  )
}

export function formatCurrency(value: number, decimals = 2): string {
  const sign = value < 0 ? '-' : ''
  return `${sign}$${Math.abs(value).toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  })}`
}

export function formatPct(decimal: number, decimals = 1): string {
  return `${(decimal * 100).toFixed(decimals)}%`
}

export function formatLegsSummary(legs: SignalLeg[]): string {
  if (!legs || legs.length === 0) return '—'
  return legs
    .map((leg) => {
      const action = leg.action === 'sell' ? 'Sell' : 'Buy'
      const typeChar = leg.option_type === 'put' ? 'P' : 'C'
      const strikeStr = Number.isInteger(leg.strike) ? String(leg.strike) : leg.strike.toFixed(1)
      return `${action} ${strikeStr}${typeChar}`
    })
    .join(' / ')
}

export function statusBadgeClass(status: string): string {
  const s = status.toLowerCase()
  if (s === 'completed' || s === 'filled') {
    return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
  }
  if (
    s === 'running' ||
    s === 'open' ||
    s === 'pending' ||
    s === 'pending_new' ||
    s === 'partially_filled' ||
    s === 'submitting' ||
    s === 'pending_cancel' ||
    s === 'accepted' ||
    s === 'new' ||
    s === 'held'
  ) {
    return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
  }
  if (s === 'failed' || s === 'rejected' || s === 'error') {
    return 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
  }
  return 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
}
