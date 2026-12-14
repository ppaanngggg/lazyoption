import { useQueries } from '@tanstack/react-query'
import { AlertTriangle, ChevronDown, ChevronRight } from 'lucide-react'
import { Fragment, useEffect, useMemo, useRef, useState } from 'react'
import {
  type AssignmentRiskInfo,
  api,
  type ExperimentLifecycleEntry,
  type OrderFillQuoteSnapshot,
  type Signal,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  STRATEGY_META,
  statusBadgeClass,
} from '../../lib/format'
import { formatOrderTypeLabel, formatTriggerSourceLabel } from '../../lib/glossary'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { formatExitReason, formatHoldMinutes } from './ExperimentOverviewCharts'
import { PaginationBar } from './ExperimentTables'
import { PositionLifecycleChart } from './PositionLifecycleChart'
import { SignalPayoffChart } from './SignalPayoffChart'

export type TimelineFilter =
  | 'all'
  | 'filled'
  | 'missed'
  | 'winners'
  | 'losers'
  | 'assignment_risk'
  | 'pin_risk'
  | 'near_pin'
  | 'full_itm'
  | 'take_profit'
  | 'stop_loss'
  | 'trailing_stop'
  | 'breakeven'
  | 'underlying_breach'
  | 'delta_exit'
  | 'time_exit'

export type TimelineSortBy = 'time' | 'realized_pl' | 'pl_pct' | 'hold_minutes'

function assignmentRiskMeta(risk: AssignmentRiskInfo): {
  label: string
  badgeClass: string
  bannerClass: string
} {
  switch (risk.level) {
    case 'assigned':
      return {
        label: 'Assigned',
        badgeClass: 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)',
        bannerClass: 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)',
      }
    case 'pin_risk':
      return {
        label: 'Pin Risk',
        badgeClass: 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)',
        bannerClass: 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)',
      }
    case 'full_itm':
      return {
        label: 'Full ITM',
        badgeClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
        bannerClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
      }
    default:
      return {
        label: 'Near Pin',
        badgeClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
        bannerClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
      }
  }
}

const etFullFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

const etShortTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

function parseTimestamp(raw: string): Date | null {
  if (!raw) return null
  const trimmed = raw.trim()
  // SQLite DATETIME without timezone is UTC ("YYYY-MM-DD HH:MM:SS")
  const normalized = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(trimmed)
    ? `${trimmed.replace(' ', 'T')}Z`
    : trimmed
  const d = new Date(normalized)
  return Number.isNaN(d.getTime()) ? null : d
}

export function formatETDateTime(raw: string): string {
  const d = parseTimestamp(raw)
  if (!d) return raw || '—'
  const parts = etFullFmt.formatToParts(d)
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')} ${get('hour')}:${get('minute')} ET`
}

export function formatETTimeOnly(raw: string): string {
  const d = parseTimestamp(raw)
  if (!d) return raw || '—'
  return `${etShortTimeFmt.format(d)} ET`
}

interface ExperimentTimelineProps {
  experimentId: number
  entries: ExperimentLifecycleEntry[]
  total: number
  totalAll: number
  limit: number
  offset: number
  hasMore: boolean
  pinRiskRuns: number
  filter: TimelineFilter
  sortBy: TimelineSortBy
  sortDir: 'asc' | 'desc'
  focusedTradeGroupId: number | null
  onFilterChange: (filter: TimelineFilter) => void
  onSortByChange: (sortBy: TimelineSortBy) => void
  onSortDirChange: (dir: 'asc' | 'desc') => void
  onOffsetChange: (offset: number) => void
  onClearFocus?: () => void
}

export function ExperimentTimeline({
  experimentId,
  entries,
  total,
  totalAll,
  limit,
  offset,
  hasMore,
  pinRiskRuns,
  filter,
  sortBy,
  sortDir,
  focusedTradeGroupId,
  onFilterChange,
  onSortByChange,
  onSortDirChange,
  onOffsetChange,
  onClearFocus,
}: ExperimentTimelineProps) {
  const [expandedRunId, setExpandedRunId] = useState<number | null>(null)
  const [inspectedSignalByRun, setInspectedSignalByRun] = useState<Record<number, number>>({})
  const rowRefs = useRef<Record<number, HTMLDivElement | null>>({})

  // When focused on a specific trade group from the chart, auto-expand & scroll to its scan run row.
  useEffect(() => {
    if (focusedTradeGroupId == null) return
    const targetEntry = entries.find((e) =>
      e.trade_groups.some((t) => t.trade_group.id === focusedTradeGroupId),
    )
    if (!targetEntry) return
    setExpandedRunId(targetEntry.scan_run.id)
    window.requestAnimationFrame(() => {
      const el = rowRefs.current[targetEntry.scan_run.id]
      el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    })
  }, [focusedTradeGroupId, entries])

  if (totalAll === 0 && entries.length === 0) {
    return (
      <div className="text-sm text-(--e-muted) py-6 text-center">
        No scan runs recorded in this experiment.
      </div>
    )
  }

  return (
    <div className="space-y-4">
      {/* Focused Trade Banner (from chart click) */}
      {focusedTradeGroupId !== null && (
        <div className="rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-canvas) px-3.5 py-2 flex items-center justify-between gap-3 text-xs text-(--e-secondary)">
          <span className="font-mono-num">
            Focused on Trade Group #{focusedTradeGroupId} from overview chart
          </span>
          <button
            type="button"
            onClick={() => onClearFocus?.()}
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
          >
            Show All Runs
          </button>
        </div>
      )}

      {/* Backend Filter & Sort Controls */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex flex-wrap items-center gap-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
          {(
            [
              ['all', `All (${totalAll})`],
              ['filled', 'Filled'],
              ['missed', 'Missed'],
              ['winners', 'Winners'],
              ['losers', 'Losers'],
              ...(pinRiskRuns > 0
                ? ([['assignment_risk', `Assign / Pin (${pinRiskRuns})`]] as [
                    TimelineFilter,
                    string,
                  ][])
                : []),
              ['take_profit', 'TP'],
              ['stop_loss', 'SL'],
              ['time_exit', 'Time Exit'],
            ] as [TimelineFilter, string][]
          ).map(([val, label]) => (
            <button
              key={val}
              type="button"
              onClick={() => {
                if (focusedTradeGroupId !== null) onClearFocus?.()
                onFilterChange(val)
              }}
              className={`px-2.5 py-1 rounded-(--r-sm) text-xs transition-colors ${
                focusedTradeGroupId === null && filter === val
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            aria-label="Sort timeline by"
            value={sortBy}
            onChange={(e) => onSortByChange(e.target.value as TimelineSortBy)}
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
          >
            <option value="time">Sort: Time</option>
            <option value="realized_pl">Sort: Realized P&amp;L</option>
            <option value="pl_pct">Sort: Return %</option>
            <option value="hold_minutes">Sort: Hold Duration</option>
          </select>
          <button
            type="button"
            onClick={() => onSortDirChange(sortDir === 'desc' ? 'asc' : 'desc')}
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
          >
            {sortDir === 'desc' ? 'Desc ↓' : 'Asc ↑'}
          </button>
          <span className="font-mono-num text-xs text-(--e-muted)">
            {total} {total === 1 ? 'run' : 'runs'} matched
          </span>
        </div>
      </div>

      {/* Causal Timeline List */}
      {entries.length === 0 ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-8 text-center text-sm text-(--e-muted)">
          No scan runs match this filter.
        </div>
      ) : (
        <>
          <div className="rounded-(--r-sm) border border-(--e-hairline) divide-y divide-(--e-hairline) overflow-hidden">
            {/* Column Header */}
            <div className="hidden lg:grid lg:grid-cols-12 gap-3 px-4 py-2.5 bg-(--e-canvas) text-xs font-medium text-(--e-muted)">
              <div className="col-span-2">Scan Time (ET)</div>
              <div className="col-span-1">Signals</div>
              <div className="col-span-3">Selected Combo</div>
              <div className="col-span-3">Entry Order</div>
              <div className="col-span-3 text-right">Outcome &amp; P&amp;L</div>
            </div>

            {entries.map((entry) => {
              const runId = entry.scan_run.id
              const isExpanded = expandedRunId === runId
              const selectedSet = new Set(entry.selected_signal_ids)
              const chosenSig: Signal | undefined =
                entry.signals.find((s) => selectedSet.has(s.id)) ?? entry.signals[0]
              const primaryOrder = entry.entry_orders[0]
              const primaryTrade = entry.trade_groups[0]
              const activeSignalId = inspectedSignalByRun[runId] ?? chosenSig?.id
              const activeSignal =
                entry.signals.find((s) => s.id === activeSignalId) ?? chosenSig ?? null

              return (
                <div
                  key={runId}
                  ref={(el) => {
                    rowRefs.current[runId] = el
                  }}
                  className="bg-(--e-surface)"
                >
                  {/* Collapsed Summary Row */}
                  <button
                    type="button"
                    onClick={() => setExpandedRunId(isExpanded ? null : runId)}
                    className={`w-full text-left px-4 py-3 grid grid-cols-1 lg:grid-cols-12 gap-3 items-center transition-colors ${
                      isExpanded ? 'bg-(--e-row-active)' : 'hover:bg-(--e-row-active)'
                    }`}
                  >
                    {/* 1. Scan Time (ET) */}
                    <div className="lg:col-span-2 flex items-center gap-2 min-w-0">
                      {isExpanded ? (
                        <ChevronDown className="w-4 h-4 text-(--e-ink) shrink-0" />
                      ) : (
                        <ChevronRight className="w-4 h-4 text-(--e-muted) shrink-0" />
                      )}
                      <div className="min-w-0">
                        <div className="font-mono-num text-sm text-(--e-ink) whitespace-nowrap">
                          {formatETDateTime(entry.scan_run.started_at)}
                        </div>
                        {entry.strategy_name && (
                          <div className="text-xs text-(--e-muted) truncate">
                            {entry.strategy_name}
                          </div>
                        )}
                      </div>
                    </div>

                    {/* 2. Candidate Signal Count */}
                    <div className="lg:col-span-1 font-mono-num text-xs text-(--e-secondary)">
                      {entry.signals.length} {entry.signals.length === 1 ? 'sig' : 'sigs'}
                    </div>

                    {/* 3. Selected Combo */}
                    <div className="lg:col-span-3 min-w-0">
                      {chosenSig ? (
                        <>
                          <div className="font-mono-num text-sm text-(--e-ink) truncate">
                            {chosenSig.symbol} {formatLegsSummary(chosenSig.legs)} · {chosenSig.dte}
                            DTE
                          </div>
                          <div className="font-mono-num text-xs text-(--e-muted) mt-0.5">
                            Spot ${chosenSig.underlying_price.toFixed(2)} · Cr $
                            {chosenSig.net_credit.toFixed(2)} · POP{' '}
                            {(chosenSig.pop * 100).toFixed(0)}%
                          </div>
                        </>
                      ) : (
                        <span className="text-sm text-(--e-muted)">No qualifying signals</span>
                      )}
                    </div>

                    {/* 4. Entry Order */}
                    <div className="lg:col-span-3 min-w-0">
                      {primaryOrder ? (
                        <div className="flex flex-wrap items-center gap-2">
                          <span
                            className={`inline-block px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                              primaryOrder.status,
                            )}`}
                          >
                            {primaryOrder.status}
                          </span>
                          <span className="font-mono-num text-xs text-(--e-secondary)">
                            {primaryOrder.order_type.toLowerCase() === 'market'
                              ? 'Market'
                              : `Lmt $${primaryOrder.limit_price.toFixed(2)}`}
                            {primaryOrder.avg_fill_price > 0 && (
                              <span className="text-(--e-ink)">
                                {' '}
                                → Fill ${primaryOrder.avg_fill_price.toFixed(2)}
                              </span>
                            )}
                          </span>
                        </div>
                      ) : (
                        <span className="text-xs text-(--e-muted)">No order placed</span>
                      )}
                    </div>

                    {/* 5. Outcome & P&L */}
                    <div className="lg:col-span-3 lg:text-right">
                      {primaryTrade ? (
                        <div className="flex lg:flex-col lg:items-end items-center justify-between gap-1">
                          <div
                            className={`font-mono-num text-sm font-medium ${
                              primaryTrade.trade_group.realized_pl >= 0
                                ? 'text-(--e-profit)'
                                : 'text-(--e-loss)'
                            }`}
                          >
                            {primaryTrade.trade_group.realized_pl >= 0 ? '+' : ''}
                            {formatCurrency(primaryTrade.trade_group.realized_pl)}{' '}
                            <span className="text-xs font-normal opacity-80">
                              ({primaryTrade.pl_pct >= 0 ? '+' : ''}
                              {(primaryTrade.pl_pct * 100).toFixed(0)}%)
                            </span>
                          </div>
                          <div className="flex flex-wrap lg:justify-end items-center gap-1.5 font-mono-num text-xs text-(--e-muted)">
                            {primaryTrade.assignment_risk && (
                              <span
                                title={primaryTrade.assignment_risk.summary}
                                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border uppercase ${
                                  assignmentRiskMeta(primaryTrade.assignment_risk).badgeClass
                                }`}
                              >
                                <AlertTriangle className="w-3 h-3 shrink-0" />
                                {assignmentRiskMeta(primaryTrade.assignment_risk).label}
                              </span>
                            )}
                            <span>
                              {formatExitReason(primaryTrade.trade_group.close_reason)}
                              {primaryTrade.trade_group.closed_at &&
                                ` · ${formatETTimeOnly(primaryTrade.trade_group.closed_at)}`}
                              {primaryTrade.hold_minutes > 0 &&
                                ` (${formatHoldMinutes(primaryTrade.hold_minutes)})`}
                            </span>
                          </div>
                        </div>
                      ) : primaryOrder ? (
                        <span className="font-mono-num text-xs text-(--e-muted)">
                          Unfilled ({primaryOrder.status})
                        </span>
                      ) : (
                        <span className="font-mono-num text-xs text-(--e-muted)">—</span>
                      )}
                    </div>
                  </button>

                  {/* Expanded 4-Step Causal Drill-Down */}
                  {isExpanded && (
                    <div className="border-t border-(--e-hairline) bg-(--e-surface) px-4 sm:px-5 py-5 space-y-5">
                      {/* Step 1 & 2: Candidate Signals + Signal Payoff Curve */}
                      <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 items-start">
                        {/* Left: Candidates + Legs */}
                        <div className="xl:col-span-7 space-y-4">
                          <div className="space-y-2">
                            <div className="flex items-center justify-between text-xs">
                              <span className="text-sm font-medium text-(--e-ink)">
                                1. Candidate Signals ({entry.signals.length})
                              </span>
                              <span className="text-(--e-muted)">
                                Click a signal to inspect its legs &amp; payoff curve
                              </span>
                            </div>
                            {entry.signals.length === 0 ? (
                              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-4 text-sm text-(--e-muted)">
                                No candidate signals passed strategy filters during this scan.
                              </div>
                            ) : (
                              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) overflow-x-auto">
                                <table className="w-full text-left text-sm border-collapse">
                                  <thead>
                                    <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                                      <th className="py-2 pl-3 pr-2 font-medium">Combo</th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          Credit <InfoTip term="credit" />
                                        </span>
                                      </th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          Max Risk <InfoTip term="max_risk" />
                                        </span>
                                      </th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          POP <InfoTip term="pop" />
                                        </span>
                                      </th>
                                      <th className="py-2 pr-3 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          Ann. <InfoTip term="min_annual_return" />
                                        </span>
                                      </th>
                                    </tr>
                                  </thead>
                                  <tbody className="divide-y divide-(--e-hairline)">
                                    {entry.signals.map((sig, idx) => {
                                      const isChosen = selectedSet.has(sig.id)
                                      const isActive = activeSignal?.id === sig.id
                                      return (
                                        <tr
                                          key={sig.id}
                                          onClick={() =>
                                            setInspectedSignalByRun((prev) => ({
                                              ...prev,
                                              [runId]: sig.id,
                                            }))
                                          }
                                          className={`cursor-pointer transition-colors ${
                                            isActive
                                              ? 'bg-(--e-row-active) shadow-[inset_2px_0_0_var(--e-ink)]'
                                              : 'hover:bg-(--e-row-active)'
                                          }`}
                                        >
                                          <td className="py-2 pl-3 pr-2 font-mono-num text-(--e-ink) whitespace-nowrap">
                                            <span className="text-xs text-(--e-muted) mr-1.5">
                                              #{idx + 1}
                                            </span>
                                            {formatLegsSummary(sig.legs)}
                                            {isChosen && (
                                              <span className="ml-2 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/40 bg-(--e-profit-fill) text-(--e-profit) text-xs uppercase">
                                                Chosen
                                              </span>
                                            )}
                                          </td>
                                          <td className="py-2 pr-2 font-mono-num text-right text-(--e-ink)">
                                            ${sig.net_credit.toFixed(2)}
                                          </td>
                                          <td className="py-2 pr-2 font-mono-num text-right text-(--e-secondary)">
                                            {formatCurrency(sig.max_loss)}
                                          </td>
                                          <td className="py-2 pr-2 font-mono-num text-right text-(--e-secondary)">
                                            {(sig.pop * 100).toFixed(1)}%
                                          </td>
                                          <td className="py-2 pr-3 font-mono-num text-right text-(--e-profit)">
                                            {formatPct(sig.annual_return)}
                                          </td>
                                        </tr>
                                      )
                                    })}
                                  </tbody>
                                </table>
                              </div>
                            )}
                          </div>

                          {/* Active Signal Legs & Greeks */}
                          {activeSignal && activeSignal.legs.length > 0 && (
                            <div className="space-y-2">
                              <div className="flex items-center justify-between text-xs">
                                <span className="text-sm font-medium text-(--e-ink)">
                                  2. Selected Legs &amp; Greeks
                                </span>
                                <span className="font-mono-num text-(--e-muted)">
                                  {STRATEGY_META[activeSignal.structure]?.label ??
                                    activeSignal.structure}{' '}
                                  · Exp {activeSignal.expiration} ({activeSignal.dte}d)
                                </span>
                              </div>
                              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) overflow-x-auto">
                                <table className="w-full text-left text-xs border-collapse font-mono-num">
                                  <thead>
                                    <tr className="border-b border-(--e-hairline) text-(--e-muted)">
                                      <th className="py-2 pl-3 pr-2 font-medium">Side</th>
                                      <th className="py-2 pr-2 font-medium">Contract</th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        Bid / Ask
                                      </th>
                                      <th className="py-2 pr-2 font-medium text-right">Mid</th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          Delta <InfoTip term="delta" />
                                        </span>
                                      </th>
                                      <th className="py-2 pr-2 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          IV <InfoTip term="iv" />
                                        </span>
                                      </th>
                                      <th className="py-2 pr-3 font-medium text-right">
                                        <span className="inline-flex items-center gap-1">
                                          Spread <InfoTip term="max_spread" />
                                        </span>
                                      </th>
                                    </tr>
                                  </thead>
                                  <tbody className="divide-y divide-(--e-hairline)">
                                    {activeSignal.legs.map((leg) => (
                                      <tr key={leg.contract_symbol}>
                                        <td className="py-2 pl-3 pr-2 uppercase">
                                          <span
                                            className={
                                              leg.action === 'sell'
                                                ? 'text-(--e-loss)'
                                                : 'text-(--e-profit)'
                                            }
                                          >
                                            {leg.action}
                                          </span>
                                        </td>
                                        <td className="py-2 pr-2 text-(--e-ink)">
                                          ${leg.strike} {leg.option_type.toUpperCase()}
                                        </td>
                                        <td className="py-2 pr-2 text-right text-(--e-secondary)">
                                          ${leg.bid.toFixed(2)} / ${leg.ask.toFixed(2)}
                                        </td>
                                        <td className="py-2 pr-2 text-right text-(--e-ink)">
                                          ${leg.mid.toFixed(2)}
                                        </td>
                                        <td className="py-2 pr-2 text-right text-(--e-secondary)">
                                          {leg.delta.toFixed(3)}
                                        </td>
                                        <td className="py-2 pr-2 text-right text-(--e-secondary)">
                                          {(leg.iv * 100).toFixed(1)}%
                                        </td>
                                        <td className="py-2 pr-3 text-right text-(--e-muted)">
                                          {(leg.spread_pct * 100).toFixed(1)}%
                                        </td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              </div>
                            </div>
                          )}
                        </div>

                        {/* Right: Signal Expiration Payoff Curve */}
                        <div className="xl:col-span-5">
                          {activeSignal ? (
                            <SignalPayoffChart signal={activeSignal} height={240} />
                          ) : (
                            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-6 text-center text-sm text-(--e-muted)">
                              No signal available to plot payoff.
                            </div>
                          )}
                        </div>
                      </div>

                      {/* Step 3: Orders & Execution Details */}
                      {/* Step 3: Order Execution & Fill Trail (with Fill-Time Quote Book) */}
                      {entry.entry_orders.length > 0 && (
                        <OrderExecutionTrail experimentId={experimentId} entry={entry} />
                      )}

                      {/* Step 4: Position Lifecycle P&L vs Underlying Chart */}
                      {entry.trade_groups.map((tradeItem) => (
                        <div key={tradeItem.trade_group.id} className="space-y-2">
                          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                            <span className="text-sm font-medium text-(--e-ink)">
                              4. Post-Entry Position Lifecycle (#{tradeItem.trade_group.id})
                            </span>
                            <span className="font-mono-num text-(--e-muted)">
                              Opened {formatETTimeOnly(tradeItem.trade_group.opened_at)}
                              {tradeItem.trade_group.closed_at &&
                                ` → Closed ${formatETTimeOnly(tradeItem.trade_group.closed_at)}`}
                              {tradeItem.hold_minutes > 0 &&
                                ` · Hold ${formatHoldMinutes(tradeItem.hold_minutes)}`}
                            </span>
                          </div>
                          {tradeItem.assignment_risk && (
                            <div
                              className={`rounded-(--r-sm) border px-3.5 py-2.5 text-sm flex flex-wrap items-center justify-between gap-2 ${
                                assignmentRiskMeta(tradeItem.assignment_risk).bannerClass
                              }`}
                            >
                              <div className="flex items-start gap-2 min-w-0">
                                <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                                <div className="min-w-0">
                                  <span className="font-mono-num text-xs uppercase font-medium mr-2">
                                    {assignmentRiskMeta(tradeItem.assignment_risk).label}
                                  </span>
                                  <span>
                                    {tradeItem.assignment_risk.summary ||
                                      'Expiration assignment / pin risk detected.'}
                                  </span>
                                </div>
                              </div>
                              <span className="shrink-0 inline-flex items-center gap-1 font-mono-num text-xs">
                                {tradeItem.assignment_risk.settlement_spot != null &&
                                  tradeItem.assignment_risk.settlement_spot > 0 && (
                                    <span>
                                      Close ${tradeItem.assignment_risk.settlement_spot.toFixed(2)}
                                    </span>
                                  )}
                                <InfoTip term="pin_risk" />
                              </span>
                            </div>
                          )}
                          <PositionLifecycleChart
                            experimentId={experimentId}
                            tradeGroupId={tradeItem.trade_group.id}
                            height={260}
                          />
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
          <PaginationBar
            total={total}
            limit={limit}
            offset={offset}
            hasMore={hasMore}
            itemLabel="scan runs"
            onOffsetChange={onOffsetChange}
          />
        </>
      )}
    </div>
  )
}

function OrderExecutionTrail({
  experimentId,
  entry,
}: {
  experimentId: number
  entry: ExperimentLifecycleEntry
}) {
  const trackQueries = useQueries({
    queries: entry.trade_groups.map((t) => ({
      queryKey: queryKeys.experimentTradeTrack(experimentId, t.trade_group.id),
      queryFn: () => api.getExperimentTradeGroupTrack(experimentId, t.trade_group.id),
    })),
  })

  const fillQuotesByOrderId = useMemo(() => {
    const map = new Map<number, OrderFillQuoteSnapshot>()
    for (const q of trackQueries) {
      for (const fq of q.data?.fill_quotes ?? []) {
        map.set(fq.order_id, fq)
      }
    }
    return map
  }, [trackQueries])

  const allOrders = useMemo(
    () => [...entry.entry_orders, ...entry.trade_groups.flatMap((t) => t.close_orders)],
    [entry.entry_orders, entry.trade_groups],
  )

  return (
    <div className="space-y-2">
      <div className="text-sm font-medium text-(--e-ink)">3. Order Execution &amp; Fill Trail</div>
      <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) overflow-x-auto">
        <table className="w-full text-left text-xs font-mono-num border-collapse">
          <thead>
            <tr className="border-b border-(--e-hairline) text-(--e-muted)">
              <th className="py-2 pl-3 pr-2 font-medium">Time (ET)</th>
              <th className="py-2 pr-2 font-medium">Intent</th>
              <th className="py-2 pr-2 font-medium">
                <span className="inline-flex items-center gap-1">
                  Trigger <InfoTip term="order_trigger" />
                </span>
              </th>
              <th className="py-2 pr-2 font-medium">
                <span className="inline-flex items-center gap-1">
                  Order Type <InfoTip term="order_type" />
                </span>
              </th>
              <th className="py-2 pr-2 font-medium text-right">Limit</th>
              <th className="py-2 pr-2 font-medium text-right">Fill</th>
              <th className="py-2 pr-3 font-medium">Status</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-(--e-hairline)">
            {allOrders.map((ord) => {
              const fq = fillQuotesByOrderId.get(ord.id)
              const createdHHMM = formatETTimeOnly(ord.created_at)
              const filledHHMM = fq ? formatETTimeOnly(fq.filled_at) : ''
              const delayedFill = Boolean(fq && filledHHMM && filledHHMM !== createdHHMM)
              return (
                <Fragment key={ord.id}>
                  <tr>
                    <td className="py-2 pl-3 pr-2 text-(--e-muted) whitespace-nowrap">
                      <div>{formatETDateTime(ord.created_at)}</div>
                      {delayedFill && (
                        <div className="text-(--e-caution)">Filled {filledHHMM} ET</div>
                      )}
                    </td>
                    <td className="py-2 pr-2 uppercase text-(--e-ink)">
                      {ord.order_intent || 'open'}
                    </td>
                    <td className="py-2 pr-2 text-(--e-secondary) whitespace-nowrap">
                      {formatTriggerSourceLabel(ord.trigger_source)}
                    </td>
                    <td className="py-2 pr-2 text-(--e-secondary) whitespace-nowrap">
                      {formatOrderTypeLabel(ord.order_type)} ({ord.quantity}x)
                    </td>
                    <td className="py-2 pr-2 text-right text-(--e-secondary)">
                      {ord.limit_price > 0 ? `$${ord.limit_price.toFixed(2)}` : '—'}
                    </td>
                    <td className="py-2 pr-2 text-right text-(--e-ink)">
                      {ord.avg_fill_price > 0 ? `$${ord.avg_fill_price.toFixed(2)}` : '—'}
                    </td>
                    <td className="py-2 pr-3">
                      <span
                        className={`inline-block px-1.5 py-0.5 rounded-(--r-sm) border uppercase ${statusBadgeClass(
                          ord.status,
                        )}`}
                      >
                        {ord.status}
                      </span>
                    </td>
                  </tr>
                  {fq && fq.legs.length > 0 && (
                    <tr className="bg-(--e-surface)">
                      <td colSpan={7} className="px-3 py-2 text-xs text-(--e-muted)">
                        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                          <span className="text-(--e-secondary) font-medium">
                            Quote Book @ {filledHHMM} ET
                          </span>
                          {fq.underlying_price > 0 && (
                            <span>
                              Spot{' '}
                              <span className="text-(--e-ink)">
                                ${fq.underlying_price.toFixed(2)}
                              </span>
                            </span>
                          )}
                          <span>
                            Net Mid <span className="text-(--e-ink)">${fq.net_mid.toFixed(3)}</span>
                          </span>
                          <span>
                            Natural{' '}
                            <span className="text-(--e-ink)">${fq.net_natural.toFixed(2)}</span>
                          </span>
                          <span className="text-(--e-hairline)">|</span>
                          {fq.legs.map((leg) => {
                            const isBuy = leg.action.toLowerCase().startsWith('buy')
                            const typeCode = leg.option_type.toLowerCase() === 'call' ? 'C' : 'P'
                            return (
                              <span key={leg.contract_symbol} className="whitespace-nowrap">
                                <span className={isBuy ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
                                  {isBuy ? 'BUY' : 'SELL'}
                                </span>{' '}
                                <span className="text-(--e-ink)">
                                  ${leg.strike}
                                  {typeCode}
                                </span>{' '}
                                <span className="text-(--e-secondary)">
                                  ${leg.bid.toFixed(2)} × ${leg.ask.toFixed(2)}
                                </span>{' '}
                                (Mid ${leg.mid.toFixed(3)})
                              </span>
                            )
                          })}
                        </div>
                      </td>
                    </tr>
                  )}
                </Fragment>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}
