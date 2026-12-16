import { formatSignedPct, humanizeEnum } from '../../lib/format'

export function allocationLabel(mode: string | undefined): string {
  switch (mode) {
    case 'margin_normalized':
      return 'Margin-Normalized'
    case 'lot_multipliers':
      return 'Lot Multipliers'
    case 'account_equity':
    case undefined:
    case '':
      return 'Account Equity'
    default:
      return humanizeEnum(mode)
  }
}

export function weightingLabel(mode: string | undefined): string {
  switch (mode) {
    case 'equal':
      return 'Equal Weight'
    case 'inverse_vol':
      return 'Inverse Vol'
    case 'manual':
      return 'Manual Weights'
    case 'lots':
      return 'Lot Multipliers'
    default:
      return mode ? humanizeEnum(mode) : 'Equal Weight'
  }
}

export function alignmentLabel(mode: string | undefined): string {
  switch (mode) {
    case 'overlap':
      return 'Overlap'
    case 'union':
      return 'Union'
    default:
      return mode ? humanizeEnum(mode) : 'Overlap'
  }
}

/**
 * Formats a value already expressed in percentage points (e.g. `12.5` -> `+12.50%`)
 * using the shared `formatSignedPct` formatter from `lib/format.ts`.
 */
export function formatPctPoints(value: number | null | undefined, decimals = 2): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return formatSignedPct(value / 100, decimals)
}
