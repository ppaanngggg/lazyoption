import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Pause, Pencil, Play, Trash2, XCircle } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  type CloseTradeGroupPayload,
  type Deployment,
  type MarkTradeGroupPayload,
  type ScanRun,
  type Signal,
  type TradeGroup,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  getStrategyMeta,
  statusBadgeClass,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, parsePositiveInt } from '../../lib/routing'
import { CloseTradeGroupModal, MarkTradeGroupModal } from '../accounts/TradeGroupModals'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { DeploymentModal } from './DeploymentModal'
import { SignalDetailPanel } from './SignalDetailPanel'
import {
  buildSignalExecutionMap,
  calcExpirationDTE,
  formatShortDateTime,
  formatSpecSchedule,
  isCancelableOrderStatus,
} from './strategyUtils'

const DETAIL_TABS = ['signals', 'positions', 'orders'] as const
type DetailTab = (typeof DETAIL_TABS)[number]

const SIGNAL_SORT_OPTIONS = ['newest', 'strategy', 'risk_adjusted', 'pop', 'annual_return'] as const
type SignalSortBy = (typeof SIGNAL_SORT_OPTIONS)[number]

const GROUP_STATUS_VALUES = ['all', 'open', 'closed', 'expired', 'assigned'] as const
const ORDER_STATUS_VALUES = ['', 'open', 'filled', 'canceled', 'rejected'] as const

function formatRunLabel(run: ScanRun): string {
  const time = formatShortDateTime(run.started_at)
  const strat = run.strategy_name ? `${run.strategy_name} · ` : ''
  const mode = run.mode ? run.mode.toUpperCase() : 'SCAN'
  return `#${run.id} · ${strat}${time} · ${mode}`
}

export function DeploymentDetailView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { deploymentId: deploymentIdParam } = useParams<{ deploymentId: string }>()
  const [searchParams, setSearchParams] = useSearchParams()

  const deploymentId = parsePositiveInt(deploymentIdParam)

  // URL-synced view state
  const activeTab = parseEnumParam<DetailTab>(searchParams.get('tab'), DETAIL_TABS, 'signals')
  const selectedRunId = searchParams.get('run') || 'all'
  const onlyAffordable = searchParams.get('affordable') === '1'
  const onlyExecuted = searchParams.get('executed') === '1'
  const viewSortBy = parseEnumParam<SignalSortBy>(
    searchParams.get('sort'),
    SIGNAL_SORT_OPTIONS,
    'newest',
  )
  const selectedSignalId = parsePositiveInt(searchParams.get('signal'))
  const groupStatusFilter = parseEnumParam(
    searchParams.get('group_status'),
    GROUP_STATUS_VALUES,
    'all',
  )
  const orderStatusFilter = parseEnumParam(
    searchParams.get('order_status'),
    ORDER_STATUS_VALUES,
    '',
  )

  const updateUrlParams = (updates: Record<string, string | null | undefined>, replace = true) => {
    setSearchParams((prev) => mergeSearchParams(prev, updates), { replace })
  }

  const setActiveTab = (tab: DetailTab) => {
    updateUrlParams({ tab: tab === 'signals' ? null : tab }, false)
  }
  const setSelectedRunId = (runId: string) => {
    updateUrlParams({ run: runId === 'all' ? null : runId, signal: null })
  }
  const setOnlyAffordable = (checked: boolean) => {
    updateUrlParams({ affordable: checked ? '1' : null })
  }
  const setOnlyExecuted = (checked: boolean) => {
    updateUrlParams({ executed: checked ? '1' : null })
  }
  const setViewSortBy = (sort: SignalSortBy) => {
    updateUrlParams({ sort: sort === 'newest' ? null : sort })
  }
  const setSelectedSignalId = (id: number | null) => {
    updateUrlParams({ signal: id !== null ? String(id) : null }, false)
  }
  const setGroupStatusFilter = (status: string) => {
    updateUrlParams({ group_status: status === 'all' ? null : status })
  }
  const setOrderStatusFilter = (status: string) => {
    updateUrlParams({ order_status: status || null })
  }
  const jumpToSignal = (sigId: number) => {
    updateUrlParams(
      {
        tab: null,
        run: null,
        affordable: null,
        executed: null,
        signal: String(sigId),
      },
      false,
    )
  }

  // Local UI state
  const [editModalOpen, setEditModalOpen] = useState(false)
  const [closingGroup, setClosingGroup] = useState<TradeGroup | null>(null)
  const [markingGroup, setMarkingGroup] = useState<TradeGroup | null>(null)
  const [cancelingOrderId, setCancelingOrderId] = useState<number | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  // Queries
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

  const runsQuery = useQuery({
    queryKey: queryKeys.deploymentScanRuns(deploymentId),
    queryFn: () => api.getScanRuns({ deployment_id: deploymentId, limit: 100 }),
    enabled: deploymentId !== null,
  })

  const signalsQuery = useQuery({
    queryKey: queryKeys.deploymentSignals(deploymentId, selectedRunId, onlyAffordable),
    queryFn: () =>
      api.getSignals({
        run_id: selectedRunId,
        deployment_id: deploymentId,
        only_affordable: onlyAffordable,
        limit: 200,
      }),
    enabled: deploymentId !== null,
  })

  const ordersQuery = useQuery({
    queryKey: queryKeys.deploymentOrders(deploymentId, ''),
    queryFn: () => api.getOrders({ deployment_id: deploymentId }),
    enabled: deploymentId !== null,
  })

  const tradeGroupsQuery = useQuery({
    queryKey: queryKeys.deploymentTradeGroups(deploymentId, 'all'),
    queryFn: () => api.getTradeGroups({ deployment_id: deploymentId, status: 'all' }),
    enabled: deploymentId !== null,
  })

  const deployments = deploymentsQuery.data ?? []
  const deployment = useMemo(
    () => deployments.find((d) => d.id === deploymentId) ?? null,
    [deployments, deploymentId],
  )

  useEffect(() => {
    if (deploymentIdParam !== undefined && deploymentId === null) {
      navigate('/deployments', { replace: true })
      return
    }
    if (!deploymentsQuery.isLoading && deploymentId !== null && !deployment) {
      navigate('/deployments', { replace: true })
    }
  }, [deploymentIdParam, deploymentId, deploymentsQuery.isLoading, deployment, navigate])

  const strategies = strategiesQuery.data ?? []
  const strategyById = useMemo(() => new Map(strategies.map((s) => [s.id, s])), [strategies])
  const accounts = accountsQuery.data ?? []

  const allOrders = ordersQuery.data ?? []
  const allTradeGroups = tradeGroupsQuery.data ?? []
  const rawSignals = signalsQuery.data?.signals ?? []
  const deploymentRuns = runsQuery.data ?? []

  const orderById = useMemo(() => {
    const map = new Map<number, (typeof allOrders)[number]>()
    for (const o of allOrders) {
      map.set(o.id, o)
    }
    return map
  }, [allOrders])

  const signalExecMap = useMemo(
    () => buildSignalExecutionMap(rawSignals, allOrders, allTradeGroups),
    [rawSignals, allOrders, allTradeGroups],
  )

  const runById = useMemo(() => {
    const map = new Map<number, ScanRun>()
    for (const r of deploymentRuns) {
      map.set(r.id, r)
    }
    return map
  }, [deploymentRuns])

  const filteredAndSortedSignals = useMemo<Signal[]>(() => {
    let list = rawSignals
    if (onlyExecuted) {
      list = list.filter((sig) => {
        const link = signalExecMap.get(sig.id)
        return Boolean(link && (link.orders.length > 0 || link.tradeGroups.length > 0))
      })
    }
    if (viewSortBy === 'newest') {
      return list
    }
    if (viewSortBy === 'strategy') {
      return [...list].sort((a, b) => a.id - b.id)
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
  }, [rawSignals, onlyExecuted, signalExecMap, viewSortBy])

  const selectedSignal = useMemo(
    () => filteredAndSortedSignals.find((s) => s.id === selectedSignalId) ?? null,
    [filteredAndSortedSignals, selectedSignalId],
  )

  const filteredTradeGroups = useMemo(() => {
    if (groupStatusFilter === 'all') return allTradeGroups
    return allTradeGroups.filter((g) => g.status.toLowerCase() === groupStatusFilter)
  }, [allTradeGroups, groupStatusFilter])

  const filteredOrders = useMemo(() => {
    if (!orderStatusFilter) return allOrders
    return allOrders.filter((o) => o.status.toLowerCase() === orderStatusFilter)
  }, [allOrders, orderStatusFilter])

  // KPI metrics scoped strictly to this deployment
  const openGroups = useMemo(
    () => allTradeGroups.filter((g) => g.status === 'open'),
    [allTradeGroups],
  )
  const openCollateral = useMemo(
    () => openGroups.reduce((sum, g) => sum + (g.collateral ?? 0), 0),
    [openGroups],
  )
  const totalRealizedPL = useMemo(
    () => allTradeGroups.reduce((sum, g) => sum + (g.realized_pl ?? 0), 0),
    [allTradeGroups],
  )
  const filledOrders = useMemo(() => allOrders.filter((o) => o.status === 'filled'), [allOrders])
  const workingOrdersCount = useMemo(
    () => allOrders.filter((o) => isCancelableOrderStatus(o.status)).length,
    [allOrders],
  )
  const creditCollected = useMemo(() => {
    let total = 0
    for (const o of filledOrders) {
      if (o.order_intent !== 'close') {
        const px = o.avg_fill_price || o.limit_price || 0
        total += px * 100 * (o.filled_quantity || o.quantity || 1)
      }
    }
    return total
  }, [filledOrders])

  const executedSignalCount = useMemo(() => {
    let count = 0
    for (const sig of rawSignals) {
      const link = signalExecMap.get(sig.id)
      if (link && (link.orders.length > 0 || link.tradeGroups.length > 0)) count++
    }
    return count
  }, [rawSignals, signalExecMap])

  // Mutations
  const toggleMutation = useMutation({
    mutationFn: (dep: Deployment) => api.updateDeployment(dep.id, { enabled: !dep.enabled }),
    onSuccess: (updated) => {
      setBanner({
        type: 'ok',
        text: updated.enabled ? 'Deployment resumed.' : 'Deployment paused.',
      })
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to update deployment.' })
    },
  })

  const deleteDeploymentMutation = useMutation({
    mutationFn: (id: number) => api.deleteDeployment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
      navigate('/deployments', { replace: true })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to delete deployment.' })
    },
  })

  const closeGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: CloseTradeGroupPayload }) =>
      api.closeTradeGroup(id, payload),
    onSuccess: (order) => {
      setClosingGroup(null)
      setBanner({
        type: 'ok',
        text: `Submitted closing order #${order.broker_order_id || order.id} (${order.status}).`,
      })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
    },
  })

  const markGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: MarkTradeGroupPayload }) =>
      api.markTradeGroup(id, payload),
    onSuccess: (tg) => {
      setMarkingGroup(null)
      setBanner({
        type: 'ok',
        text: `Updated Group #${tg.id} to ${tg.status}.`,
      })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
    },
  })

  const deleteGroupMutation = useMutation({
    mutationFn: (id: number) => api.deleteTradeGroup(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to delete position.' })
    },
  })

  const cancelOrderMutation = useMutation({
    mutationFn: (id: number) => {
      setCancelingOrderId(id)
      return api.cancelOrder(id)
    },
    onSuccess: (order) => {
      setCancelingOrderId(null)
      setBanner({
        type: 'ok',
        text: `Order #${order.broker_order_id || order.id} status: ${order.status}.`,
      })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
    },
    onError: (err) => {
      setCancelingOrderId(null)
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to cancel order.' })
    },
  })

  if (deploymentsQuery.isLoading || !deployment) {
    return (
      <div className="p-12 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
        <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
        Loading deployment...
      </div>
    )
  }

  const acc =
    deployment.broker_account_id != null
      ? (accounts.find((a) => a.id === deployment.broker_account_id) ?? null)
      : null
  const accName =
    deployment.broker_account_id != null
      ? (deployment.broker_account_name ?? acc?.name ?? `Account #${deployment.broker_account_id}`)
      : null

  const hasStrategies = deployment.strategy_ids.length > 0
  const maxOpen = deployment.risk_policy?.max_open_positions ?? 0
  const maxDaily = deployment.risk_policy?.max_trades_per_day ?? 0

  const closingGroupAccount =
    closingGroup?.broker_account_id != null
      ? (accounts.find((a) => a.id === closingGroup.broker_account_id) ?? null)
      : null
  const isProductionAccount = closingGroupAccount?.env === 'production'

  return (
    <div className="space-y-6">
      {/* Top Breadcrumb + Action Bar */}
      <DetailTopBar
        parentLabel="Deployments"
        parentTo="/deployments"
        currentLabel={`#${deployment.id} · ${deployment.name || `Deployment #${deployment.id}`}`}
        actions={
          <>
            <button
              type="button"
              disabled={toggleMutation.isPending || (!deployment.enabled && !hasStrategies)}
              onClick={() => toggleMutation.mutate(deployment)}
              title={
                !deployment.enabled && !hasStrategies
                  ? 'Attach at least one strategy before enabling'
                  : deployment.enabled
                    ? 'Pause deployment'
                    : 'Resume deployment'
              }
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border text-sm font-medium transition-colors disabled:opacity-50 ${
                deployment.enabled
                  ? 'border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-(--e-ink)'
                  : 'border-(--e-btn-bg) bg-(--e-btn-bg) text-(--e-btn-text) hover:opacity-90'
              }`}
            >
              {deployment.enabled ? (
                <>
                  <Pause className="w-3.5 h-3.5" />
                  Pause
                </>
              ) : (
                <>
                  <Play className="w-3.5 h-3.5" />
                  Resume
                </>
              )}
            </button>
            <button
              type="button"
              onClick={() => setEditModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <Pencil className="w-3.5 h-3.5" />
              Edit
            </button>
            <button
              type="button"
              disabled={deleteDeploymentMutation.isPending}
              onClick={() => {
                if (
                  window.confirm(
                    `Delete deployment "${deployment.name || `#${deployment.id}`}"? Historical orders and positions remain in Accounts.`,
                  )
                ) {
                  deleteDeploymentMutation.mutate(deployment.id)
                }
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/35 hover:bg-(--e-loss-fill) text-sm transition-colors"
              title="Delete deployment"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Delete
            </button>
          </>
        }
      />

      {/* Header & Metadata */}
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            {deployment.name || `Deployment #${deployment.id}`}
          </h2>
          {deployment.mode === 'auto' ? (
            <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)">
              Auto
            </span>
          ) : (
            <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)">
              Signal Only
            </span>
          )}
          <span
            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${
              deployment.enabled
                ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
            }`}
          >
            {deployment.enabled ? 'Running' : hasStrategies ? 'Paused' : '0 strategies · Paused'}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-(--e-secondary)">
          <span>
            Account:{' '}
            {deployment.broker_account_id != null ? (
              <Link
                to={`/accounts/${deployment.broker_account_id}`}
                className="text-(--e-ink) hover:underline"
              >
                {accName}
              </Link>
            ) : (
              <span className="text-(--e-muted)">Market Data Only</span>
            )}
          </span>
          {(maxOpen > 0 || maxDaily > 0) && (
            <>
              <span className="text-(--e-muted)">·</span>
              <span className="font-mono-num text-(--e-muted)">
                Bundle Risk:{' '}
                <span className="text-(--e-ink)">
                  {[
                    maxOpen > 0 ? `Max ${maxOpen} open` : null,
                    maxDaily > 0 ? `${maxDaily}/day` : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
              </span>
            </>
          )}
          {deployment.source_experiment_id != null && (
            <>
              <span className="text-(--e-muted)">·</span>
              <Link
                to={`/experiments/${deployment.source_experiment_id}`}
                className="font-mono-num text-(--e-secondary) hover:text-(--e-ink) hover:underline"
              >
                From Experiment #{deployment.source_experiment_id}
              </Link>
            </>
          )}
          <span className="text-(--e-muted)">·</span>
          <span className="font-mono-num text-xs text-(--e-muted)">
            Created {formatShortDateTime(deployment.created_at)}
          </span>
        </div>
      </div>

      {/* Status Banner */}
      {banner && (
        <div
          className={`rounded-(--r-sm) border px-4 py-2.5 text-sm flex items-center justify-between ${
            banner.type === 'ok'
              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
              : 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
          }`}
        >
          <span>{banner.text}</span>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="text-(--e-secondary) hover:text-(--e-ink) ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Deployment KPI Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-(--e-hairline) rounded-(--r-md) bg-(--e-surface) overflow-hidden">
        <div className="p-4 border-b lg:border-b-0 border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Open Positions</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {openGroups.length}
            <span className="text-sm font-normal text-(--e-muted) ml-1.5">
              / {allTradeGroups.length} total
            </span>
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            Collateral: {formatCurrency(openCollateral, 0)}
          </p>
        </div>

        <div className="p-4 border-b lg:border-b-0 lg:border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Signals Received</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {rawSignals.length}
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {executedSignalCount} executed · {deploymentRuns.length} runs
          </p>
        </div>

        <div className="p-4 border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Orders</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {filledOrders.length}
            <span className="text-sm font-normal text-(--e-muted) ml-1.5">
              filled / {allOrders.length}
            </span>
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {workingOrdersCount} working
          </p>
        </div>

        <div className="p-4">
          <p className="text-xs text-(--e-muted)">Realized P&amp;L</p>
          <p
            className={`font-mono-num text-xl font-semibold mt-1 ${
              totalRealizedPL > 0
                ? 'text-(--e-profit)'
                : totalRealizedPL < 0
                  ? 'text-(--e-loss)'
                  : 'text-(--e-ink)'
            }`}
          >
            {totalRealizedPL >= 0 ? '+' : ''}
            {formatCurrency(totalRealizedPL)}
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            Credit collected: {formatCurrency(creditCollected)}
          </p>
        </div>
      </div>

      {/* Attached Strategies Section */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <div className="flex items-center gap-1.5">
            <h3 className="font-serif-editorial text-base text-(--e-ink)">Attached Strategies</h3>
            <span className="text-xs font-mono-num text-(--e-muted) ml-1">
              ({deployment.strategies.length})
            </span>
          </div>
          <button
            type="button"
            onClick={() => setEditModalOpen(true)}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
          >
            <Pencil className="w-3.5 h-3.5" />
            Manage Strategies
          </button>
        </div>

        {deployment.strategies.length === 0 ? (
          <div className="px-4 py-6 text-center text-sm text-(--e-muted)">
            No strategies attached — this deployment is paused. Edit it to attach strategies, or
            inspect its historical signals, positions, and orders below.
          </div>
        ) : (
          <div className="p-4 flex flex-wrap gap-2.5">
            {deployment.strategies.map((sRef) => {
              const full = strategyById.get(sRef.id)
              const meta = getStrategyMeta(sRef.structure)
              return (
                <Link
                  key={sRef.id}
                  to={`/strategies/${sRef.id}`}
                  className="inline-flex items-center gap-2 px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) transition-colors"
                >
                  <span className="font-medium text-sm text-(--e-ink)">{sRef.name}</span>
                  <span
                    className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) text-xs font-medium border ${meta.badgeClass}`}
                  >
                    {meta.shortLabel}
                  </span>
                  {full?.spec?.symbols && full.spec.symbols.length > 0 && (
                    <span className="text-xs font-mono-num text-(--e-muted)">
                      {full.spec.symbols.join(', ')}
                    </span>
                  )}
                  {full && (
                    <span className="text-xs font-mono-num text-(--e-muted)">
                      · {formatSpecSchedule(full.spec)}
                    </span>
                  )}
                </Link>
              )
            })}
          </div>
        )}
      </div>

      {/* Main Tabbed Workspace: Signals / Positions / Orders */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 pt-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-6 overflow-x-auto whitespace-nowrap">
            <button
              type="button"
              onClick={() => setActiveTab('signals')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                activeTab === 'signals'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Signals{' '}
              <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                ({rawSignals.length})
              </span>
            </button>
            <button
              type="button"
              onClick={() => setActiveTab('positions')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                activeTab === 'positions'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Positions{' '}
              <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                ({openGroups.length} open / {allTradeGroups.length})
              </span>
            </button>
            <button
              type="button"
              onClick={() => setActiveTab('orders')}
              className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                activeTab === 'orders'
                  ? 'border-(--e-ink) text-(--e-ink)'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
              }`}
            >
              Orders{' '}
              <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                ({allOrders.length})
              </span>
            </button>
          </div>

          {activeTab === 'signals' && (
            <div className="flex flex-wrap items-center gap-3 pb-2.5">
              <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={onlyExecuted}
                  onChange={(e) => setOnlyExecuted(e.target.checked)}
                  className="accent-(--e-ink)"
                />
                Executed Only
              </label>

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
                onChange={(e) => setViewSortBy(e.target.value as SignalSortBy)}
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                title="Sort signals"
              >
                <option value="newest">Sort: Newest Runs</option>
                <option value="strategy">Sort: Strategy Rank</option>
                <option value="risk_adjusted">Sort: Risk-Adj (AR × POP)</option>
                <option value="pop">Sort: POP</option>
                <option value="annual_return">Sort: Ann. Yield</option>
              </select>

              <select
                value={selectedRunId}
                onChange={(e) => setSelectedRunId(e.target.value)}
                className="rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-2.5 py-1.5 text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                title="Filter by scan run"
              >
                <option value="all">All Runs</option>
                {deploymentRuns.map((run) => (
                  <option key={run.id} value={String(run.id)}>
                    {formatRunLabel(run)}
                  </option>
                ))}
              </select>
            </div>
          )}

          {activeTab === 'positions' && (
            <div className="flex items-center gap-1.5 pb-2.5">
              {GROUP_STATUS_VALUES.map((st) => (
                <button
                  key={st}
                  type="button"
                  onClick={() => setGroupStatusFilter(st)}
                  className={`px-2.5 py-1 rounded-(--r-sm) text-xs font-medium capitalize border transition-colors ${
                    groupStatusFilter === st
                      ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                      : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                  }`}
                >
                  {st}
                </button>
              ))}
            </div>
          )}

          {activeTab === 'orders' && (
            <div className="flex items-center gap-1.5 pb-2.5">
              {ORDER_STATUS_VALUES.map((st) => (
                <button
                  key={st || 'all'}
                  type="button"
                  onClick={() => setOrderStatusFilter(st)}
                  className={`px-2.5 py-1 rounded-(--r-sm) text-xs font-medium capitalize border transition-colors ${
                    orderStatusFilter === st
                      ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                      : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                  }`}
                >
                  {st || 'All'}
                </button>
              ))}
            </div>
          )}
        </div>

        {/* Tab 1: Signals */}
        {activeTab === 'signals' && (
          <div className="grid grid-cols-1 xl:grid-cols-12 items-start">
            <div className={`${selectedSignal ? 'xl:col-span-7' : 'xl:col-span-12'} min-w-0`}>
              {signalsQuery.isLoading ? (
                <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                  <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
                  Loading signals...
                </div>
              ) : signalsQuery.isError ? (
                <div className="p-8 text-center text-sm text-(--e-loss)">
                  {(signalsQuery.error as Error).message}
                </div>
              ) : filteredAndSortedSignals.length === 0 ? (
                <div className="p-10 text-center space-y-1">
                  <p className="font-serif-editorial text-lg text-(--e-ink)">No signals yet</p>
                  <p className="text-sm text-(--e-muted)">
                    Signals delivered to this deployment during scheduled scans will appear here.
                  </p>
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm text-left border-collapse">
                    <thead>
                      <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                        <th className="pl-4 pr-3 py-2.5 font-medium">Time / Strategy</th>
                        <th className="px-3 py-2.5 font-medium">Ticker</th>
                        <th className="px-3 py-2.5 font-medium">
                          <span className="inline-flex items-center gap-1">
                            Exp / DTE <InfoTip term="dte" />
                          </span>
                        </th>
                        <th className="px-3 py-2.5 font-medium">Legs</th>
                        <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                        <th className="px-3 py-2.5 font-medium text-right">Risk</th>
                        <th className="px-3 py-2.5 font-medium text-right">
                          <span className="inline-flex items-center gap-1">
                            POP / Yield <InfoTip term="pop" />
                          </span>
                        </th>
                        <th className="pl-3 pr-4 py-2.5 font-medium">Position / Order</th>
                      </tr>
                    </thead>
                    <tbody>
                      {filteredAndSortedSignals.map((sig) => {
                        const active = sig.id === selectedSignalId
                        const link = signalExecMap.get(sig.id)
                        const primaryGroup = link?.tradeGroups[0] ?? null
                        const primaryOrder = link?.openOrders[0] ?? null
                        const runInfo = runById.get(sig.run_id)
                        const stratLabel =
                          sig.strategy_name ||
                          runInfo?.strategy_name ||
                          (sig.strategy_id != null ? `Strategy #${sig.strategy_id}` : '')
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
                              <div className="text-(--e-ink) font-mono-num text-xs">
                                {formatShortDateTime(sig.created_at || runInfo?.started_at)}
                              </div>
                              <div className="text-xs text-(--e-muted) flex items-center gap-1.5">
                                <span className="font-mono-num">Run #{sig.run_id}</span>
                                {stratLabel && (
                                  <span className="truncate max-w-[140px]">· {stratLabel}</span>
                                )}
                              </div>
                            </td>
                            <td className="px-3 py-2.5 whitespace-nowrap">
                              <div className="font-semibold text-(--e-ink)">{sig.symbol}</div>
                              <div className="text-xs text-(--e-muted) font-mono-num">
                                ${sig.underlying_price.toFixed(2)}
                              </div>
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
                            <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                              <div className="font-semibold text-(--e-ink)">
                                {formatPct(sig.annual_return)}
                              </div>
                              <div className="text-xs text-(--e-muted)">
                                POP {formatPct(sig.pop ?? 0)}
                              </div>
                            </td>
                            <td className="pl-3 pr-4 py-2.5 whitespace-nowrap">
                              {primaryGroup ? (
                                <div className="space-y-0.5">
                                  <span
                                    className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(primaryGroup.status)}`}
                                  >
                                    {primaryGroup.status} · {primaryGroup.remaining_quantity}/
                                    {primaryGroup.open_quantity}x
                                  </span>
                                  <div className="text-xs font-mono-num">
                                    {primaryGroup.status === 'open' ? (
                                      <span className="text-(--e-muted)">
                                        Entry {formatCurrency(primaryGroup.entry_credit)}
                                      </span>
                                    ) : (
                                      <span
                                        className={
                                          primaryGroup.realized_pl >= 0
                                            ? 'text-(--e-profit)'
                                            : 'text-(--e-loss)'
                                        }
                                      >
                                        P&amp;L {primaryGroup.realized_pl >= 0 ? '+' : ''}
                                        {formatCurrency(primaryGroup.realized_pl)}
                                      </span>
                                    )}
                                  </div>
                                </div>
                              ) : primaryOrder ? (
                                <div className="space-y-0.5">
                                  <span
                                    className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(primaryOrder.status)}`}
                                  >
                                    Order {primaryOrder.status}
                                  </span>
                                  <div className="text-xs font-mono-num text-(--e-muted)">
                                    {primaryOrder.quantity}x @{' '}
                                    {formatCurrency(
                                      primaryOrder.avg_fill_price || primaryOrder.limit_price,
                                    )}
                                  </div>
                                </div>
                              ) : (
                                <span className="text-xs text-(--e-muted)">Not executed</span>
                              )}
                            </td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            {selectedSignal && (
              <div className="xl:col-span-5 border-t xl:border-t-0 xl:border-l border-(--e-hairline) min-w-0">
                <SignalDetailPanel
                  signal={selectedSignal}
                  executionLink={signalExecMap.get(selectedSignal.id)}
                  onCloseGroup={(tg) => {
                    closeGroupMutation.reset()
                    setClosingGroup(tg)
                  }}
                  onMarkGroup={(tg) => {
                    markGroupMutation.reset()
                    setMarkingGroup(tg)
                  }}
                  onCancelOrder={(orderId) => cancelOrderMutation.mutate(orderId)}
                  cancelingOrderId={cancelingOrderId}
                  onClose={() => setSelectedSignalId(null)}
                />
              </div>
            )}
          </div>
        )}

        {/* Tab 2: Positions */}
        {activeTab === 'positions' && (
          <div>
            {tradeGroupsQuery.isLoading ? (
              <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
                Loading positions...
              </div>
            ) : filteredTradeGroups.length === 0 ? (
              <div className="p-10 text-center space-y-1">
                <p className="font-serif-editorial text-lg text-(--e-ink)">No positions</p>
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm text-left border-collapse">
                  <thead>
                    <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                      <th className="pl-4 pr-3 py-2.5 font-medium">Group / Strategy</th>
                      <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
                      <th className="px-3 py-2.5 font-medium">Exp / DTE</th>
                      <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                      <th className="px-3 py-2.5 font-medium text-right">Entry Credit</th>
                      <th className="px-3 py-2.5 font-medium text-right">
                        <span className="inline-flex items-center gap-1">
                          Collateral <InfoTip term="collateral" />
                        </span>
                      </th>
                      <th className="px-3 py-2.5 font-medium text-right">
                        <span className="inline-flex items-center gap-1">
                          Realized P&amp;L <InfoTip term="realized_pl" />
                        </span>
                      </th>
                      <th className="px-3 py-2.5 font-medium">Signal</th>
                      <th className="px-3 py-2.5 font-medium">Status</th>
                      <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredTradeGroups.map((tg) => {
                      const openOrder =
                        tg.open_order_id != null ? orderById.get(tg.open_order_id) : null
                      const sourceSignalId = openOrder?.signal_id ?? null
                      return (
                        <tr
                          key={tg.id}
                          className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                        >
                          <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                            <div className="font-mono-num font-medium text-(--e-ink)">
                              #{tg.id}
                              {tg.strategy_name && (
                                <span className="font-sans font-normal text-xs text-(--e-secondary) ml-1.5">
                                  {tg.strategy_name}
                                </span>
                              )}
                            </div>
                            <div className="text-xs font-mono-num text-(--e-muted)">
                              {formatShortDateTime(tg.opened_at)}
                            </div>
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap">
                            <div className="font-semibold text-(--e-ink)">{tg.symbol}</div>
                            <div className="text-xs font-mono-num text-(--e-secondary)">
                              {formatLegsSummary(tg.legs)}
                            </div>
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap font-mono-num">
                            <div className="text-(--e-ink)">{tg.expiration || '—'}</div>
                            <div className="text-xs text-(--e-muted)">
                              {calcExpirationDTE(tg.expiration)}
                            </div>
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap text-(--e-ink)">
                            {tg.remaining_quantity} / {tg.open_quantity}
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit) whitespace-nowrap">
                            {formatCurrency(tg.entry_credit)}
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                            {formatCurrency(tg.collateral, 0)}
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                            <span
                              className={
                                tg.realized_pl > 0
                                  ? 'text-(--e-profit) font-medium'
                                  : tg.realized_pl < 0
                                    ? 'text-(--e-loss) font-medium'
                                    : 'text-(--e-muted)'
                              }
                            >
                              {tg.realized_pl >= 0 ? '+' : ''}
                              {formatCurrency(tg.realized_pl)}
                            </span>
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap">
                            {sourceSignalId != null ? (
                              <button
                                type="button"
                                onClick={() => jumpToSignal(sourceSignalId)}
                                className="font-mono-num text-xs text-(--e-ink) underline decoration-(--e-hairline-strong) hover:opacity-80"
                              >
                                Signal #{sourceSignalId}
                              </button>
                            ) : (
                              <span className="text-xs text-(--e-muted) capitalize">
                                {tg.source || '—'}
                              </span>
                            )}
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap">
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(tg.status)}`}
                            >
                              {tg.status}
                            </span>
                            {tg.close_reason && (
                              <div className="text-xs text-(--e-muted) mt-0.5">
                                {tg.close_reason}
                              </div>
                            )}
                          </td>
                          <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                            <div className="inline-flex items-center gap-1.5">
                              {tg.status === 'open' && (
                                <>
                                  <button
                                    type="button"
                                    onClick={() => {
                                      closeGroupMutation.reset()
                                      setClosingGroup(tg)
                                    }}
                                    className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
                                  >
                                    Close
                                  </button>
                                  <button
                                    type="button"
                                    onClick={() => {
                                      markGroupMutation.reset()
                                      setMarkingGroup(tg)
                                    }}
                                    className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-secondary) hover:text-(--e-ink) transition-colors"
                                  >
                                    Mark
                                  </button>
                                </>
                              )}
                              <button
                                type="button"
                                onClick={() => {
                                  if (window.confirm(`Delete trade group #${tg.id}?`)) {
                                    deleteGroupMutation.mutate(tg.id)
                                  }
                                }}
                                className="p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                                title="Delete trade group"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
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
          </div>
        )}

        {/* Tab 3: Orders */}
        {activeTab === 'orders' && (
          <div>
            {ordersQuery.isLoading ? (
              <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
                Loading orders...
              </div>
            ) : filteredOrders.length === 0 ? (
              <div className="p-10 text-center space-y-1">
                <p className="font-serif-editorial text-lg text-(--e-ink)">No orders</p>
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm text-left border-collapse">
                  <thead>
                    <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                      <th className="pl-4 pr-3 py-2.5 font-medium">Time / Strategy</th>
                      <th className="px-3 py-2.5 font-medium">Intent</th>
                      <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
                      <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                      <th className="px-3 py-2.5 font-medium text-right">Limit / Fill</th>
                      <th className="px-3 py-2.5 font-medium">Signal / Group</th>
                      <th className="px-3 py-2.5 font-medium">Status</th>
                      <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredOrders.map((ord) => (
                      <tr
                        key={ord.id}
                        className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                      >
                        <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                          <div className="font-mono-num text-xs text-(--e-ink)">
                            {formatShortDateTime(ord.created_at)}
                          </div>
                          <div className="text-xs text-(--e-muted) flex items-center gap-1.5">
                            <span className="font-mono-num">#{ord.broker_order_id || ord.id}</span>
                            {ord.strategy_name && (
                              <span className="truncate max-w-[140px]">· {ord.strategy_name}</span>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap font-mono-num text-xs uppercase text-(--e-secondary)">
                          {ord.order_intent || 'open'}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <div className="font-semibold text-(--e-ink)">{ord.symbol}</div>
                          <div className="text-xs font-mono-num text-(--e-secondary)">
                            {formatLegsSummary(ord.legs)}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap text-(--e-ink)">
                          {ord.filled_quantity ?? 0}/{ord.quantity}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                          <div className="text-(--e-ink)">{formatCurrency(ord.limit_price)}</div>
                          {ord.avg_fill_price > 0 && (
                            <div className="text-xs text-(--e-profit)">
                              Fill {formatCurrency(ord.avg_fill_price)}
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <div className="flex flex-col gap-0.5 text-xs font-mono-num">
                            {ord.signal_id != null && (
                              <button
                                type="button"
                                onClick={() => {
                                  if (ord.signal_id != null) jumpToSignal(ord.signal_id)
                                }}
                                className="text-left text-(--e-ink) underline decoration-(--e-hairline-strong) hover:opacity-80"
                              >
                                Signal #{ord.signal_id}
                              </button>
                            )}
                            {ord.trade_group_id != null && (
                              <button
                                type="button"
                                onClick={() => setActiveTab('positions')}
                                className="text-left text-(--e-secondary) hover:text-(--e-ink)"
                              >
                                Group #{ord.trade_group_id}
                              </button>
                            )}
                            {ord.signal_id == null && ord.trade_group_id == null && (
                              <span className="text-(--e-muted)">—</span>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <span
                            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(ord.status)}`}
                          >
                            {ord.status}
                          </span>
                          {ord.error_msg && (
                            <div className="text-xs text-(--e-loss) max-w-[220px] truncate mt-0.5">
                              {ord.error_msg}
                            </div>
                          )}
                        </td>
                        <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                          {isCancelableOrderStatus(ord.status) ? (
                            <button
                              type="button"
                              onClick={() => cancelOrderMutation.mutate(ord.id)}
                              disabled={cancelingOrderId === ord.id}
                              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/35 text-xs text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors"
                            >
                              {cancelingOrderId === ord.id ? (
                                <Loader2 className="w-3.5 h-3.5 animate-spin" />
                              ) : (
                                <XCircle className="w-3.5 h-3.5" />
                              )}
                              Cancel
                            </button>
                          ) : (
                            <span className="text-xs text-(--e-muted)">—</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </div>

      {/* Modals */}
      {editModalOpen && (
        <DeploymentModal
          editingDeployment={deployment}
          onCreated={() => {
            setBanner({ type: 'ok', text: 'Deployment updated.' })
          }}
          onClose={() => setEditModalOpen(false)}
        />
      )}

      {closingGroup && (
        <CloseTradeGroupModal
          group={closingGroup}
          isProduction={isProductionAccount}
          isPending={closeGroupMutation.isPending}
          error={closeGroupMutation.isError ? (closeGroupMutation.error as Error).message : null}
          onClose={() => setClosingGroup(null)}
          onSubmit={(payload) => closeGroupMutation.mutate({ id: closingGroup.id, payload })}
        />
      )}

      {markingGroup && (
        <MarkTradeGroupModal
          group={markingGroup}
          isPending={markGroupMutation.isPending}
          error={markGroupMutation.isError ? (markGroupMutation.error as Error).message : null}
          onClose={() => setMarkingGroup(null)}
          onSubmit={(payload) => markGroupMutation.mutate({ id: markingGroup.id, payload })}
        />
      )}
    </div>
  )
}
