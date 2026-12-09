import type { SignalLeg, StrategyType } from './api'

export const STRATEGY_META: Record<
  StrategyType,
  { label: string; shortLabel: string; badgeClass: string }
> = {
  csp: {
    label: 'Cash-Secured Put',
    shortLabel: 'CSP',
    badgeClass: 'bg-[var(--e-subtle)] text-[var(--e-secondary)] border-[var(--e-hairline)]',
  },
  cc: {
    label: 'Covered Call',
    shortLabel: 'CC',
    badgeClass: 'bg-[var(--e-subtle)] text-[var(--e-secondary)] border-[var(--e-hairline)]',
  },
  bull_put_spread: {
    label: 'Bull Put Spread',
    shortLabel: 'Bull Put',
    badgeClass: 'bg-[var(--e-subtle)] text-[var(--e-secondary)] border-[var(--e-hairline)]',
  },
  bear_call_spread: {
    label: 'Bear Call Spread',
    shortLabel: 'Bear Call',
    badgeClass: 'bg-[var(--e-subtle)] text-[var(--e-secondary)] border-[var(--e-hairline)]',
  },
  iron_condor: {
    label: 'Iron Condor',
    shortLabel: 'Iron Condor',
    badgeClass: 'bg-[var(--e-subtle)] text-[var(--e-secondary)] border-[var(--e-hairline)]',
  },
}

export const STRATEGY_OPTIONS: StrategyType[] = [
  'csp',
  'cc',
  'bull_put_spread',
  'bear_call_spread',
  'iron_condor',
]

export function isSpreadStrategy(strategy: StrategyType): boolean {
  return (
    strategy === 'bull_put_spread' ||
    strategy === 'bear_call_spread' ||
    strategy === 'iron_condor'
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
    return 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
  }
  if (s === 'running' || s === 'open' || s === 'pending' || s === 'partially_filled') {
    return 'border-[var(--e-caution)]/35 bg-[var(--e-caution-fill)] text-[var(--e-caution)]'
  }
  if (s === 'failed' || s === 'rejected' || s === 'error') {
    return 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
  }
  return 'border-[var(--e-hairline)] bg-[var(--e-subtle)] text-[var(--e-muted)]'
}
