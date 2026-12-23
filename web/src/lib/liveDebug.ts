import type { ScanRun } from './api'

export interface SymbolDiagnostic {
  strategy_id: number
  symbol: string
  spot?: number
  session_open?: number
  prior_close?: number
  vwap?: number
  orb_high?: number
  orb_low?: number
  gap_pct?: number
  atm_iv?: number
  session_move_pct?: number
  rolling_return_pct?: number
  range_to_em?: number
  vwap_dist_pct?: number
  chain_contracts?: number
  quoted_contracts?: number
  signal_count: number
  skip_reason?: string
}

export interface ScanDiagnostics {
  evaluated_at?: string
  symbols?: SymbolDiagnostic[]
  warnings?: string[]
}

export interface AttributedExternalFill {
  broker_order_id?: string
  contract_symbol?: string
  action?: string
  quantity?: number
  avg_fill_price?: number
  filled_at?: string
}

export interface ExitSnapshot {
  triggered_at?: string
  rule_name?: string
  close_reason?: string
  order_type?: string
  spot?: number
  spot_source?: string
  close_cost?: number
  peak_profit_frac?: number
  max_short_abs_delta?: number
  remaining_dte?: number
  minutes_to_close?: number
  external_fills?: AttributedExternalFill[]
}

export function parseScanDiagnostics(raw?: string | null): ScanDiagnostics | null {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed === '{}') return null
  try {
    const parsed = JSON.parse(trimmed) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    return parsed as ScanDiagnostics
  } catch {
    return null
  }
}

export function parseExitSnapshot(raw?: string | null): ExitSnapshot | null {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed === '{}') return null
  try {
    const parsed = JSON.parse(trimmed) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    return parsed as ExitSnapshot
  } catch {
    return null
  }
}

export interface ScanRunOutcomeSummary {
  tone: 'profit' | 'caution' | 'loss' | 'muted'
  label: string
  detail: string
  hasIssue: boolean
  isSkipped: boolean
}

export function summarizeScanRunOutcome(run: ScanRun): ScanRunOutcomeSummary {
  const status = (run.status || '').trim().toLowerCase()
  const diag = parseScanDiagnostics(run.diagnostics_json)
  const firstWarning = diag?.warnings?.find((w) => w.trim().length > 0)?.trim() ?? ''
  const firstSkip = diag?.symbols?.find((s) => s.skip_reason?.trim())?.skip_reason?.trim() ?? ''
  const errMsg = (run.error_msg || '').trim()

  if (status === 'failed') {
    return {
      tone: 'loss',
      label: 'Failed',
      detail: errMsg || firstWarning || firstSkip || 'Scan failed',
      hasIssue: true,
      isSkipped: false,
    }
  }

  if (errMsg || firstWarning) {
    return {
      tone: 'loss',
      label: run.signal_count > 0 ? `${run.signal_count} sig · Warn` : 'Error / Warn',
      detail: errMsg || firstWarning,
      hasIssue: true,
      isSkipped: run.signal_count === 0,
    }
  }

  if (run.signal_count > 0) {
    const ordPart = run.order_count > 0 ? ` · ${run.order_count} ord` : ''
    const firstSym = diag?.symbols?.[0]
    const symDetail = firstSym
      ? [
          firstSym.spot ? `Spot $${firstSym.spot.toFixed(2)}` : '',
          firstSym.quoted_contracts != null ? `${firstSym.quoted_contracts} quoted` : '',
        ]
          .filter(Boolean)
          .join(' · ')
      : ''
    return {
      tone: 'profit',
      label: `${run.signal_count} sig${ordPart}`,
      detail: symDetail || 'Signal generated',
      hasIssue: false,
      isSkipped: false,
    }
  }

  if (firstSkip) {
    return {
      tone: 'caution',
      label: 'Skipped',
      detail: firstSkip,
      hasIssue: false,
      isSkipped: true,
    }
  }

  if (status === 'running') {
    return {
      tone: 'caution',
      label: 'Running',
      detail: 'Evaluating market data…',
      hasIssue: false,
      isSkipped: false,
    }
  }

  return {
    tone: 'muted',
    label: '0 sig',
    detail: diag?.symbols?.length
      ? 'Evaluated — no qualifying contracts'
      : 'No diagnostics recorded',
    hasIssue: false,
    isSkipped: true,
  }
}

export function formatPrettyJSON(raw?: string | null): string {
  if (!raw) return '{}'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}
