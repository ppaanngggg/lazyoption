import type { StrategyType } from '../../lib/api'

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
