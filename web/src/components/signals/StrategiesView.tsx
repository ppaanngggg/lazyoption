import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, type Strategy, type StrategyPayload } from '../../lib/api'
import { formatCurrency, formatPct, getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from './StrategyDrawer'
import {
  formatSpecDTE,
  formatSpecSchedule,
  formatSpecShortDelta,
  formatSpecSizing,
  strategyToPayload,
} from './strategyUtils'

export function StrategiesView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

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

          <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
            <table className="w-full text-sm border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs font-medium text-(--e-muted) text-left">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Structure</th>
                  <th className="px-3 py-2.5 font-medium">Rules & Schedule</th>
                  <th className="px-3 py-2.5 font-medium">Account</th>
                  <th className="px-3 py-2.5 font-medium text-right">Open</th>
                  <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                  <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                  <th className="px-3 py-2.5 font-medium">Status</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {strategies.map((strat) => {
                  const meta = getStrategyMeta(strat.structure)
                  const spec = strat.spec
                  const isScanningThis = scanMutation.isPending && scanningStrategyId === strat.id
                  const perf = perfByStrategyId.get(strat.id)
                  const openPosCount = openPositionsByStrategyId.get(strat.id) ?? 0
                  const symbols = spec?.symbols ?? []

                  return (
                    <tr
                      key={strat.id}
                      onClick={() => navigate(`/strategies/${strat.id}`)}
                      className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors ${
                        strat.enabled ? '' : 'opacity-60 hover:opacity-85'
                      }`}
                    >
                      <td className="pl-4 pr-3 py-3 align-middle">
                        <Link
                          to={`/strategies/${strat.id}`}
                          onClick={(e) => e.stopPropagation()}
                          className="font-medium text-(--e-ink) hover:underline block"
                        >
                          {strat.name}
                        </Link>
                        <span className="text-xs font-mono-num text-(--e-muted) block mt-0.5 truncate max-w-[240px]">
                          {symbols.length > 0
                            ? symbols.join(', ')
                            : strat.auto_cc_positions
                              ? 'Auto-detected Stock Positions'
                              : 'No symbols'}
                        </span>
                      </td>

                      <td className="px-3 py-3 align-middle whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${meta.badgeClass}`}
                        >
                          {meta.shortLabel}
                        </span>
                      </td>

                      <td className="px-3 py-3 align-middle">
                        <div className="text-xs font-mono-num text-(--e-ink) whitespace-nowrap">
                          DTE {formatSpecDTE(spec)} · Δ {formatSpecShortDelta(spec)} ·{' '}
                          <span className="text-(--e-profit)">
                            ≥{formatPct(spec?.constraints?.min_annual_return ?? 0)}
                          </span>
                        </div>
                        <div className="text-xs font-mono-num text-(--e-muted) mt-0.5 truncate max-w-[280px]">
                          {formatSpecSchedule(spec)} · {spec?.entry?.pricing_mode ?? 'mid'}/
                          {spec?.entry?.order_type ?? 'limit'}
                        </div>
                      </td>

                      <td className="px-3 py-3 align-middle whitespace-nowrap">
                        <div className="flex flex-col items-start gap-1">
                          {strat.broker_account_id != null ? (
                            <Link
                              to={`/accounts/${strat.broker_account_id}`}
                              onClick={(e) => e.stopPropagation()}
                              className="text-(--e-ink) hover:underline"
                              title="Inspect account balances, positions, and orders"
                            >
                              {accountNameById.get(strat.broker_account_id) ??
                                `Account #${strat.broker_account_id}`}
                            </Link>
                          ) : (
                            <span className="text-(--e-muted)">Signal Only</span>
                          )}
                          {strat.auto_execute && (
                            <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)">
                              Auto · {formatSpecSizing(spec)}
                              {spec?.max_open_positions ? ` · Max ${spec.max_open_positions}` : ''}
                            </span>
                          )}
                        </div>
                      </td>

                      <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                        {openPosCount}
                      </td>

                      <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                        {perf?.filled_orders ?? 0}
                      </td>

                      <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-profit) whitespace-nowrap">
                        {formatCurrency(perf?.credit_collected ?? 0, 0)}
                      </td>

                      <td className="px-3 py-3 align-middle whitespace-nowrap">
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            toggleStrategyMutation.mutate(strat)
                          }}
                          className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                            strat.enabled
                              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                          }`}
                          title="Toggle strategy enabled"
                        >
                          {strat.enabled ? 'Enabled' : 'Paused'}
                        </button>
                      </td>

                      <td className="pl-3 pr-4 py-3 align-middle whitespace-nowrap">
                        <div className="flex items-center justify-end gap-1.5">
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              scanMutation.mutate(strat.id)
                            }}
                            disabled={scanMutation.isPending}
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-(--e-ink) text-xs font-medium disabled:opacity-50 transition-colors"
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
                            onClick={(e) => {
                              e.stopPropagation()
                              openEditDrawer(strat)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                            title="Edit strategy"
                          >
                            <Pencil className="w-4 h-4" />
                          </button>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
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
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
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
