import { AlertTriangle, ChevronDown, ChevronRight, Code2 } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { Link } from 'react-router'
import type { ScanRun } from '../../lib/api'
import {
  formatDurationBetween,
  formatETDateTimeSeconds,
  formatETShortDateTime,
  formatPct,
  humanizeEnum,
} from '../../lib/format'
import {
  formatPrettyJSON,
  parseScanDiagnostics,
  type SymbolDiagnostic,
  summarizeScanRunOutcome,
} from '../../lib/liveDebug'
import { CopyButton } from '../ui/CopyButton'
import { InfoTip } from '../ui/InfoTip'
import { SegmentedControl, type SegmentedOption } from '../ui/SegmentedControl'
import { StatePanel } from '../ui/StatePanel'

type RunFilter = 'all' | 'signals' | 'skipped' | 'errors'

export interface ScanRunsPanelProps {
  runs: ScanRun[]
  isLoading: boolean
  isError: boolean
  error: unknown
  onRetry: () => void
  showStrategyColumn?: boolean
  onInspectRunSignals?: (runId: number) => void
  emptyMessage?: string
}

function outcomeBadgeClass(tone: 'profit' | 'caution' | 'loss' | 'muted'): string {
  switch (tone) {
    case 'profit':
      return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
    case 'caution':
      return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
    case 'loss':
      return 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
    default:
      return 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
  }
}

export function ScanRunDiagnosticDetail({
  run,
  onInspectRunSignals,
}: {
  run: ScanRun
  onInspectRunSignals?: (runId: number) => void
}) {
  const [showRaw, setShowRaw] = useState(false)
  const diag = useMemo(() => parseScanDiagnostics(run.diagnostics_json), [run.diagnostics_json])
  const warnings = diag?.warnings?.filter((w) => w.trim().length > 0) ?? []
  const symbols = diag?.symbols ?? []
  const hasRaw = Boolean(run.diagnostics_json && run.diagnostics_json.trim() !== '{}')

  return (
    <div className="space-y-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2 text-(--e-muted) font-mono-num">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <span>
            Started:{' '}
            <span className="text-(--e-ink)">{formatETDateTimeSeconds(run.started_at)}</span>
          </span>
          {run.finished_at && (
            <span>
              Finished:{' '}
              <span className="text-(--e-ink)">{formatETDateTimeSeconds(run.finished_at)}</span>
            </span>
          )}
          <span>
            Duration:{' '}
            <span className="text-(--e-ink)">
              {formatDurationBetween(run.started_at, run.finished_at)}
            </span>
          </span>
          {diag?.evaluated_at && (
            <span>
              Evaluated:{' '}
              <span className="text-(--e-secondary)">
                {formatETDateTimeSeconds(diag.evaluated_at)}
              </span>
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          {run.signal_count > 0 && onInspectRunSignals && (
            <button
              type="button"
              onClick={() => onInspectRunSignals(run.id)}
              className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-ink) hover:border-(--e-hairline-strong) font-sans font-medium transition-colors"
            >
              View Signals ({run.signal_count})
            </button>
          )}
          {hasRaw && (
            <button
              type="button"
              onClick={() => setShowRaw((v) => !v)}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) font-sans transition-colors"
            >
              <Code2 className="w-3.5 h-3.5" />
              {showRaw ? 'Hide Raw JSON' : 'Raw JSON'}
            </button>
          )}
        </div>
      </div>

      {/* Errors / Warnings */}
      {(run.error_msg || warnings.length > 0) && (
        <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2.5 space-y-1 text-(--e-loss)">
          <div className="flex items-center gap-1.5 font-medium">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
            <span>Errors &amp; Execution Warnings</span>
          </div>
          {run.error_msg && <p className="font-mono-num break-words">{run.error_msg}</p>}
          {warnings
            .filter((w) => w !== run.error_msg)
            .map((w) => (
              <p key={`${run.id}-warn-${w}`} className="font-mono-num break-words">
                {w}
              </p>
            ))}
        </div>
      )}

      {/* Per-Symbol Diagnostic Cards */}
      {symbols.length > 0 ? (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
          {symbols.map((sym) => (
            <SymbolDiagCard
              key={`${run.id}-${sym.strategy_id}-${sym.symbol}-${sym.skip_reason ?? ''}`}
              diag={sym}
            />
          ))}
        </div>
      ) : !run.error_msg && warnings.length === 0 ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-3 py-2.5 text-(--e-muted)">
          No per-symbol diagnostics were persisted for this scan run.
        </div>
      ) : null}

      {showRaw && hasRaw && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) overflow-hidden">
          <div className="px-3 py-1.5 border-b border-(--e-hairline) flex items-center justify-between">
            <span className="font-mono-num text-(--e-muted)">diagnostics_json</span>
            <CopyButton
              value={formatPrettyJSON(run.diagnostics_json)}
              label="Copy JSON"
              title="Copy diagnostics JSON"
            />
          </div>
          <pre className="p-3 overflow-x-auto max-h-64 font-mono-num text-xs text-(--e-secondary) leading-relaxed">
            {formatPrettyJSON(run.diagnostics_json)}
          </pre>
        </div>
      )}
    </div>
  )
}

function SymbolDiagCard({ diag }: { diag: SymbolDiagnostic }) {
  const metrics: { label: string; value: string }[] = []
  if (diag.spot != null && diag.spot > 0) {
    metrics.push({ label: 'Spot', value: `$${diag.spot.toFixed(2)}` })
  }
  if (diag.session_open != null && diag.session_open > 0) {
    metrics.push({ label: 'Session Open', value: `$${diag.session_open.toFixed(2)}` })
  }
  if (diag.prior_close != null && diag.prior_close > 0) {
    metrics.push({ label: 'Prior Close', value: `$${diag.prior_close.toFixed(2)}` })
  }
  if (diag.gap_pct != null && Math.abs(diag.gap_pct) > 1e-9) {
    metrics.push({ label: 'Gap %', value: formatPct(diag.gap_pct, 2) })
  }
  if (diag.vwap != null && diag.vwap > 0) {
    metrics.push({ label: 'VWAP', value: `$${diag.vwap.toFixed(2)}` })
  }
  if (diag.vwap_dist_pct != null && Math.abs(diag.vwap_dist_pct) > 1e-9) {
    metrics.push({ label: 'VWAP Dist', value: formatPct(diag.vwap_dist_pct, 2) })
  }
  if (diag.orb_high != null && diag.orb_low != null && (diag.orb_high > 0 || diag.orb_low > 0)) {
    metrics.push({
      label: 'ORB Range',
      value: `$${diag.orb_low.toFixed(2)}–$${diag.orb_high.toFixed(2)}`,
    })
  }
  if (diag.atm_iv != null && diag.atm_iv > 0) {
    metrics.push({ label: 'ATM IV', value: formatPct(diag.atm_iv, 2) })
  }
  if (diag.session_move_pct != null && Math.abs(diag.session_move_pct) > 1e-9) {
    metrics.push({ label: 'Day Move', value: formatPct(diag.session_move_pct, 2) })
  }
  if (diag.rolling_return_pct != null && Math.abs(diag.rolling_return_pct) > 1e-9) {
    metrics.push({ label: 'Roll Ret', value: formatPct(diag.rolling_return_pct, 2) })
  }
  if (diag.range_to_em != null && diag.range_to_em > 0) {
    metrics.push({ label: 'Range / EM', value: `${diag.range_to_em.toFixed(2)}x` })
  }
  if (diag.chain_contracts != null || diag.quoted_contracts != null) {
    metrics.push({
      label: 'Chain / Quoted',
      value: `${diag.chain_contracts ?? '—'} / ${diag.quoted_contracts ?? '—'}`,
    })
  }

  return (
    <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3 space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="font-mono-num text-sm font-semibold text-(--e-ink)">
            {diag.symbol || 'Unknown'}
          </span>
          <span
            className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-xs ${
              diag.signal_count > 0
                ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                : diag.skip_reason
                  ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                  : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
            }`}
          >
            {diag.signal_count} sig
          </span>
        </div>
        {diag.spot != null && diag.spot > 0 && (
          <span className="font-mono-num text-xs text-(--e-secondary)">
            ${diag.spot.toFixed(2)}
          </span>
        )}
      </div>

      {diag.skip_reason && (
        <div className="rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) px-2.5 py-1.5 font-mono-num text-xs text-(--e-caution) break-words">
          Skip reason: {diag.skip_reason}
        </div>
      )}

      {metrics.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {metrics.map((m) => (
            <span
              key={m.label}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs"
            >
              <span className="text-(--e-muted)">{m.label}:</span>
              <span className="text-(--e-ink)">{m.value}</span>
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

export function ScanRunsPanel({
  runs,
  isLoading,
  isError,
  error,
  onRetry,
  showStrategyColumn = true,
  onInspectRunSignals,
  emptyMessage = 'No scheduled scan runs recorded yet.',
}: ScanRunsPanelProps) {
  const [filter, setFilter] = useState<RunFilter>('all')
  const [expandedRunId, setExpandedRunId] = useState<number | null>(null)

  const summarized = useMemo(
    () => runs.map((run) => ({ run, summary: summarizeScanRunOutcome(run) })),
    [runs],
  )

  const counts = useMemo(() => {
    let signals = 0
    let skipped = 0
    let errors = 0
    for (const item of summarized) {
      if (item.run.signal_count > 0) signals++
      if (item.summary.isSkipped) skipped++
      if (item.summary.hasIssue) errors++
    }
    return { all: summarized.length, signals, skipped, errors }
  }, [summarized])

  const filtered = useMemo(() => {
    switch (filter) {
      case 'signals':
        return summarized.filter((i) => i.run.signal_count > 0)
      case 'skipped':
        return summarized.filter((i) => i.summary.isSkipped)
      case 'errors':
        return summarized.filter((i) => i.summary.hasIssue)
      default:
        return summarized
    }
  }, [summarized, filter])

  const filterOptions: SegmentedOption<RunFilter>[] = [
    { value: 'all', label: 'All', count: counts.all },
    { value: 'signals', label: 'Signals', count: counts.signals },
    { value: 'skipped', label: 'Skipped (0)', count: counts.skipped },
    { value: 'errors', label: 'Errors', count: counts.errors },
  ]

  const colSpan = showStrategyColumn ? 6 : 5

  return (
    <div>
      {/* Filter Strip */}
      <div className="px-4 py-2.5 border-b border-(--e-hairline) bg-(--e-canvas)/40 flex flex-wrap items-center justify-between gap-3">
        <SegmentedControl
          value={filter}
          options={filterOptions}
          onChange={setFilter}
          size="xs"
          ariaLabel="Filter scan runs"
          className="flex-wrap"
        />
        <span className="inline-flex items-center gap-1 text-xs text-(--e-muted)">
          Click a row to inspect filter &amp; skip diagnostics
          <InfoTip term="scan_diagnostics" />
        </span>
      </div>

      {isLoading ? (
        <StatePanel kind="loading" compact message="Loading scan runs…" />
      ) : isError ? (
        <div className="p-4">
          <StatePanel
            kind="error"
            title="Failed to load scan runs"
            error={error}
            onRetry={onRetry}
          />
        </div>
      ) : filtered.length === 0 ? (
        <div className="p-4">
          <StatePanel
            kind="empty"
            compact
            message={runs.length === 0 ? emptyMessage : 'No scan runs match the current filter.'}
          />
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="pl-4 pr-1 py-2.5 w-8 font-medium" aria-label="Expand" />
                <th className="px-2 py-2.5 font-medium">Run / Time (ET)</th>
                {showStrategyColumn && <th className="px-3 py-2.5 font-medium">Strategy</th>}
                <th className="px-3 py-2.5 font-medium">Trigger / Mode</th>
                <th className="px-3 py-2.5 font-medium">Outcome</th>
                <th className="pl-3 pr-4 py-2.5 font-medium">Diagnostic / Reason</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map(({ run, summary }) => {
                const expanded = expandedRunId === run.id
                const duration = formatDurationBetween(run.started_at, run.finished_at)
                return (
                  <Fragment key={run.id}>
                    <tr
                      tabIndex={0}
                      onClick={() => setExpandedRunId(expanded ? null : run.id)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          setExpandedRunId(expanded ? null : run.id)
                        }
                      }}
                      className={`cursor-pointer border-b border-(--e-hairline) focus-visible:outline-none focus-visible:bg-(--e-row-active) transition-colors ${
                        expanded ? 'bg-(--e-row-active)' : 'hover:bg-(--e-row-active)'
                      }`}
                    >
                      <td className="pl-4 pr-1 py-2.5 text-(--e-muted)">
                        {expanded ? (
                          <ChevronDown className="w-4 h-4" />
                        ) : (
                          <ChevronRight className="w-4 h-4" />
                        )}
                      </td>
                      <td className="px-2 py-2.5 whitespace-nowrap">
                        <div className="font-mono-num text-xs text-(--e-ink)">
                          #{run.id}{' '}
                          <span className="text-(--e-secondary)">
                            {formatETShortDateTime(run.started_at)}
                          </span>
                        </div>
                        <div className="font-mono-num text-xs text-(--e-muted)">
                          {duration !== '—' ? `Duration ${duration}` : humanizeEnum(run.status)}
                        </div>
                      </td>
                      {showStrategyColumn && (
                        <td
                          className="px-3 py-2.5 max-w-[240px]"
                          onClick={(e) => e.stopPropagation()}
                          onKeyDown={(e) => e.stopPropagation()}
                        >
                          {run.strategy_id != null ? (
                            <Link
                              to={`/strategies/${run.strategy_id}`}
                              title={run.strategy_name || `Strategy #${run.strategy_id}`}
                              className="block truncate font-medium text-(--e-ink) hover:underline"
                            >
                              {run.strategy_name || `Strategy #${run.strategy_id}`}
                            </Link>
                          ) : (
                            <span className="block truncate text-(--e-secondary)">
                              {run.strategy_name || '—'}
                            </span>
                          )}
                        </td>
                      )}
                      <td className="px-3 py-2.5 whitespace-nowrap text-xs font-mono-num text-(--e-secondary)">
                        {humanizeEnum(run.trigger_type)} · {humanizeEnum(run.mode || 'scan')}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs font-medium ${outcomeBadgeClass(
                            summary.tone,
                          )}`}
                        >
                          {summary.label}
                        </span>
                      </td>
                      <td className="pl-3 pr-4 py-2.5 min-w-[180px] max-w-[380px]">
                        <div
                          className={`truncate font-mono-num text-xs ${
                            summary.tone === 'loss'
                              ? 'text-(--e-loss)'
                              : summary.tone === 'caution'
                                ? 'text-(--e-caution)'
                                : 'text-(--e-secondary)'
                          }`}
                          title={summary.detail}
                        >
                          {summary.detail}
                        </div>
                      </td>
                    </tr>
                    {expanded && (
                      <tr className="border-b border-(--e-hairline) bg-(--e-canvas)/50">
                        <td colSpan={colSpan} className="px-4 py-3">
                          <ScanRunDiagnosticDetail
                            run={run}
                            onInspectRunSignals={onInspectRunSignals}
                          />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
