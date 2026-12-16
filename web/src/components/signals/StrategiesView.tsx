import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { type AccountStrategy, api, type Strategy, type StrategyPayload } from '../../lib/api'
import { formatCurrency, formatPct, getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { formatSpecDTE, formatSpecShortDelta } from '../../lib/strategyMeta'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BTN_PRIMARY_CLASS } from '../ui/formStyles'
import { StatePanel } from '../ui/StatePanel'
import { StrategyDrawer } from './StrategyDrawer'
import { formatSpecSchedule } from './strategyUtils'

export function StrategiesView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editingStrategy, setEditingStrategy] = useState<Strategy | null>(null)
  const [confirmDelete, setConfirmDelete] = useState<Strategy | null>(null)

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const accountStrategiesQuery = useQuery({
    queryKey: queryKeys.accountStrategies(),
    queryFn: () => api.getAccountStrategies(),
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
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setDrawerOpen(false)
      setEditingStrategy(null)
    },
  })

  const deleteStrategyMutation = useMutation({
    mutationFn: (id: number) => api.deleteStrategy(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setConfirmDelete(null)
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

  const bindingsByStrategyId = useMemo(() => {
    const map = new Map<number, AccountStrategy[]>()
    for (const binding of accountStrategiesQuery.data ?? []) {
      const list = map.get(binding.strategy_id) ?? []
      list.push(binding)
      map.set(binding.strategy_id, list)
    }
    return map
  }, [accountStrategiesQuery.data])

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

  const openDeleteConfirm = (strat: Strategy) => {
    deleteStrategyMutation.reset()
    setConfirmDelete(strat)
  }

  const allBindings = accountStrategiesQuery.data ?? []
  const activeBindingCount = allBindings.filter((b) => b.enabled).length
  const uniqueBoundAccountCount = new Set(allBindings.map((b) => b.broker_account_id)).size

  return (
    <div className="space-y-6">
      {/* Page Header & Top Action Bar */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
          Strategies
        </h2>

        <div className="flex flex-wrap items-center gap-2">
          <button type="button" onClick={openCreateDrawer} className={BTN_PRIMARY_CLASS}>
            <Plus className="w-4 h-4" />
            New Strategy
          </button>
        </div>
      </div>

      {/* Strategies Table */}
      {strategiesQuery.isLoading ? (
        <StatePanel
          kind="loading"
          message="Loading strategies…"
          className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface)"
        />
      ) : strategiesQuery.isError ? (
        <StatePanel
          kind="error"
          title="Failed to load strategies"
          error={strategiesQuery.error}
          onRetry={() => strategiesQuery.refetch()}
        />
      ) : strategies.length === 0 ? (
        <StatePanel
          kind="empty"
          title="No strategies yet"
          message="Create a reusable strategy template, then backtest it or attach it to an account."
          action={
            <button type="button" onClick={openCreateDrawer} className={BTN_PRIMARY_CLASS}>
              <Plus className="w-4 h-4" />
              New Strategy
            </button>
          }
        />
      ) : (
        <div className="space-y-3">
          <div className="text-xs font-mono-num text-(--e-muted)">
            {strategies.length} {strategies.length === 1 ? 'strategy' : 'strategies'} ·{' '}
            {activeBindingCount} running / {uniqueBoundAccountCount}{' '}
            {uniqueBoundAccountCount === 1 ? 'account' : 'accounts'}
          </div>

          <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
            <table className="w-full text-sm border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs font-medium text-(--e-muted) text-left">
                  <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                  <th className="px-3 py-2.5 font-medium">Structure</th>
                  <th className="px-3 py-2.5 font-medium">Rules &amp; Schedule</th>
                  <th className="px-3 py-2.5 font-medium">Attached Accounts</th>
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
                  const bindings = bindingsByStrategyId.get(strat.id) ?? []
                  const shortDelta = formatSpecShortDelta(spec)
                  const deltaLabel =
                    shortDelta === 'ATM' || shortDelta === '—' ? shortDelta : `Δ ${shortDelta}`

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
                          {symbols.length > 0 ? symbols.join(', ') : 'No symbols'}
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
                          DTE {formatSpecDTE(spec)} · {deltaLabel} ·{' '}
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
                        {bindings.length === 0 ? (
                          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)">
                            Unattached
                          </span>
                        ) : (
                          <div className="flex flex-wrap items-center gap-1.5 max-w-[300px]">
                            {bindings.map((binding) => {
                              const accLabel =
                                binding.broker_account_name ??
                                accountNameById.get(binding.broker_account_id) ??
                                `Account #${binding.broker_account_id}`
                              const badgeStyle = !binding.enabled
                                ? 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                                : binding.mode === 'auto'
                                  ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                  : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              const suffix = !binding.enabled
                                ? 'Paused'
                                : binding.mode === 'auto'
                                  ? 'Auto'
                                  : 'Signal Only'
                              return (
                                <Link
                                  key={`${binding.broker_account_id}-${binding.strategy_id}`}
                                  to={`/accounts/${binding.broker_account_id}`}
                                  onClick={(e) => e.stopPropagation()}
                                  className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border whitespace-nowrap hover:opacity-85 transition-opacity ${badgeStyle}`}
                                >
                                  {accLabel} · {suffix}
                                </Link>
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
                            aria-label={`Edit ${strat.name}`}
                          >
                            <Pencil className="w-4 h-4" />
                          </button>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              openDeleteConfirm(strat)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                            title="Delete strategy"
                            aria-label={`Delete ${strat.name}`}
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

      {/* Delete Strategy Confirmation */}
      {confirmDelete && (
        <ConfirmModal
          title="Delete Strategy"
          description={
            <>
              Delete strategy{' '}
              <span className="font-medium text-(--e-ink)">{confirmDelete.name}</span>? It will be
              detached from all accounts, while historical signals, orders, and positions are
              preserved.
            </>
          }
          confirmLabel="Delete Strategy"
          tone="danger"
          isPending={deleteStrategyMutation.isPending}
          error={
            deleteStrategyMutation.isError ? (deleteStrategyMutation.error as Error).message : null
          }
          onConfirm={() => deleteStrategyMutation.mutate(confirmDelete.id)}
          onClose={() => {
            deleteStrategyMutation.reset()
            setConfirmDelete(null)
          }}
        />
      )}
    </div>
  )
}
