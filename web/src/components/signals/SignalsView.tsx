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
import { useMemo, useState } from 'react'
import {
  api,
  type ScanRun,
  type Signal,
  type Strategy,
  type StrategyPayload,
  type StrategyType,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  STRATEGY_META,
  STRATEGY_OPTIONS,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { SignalDetailPanel } from './SignalDetailPanel'
import { StrategyDrawer } from './StrategyDrawer'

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

interface SignalsViewProps {
  onInspectAccount?: (accountId: number | null) => void
}

export function SignalsView({ onInspectAccount }: SignalsViewProps) {
  const queryClient = useQueryClient()

  // Filters & UI state
  const [selectedRunId, setSelectedRunId] = useState<string>('latest')
  const [structureFilter, setStructureFilter] = useState<StrategyType | ''>('')
  const [onlyAffordable, setOnlyAffordable] = useState<boolean>(false)
  const [viewSortBy, setViewSortBy] = useState<
    'strategy' | 'risk_adjusted' | 'pop' | 'annual_return'
  >('strategy')
  const [strategiesExpanded, setStrategiesExpanded] = useState<boolean>(true)
  const [selectedSignalId, setSelectedSignalId] = useState<number | null>(null)

  // Strategy drawer state
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingStrategy, setEditingStrategy] = useState<Strategy | null>(null)
  const [scanningStrategyId, setScanningStrategyId] = useState<number | null>(null)
  const [scanBanner, setScanBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  // Queries
  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const runsQuery = useQuery({
    queryKey: queryKeys.scanRuns,
    queryFn: api.getScanRuns,
  })

  const signalsQuery = useQuery({
    queryKey: queryKeys.signals(selectedRunId, structureFilter, onlyAffordable),
    queryFn: () =>
      api.getSignals({
        run_id: selectedRunId,
        structure: structureFilter,
        only_affordable: onlyAffordable,
      }),
  })

  // Mutations
  const saveStrategyMutation = useMutation({
    mutationFn: (payload: StrategyPayload) =>
      editingStrategy
        ? api.updateStrategy(editingStrategy.id, payload)
        : api.createStrategy(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setDrawerOpen(false)
      setEditingStrategy(null)
    },
  })

  const toggleStrategyMutation = useMutation({
    mutationFn: (strat: Strategy) =>
      api.updateStrategy(strat.id, {
        name: strat.name,
        broker_account_id: strat.broker_account_id ?? null,
        structure: strat.structure,
        symbols: strat.symbols,
        min_dte: strat.min_dte,
        max_dte: strat.max_dte,
        min_delta: strat.min_delta,
        max_delta: strat.max_delta,
        min_annual_return: strat.min_annual_return,
        pricing_mode: strat.pricing_mode,
        min_open_interest: strat.min_open_interest,
        max_spread_pct: strat.max_spread_pct,
        wing_mode: strat.wing_mode,
        wing_width: strat.wing_width,
        long_min_delta: strat.long_min_delta,
        long_max_delta: strat.long_max_delta,
        auto_cc_positions: strat.auto_cc_positions,
        filter_by_bp: strat.filter_by_bp,
        rank_by: strat.rank_by,
        enabled: !strat.enabled,
        auto_execute: strat.auto_execute,
        order_quantity: strat.order_quantity,
        max_open_positions: strat.max_open_positions,
        max_orders_per_run: strat.max_orders_per_run,
        max_positions_per_symbol: strat.max_positions_per_symbol ?? 0,
        order_type: strat.order_type,
        order_duration: 'day',
        reprice_enabled: Boolean(strat.reprice_enabled),
        reprice_interval_sec: strat.reprice_interval_sec ?? 30,
        reprice_step: strat.reprice_step ?? 0.01,
        reprice_max_attempts: strat.reprice_max_attempts ?? 3,
        reprice_max_concession: strat.reprice_max_concession ?? 0.05,
        cancel_after_min: strat.cancel_after_min ?? 0,
        exit_enabled: Boolean(strat.exit_enabled),
        take_profit_pct: strat.take_profit_pct ?? 0,
        stop_loss_pct: strat.stop_loss_pct ?? 0,
        exit_dte: strat.exit_dte ?? 0,
        exit_time_et: strat.exit_time_et ?? '',
        exit_order_type: strat.exit_order_type === 'market' ? 'market' : 'limit',
        orb_filter: strat.orb_filter ?? '',
        orb_window_min: strat.orb_window_min ?? 30,
        schedule_mode: strat.schedule_mode ?? 'manual',
        schedule_interval_min: strat.schedule_interval_min ?? 15,
        schedule_fixed_times: strat.schedule_fixed_times ?? [],
        market_open_offset_min: strat.market_open_offset_min ?? 15,
        market_close_offset_min: strat.market_close_offset_min ?? 15,
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
  })

  const deleteStrategyMutation = useMutation({
    mutationFn: (id: number) => api.deleteStrategy(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
  })

  const scanMutation = useMutation({
    mutationFn: (strategyId?: number | null) => {
      setScanningStrategyId(strategyId ?? null)
      setScanBanner(null)
      return api.runScan(strategyId)
    },
    onSuccess: (run) => {
      setScanningStrategyId(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.scanRuns })
      queryClient.invalidateQueries({ queryKey: queryKeys.signalsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setSelectedRunId('latest')
      if (run.status === 'failed' && run.error_msg) {
        setScanBanner({ type: 'err', text: `Scan finished with error: ${run.error_msg}` })
      } else {
        const orderSuffix =
          run.order_count > 0
            ? ` · ${run.order_count} auto-order${run.order_count === 1 ? '' : 's'} placed`
            : ''
        const warnSuffix = run.error_msg ? ` (${run.error_msg})` : ''
        setScanBanner({
          type: 'ok',
          text: `Scan #${run.id} completed (${run.mode}): ${run.signal_count} signal${
            run.signal_count === 1 ? '' : 's'
          } found${orderSuffix}${warnSuffix}.`,
        })
      }
    },
    onError: (err) => {
      setScanningStrategyId(null)
      setScanBanner({ type: 'err', text: (err as Error).message || 'Scan failed.' })
    },
  })

  const strategies = strategiesQuery.data ?? []
  const runs = runsQuery.data ?? []
  const defaultAccountId = useMemo(() => {
    const list = accountsQuery.data ?? []
    const def = list.find((a) => a.is_default)
    return def ? def.id : (list[0]?.id ?? null)
  }, [accountsQuery.data])
  const accountNameById = useMemo(() => {
    const map = new Map<number, string>()
    for (const acc of accountsQuery.data ?? []) {
      map.set(acc.id, acc.name)
    }
    return map
  }, [accountsQuery.data])

  const sortedSignals = useMemo<Signal[]>(() => {
    const list = signalsQuery.data?.signals ?? []
    if (viewSortBy === 'strategy') {
      return list
    }
    return [...list].sort((a, b) => {
      if (viewSortBy === 'risk_adjusted') {
        return b.annual_return * (b.pop ?? 0) - a.annual_return * (a.pop ?? 0)
      }
      if (viewSortBy === 'pop') {
        const diff = (b.pop ?? 0) - (a.pop ?? 0)
        return Math.abs(diff) > 1e-9 ? diff : b.annual_return - a.annual_return
      }
      return b.annual_return - a.annual_return
    })
  }, [signalsQuery.data, viewSortBy])

  const selectedSignal = useMemo(
    () => sortedSignals.find((s) => s.id === selectedSignalId) ?? null,
    [sortedSignals, selectedSignalId],
  )

  const openCreateDrawer = () => {
    setEditingStrategy(null)
    saveStrategyMutation.reset()
    setDrawerOpen(true)
  }

  const openEditDrawer = (strat: Strategy) => {
    setEditingStrategy(strat)
    saveStrategyMutation.reset()
    setDrawerOpen(true)
  }

  return (
    <div className="space-y-6">
      {/* Page Header & Top Action Bar */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Signals
          </h2>
          <p className="text-sm text-(--e-secondary) mt-1">
            Deterministic multi-leg options scanner with local Black-Scholes IV, Greeks, and payoff
            analysis.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={openCreateDrawer}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
          >
            <Plus className="w-4 h-4 text-(--e-secondary)" />
            New Strategy
          </button>

          <button
            type="button"
            onClick={() => scanMutation.mutate(null)}
            disabled={scanMutation.isPending}
            className="inline-flex items-center gap-2 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {scanMutation.isPending && scanningStrategyId === null ? (
              <Loader2 className="w-4 h-4 animate-spin" />
            ) : (
              <ScanSearch className="w-4 h-4" />
            )}
            Scan All
          </button>
        </div>
      </div>

      {/* Scan Status Banner */}
      {scanBanner && (
        <div
          className={`rounded-(--r-sm) border px-4 py-2.5 text-sm flex items-center justify-between ${
            scanBanner.type === 'ok'
              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
              : 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
          }`}
        >
          <span>{scanBanner.text}</span>
          <button
            type="button"
            onClick={() => setScanBanner(null)}
            className="text-(--e-secondary) hover:text-(--e-ink) ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Collapsible Strategies Section */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <button
          type="button"
          onClick={() => setStrategiesExpanded((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-(--e-row-active) transition-colors"
        >
          <div className="flex items-center gap-2">
            {strategiesExpanded ? (
              <ChevronDown className="w-4 h-4 text-(--e-muted)" />
            ) : (
              <ChevronRight className="w-4 h-4 text-(--e-muted)" />
            )}
            <span className="font-serif-editorial text-base text-(--e-ink)">Strategies</span>
            <span className="text-xs font-mono-num text-(--e-muted)">
              ({strategies.filter((r) => r.enabled).length} enabled / {strategies.length} total)
            </span>
          </div>
          <span className="text-sm text-(--e-muted)">
            {strategiesExpanded ? 'Collapse' : 'Expand'}
          </span>
        </button>

        {strategiesExpanded && (
          <div className="p-4 pt-2 border-t border-(--e-hairline)">
            {strategiesQuery.isLoading ? (
              <p className="text-sm text-(--e-muted) py-3">Loading strategies...</p>
            ) : strategies.length === 0 ? (
              <div className="py-6 text-center space-y-2.5">
                <p className="text-sm text-(--e-secondary)">No strategies configured yet.</p>
                <button
                  type="button"
                  onClick={openCreateDrawer}
                  className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
                >
                  <Plus className="w-4 h-4" />
                  Create First Strategy
                </button>
              </div>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3 pt-2">
                {strategies.map((strat) => {
                  const meta = STRATEGY_META[strat.structure]
                  const isScanningThis = scanMutation.isPending && scanningStrategyId === strat.id
                  return (
                    <div
                      key={strat.id}
                      className={`rounded-(--r-sm) border p-4 space-y-3 transition-opacity ${
                        strat.enabled
                          ? 'border-(--e-hairline) bg-(--e-canvas)'
                          : 'border-(--e-hairline) bg-(--e-canvas) opacity-55'
                      }`}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 flex-wrap">
                            <h4 className="text-sm font-semibold text-(--e-ink) truncate">
                              {strat.name}
                            </h4>
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${meta.badgeClass}`}
                            >
                              {meta.shortLabel}
                            </span>
                            {strat.auto_execute && (
                              <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)">
                                Auto · {strat.order_quantity}x · Max {strat.max_open_positions}
                              </span>
                            )}
                          </div>
                          <p className="text-xs font-mono-num text-(--e-muted) mt-1 truncate">
                            {strat.symbols.length > 0
                              ? strat.symbols.join(', ')
                              : strat.auto_cc_positions
                                ? 'Auto-detected Stock Positions'
                                : 'No symbols'}
                          </p>
                        </div>

                        <button
                          type="button"
                          onClick={() => toggleStrategyMutation.mutate(strat)}
                          className={`shrink-0 px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                            strat.enabled
                              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                          }`}
                          title="Toggle strategy enabled"
                        >
                          {strat.enabled ? 'Enabled' : 'Paused'}
                        </button>
                      </div>

                      <div className="grid grid-cols-2 gap-x-3 gap-y-1.5 text-sm text-(--e-muted)">
                        <div>
                          DTE:{' '}
                          <span className="text-(--e-ink) font-mono-num">
                            {strat.min_dte}–{strat.max_dte}d
                          </span>
                        </div>
                        <div>
                          Delta:{' '}
                          <span className="text-(--e-ink) font-mono-num">
                            {strat.min_delta.toFixed(2)}–{strat.max_delta.toFixed(2)}
                          </span>
                        </div>
                        <div>
                          Min Yield:{' '}
                          <span className="text-(--e-profit) font-mono-num">
                            {formatPct(strat.min_annual_return)}
                          </span>
                        </div>
                        <div>
                          Pricing:{' '}
                          <span className="text-(--e-ink) capitalize">{strat.pricing_mode}</span>
                        </div>
                        <div className="col-span-2 truncate">
                          Schedule:{' '}
                          <span className="text-(--e-ink) font-mono-num">
                            {strat.schedule_mode === 'interval'
                              ? `Every ${strat.schedule_interval_min}m`
                              : strat.schedule_mode === 'fixed_times'
                                ? `${(strat.schedule_fixed_times ?? []).join(', ') || '—'} ET`
                                : 'Manual'}
                          </span>
                        </div>
                        {strat.exit_enabled &&
                          (strat.take_profit_pct > 0 ||
                            strat.stop_loss_pct > 0 ||
                            strat.exit_dte > 0 ||
                            Boolean(strat.exit_time_et)) && (
                            <div className="col-span-2 truncate">
                              Exit:{' '}
                              <span className="text-(--e-ink) font-mono-num">
                                {[
                                  strat.take_profit_pct > 0
                                    ? `TP ${Math.round(strat.take_profit_pct * 100)}%`
                                    : null,
                                  strat.stop_loss_pct > 0
                                    ? `SL ${Math.round(strat.stop_loss_pct * 100)}%`
                                    : null,
                                  strat.exit_dte > 0 ? `≤${strat.exit_dte}d` : null,
                                  strat.exit_time_et ? `${strat.exit_time_et} ET` : null,
                                ]
                                  .filter(Boolean)
                                  .join(' · ')}
                              </span>
                            </div>
                          )}
                        {strat.orb_filter && (
                          <div className="col-span-2 truncate">
                            ORB:{' '}
                            <span className="text-(--e-ink) font-mono-num">
                              {strat.orb_filter === 'breakout_up'
                                ? 'Breakout Up'
                                : strat.orb_filter === 'breakout_down'
                                  ? 'Breakout Down'
                                  : 'Inside Range'}{' '}
                              ({strat.orb_window_min || 30}m)
                            </span>
                          </div>
                        )}
                        <div className="col-span-2 truncate">
                          Account:{' '}
                          {onInspectAccount ? (
                            <button
                              type="button"
                              onClick={() => {
                                const targetId = strat.broker_account_id ?? defaultAccountId
                                onInspectAccount(targetId)
                              }}
                              className="text-(--e-ink) hover:underline text-left"
                              title="Inspect account balances, positions, and orders"
                            >
                              {strat.broker_account_id != null
                                ? (accountNameById.get(strat.broker_account_id) ??
                                  `Account #${strat.broker_account_id}`)
                                : 'Default'}
                            </button>
                          ) : (
                            <span className="text-(--e-ink)">
                              {strat.broker_account_id != null
                                ? (accountNameById.get(strat.broker_account_id) ??
                                  `Account #${strat.broker_account_id}`)
                                : 'Default'}
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="pt-2 border-t border-(--e-hairline) flex items-center justify-end gap-1.5">
                        <button
                          type="button"
                          onClick={() => scanMutation.mutate(strat.id)}
                          disabled={scanMutation.isPending}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-(--e-ink) text-sm font-medium disabled:opacity-50 transition-colors"
                          title="Scan this strategy"
                        >
                          {isScanningThis ? (
                            <Loader2 className="w-3.5 h-3.5 animate-spin" />
                          ) : (
                            <Play className="w-3.5 h-3.5" />
                          )}
                          Scan
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditDrawer(strat)}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                          title="Edit strategy"
                        >
                          <Pencil className="w-4 h-4" />
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            if (window.confirm(`Delete strategy "${strat.name}"?`)) {
                              deleteStrategyMutation.mutate(strat.id)
                            }
                          }}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                          title="Delete strategy"
                        >
                          <Trash2 className="w-4 h-4" />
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
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden grid grid-cols-1 xl:grid-cols-12 items-start">
        <div className={`${selectedSignal ? 'xl:col-span-7' : 'xl:col-span-12'} min-w-0`}>
          {/* Filter Tabs & Run Selector */}
          <div className="px-4 pt-3 pb-0 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-5 overflow-x-auto whitespace-nowrap">
              <button
                type="button"
                onClick={() => setStructureFilter('')}
                className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                  structureFilter === ''
                    ? 'border-(--e-ink) text-(--e-ink)'
                    : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
                }`}
              >
                All
              </button>
              {STRATEGY_OPTIONS.map((structure) => {
                const active = structureFilter === structure
                return (
                  <button
                    key={structure}
                    type="button"
                    onClick={() => setStructureFilter(structure)}
                    className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                      active
                        ? 'border-(--e-ink) text-(--e-ink)'
                        : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
                    }`}
                  >
                    {STRATEGY_META[structure].shortLabel}
                  </button>
                )
              })}
            </div>

            <div className="flex flex-wrap items-center gap-3 pb-2.5">
              <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={onlyAffordable}
                  onChange={(e) => setOnlyAffordable(e.target.checked)}
                  className="accent-(--e-ink)"
                />
                Affordable Only
              </label>

              <select
                value={viewSortBy}
                onChange={(e) =>
                  setViewSortBy(
                    e.target.value as 'strategy' | 'risk_adjusted' | 'pop' | 'annual_return',
                  )
                }
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                title="Sort signals table"
              >
                <option value="strategy">Sort: Strategy Rank</option>
                <option value="risk_adjusted">Sort: Risk-Adj (AR × POP)</option>
                <option value="pop">Sort: POP</option>
                <option value="annual_return">Sort: Ann. Yield</option>
              </select>

              <select
                value={selectedRunId}
                onChange={(e) => {
                  setSelectedRunId(e.target.value)
                  setSelectedSignalId(null)
                }}
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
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
            <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
              Loading signals...
            </div>
          ) : signalsQuery.isError ? (
            <div className="p-8 text-center text-sm text-(--e-loss)">
              {(signalsQuery.error as Error).message}
            </div>
          ) : sortedSignals.length === 0 ? (
            <div className="p-10 text-center space-y-1.5">
              <p className="font-serif-editorial text-lg text-(--e-ink)">
                No signals match your filters
              </p>
              <p className="text-sm text-(--e-muted) max-w-md mx-auto">
                Click <span className="text-(--e-secondary)">Scan All</span> to run your enabled
                strategies or adjust your structure / affordability filters.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm text-left border-collapse">
                <thead>
                  <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                    <th className="pl-4 pr-3 py-2.5 font-medium">Ticker</th>
                    <th className="px-3 py-2.5 font-medium">Strategy</th>
                    <th className="px-3 py-2.5 font-medium">Exp / DTE</th>
                    <th className="px-3 py-2.5 font-medium">Legs</th>
                    <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                    <th className="px-3 py-2.5 font-medium text-right">Risk</th>
                    <th className="px-3 py-2.5 font-medium text-right">POP</th>
                    <th className="px-3 py-2.5 font-medium text-right">Ann. Yield</th>
                    <th className="pl-3 pr-4 py-2.5 font-medium">BP</th>
                  </tr>
                </thead>
                <tbody>
                  {sortedSignals.map((sig) => {
                    const active = sig.id === selectedSignalId
                    const meta = STRATEGY_META[sig.structure]
                    return (
                      <tr
                        key={sig.id}
                        onClick={() => setSelectedSignalId(sig.id)}
                        className={`cursor-pointer border-b border-(--e-hairline) transition-colors ${
                          active
                            ? 'bg-(--e-row-active) shadow-[inset_2px_0_0_var(--e-ink)]'
                            : 'hover:bg-(--e-row-active)'
                        }`}
                      >
                        <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                          <div className="font-semibold text-(--e-ink)">{sig.symbol}</div>
                          <div className="text-xs text-(--e-muted) font-mono-num">
                            ${sig.underlying_price.toFixed(2)}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap text-(--e-secondary)">
                          {meta.shortLabel}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <div className="text-(--e-ink) font-mono-num">{sig.expiration}</div>
                          <div className="text-xs font-mono-num">
                            {sig.dte === 0 ? (
                              <span className="text-(--e-caution) font-semibold">0DTE</span>
                            ) : (
                              <span className="text-(--e-muted)">{sig.dte}d</span>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                          {formatLegsSummary(sig.legs)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num font-medium text-(--e-profit) whitespace-nowrap">
                          {formatCurrency(sig.net_credit)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                          {formatCurrency(sig.max_loss || sig.collateral, 0)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                          {formatPct(sig.pop ?? 0)}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                          <div className="font-semibold text-(--e-ink)">
                            {formatPct(sig.annual_return)}
                          </div>
                          {sig.dte === 0 && sig.collateral > 0 && (
                            <div className="text-xs text-(--e-muted)">
                              ROC {formatPct((sig.net_credit * 100) / sig.collateral)}
                            </div>
                          )}
                        </td>
                        <td className="pl-3 pr-4 py-2.5 whitespace-nowrap font-mono-num">
                          <span
                            className={sig.sufficient_bp ? 'text-(--e-profit)' : 'text-(--e-loss)'}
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
          <div className="xl:col-span-5 border-t xl:border-t-0 xl:border-l border-(--e-hairline) min-w-0">
            <SignalDetailPanel signal={selectedSignal} onClose={() => setSelectedSignalId(null)} />
          </div>
        )}
      </div>

      {/* Strategy Create/Edit Drawer */}
      <StrategyDrawer
        open={drawerOpen}
        strategy={editingStrategy}
        isSaving={saveStrategyMutation.isPending}
        errorMessage={
          saveStrategyMutation.isError ? (saveStrategyMutation.error as Error).message : null
        }
        onClose={() => {
          setDrawerOpen(false)
          setEditingStrategy(null)
        }}
        onSave={(payload) => saveStrategyMutation.mutate(payload)}
      />
    </div>
  )
}
