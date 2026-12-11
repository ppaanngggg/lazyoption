import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Loader2, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { api, type Strategy, type StrategyPayload } from '../../lib/api'
import { formatCurrency, formatPct, STRATEGY_META } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from './StrategyDrawer'
import { strategyToPayload } from './strategyUtils'

export function StrategiesView() {
  const queryClient = useQueryClient()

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

  const perfQuery = useQuery({
    queryKey: queryKeys.strategyPerformance,
    queryFn: api.getStrategyPerformance,
  })

  const tradeGroupsQuery = useQuery({
    queryKey: queryKeys.tradeGroups(null, null, 'open'),
    queryFn: () => api.getTradeGroups({ status: 'open' }),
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
      api.updateStrategy(strat.id, strategyToPayload(strat, { enabled: !strat.enabled })),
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
    mutationFn: (strategyId: number) => {
      setScanningStrategyId(strategyId)
      setScanBanner(null)
      return api.runScan(strategyId)
    },
    onSuccess: (run) => {
      setScanningStrategyId(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.scanRuns })
      queryClient.invalidateQueries({ queryKey: queryKeys.signalsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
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

  const perfByStrategyId = useMemo(() => {
    const map = new Map<number, typeof perfQuery.data extends (infer T)[] | undefined ? T : never>()
    for (const p of perfQuery.data ?? []) {
      map.set(p.strategy_id, p)
    }
    return map
  }, [perfQuery.data])

  const openPositionsByStrategyId = useMemo(() => {
    const map = new Map<number, number>()
    for (const tg of tradeGroupsQuery.data ?? []) {
      if (tg.strategy_id != null) {
        map.set(tg.strategy_id, (map.get(tg.strategy_id) ?? 0) + 1)
      }
    }
    return map
  }, [tradeGroupsQuery.data])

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
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
          Strategies
        </h2>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={openCreateDrawer}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            New Strategy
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

      {/* Strategies Grid */}
      {strategiesQuery.isLoading ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
          Loading strategies...
        </div>
      ) : strategies.length === 0 ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) py-12 px-6 text-center space-y-3">
          <p className="font-serif-editorial text-lg text-(--e-ink)">No strategies yet</p>
          <button
            type="button"
            onClick={openCreateDrawer}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            New Strategy
          </button>
        </div>
      ) : (
        <div className="space-y-3">
          <div className="text-xs font-mono-num text-(--e-muted)">
            {strategies.filter((r) => r.enabled).length} enabled / {strategies.length} total
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
            {strategies.map((strat) => {
              const meta = STRATEGY_META[strat.structure]
              const isScanningThis = scanMutation.isPending && scanningStrategyId === strat.id
              const perf = perfByStrategyId.get(strat.id)
              const openPosCount = openPositionsByStrategyId.get(strat.id) ?? 0

              return (
                <article
                  key={strat.id}
                  className={`group relative rounded-(--r-md) border p-4 space-y-3.5 text-left transition-colors ${
                    strat.enabled
                      ? 'border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong)'
                      : 'border-(--e-hairline) bg-(--e-surface) opacity-60 hover:opacity-85 hover:border-(--e-hairline-strong)'
                  }`}
                >
                  {/* Card Header */}
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <h3 className="text-base font-semibold text-(--e-ink) truncate">
                          <Link
                            to={`/strategies/${strat.id}`}
                            className="after:absolute after:inset-0 focus:outline-none"
                          >
                            {strat.name}
                          </Link>
                        </h3>
                      </div>
                      <div className="flex items-center gap-1.5 flex-wrap mt-1.5">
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
                      <p className="text-xs font-mono-num text-(--e-muted) mt-1.5 truncate">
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
                      className={`relative z-10 shrink-0 px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                        strat.enabled
                          ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                          : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                      }`}
                      title="Toggle strategy enabled"
                    >
                      {strat.enabled ? 'Enabled' : 'Paused'}
                    </button>
                  </div>

                  {/* Live Activity Summary */}
                  <div className="grid grid-cols-3 border border-(--e-hairline) rounded-(--r-sm) bg-(--e-canvas) divide-x divide-(--e-hairline) text-xs font-mono-num">
                    <div className="px-2.5 py-2">
                      <span className="text-(--e-muted) block">Open Pos</span>
                      <span className="text-(--e-ink) font-semibold text-sm">{openPosCount}</span>
                    </div>
                    <div className="px-2.5 py-2">
                      <span className="text-(--e-muted) block">Filled</span>
                      <span className="text-(--e-ink) font-semibold text-sm">
                        {perf?.filled_orders ?? 0}
                      </span>
                    </div>
                    <div className="px-2.5 py-2">
                      <span className="text-(--e-muted) block">Credit</span>
                      <span className="text-(--e-profit) font-semibold text-sm">
                        {formatCurrency(perf?.credit_collected ?? 0, 0)}
                      </span>
                    </div>
                  </div>

                  {/* Strategy Rules Summary */}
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
                        strat.exit_minutes_before_close > 0) && (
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
                              strat.exit_minutes_before_close > 0
                                ? `-${strat.exit_minutes_before_close}m close`
                                : null,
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
                      <Link
                        to={
                          (strat.broker_account_id ?? defaultAccountId) != null
                            ? `/accounts/${strat.broker_account_id ?? defaultAccountId}`
                            : '/accounts'
                        }
                        className="relative z-10 text-(--e-ink) hover:underline text-left"
                        title="Inspect account balances, positions, and orders"
                      >
                        {strat.broker_account_id != null
                          ? (accountNameById.get(strat.broker_account_id) ??
                            `Account #${strat.broker_account_id}`)
                          : 'Default'}
                      </Link>
                    </div>
                  </div>

                  {/* Card Footer */}
                  <div className="pt-2.5 border-t border-(--e-hairline) flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1 text-sm font-medium text-(--e-secondary) group-hover:text-(--e-ink) transition-colors">
                      Details
                      <ArrowRight className="w-3.5 h-3.5 transition-transform group-hover:translate-x-0.5" />
                    </span>

                    <div className="relative z-10 flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => scanMutation.mutate(strat.id)}
                        disabled={scanMutation.isPending}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-(--e-ink) text-sm font-medium disabled:opacity-50 transition-colors"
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
                </article>
              )
            })}
          </div>
        </div>
      )}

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
