import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Pencil, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { api, type Deployment, type Strategy, type StrategyPayload } from '../../lib/api'
import { formatCurrency, formatPct, getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { StrategyDrawer } from './StrategyDrawer'
import { formatSpecDTE, formatSpecSchedule, formatSpecShortDelta } from './strategyUtils'

export function StrategiesView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingStrategy, setEditingStrategy] = useState<Strategy | null>(null)

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const deploymentsQuery = useQuery({
    queryKey: queryKeys.deployments(),
    queryFn: () => api.getDeployments(),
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

  const saveStrategyMutation = useMutation({
    mutationFn: (payload: StrategyPayload) =>
      editingStrategy
        ? api.updateStrategy(editingStrategy.id, payload)
        : api.createStrategy(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setDrawerOpen(false)
      setEditingStrategy(null)
    },
  })

  const deleteStrategyMutation = useMutation({
    mutationFn: (id: number) => api.deleteStrategy(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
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

  const deploymentsByStrategyId = useMemo(() => {
    const map = new Map<number, Deployment[]>()
    for (const dep of deploymentsQuery.data ?? []) {
      const list = map.get(dep.strategy_id) ?? []
      list.push(dep)
      map.set(dep.strategy_id, list)
    }
    return map
  }, [deploymentsQuery.data])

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

  const activeDeployCount = (deploymentsQuery.data ?? []).filter((d) => d.enabled).length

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

      {/* Strategies Table */}
      {strategiesQuery.isLoading ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
          Loading strategies...
        </div>
      ) : strategies.length === 0 ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) py-12 px-6 text-center space-y-3">
          <p className="font-serif-editorial text-lg text-(--e-ink)">No strategies yet</p>
          <p className="text-sm text-(--e-muted)">
            Create a reusable strategy template, then backtest it or deploy it to an account.
          </p>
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
            {strategies.length} {strategies.length === 1 ? 'strategy' : 'strategies'} ·{' '}
            {activeDeployCount} running {activeDeployCount === 1 ? 'deployment' : 'deployments'}
          </div>

          <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
            <table className="w-full text-sm border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs font-medium text-(--e-muted) text-left">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Structure</th>
                  <th className="px-3 py-2.5 font-medium">Rules &amp; Schedule</th>
                  <th className="px-3 py-2.5 font-medium">Deployments</th>
                  <th className="px-3 py-2.5 font-medium text-right">Open</th>
                  <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                  <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                  <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {strategies.map((strat) => {
                  const meta = getStrategyMeta(strat.structure)
                  const spec = strat.spec
                  const perf = perfByStrategyId.get(strat.id)
                  const openPosCount = openPositionsByStrategyId.get(strat.id) ?? 0
                  const symbols = spec?.symbols ?? []
                  const deps = deploymentsByStrategyId.get(strat.id) ?? []

                  return (
                    <tr
                      key={strat.id}
                      onClick={() => navigate(`/strategies/${strat.id}`)}
                      className="cursor-pointer border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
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

                      <td className="px-3 py-3 align-middle">
                        {deps.length === 0 ? (
                          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)">
                            Idle
                          </span>
                        ) : (
                          <div className="flex flex-wrap items-center gap-1.5 max-w-[300px]">
                            {deps.map((dep) => {
                              const accLabel =
                                dep.broker_account_id != null
                                  ? (dep.broker_account_name ??
                                    accountNameById.get(dep.broker_account_id) ??
                                    `Account #${dep.broker_account_id}`)
                                  : 'Signal Only'
                              const badgeStyle = !dep.enabled
                                ? 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                                : dep.mode === 'auto'
                                  ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                  : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              const suffix = !dep.enabled
                                ? 'Paused'
                                : dep.mode === 'auto'
                                  ? 'Auto'
                                  : 'Running'
                              return (
                                <span
                                  key={dep.id}
                                  className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border whitespace-nowrap ${badgeStyle}`}
                                >
                                  {accLabel} · {suffix}
                                </span>
                              )
                            })}
                          </div>
                        )}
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

                      <td className="pl-3 pr-4 py-3 align-middle whitespace-nowrap">
                        <div className="flex items-center justify-end gap-1.5">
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
                              if (
                                window.confirm(
                                  `Delete strategy "${strat.name}"? Any deployments bound to it will also be deleted.`,
                                )
                              ) {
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
