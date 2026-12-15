import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Pencil, Plus, Search, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { api, type Deployment, type DeploymentMode } from '../../lib/api'
import { formatCurrency, getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { DeploymentModal } from './DeploymentModal'
import { formatSpecSchedule } from './strategyUtils'

type ModeFilter = 'all' | DeploymentMode
type StatusFilter = 'all' | 'running' | 'paused'

export function DeploymentsView() {
  const queryClient = useQueryClient()

  const [modeFilter, setModeFilter] = useState<ModeFilter>('all')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [accountFilter, setAccountFilter] = useState<string>('all')
  const [strategyFilter, setStrategyFilter] = useState<string>('all')
  const [searchQuery, setSearchQuery] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const [editingDeployment, setEditingDeployment] = useState<Deployment | null>(null)

  const deploymentsQuery = useQuery({
    queryKey: queryKeys.deployments(),
    queryFn: () => api.getDeployments(),
  })

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(null, null, ''),
    queryFn: () => api.getOrders(),
  })

  const tradeGroupsQuery = useQuery({
    queryKey: queryKeys.tradeGroups(null, null, 'open'),
    queryFn: () => api.getTradeGroups({ status: 'open' }),
  })

  const toggleMutation = useMutation({
    mutationFn: (dep: Deployment) => api.updateDeployment(dep.id, { enabled: !dep.enabled }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteDeployment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    },
  })

  const deployments = deploymentsQuery.data ?? []
  const strategies = strategiesQuery.data ?? []
  const accounts = accountsQuery.data ?? []

  const strategyById = useMemo(() => {
    const map = new Map(strategies.map((s) => [s.id, s]))
    return map
  }, [strategies])

  const accountById = useMemo(() => {
    const map = new Map(accounts.map((a) => [a.id, a]))
    return map
  }, [accounts])

  const metricsByDeploymentId = useMemo(() => {
    const map = new Map<number, { open: number; filled: number; credit: number }>()
    const ensure = (id: number) => {
      let cur = map.get(id)
      if (!cur) {
        cur = { open: 0, filled: 0, credit: 0 }
        map.set(id, cur)
      }
      return cur
    }
    for (const tg of tradeGroupsQuery.data ?? []) {
      if (tg.deployment_id != null) {
        ensure(tg.deployment_id).open += 1
      }
    }
    for (const ord of ordersQuery.data ?? []) {
      if (ord.deployment_id != null && ord.status === 'filled') {
        const cur = ensure(ord.deployment_id)
        cur.filled += 1
        if (ord.order_intent !== 'close') {
          const fillPx = ord.avg_fill_price || ord.limit_price || 0
          cur.credit += fillPx * 100 * (ord.filled_quantity || ord.quantity || 1)
        }
      }
    }
    return map
  }, [tradeGroupsQuery.data, ordersQuery.data])

  const filtered = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return deployments.filter((dep) => {
      if (modeFilter !== 'all' && dep.mode !== modeFilter) return false
      if (statusFilter === 'running' && !dep.enabled) return false
      if (statusFilter === 'paused' && dep.enabled) return false
      if (accountFilter !== 'all') {
        if (accountFilter === 'none' && dep.broker_account_id != null) return false
        if (accountFilter !== 'none' && String(dep.broker_account_id) !== accountFilter) {
          return false
        }
      }
      if (strategyFilter !== 'all') {
        const targetId = Number(strategyFilter)
        if (!dep.strategy_ids.includes(targetId)) return false
      }
      if (q) {
        const attached = dep.strategy_ids
          .map((sid) => strategyById.get(sid))
          .filter((s): s is NonNullable<typeof s> => s != null)
        const acc = dep.broker_account_id != null ? accountById.get(dep.broker_account_id) : null
        const haystack = [
          dep.name ?? '',
          ...dep.strategies.map((s) => s.name),
          ...attached.flatMap((s) => s.spec?.symbols ?? []),
          dep.broker_account_name ?? acc?.name ?? '',
          dep.mode,
        ]
          .join(' ')
          .toLowerCase()
        if (!haystack.includes(q)) return false
      }
      return true
    })
  }, [
    deployments,
    modeFilter,
    statusFilter,
    accountFilter,
    strategyFilter,
    searchQuery,
    strategyById,
    accountById,
  ])

  const runningCount = deployments.filter((d) => d.enabled).length
  const autoCount = deployments.filter((d) => d.mode === 'auto').length
  const signalOnlyCount = deployments.filter((d) => d.mode === 'signal_only').length

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-2">
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Deployments
          </h2>
          <InfoTip term="deployment" />
        </div>

        <button
          type="button"
          onClick={() => setModalOpen(true)}
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
        >
          <Plus className="w-4 h-4" />
          Create Deployment
        </button>
      </div>

      {/* KPI Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-(--e-hairline) rounded-(--r-md) bg-(--e-surface) overflow-hidden">
        <div className="p-4 border-b lg:border-b-0 border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Total Deployments</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {deployments.length}
          </p>
        </div>
        <div className="p-4 border-b lg:border-b-0 lg:border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Running</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-profit) mt-1">
            {runningCount}
            <span className="text-sm font-normal text-(--e-muted) ml-1.5">
              / {deployments.length - runningCount} paused
            </span>
          </p>
        </div>
        <div className="p-4 border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Auto Trading</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-caution) mt-1">{autoCount}</p>
        </div>
        <div className="p-4">
          <p className="text-xs text-(--e-muted)">Signal Only</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {signalOnlyCount}
          </p>
        </div>
      </div>

      {/* Filter Bar */}
      <div className="flex flex-wrap items-center gap-2.5">
        <div className="relative flex-1 min-w-[200px] max-w-xs">
          <Search className="w-4 h-4 text-(--e-muted) absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            type="text"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search strategy, ticker, account..."
            className="w-full rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) pl-9 pr-3 py-1.5 text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)"
          />
        </div>

        <select
          value={modeFilter}
          onChange={(e) => setModeFilter(e.target.value as ModeFilter)}
          className="rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          aria-label="Filter by mode"
        >
          <option value="all">All Modes</option>
          <option value="auto">Auto</option>
          <option value="signal_only">Signal Only</option>
        </select>

        <select
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value as StatusFilter)}
          className="rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          aria-label="Filter by status"
        >
          <option value="all">All Statuses</option>
          <option value="running">Running</option>
          <option value="paused">Paused</option>
        </select>

        <select
          value={accountFilter}
          onChange={(e) => setAccountFilter(e.target.value)}
          className="rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          aria-label="Filter by account"
        >
          <option value="all">All Accounts</option>
          <option value="none">Market Data Only</option>
          {accounts.map((acc) => (
            <option key={acc.id} value={String(acc.id)}>
              {acc.name}
            </option>
          ))}
        </select>

        <select
          value={strategyFilter}
          onChange={(e) => setStrategyFilter(e.target.value)}
          className="rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          aria-label="Filter by strategy"
        >
          <option value="all">All Strategies</option>
          {strategies.map((st) => (
            <option key={st.id} value={String(st.id)}>
              {st.name}
            </option>
          ))}
        </select>
      </div>

      {/* Table */}
      {deploymentsQuery.isLoading ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
          Loading deployments...
        </div>
      ) : filtered.length === 0 ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) py-12 px-6 text-center space-y-3">
          <p className="font-serif-editorial text-lg text-(--e-ink)">
            {deployments.length === 0 ? 'No deployments yet' : 'No matching deployments'}
          </p>
          <p className="text-sm text-(--e-muted)">
            {deployments.length === 0
              ? 'Deploy a strategy template in Signal Only or Auto mode to run on schedule.'
              : 'Try adjusting your filters above.'}
          </p>
          {deployments.length === 0 && (
            <button
              type="button"
              onClick={() => setModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
            >
              <Plus className="w-4 h-4" />
              Create Deployment
            </button>
          )}
        </div>
      ) : (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
          <table className="w-full text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs font-medium text-(--e-muted) text-left">
                <th className="pl-4 pr-3 py-2.5 font-medium">Deployment</th>
                <th className="px-3 py-2.5 font-medium">Strategies</th>
                <th className="px-3 py-2.5 font-medium">Mode</th>
                <th className="px-3 py-2.5 font-medium">Account</th>
                <th className="px-3 py-2.5 font-medium">Risk Limits</th>
                <th className="px-3 py-2.5 font-medium">Status</th>
                <th className="px-3 py-2.5 font-medium text-right">Open</th>
                <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((dep) => {
                const acc =
                  dep.broker_account_id != null ? accountById.get(dep.broker_account_id) : null
                const firstStrat =
                  dep.strategy_ids.length > 0 ? strategyById.get(dep.strategy_ids[0]) : undefined
                const allSymbols = Array.from(
                  new Set(
                    dep.strategy_ids.flatMap((sid) => strategyById.get(sid)?.spec?.symbols ?? []),
                  ),
                )
                const m = metricsByDeploymentId.get(dep.id) ?? { open: 0, filled: 0, credit: 0 }
                const maxOpen = dep.risk_policy?.max_open_positions ?? 0
                const maxDaily = dep.risk_policy?.max_trades_per_day ?? 0
                const riskSummary =
                  maxOpen > 0 || maxDaily > 0
                    ? [
                        maxOpen > 0 ? `Max ${maxOpen} open` : null,
                        maxDaily > 0 ? `${maxDaily}/day` : null,
                      ]
                        .filter(Boolean)
                        .join(' · ')
                    : firstStrat
                      ? formatSpecSchedule(firstStrat.spec)
                      : '—'

                return (
                  <tr
                    key={dep.id}
                    className={`border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors ${
                      dep.enabled ? '' : 'opacity-65 hover:opacity-90'
                    }`}
                  >
                    <td className="pl-4 pr-3 py-3 align-middle">
                      <Link
                        to={`/deployments/${dep.id}`}
                        className="font-medium text-(--e-ink) hover:underline"
                      >
                        {dep.name || `Deployment #${dep.id}`}
                      </Link>
                      <div className="flex flex-wrap items-center gap-1.5 mt-0.5 text-xs font-mono-num text-(--e-muted)">
                        {allSymbols.length > 0 && (
                          <span className="truncate max-w-[180px]">{allSymbols.join(', ')}</span>
                        )}
                        {dep.source_experiment_id != null && (
                          <Link
                            to={`/experiments/${dep.source_experiment_id}`}
                            className="text-(--e-secondary) hover:text-(--e-ink) hover:underline"
                          >
                            Exp #{dep.source_experiment_id}
                          </Link>
                        )}
                      </div>
                    </td>

                    <td className="px-3 py-3 align-middle">
                      {dep.strategies.length === 0 ? (
                        <span className="text-xs text-(--e-muted)">0 strategies</span>
                      ) : (
                        <div className="flex flex-wrap items-center gap-1.5">
                          {dep.strategies.map((sRef) => {
                            const meta = getStrategyMeta(sRef.structure)
                            return (
                              <Link
                                key={sRef.id}
                                to={`/strategies/${sRef.id}`}
                                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs text-(--e-ink)"
                              >
                                <span className="truncate max-w-[140px]">{sRef.name}</span>
                                <span className="text-(--e-muted) font-mono-num">
                                  {meta.shortLabel}
                                </span>
                              </Link>
                            )
                          })}
                        </div>
                      )}
                    </td>

                    <td className="px-3 py-3 align-middle whitespace-nowrap">
                      {dep.mode === 'auto' ? (
                        <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)">
                          Auto
                        </span>
                      ) : (
                        <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)">
                          Signal Only
                        </span>
                      )}
                    </td>

                    <td className="px-3 py-3 align-middle whitespace-nowrap">
                      {dep.broker_account_id != null ? (
                        <Link
                          to={`/accounts/${dep.broker_account_id}`}
                          className="text-(--e-ink) hover:underline"
                        >
                          {dep.broker_account_name ??
                            acc?.name ??
                            `Account #${dep.broker_account_id}`}
                        </Link>
                      ) : (
                        <span className="text-(--e-muted)">Market Data Only</span>
                      )}
                    </td>

                    <td className="px-3 py-3 align-middle font-mono-num text-xs text-(--e-secondary) whitespace-nowrap">
                      {riskSummary}
                    </td>

                    <td className="px-3 py-3 align-middle whitespace-nowrap">
                      <button
                        type="button"
                        disabled={
                          toggleMutation.isPending ||
                          (!dep.enabled && dep.strategy_ids.length === 0)
                        }
                        onClick={() => toggleMutation.mutate(dep)}
                        className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors disabled:opacity-50 ${
                          dep.enabled
                            ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                            : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                        }`}
                        title={
                          !dep.enabled && dep.strategy_ids.length === 0
                            ? 'Attach at least one strategy before enabling'
                            : 'Toggle deployment running/paused'
                        }
                      >
                        {dep.enabled ? 'Running' : 'Paused'}
                      </button>
                    </td>

                    <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                      {m.open}
                    </td>

                    <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                      {m.filled}
                    </td>

                    <td className="px-3 py-3 align-middle text-right font-mono-num text-(--e-profit) whitespace-nowrap">
                      {formatCurrency(m.credit, 0)}
                    </td>

                    <td className="pl-3 pr-4 py-3 align-middle text-right whitespace-nowrap">
                      <div className="inline-flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => setEditingDeployment(dep)}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                          title="Edit deployment"
                        >
                          <Pencil className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={deleteMutation.isPending}
                          onClick={() => {
                            if (
                              window.confirm(
                                `Delete ${dep.mode === 'auto' ? 'Auto' : 'Signal Only'} deployment "${dep.name || `#${dep.id}`}"?`,
                              )
                            ) {
                              deleteMutation.mutate(dep.id)
                            }
                          }}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                          title="Delete deployment"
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
      )}

      {modalOpen && <DeploymentModal onClose={() => setModalOpen(false)} />}
      {editingDeployment && (
        <DeploymentModal
          editingDeployment={editingDeployment}
          onClose={() => setEditingDeployment(null)}
        />
      )}
    </div>
  )
}
