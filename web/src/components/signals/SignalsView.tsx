import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  Loader2,
  Pencil,
  Play,
  Plus,
  ScanSearch,
  Trash2,
} from 'lucide-react'
import {
  api,
  type Rule,
  type RulePayload,
  type ScanRun,
  type Signal,
  type SignalLeg,
  type StrategyType,
} from '../../lib/api'
import { RuleDrawer } from './RuleDrawer'
import { SignalDetailPanel } from './SignalDetailPanel'
import {
  formatCurrency,
  formatPct,
  STRATEGY_META,
  STRATEGY_OPTIONS,
} from './constants'

function formatLegsSummary(legs: SignalLeg[]): string {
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

function formatRunLabel(run: ScanRun): string {
  const time = new Date(run.started_at).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
  const mode = run.mode ? run.mode.toUpperCase() : 'SCAN'
  return `${time} · ${mode} · ${run.signal_count} signals`
}

export function SignalsView() {
  const queryClient = useQueryClient()

  // Filters & UI state
  const [selectedRunId, setSelectedRunId] = useState<string>('latest')
  const [strategyFilter, setStrategyFilter] = useState<StrategyType | ''>('')
  const [onlyAffordable, setOnlyAffordable] = useState<boolean>(false)
  const [rulesExpanded, setRulesExpanded] = useState<boolean>(true)
  const [selectedSignalId, setSelectedSignalId] = useState<number | null>(null)

  // Rule drawer state
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingRule, setEditingRule] = useState<Rule | null>(null)
  const [scanningRuleId, setScanningRuleId] = useState<number | null>(null)
  const [scanBanner, setScanBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  // Queries
  const rulesQuery = useQuery({
    queryKey: ['rules'],
    queryFn: api.getRules,
  })

  const runsQuery = useQuery({
    queryKey: ['scan-runs'],
    queryFn: api.getScanRuns,
  })

  const signalsQuery = useQuery({
    queryKey: ['signals', selectedRunId, strategyFilter, onlyAffordable],
    queryFn: () =>
      api.getSignals({
        run_id: selectedRunId,
        strategy: strategyFilter,
        only_affordable: onlyAffordable,
      }),
  })

  // Mutations
  const saveRuleMutation = useMutation({
    mutationFn: (payload: RulePayload) =>
      editingRule ? api.updateRule(editingRule.id, payload) : api.createRule(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rules'] })
      setDrawerOpen(false)
      setEditingRule(null)
    },
  })

  const toggleRuleMutation = useMutation({
    mutationFn: (rule: Rule) =>
      api.updateRule(rule.id, {
        name: rule.name,
        strategy: rule.strategy,
        symbols: rule.symbols,
        min_dte: rule.min_dte,
        max_dte: rule.max_dte,
        min_delta: rule.min_delta,
        max_delta: rule.max_delta,
        min_annual_return: rule.min_annual_return,
        pricing_mode: rule.pricing_mode,
        min_open_interest: rule.min_open_interest,
        max_spread_pct: rule.max_spread_pct,
        wing_mode: rule.wing_mode,
        wing_width: rule.wing_width,
        long_min_delta: rule.long_min_delta,
        long_max_delta: rule.long_max_delta,
        auto_cc_positions: rule.auto_cc_positions,
        filter_by_bp: rule.filter_by_bp,
        enabled: !rule.enabled,
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rules'] })
    },
  })

  const deleteRuleMutation = useMutation({
    mutationFn: (id: number) => api.deleteRule(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rules'] })
    },
  })

  const scanMutation = useMutation({
    mutationFn: (ruleId?: number | null) => {
      setScanningRuleId(ruleId ?? null)
      setScanBanner(null)
      return api.runScan(ruleId)
    },
    onSuccess: (run) => {
      setScanningRuleId(null)
      queryClient.invalidateQueries({ queryKey: ['scan-runs'] })
      queryClient.invalidateQueries({ queryKey: ['signals'] })
      setSelectedRunId('latest')
      if (run.status === 'failed' && run.error_msg) {
        setScanBanner({ type: 'err', text: `Scan finished with error: ${run.error_msg}` })
      } else {
        setScanBanner({
          type: 'ok',
          text: `Scan #${run.id} completed (${run.mode}): ${run.signal_count} signal${
            run.signal_count === 1 ? '' : 's'
          } found.`,
        })
      }
    },
    onError: (err) => {
      setScanningRuleId(null)
      setScanBanner({ type: 'err', text: (err as Error).message || 'Scan failed.' })
    },
  })

  const rules = rulesQuery.data ?? []
  const runs = runsQuery.data ?? []

  const sortedSignals = useMemo<Signal[]>(() => {
    const list = signalsQuery.data?.signals ?? []
    return [...list].sort((a, b) => b.annual_return - a.annual_return)
  }, [signalsQuery.data])

  const selectedSignal = useMemo(
    () => sortedSignals.find((s) => s.id === selectedSignalId) ?? null,
    [sortedSignals, selectedSignalId],
  )

  const openCreateDrawer = () => {
    setEditingRule(null)
    saveRuleMutation.reset()
    setDrawerOpen(true)
  }

  const openEditDrawer = (rule: Rule) => {
    setEditingRule(rule)
    saveRuleMutation.reset()
    setDrawerOpen(true)
  }

  return (
    <div className="space-y-6">
      {/* Page Header & Top Action Bar */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-[var(--e-ink)]">
            Signals
          </h2>
          <p className="text-xs text-[var(--e-secondary)] mt-1">
            Deterministic multi-leg options scanner with local Black-Scholes IV, Greeks, and payoff
            analysis.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={openCreateDrawer}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-surface)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] transition-colors"
          >
            <Plus className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
            New Rule
          </button>

          <button
            type="button"
            onClick={() => scanMutation.mutate(null)}
            disabled={scanMutation.isPending}
            className="inline-flex items-center gap-2 px-3.5 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {scanMutation.isPending && scanningRuleId === null ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <ScanSearch className="w-3.5 h-3.5" />
            )}
            Scan All
          </button>
        </div>
      </div>

      {/* Scan Status Banner */}
      {scanBanner && (
        <div
          className={`rounded-[var(--r-sm)] border px-4 py-2.5 text-xs flex items-center justify-between ${
            scanBanner.type === 'ok'
              ? 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
              : 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
          }`}
        >
          <span>{scanBanner.text}</span>
          <button
            type="button"
            onClick={() => setScanBanner(null)}
            className="text-[var(--e-secondary)] hover:text-[var(--e-ink)] ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Collapsible Rules Section */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
        <button
          type="button"
          onClick={() => setRulesExpanded((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-[var(--e-row-active)] transition-colors"
        >
          <div className="flex items-center gap-2">
            {rulesExpanded ? (
              <ChevronDown className="w-4 h-4 text-[var(--e-muted)]" />
            ) : (
              <ChevronRight className="w-4 h-4 text-[var(--e-muted)]" />
            )}
            <span className="font-serif-editorial text-sm text-[var(--e-ink)]">Scan Rules</span>
            <span className="text-xs font-mono-num text-[var(--e-muted)]">
              ({rules.filter((r) => r.enabled).length} enabled / {rules.length} total)
            </span>
          </div>
          <span className="text-xs text-[var(--e-muted)]">
            {rulesExpanded ? 'Collapse' : 'Expand'}
          </span>
        </button>

        {rulesExpanded && (
          <div className="p-4 pt-2 border-t border-[var(--e-hairline)]">
            {rulesQuery.isLoading ? (
              <p className="text-xs text-[var(--e-muted)] py-3">Loading rules...</p>
            ) : rules.length === 0 ? (
              <div className="py-6 text-center space-y-2.5">
                <p className="text-xs text-[var(--e-secondary)]">No scan rules configured yet.</p>
                <button
                  type="button"
                  onClick={openCreateDrawer}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 transition-opacity"
                >
                  <Plus className="w-3.5 h-3.5" />
                  Create First Rule
                </button>
              </div>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3 pt-2">
                {rules.map((rule) => {
                  const meta = STRATEGY_META[rule.strategy]
                  const isScanningThis = scanMutation.isPending && scanningRuleId === rule.id
                  return (
                    <div
                      key={rule.id}
                      className={`rounded-[var(--r-sm)] border p-4 space-y-3 transition-opacity ${
                        rule.enabled
                          ? 'border-[var(--e-hairline)] bg-[var(--e-canvas)]'
                          : 'border-[var(--e-hairline)] bg-[var(--e-canvas)] opacity-55'
                      }`}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 flex-wrap">
                            <h4 className="text-xs font-semibold text-[var(--e-ink)] truncate">
                              {rule.name}
                            </h4>
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-[var(--r-sm)] text-xs font-medium border ${meta.badgeClass}`}
                            >
                              {meta.shortLabel}
                            </span>
                          </div>
                          <p className="text-xs font-mono-num text-[var(--e-muted)] mt-1 truncate">
                            {rule.symbols.length > 0
                              ? rule.symbols.join(', ')
                              : rule.auto_cc_positions
                                ? 'Auto-detected Stock Positions'
                                : 'No symbols'}
                          </p>
                        </div>

                        <button
                          type="button"
                          onClick={() => toggleRuleMutation.mutate(rule)}
                          className={`shrink-0 px-2 py-0.5 rounded-[var(--r-sm)] text-xs font-medium border transition-colors ${
                            rule.enabled
                              ? 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
                              : 'border-[var(--e-hairline)] bg-[var(--e-subtle)] text-[var(--e-muted)]'
                          }`}
                          title="Toggle rule enabled"
                        >
                          {rule.enabled ? 'Enabled' : 'Paused'}
                        </button>
                      </div>

                      <div className="grid grid-cols-2 gap-x-3 gap-y-1 text-xs text-[var(--e-muted)]">
                        <div>
                          DTE:{' '}
                          <span className="text-[var(--e-ink)] font-mono-num">
                            {rule.min_dte}–{rule.max_dte}d
                          </span>
                        </div>
                        <div>
                          Delta:{' '}
                          <span className="text-[var(--e-ink)] font-mono-num">
                            {rule.min_delta.toFixed(2)}–{rule.max_delta.toFixed(2)}
                          </span>
                        </div>
                        <div>
                          Min Yield:{' '}
                          <span className="text-[var(--e-profit)] font-mono-num">
                            {formatPct(rule.min_annual_return)}
                          </span>
                        </div>
                        <div>
                          Pricing:{' '}
                          <span className="text-[var(--e-ink)] capitalize">{rule.pricing_mode}</span>
                        </div>
                      </div>

                      <div className="pt-2 border-t border-[var(--e-hairline)] flex items-center justify-end gap-1.5">
                        <button
                          type="button"
                          onClick={() => scanMutation.mutate(rule.id)}
                          disabled={scanMutation.isPending}
                          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-surface)] hover:border-[var(--e-hairline-strong)] text-[var(--e-ink)] text-xs font-medium disabled:opacity-50 transition-colors"
                          title="Scan this rule"
                        >
                          {isScanningThis ? (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          ) : (
                            <Play className="w-3 h-3" />
                          )}
                          Scan
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditDrawer(rule)}
                          className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
                          title="Edit rule"
                        >
                          <Pencil className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            if (window.confirm(`Delete rule "${rule.name}"?`)) {
                              deleteRuleMutation.mutate(rule.id)
                            }
                          }}
                          className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-loss)] hover:bg-[var(--e-loss-fill)] transition-colors"
                          title="Delete rule"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Main Split Workspace: Signals Table + Right Detail Panel */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden grid grid-cols-1 xl:grid-cols-12 items-start">
        <div className={`${selectedSignal ? 'xl:col-span-7' : 'xl:col-span-12'} min-w-0`}>
          {/* Filter Tabs & Run Selector */}
          <div className="px-4 pt-3 pb-0 border-b border-[var(--e-hairline)] flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-5 overflow-x-auto whitespace-nowrap">
              <button
                type="button"
                onClick={() => setStrategyFilter('')}
                className={`pb-2.5 text-xs font-medium border-b-2 transition-colors ${
                  strategyFilter === ''
                    ? 'border-[var(--e-ink)] text-[var(--e-ink)]'
                    : 'border-transparent text-[var(--e-muted)] hover:text-[var(--e-secondary)]'
                }`}
              >
                All
              </button>
              {STRATEGY_OPTIONS.map((strategy) => {
                const active = strategyFilter === strategy
                return (
                  <button
                    key={strategy}
                    type="button"
                    onClick={() => setStrategyFilter(strategy)}
                    className={`pb-2.5 text-xs font-medium border-b-2 transition-colors ${
                      active
                        ? 'border-[var(--e-ink)] text-[var(--e-ink)]'
                        : 'border-transparent text-[var(--e-muted)] hover:text-[var(--e-secondary)]'
                    }`}
                  >
                    {STRATEGY_META[strategy].shortLabel}
                  </button>
                )
              })}
            </div>

            <div className="flex flex-wrap items-center gap-3 pb-2.5">
              <label className="inline-flex items-center gap-2 text-xs text-[var(--e-secondary)] cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={onlyAffordable}
                  onChange={(e) => setOnlyAffordable(e.target.checked)}
                  className="accent-[var(--e-ink)]"
                />
                Affordable Only
              </label>

              <select
                value={selectedRunId}
                onChange={(e) => {
                  setSelectedRunId(e.target.value)
                  setSelectedSignalId(null)
                }}
                className="rounded-[var(--r-sm)] bg-[var(--e-canvas)] border border-[var(--e-hairline)] px-2.5 py-1 text-xs text-[var(--e-ink)] focus:outline-none focus:border-[var(--e-hairline-strong)]"
              >
                <option value="latest">
                  Latest Scan
                  {signalsQuery.data?.run ? ` (${formatRunLabel(signalsQuery.data.run)})` : ''}
                </option>
                {runs.map((run) => (
                  <option key={run.id} value={String(run.id)}>
                    #{run.id} · {formatRunLabel(run)}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {signalsQuery.isLoading ? (
            <div className="p-10 text-center text-xs text-[var(--e-muted)] flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-[var(--e-secondary)]" />
              Loading signals...
            </div>
          ) : signalsQuery.isError ? (
            <div className="p-8 text-center text-xs text-[var(--e-loss)]">
              {(signalsQuery.error as Error).message}
            </div>
          ) : sortedSignals.length === 0 ? (
            <div className="p-10 text-center space-y-1.5">
              <p className="font-serif-editorial text-base text-[var(--e-ink)]">
                No signals match your filters
              </p>
              <p className="text-xs text-[var(--e-muted)] max-w-md mx-auto">
                Click <span className="text-[var(--e-secondary)]">Scan All</span> to run your
                enabled rules or adjust your strategy / affordability filters.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-xs text-left border-collapse">
                <thead>
                  <tr className="border-b border-[var(--e-hairline)] text-[var(--e-muted)]">
                    <th className="pl-4 pr-3 py-2.5 font-medium">Ticker</th>
                    <th className="px-3 py-2.5 font-medium">Strategy</th>
                    <th className="px-3 py-2.5 font-medium">Exp / DTE</th>
                    <th className="px-3 py-2.5 font-medium">Legs</th>
                    <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                    <th className="px-3 py-2.5 font-medium text-right">Risk</th>
                    <th className="px-3 py-2.5 font-medium text-right">Ann. Yield</th>
                    <th className="pl-3 pr-4 py-2.5 font-medium">BP</th>
                  </tr>
                </thead>
                <tbody>
                  {sortedSignals.map((sig) => {
                    const active = sig.id === selectedSignalId
                    const meta = STRATEGY_META[sig.strategy]
                    return (
                      <tr
                        key={sig.id}
                        onClick={() => setSelectedSignalId(sig.id)}
                        className={`cursor-pointer border-b border-[var(--e-hairline)] transition-colors ${
                          active
                            ? 'bg-[var(--e-row-active)] shadow-[inset_2px_0_0_var(--e-ink)]'
                            : 'hover:bg-[var(--e-row-active)]'
                        }`}
                      >
                        <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                          <div className="font-semibold text-[var(--e-ink)]">{sig.symbol}</div>
                          <div className="text-xs text-[var(--e-muted)] font-mono-num">
                            ${sig.underlying_price.toFixed(2)}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap text-[var(--e-secondary)]">
                          {meta.shortLabel}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <div className="text-[var(--e-ink)] font-mono-num">{sig.expiration}</div>
                          <div className="text-xs font-mono-num">
                            {sig.dte === 0 ? (
                              <span className="text-[var(--e-caution)] font-semibold">0DTE</span>
                            ) : (
                              <span className="text-[var(--e-muted)]">{sig.dte}d</span>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-[var(--e-secondary)] whitespace-nowrap">
                          {formatLegsSummary(sig.legs)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num font-medium text-[var(--e-profit)] whitespace-nowrap">
                          {formatCurrency(sig.net_credit)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-[var(--e-secondary)] whitespace-nowrap">
                          {formatCurrency(sig.max_loss || sig.collateral, 0)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                          <div className="font-semibold text-[var(--e-ink)]">
                            {formatPct(sig.annual_return)}
                          </div>
                          {sig.dte === 0 && sig.collateral > 0 && (
                            <div className="text-[11px] text-[var(--e-muted)]">
                              ROC {formatPct((sig.net_credit * 100) / sig.collateral)}
                            </div>
                          )}
                        </td>
                        <td className="pl-3 pr-4 py-2.5 whitespace-nowrap font-mono-num">
                          <span
                            className={
                              sig.sufficient_bp ? 'text-[var(--e-profit)]' : 'text-[var(--e-loss)]'
                            }
                          >
                            {sig.sufficient_bp ? 'OK' : 'Low'}
                          </span>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {/* Right Detail Panel */}
        {selectedSignal && (
          <div className="xl:col-span-5 border-t xl:border-t-0 xl:border-l border-[var(--e-hairline)] min-w-0">
            <SignalDetailPanel
              signal={selectedSignal}
              onClose={() => setSelectedSignalId(null)}
            />
          </div>
        )}
      </div>

      {/* Rule Create/Edit Drawer */}
      <RuleDrawer
        open={drawerOpen}
        rule={editingRule}
        isSaving={saveRuleMutation.isPending}
        errorMessage={
          saveRuleMutation.isError ? (saveRuleMutation.error as Error).message : null
        }
        onClose={() => {
          setDrawerOpen(false)
          setEditingRule(null)
        }}
        onSave={(payload) => saveRuleMutation.mutate(payload)}
      />
    </div>
  )
}
