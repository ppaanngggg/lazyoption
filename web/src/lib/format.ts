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

export function humanizeEnum(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return '—'
  return trimmed.replace(/[_-]+/g, ' ').replace(/\b\w/g, (ch) => ch.toUpperCase())
}

export function getStrategyMeta(structure: string): {
  label: string
  shortLabel: string
  badgeClass: string
} {
  const hit = STRATEGY_META[structure]
  if (hit) return hit
  const fallback = structure.trim() ? humanizeEnum(structure) : 'Custom'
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

const ZERO_EPSILON = 1e-9

export function formatCurrency(value: number, decimals = 2): string {
  if (!Number.isFinite(value)) return '—'
  const normalized = Math.abs(value) < ZERO_EPSILON ? 0 : value
  const sign = normalized < 0 ? '-' : ''
  return `${sign}$${Math.abs(normalized).toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  })}`
}

/**
 * Formats a per-share option premium without forcing cent rounding or truncating
 * sub-cent mid values (e.g. 0.425 -> $0.425, 0.45 -> $0.45, 1 -> $1.00).
 */
export function formatOptionPrice(value: number): string {
  if (!Number.isFinite(value)) return '—'
  const normalized = Math.abs(value) < ZERO_EPSILON ? 0 : value
  const sign = normalized < 0 ? '-' : ''
  return `${sign}$${Math.abs(normalized).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 20,
  })}`
}

/** Signed variant of formatOptionPrice with explicit +/- prefix. */
export function formatSignedOptionPrice(value: number): string {
  if (!Number.isFinite(value)) return '—'
  if (Math.abs(value) < ZERO_EPSILON) return '$0.00'
  const sign = value > 0 ? '+' : '-'
  return `${sign}$${Math.abs(value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 20,
  })}`
}

/**
 * Formats a signed USD amount, handling `-0` / `< 1e-9` cleanly as `$0.00`.
 * Negatives always format as `-$150.00`, never `$-150.00`.
 */
export function formatSignedCurrency(value: number, decimals = 2): string {
  if (!Number.isFinite(value)) return '—'
  if (Math.abs(value) < ZERO_EPSILON) {
    return `$${(0).toLocaleString(undefined, {
      minimumFractionDigits: decimals,
      maximumFractionDigits: decimals,
    })}`
  }
  const sign = value > 0 ? '+' : '-'
  return `${sign}$${Math.abs(value).toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  })}`
}

/**
 * Formats a USD chart axis tick cleanly (e.g. `-$150`, `$0`, `$250`, `-$1.5k`).
 * Never produces `$-150`.
 */
export function formatUsdAxisTick(value: number): string {
  if (!Number.isFinite(value)) return ''
  const normalized = Math.abs(value) < ZERO_EPSILON ? 0 : value
  const sign = normalized < 0 ? '-' : ''
  const abs = Math.abs(normalized)
  if (abs >= 1_000_000) {
    const scaled = abs / 1_000_000
    return `${sign}$${Number.isInteger(scaled) ? scaled.toFixed(0) : scaled.toFixed(1)}M`
  }
  if (abs >= 10_000) {
    const scaled = abs / 1_000
    return `${sign}$${Number.isInteger(scaled) ? scaled.toFixed(0) : scaled.toFixed(1)}k`
  }
  const formatted = Number.isInteger(abs)
    ? abs.toLocaleString(undefined, { maximumFractionDigits: 0 })
    : abs.toLocaleString(undefined, { maximumFractionDigits: 2 })
  return `${sign}$${formatted}`
}

export function formatPct(decimal: number, decimals = 1): string {
  if (!Number.isFinite(decimal)) return '—'
  const normalized = Math.abs(decimal) < ZERO_EPSILON ? 0 : decimal
  return `${(normalized * 100).toFixed(decimals)}%`
}

/**
 * Formats a decimal ratio as a signed percentage (e.g. `0.125` -> `+12.5%`, `-0.032` -> `-3.2%`).
 */
export function formatSignedPct(decimal: number, decimals = 1): string {
  if (!Number.isFinite(decimal)) return '—'
  if (Math.abs(decimal) < ZERO_EPSILON) {
    return `${(0).toFixed(decimals)}%`
  }
  const sign = decimal > 0 ? '+' : '-'
  return `${sign}${(Math.abs(decimal) * 100).toFixed(decimals)}%`
}

export function formatOptNum(value: number | null | undefined, decimals = 2, suffix = ''): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  const normalized = Math.abs(value) < ZERO_EPSILON ? 0 : value
  return `${normalized.toFixed(decimals)}${suffix}`
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '—'
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`
  const mins = Math.floor(ms / 60_000)
  const remSec = Math.round((ms % 60_000) / 1000)
  return remSec > 0 ? `${mins}m ${remSec}s` : `${mins}m`
}

// ---------------------------------------------------------------------------
// US Eastern (America/New_York) timestamp formatters
// ---------------------------------------------------------------------------

const etFullFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

const etFullSecFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
})

const etShortDateTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

const etShortTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

const etTimeSecFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hourCycle: 'h23',
})

const etAxisDateTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

const etDateKeyFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

function parseTimestamp(raw: string | null | undefined): Date | null {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!trimmed) return null
  // SQLite DATETIME without timezone is UTC ("YYYY-MM-DD HH:MM:SS")
  const normalized = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(trimmed)
    ? `${trimmed.replace(' ', 'T')}Z`
    : trimmed
  const d = new Date(normalized)
  return Number.isNaN(d.getTime()) ? null : d
}

function getFmtPart(parts: Intl.DateTimeFormatPart[], type: string): string {
  return parts.find((p) => p.type === type)?.value ?? ''
}

/**
 * Formats an ISO or SQLite UTC timestamp as `YYYY-MM-DD HH:MM ET`.
 */
export function formatETDateTime(iso: string | null | undefined): string {
  const d = parseTimestamp(iso)
  if (!d) return iso || '—'
  const parts = etFullFmt.formatToParts(d)
  return `${getFmtPart(parts, 'year')}-${getFmtPart(parts, 'month')}-${getFmtPart(parts, 'day')} ${getFmtPart(parts, 'hour')}:${getFmtPart(parts, 'minute')} ET`
}

/**
 * Formats an ISO or SQLite UTC timestamp as `YYYY-MM-DD HH:MM:SS ET`.
 */
export function formatETDateTimeSeconds(iso: string | null | undefined): string {
  const d = parseTimestamp(iso)
  if (!d) return iso || '—'
  const parts = etFullSecFmt.formatToParts(d)
  return `${getFmtPart(parts, 'year')}-${getFmtPart(parts, 'month')}-${getFmtPart(parts, 'day')} ${getFmtPart(parts, 'hour')}:${getFmtPart(parts, 'minute')}:${getFmtPart(parts, 'second')} ET`
}

/**
 * Formats an ISO or SQLite UTC timestamp compactly as `MM-DD HH:MM ET`.
 */
export function formatETShortDateTime(iso: string | null | undefined): string {
  const d = parseTimestamp(iso)
  if (!d) return iso || '—'
  const parts = etShortDateTimeFmt.formatToParts(d)
  return `${getFmtPart(parts, 'month')}-${getFmtPart(parts, 'day')} ${getFmtPart(parts, 'hour')}:${getFmtPart(parts, 'minute')} ET`
}

/**
 * Formats an ISO or SQLite UTC timestamp as `HH:MM ET`.
 * NOTE: Already includes the trailing `ET` suffix — callers MUST NOT append `ET` again.
 */
export function formatETTimeOnly(iso: string | null | undefined): string {
  const d = parseTimestamp(iso)
  if (!d) return iso || '—'
  return `${etShortTimeFmt.format(d)} ET`
}

/**
 * Formats an ISO or SQLite UTC timestamp as `HH:MM:SS ET`.
 */
export function formatETTimeSeconds(iso: string | null | undefined): string {
  const d = parseTimestamp(iso)
  if (!d) return iso || '—'
  return `${etTimeSecFmt.format(d)} ET`
}

/**
 * Formats elapsed duration between two ISO/UTC timestamps (e.g. `1.2s`, `420ms`, `2m 15s`).
 */
export function formatDurationBetween(
  startedIso: string | null | undefined,
  finishedIso: string | null | undefined,
): string {
  const a = parseTimestamp(startedIso)
  const b = parseTimestamp(finishedIso)
  if (!a || !b) return '—'
  const diff = b.getTime() - a.getTime()
  if (diff < 0) return '—'
  if (diff === 0) return '0ms'
  return formatDuration(diff)
}

/**
 * Formats human-readable position hold duration (e.g. `45m`, `1h 15m`, `2d 3h`).
 */
export function formatHoldDuration(
  openedIso: string | null | undefined,
  closedIso: string | null | undefined,
): string {
  const a = parseTimestamp(openedIso)
  const b = parseTimestamp(closedIso)
  if (!a || !b) return '—'
  const diffMs = b.getTime() - a.getTime()
  if (diffMs < 0) return '—'
  const totalMin = Math.floor(diffMs / 60_000)
  if (totalMin < 1) return `${Math.max(0, Math.round(diffMs / 1000))}s`
  if (totalMin < 60) return `${totalMin}m`
  const h = Math.floor(totalMin / 60)
  const m = totalMin % 60
  if (h < 24) return m > 0 ? `${h}h ${m}m` : `${h}h`
  const d = Math.floor(h / 24)
  const remH = h % 24
  return remH > 0 ? `${d}d ${remH}h` : `${d}d`
}

/**
 * Shortens a UUID or long broker ID for compact table display (e.g. `84f3151d`).
 */
export function formatShortId(id: string | null | undefined, head = 8): string {
  if (!id) return '—'
  const trimmed = id.trim()
  if (trimmed.length <= head) return trimmed
  return trimmed.slice(0, head)
}

/**
 * Masks long account IDs for compact tables (e.g. `PK7C…GSU43`).
 */
export function maskAccountId(id: string | null | undefined): string {
  if (!id) return '—'
  const trimmed = id.trim()
  if (trimmed.length <= 12) return trimmed
  return `${trimmed.slice(0, 4)}…${trimmed.slice(-5)}`
}

/**
 * Formats an ISO timestamp for chart axes in US Eastern time (`MM/DD HH:MM` when multiDay, `HH:MM` otherwise).
 */
export function formatETAxis(iso: string, multiDay: boolean): string {
  const d = parseTimestamp(iso)
  if (!d) return iso
  return multiDay ? etAxisDateTimeFmt.format(d) : etShortTimeFmt.format(d)
}

/**
 * Returns the US Eastern calendar date (`YYYY-MM-DD`) for an ISO timestamp,
 * suitable for accurate ET multi-day span detection.
 */
export function getETDateKey(iso: string): string {
  const d = parseTimestamp(iso)
  if (!d) return ''
  const parts = etDateKeyFmt.formatToParts(d)
  return `${getFmtPart(parts, 'year')}-${getFmtPart(parts, 'month')}-${getFmtPart(parts, 'day')}`
}

/**
 * Returns the current live US Eastern clock parts (`dateKey`, `timeStr`) for a Date instance.
 */
export function getETClockSnapshot(date: Date = new Date()): {
  dateKey: string
  timeStr: string
} {
  const parts = etFullSecFmt.formatToParts(date)
  return {
    dateKey: `${getFmtPart(parts, 'year')}-${getFmtPart(parts, 'month')}-${getFmtPart(parts, 'day')}`,
    timeStr: `${getFmtPart(parts, 'hour')}:${getFmtPart(parts, 'minute')}:${getFmtPart(parts, 'second')} ET`,
  }
}

/**
 * Formats calendar days to expiration (e.g. `5d`, `0d`) relative to today's
 * US Eastern (`America/New_York`) trading date.
 */
export function calcExpirationDTE(expiration: string): string {
  if (!expiration) return '—'
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(expiration.trim())
  if (!m) return '—'
  const expUtc = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  const todayParts = etDateKeyFmt.formatToParts(new Date())
  const get = (t: string) => Number(todayParts.find((p) => p.type === t)?.value ?? Number.NaN)
  const todayUtc = Date.UTC(get('year'), get('month') - 1, get('day'))
  if (Number.isNaN(expUtc) || Number.isNaN(todayUtc)) return '—'
  const diffDays = Math.round((expUtc - todayUtc) / 86_400_000)
  return `${diffDays}d`
}

// ---------------------------------------------------------------------------
// Semantic tones, OCC option symbols, and order status helpers
// ---------------------------------------------------------------------------

export function pnlToneClass(value: number | null | undefined, zeroAsMuted = true): string {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return 'text-(--e-muted)'
  }
  if (Math.abs(value) < ZERO_EPSILON) {
    return zeroAsMuted ? 'text-(--e-muted)' : 'text-(--e-ink)'
  }
  return value > 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
}

export const OCC_OPTION_RE = /^[A-Z]{1,6}\d{6}[CP]\d{8}$/

export interface ParsedOCC {
  underlying: string
  expiration: string
  optionType: 'put' | 'call'
  strike: number
}

export function parseOCCSymbol(sym: string): ParsedOCC | null {
  const m = /^([A-Z]{1,6})(\d{2})(\d{2})(\d{2})([CP])(\d{8})$/.exec(sym.trim().toUpperCase())
  if (!m) return null
  return {
    underlying: m[1],
    expiration: `20${m[2]}-${m[3]}-${m[4]}`,
    optionType: m[5] === 'P' ? 'put' : 'call',
    strike: Number(m[6]) / 1000,
  }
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
    s === 'queued' ||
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
