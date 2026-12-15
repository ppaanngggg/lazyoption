import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  FlaskConical,
  Layers,
  Loader2,
  Pencil,
  Plus,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  type CloseTradeGroupPayload,
  type Deployment,
  type MarkTradeGroupPayload,
  type ScanRun,
  type Signal,
  type StrategyPayload,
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
import { NewExperimentModal } from '../experiments/NewExperimentModal'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { DeploymentModal } from './DeploymentModal'
import { SignalDetailPanel } from './SignalDetailPanel'
import { StrategyDrawer } from './StrategyDrawer'
import {
  buildSignalExecutionMap,
  calcExpirationDTE,
  formatExitChip,
  formatFilterChip,
  formatShortDateTime,
  formatSpecDTE,
  formatSpecSchedule,
  formatSpecShortDelta,
  formatSpecSizing,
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
  const mode = run.mode ? run.mode.toUpperCase() : 'SCAN'
  return `#${run.id} · ${time} · ${mode}`
}

export function StrategyDetailView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { strategyId: strategyIdParam } = useParams<{ strategyId: string }>()
  const [searchParams, setSearchParams] = useSearchParams()

  const strategyId = parsePositiveInt(strategyIdParam)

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
  const [configExpanded, setConfigExpanded] = useState(false)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [deploymentModalOpen, setDeploymentModalOpen] = useState(false)
  const [backtestModalOpen, setBacktestModalOpen] = useState(false)
  const [closingGroup, setClosingGroup] = useState<TradeGroup | null>(null)
  const [markingGroup, setMarkingGroup] = useState<TradeGroup | null>(null)
  const [cancelingOrderId, setCancelingOrderId] = useState<number | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  // Queries
  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const deploymentsQuery = useQuery({
    queryKey: queryKeys.deployments(strategyId, null),
    queryFn: () => api.getDeployments({ strategy_id: strategyId }),
    enabled: strategyId !== null,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const perfQuery = useQuery({
    queryKey: queryKeys.strategyPerformance,
    queryFn: api.getStrategyPerformance,
  })

  const runsQuery = useQuery({
    queryKey: queryKeys.scanRuns,
    queryFn: api.getScanRuns,
  })

  const signalsQuery = useQuery({
    queryKey: queryKeys.signals(selectedRunId, '', onlyAffordable, strategyId),
    queryFn: () =>
      api.getSignals({
        run_id: selectedRunId,
        strategy_id: strategyId,
        only_affordable: onlyAffordable,
        limit: 200,
      }),
    enabled: strategyId !== null,
  })

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(null, strategyId, ''),
    queryFn: () => api.getOrders({ strategy_id: strategyId }),
    enabled: strategyId !== null,
  })

  const tradeGroupsQuery = useQuery({
    queryKey: queryKeys.tradeGroups(null, strategyId, 'all'),
    queryFn: () => api.getTradeGroups({ strategy_id: strategyId, status: 'all' }),
    enabled: strategyId !== null,
  })

  const strategies = strategiesQuery.data ?? []
  const strategy = useMemo(
    () => strategies.find((s) => s.id === strategyId) ?? null,
    [strategies, strategyId],
  )

  useEffect(() => {
    if (strategyIdParam !== undefined && strategyId === null) {
      navigate('/strategies', { replace: true })
      return
    }
    if (!strategiesQuery.isLoading && strategyId !== null && !strategy) {
      navigate('/strategies', { replace: true })
    }
  }, [strategyIdParam, strategyId, strategiesQuery.isLoading, strategy, navigate])

  const accounts = accountsQuery.data ?? []

  const perf = useMemo(
    () => (perfQuery.data ?? []).find((p) => p.strategy_id === strategyId) ?? null,
    [perfQuery.data, strategyId],
  )

  const allOrders = ordersQuery.data ?? []
  const allTradeGroups = tradeGroupsQuery.data ?? []
  const rawSignals = signalsQuery.data?.signals ?? []

  // Map open_order_id -> signal_id so Positions tab can link back to the originating signal
  const orderById = useMemo(() => {
    const map = new Map<number, (typeof allOrders)[number]>()
    for (const o of allOrders) {
      map.set(o.id, o)
    }
    return map
  }, [allOrders])

  // Map signal_id -> linked orders & trade groups
  const signalExecMap = useMemo(
    () => buildSignalExecutionMap(rawSignals, allOrders, allTradeGroups),
    [rawSignals, allOrders, allTradeGroups],
  )

  // Relevant scan runs for the run selector dropdown
  const strategyRuns = useMemo(() => {
    const signalRunIds = new Set(rawSignals.map((s) => s.run_id))
    return (runsQuery.data ?? []).filter(
      (r) => r.strategy_id === strategyId || signalRunIds.has(r.id),
    )
  }, [runsQuery.data, rawSignals, strategyId])

  const runById = useMemo(() => {
    const map = new Map<number, ScanRun>()
    for (const r of runsQuery.data ?? []) {
      map.set(r.id, r)
    }
    return map
  }, [runsQuery.data])

  const filteredAndSortedSignals = useMemo<Signal[]>(() => {
    let list = rawSignals
    if (onlyExecuted) {
      list = list.filter((sig) => {
        const link = signalExecMap.get(sig.id)
        return Boolean(link && (link.orders.length > 0 || link.tradeGroups.length > 0))
      })
    }
    if (viewSortBy === 'newest') {
      // Backend returns ORDER BY run_id DESC, id ASC when run_id=all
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

  // Summary KPIs
  const openGroups = useMemo(
    () => allTradeGroups.filter((g) => g.status.toLowerCase() === 'open'),
    [allTradeGroups],
  )
  const openCollateral = useMemo(
    () => openGroups.reduce((sum, g) => sum + g.collateral, 0),
    [openGroups],
  )
  const totalRealizedPL = useMemo(
    () => allTradeGroups.reduce((sum, g) => sum + g.realized_pl, 0),
    [allTradeGroups],
  )
  const executedSignalCount = useMemo(() => {
    let count = 0
    for (const sig of rawSignals) {
      const link = signalExecMap.get(sig.id)
      if (link && (link.orders.length > 0 || link.tradeGroups.length > 0)) {
        count += 1
      }
    }
    return count
  }, [rawSignals, signalExecMap])

  // Mutations
  const saveStrategyMutation = useMutation({
    mutationFn: (payload: StrategyPayload) => {
      if (strategyId === null) {
        return Promise.reject(new Error('Invalid strategy ID'))
      }
      return api.updateStrategy(strategyId, payload)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setDrawerOpen(false)
    },
  })

  const strategyDeployments = deploymentsQuery.data ?? []

  const toggleDeploymentMutation = useMutation({
    mutationFn: (dep: Deployment) => api.updateDeployment(dep.id, { enabled: !dep.enabled }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
  })

  const deleteDeploymentMutation = useMutation({
    mutationFn: (id: number) => api.deleteDeployment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    },
  })

  const deleteStrategyMutation = useMutation({
    mutationFn: (id: number) => api.deleteStrategy(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      navigate('/strategies', { replace: true })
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
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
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
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
  })

  const deleteGroupMutation = useMutation({
    mutationFn: (id: number) => api.deleteTradeGroup(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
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
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
    onError: (err) => {
      setCancelingOrderId(null)
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to cancel order.' })
    },
  })

  if (strategiesQuery.isLoading || !strategy) {
    return (
      <div className="p-12 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
        <Loader2 className="w-4 h-4 animate-spin text-(--e-secondary)" />
        Loading strategy...
      </div>
    )
  }

  const meta = getStrategyMeta(strategy.structure)
  const closingGroupAccount =
    closingGroup?.broker_account_id != null
      ? (accounts.find((a) => a.id === closingGroup.broker_account_id) ?? null)
      : null
  const isProductionAccount = closingGroupAccount?.env === 'production'

  return (
    <div className="space-y-6">
      {/* Top Breadcrumb + Action Bar */}
      <DetailTopBar
        parentLabel="Strategies"
        parentTo="/strategies"
        currentLabel={`#${strategy.id} · ${meta.shortLabel}`}
        actions={
          <>
            <button
              type="button"
              onClick={() => setBacktestModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <FlaskConical className="w-3.5 h-3.5" />
              Create Backtest
            </button>
            <button
              type="button"
              onClick={() => setDeploymentModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
            >
              <Layers className="w-3.5 h-3.5" />
              Create Deployment
            </button>
            <button
              type="button"
              onClick={() => {
                saveStrategyMutation.reset()
                setDrawerOpen(true)
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <Pencil className="w-3.5 h-3.5" />
              Edit
            </button>
            <button
              type="button"
              onClick={() => {
                if (
                  window.confirm(
                    `Delete strategy "${strategy.name}"? Any deployments bound to it will also be deleted.`,
                  )
                ) {
                  deleteStrategyMutation.mutate(strategy.id)
                }
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/35 hover:bg-(--e-loss-fill) text-sm transition-colors"
              title="Delete strategy"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Delete
            </button>
          </>
        }
      />

      {/* Title & Metadata */}
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            {strategy.name}
          </h2>
          <span
            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${meta.badgeClass}`}
          >
            {meta.shortLabel}
          </span>
          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)">
            {strategyDeployments.filter((d) => d.enabled).length} running /{' '}
            {strategyDeployments.length} deployed
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-(--e-secondary)">
          <span className="font-mono-num">
            {(strategy.spec?.symbols?.length ?? 0) > 0
              ? strategy.spec.symbols.join(', ')
              : strategy.auto_cc_positions
                ? 'Auto-detected Stock Positions'
                : 'No symbols'}
          </span>
          <span className="text-(--e-muted)">·</span>
          <span className="font-mono-num text-(--e-muted)">
            Schedule: <span className="text-(--e-ink)">{formatSpecSchedule(strategy.spec)}</span>
          </span>
          <span className="text-(--e-muted)">·</span>
          <span className="font-mono-num text-(--e-muted)">
            Sizing: <span className="text-(--e-ink)">{formatSpecSizing(strategy.spec)}</span>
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

      {/* Strategy KPI Strip */}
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
          <p className="text-xs text-(--e-muted)">Signals</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {rawSignals.length}
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {executedSignalCount} executed
          </p>
        </div>

        <div className="p-4 border-r border-(--e-hairline)">
          <p className="text-xs text-(--e-muted)">Orders</p>
          <p className="font-mono-num text-xl font-semibold text-(--e-ink) mt-1">
            {perf?.filled_orders ?? allOrders.filter((o) => o.status === 'filled').length}
            <span className="text-sm font-normal text-(--e-muted) ml-1.5">
              filled / {perf?.total_orders ?? allOrders.length}
            </span>
          </p>
          <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {perf?.open_orders ?? allOrders.filter((o) => isCancelableOrderStatus(o.status)).length}{' '}
            working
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
            Credit collected: {formatCurrency(perf?.credit_collected ?? 0)}
          </p>
        </div>
      </div>

      {/* Collapsible Strategy Parameters Strip */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <button
          type="button"
          onClick={() => setConfigExpanded((v) => !v)}
          className="w-full px-4 py-2.5 flex items-center justify-between text-left hover:bg-(--e-row-active) transition-colors"
        >
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
            <span className="inline-flex items-center gap-1.5 font-medium text-(--e-ink)">
              {configExpanded ? (
                <ChevronDown className="w-4 h-4 text-(--e-muted)" />
              ) : (
                <ChevronRight className="w-4 h-4 text-(--e-muted)" />
              )}
              Parameters
            </span>
            <span className="font-mono-num text-xs text-(--e-muted)">
              {formatSpecDTE(strategy.spec)} · {formatSpecShortDelta(strategy.spec)} · Min Yield{' '}
              {formatPct(strategy.spec?.constraints?.min_annual_return ?? 0)} ·{' '}
              <span className="capitalize">{strategy.spec?.entry?.pricing_mode ?? 'mid'}</span>
            </span>
          </div>
          <span className="text-xs text-(--e-muted) shrink-0">
            {configExpanded ? 'Hide' : 'Details'}
          </span>
        </button>

        {configExpanded && (
          <div className="px-4 py-3 border-t border-(--e-hairline) grid grid-cols-2 md:grid-cols-4 gap-4 text-sm">
            <div>
              <p className="text-xs text-(--e-muted)">Legs ({strategy.spec?.legs?.length ?? 0})</p>
              <p className="font-mono-num text-(--e-ink) mt-0.5">
                {formatSpecDTE(strategy.spec)} · {formatSpecShortDelta(strategy.spec)}
              </p>
            </div>
            <div>
              <p className="text-xs text-(--e-muted)">Filters</p>
              <p className="font-mono-num text-(--e-ink) mt-0.5">
                {(strategy.spec?.filters?.length ?? 0) > 0
                  ? (strategy.spec.filters ?? []).map(formatFilterChip).join(' · ')
                  : 'None'}
              </p>
            </div>
            <div>
              <p className="text-xs text-(--e-muted)">Exit Rules</p>
              <p className="font-mono-num text-(--e-ink) mt-0.5">
                {(strategy.spec?.exits?.length ?? 0) > 0
                  ? (strategy.spec.exits ?? []).map(formatExitChip).join(' · ')
                  : 'Manual Exit'}
              </p>
            </div>
            <div>
              <p className="text-xs text-(--e-muted)">Entry &amp; Sizing</p>
              <p className="font-mono-num text-(--e-ink) mt-0.5">
                {`${formatSpecSizing(strategy.spec)} · ${strategy.spec?.entry?.pricing_mode ?? 'mid'}/${strategy.spec?.entry?.order_type ?? 'limit'}${strategy.spec?.max_open_positions ? ` · Max ${strategy.spec.max_open_positions} open` : ''}`}
              </p>
            </div>
          </div>
        )}
      </div>

      {/* Deployments Management Section */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <div className="flex items-center gap-1.5">
            <h3 className="font-serif-editorial text-base text-(--e-ink)">Deployments</h3>
            <InfoTip term="deployment" />
            <span className="text-xs font-mono-num text-(--e-muted) ml-1">
              ({strategyDeployments.length})
            </span>
          </div>
          <button
            type="button"
            onClick={() => setDeploymentModalOpen(true)}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
          >
            <Plus className="w-3.5 h-3.5" />
            Add Deployment
          </button>
        </div>

        {deploymentsQuery.isLoading ? (
          <div className="p-6 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            Loading deployments...
          </div>
        ) : strategyDeployments.length === 0 ? (
          <div className="px-4 py-6 text-center text-sm text-(--e-muted)">
            Not deployed — create a <span className="text-(--e-ink)">Signal Only</span> or{' '}
            <span className="text-(--e-ink)">Auto</span> deployment to run this strategy on
            schedule.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm border-collapse text-left">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2 font-medium">Mode</th>
                  <th className="px-3 py-2 font-medium">Account</th>
                  <th className="px-3 py-2 font-medium">Status</th>
                  <th className="px-3 py-2 font-medium">Created</th>
                  <th className="pl-3 pr-4 py-2 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {strategyDeployments.map((dep) => {
                  const accName =
                    dep.broker_account_id != null
                      ? (dep.broker_account_name ??
                        accounts.find((a) => a.id === dep.broker_account_id)?.name ??
                        `Account #${dep.broker_account_id}`)
                      : null
                  return (
                    <tr
                      key={dep.id}
                      className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active)"
                    >
                      <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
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
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        {dep.broker_account_id != null ? (
                          <Link
                            to={`/accounts/${dep.broker_account_id}`}
                            className="text-(--e-ink) hover:underline"
                          >
                            {accName}
                          </Link>
                        ) : (
                          <span className="text-(--e-muted)">Market Data Only</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <button
                          type="button"
                          disabled={toggleDeploymentMutation.isPending}
                          onClick={() => toggleDeploymentMutation.mutate(dep)}
                          className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                            dep.enabled
                              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                          }`}
                        >
                          {dep.enabled ? 'Running' : 'Paused'}
                        </button>
                      </td>
                      <td className="px-3 py-2.5 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                        {formatShortDateTime(dep.created_at)}
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                        <button
                          type="button"
                          disabled={deleteDeploymentMutation.isPending}
                          onClick={() => {
                            if (window.confirm('Delete this deployment?')) {
                              deleteDeploymentMutation.mutate(dep.id)
                            }
                          }}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                          title="Delete deployment"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Main Tabbed Workspace */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        {/* Top Tab Bar */}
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

          {/* Contextual Filters per Tab */}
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
                {strategyRuns.map((run) => (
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

        {/* Tab 1: Signals (with linked Positions & Orders) */}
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
                  <p className="font-serif-editorial text-lg text-(--e-ink)">No signals</p>
                  <p className="text-sm text-(--e-muted)">Run a scan or adjust filters.</p>
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm text-left border-collapse">
                    <thead>
                      <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                        <th className="pl-4 pr-3 py-2.5 font-medium">Time / Run</th>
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
                              <div className="text-xs font-mono-num text-(--e-muted)">
                                Run #{sig.run_id}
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

            {/* Right Signal Detail Panel (with Linked Position & Orders) */}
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

        {/* Tab 2: Strategy Positions (Trade Groups) */}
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
                      <th className="pl-4 pr-3 py-2.5 font-medium">Group</th>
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
                            <div className="font-mono-num font-medium text-(--e-ink)">#{tg.id}</div>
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

        {/* Tab 3: Strategy Orders */}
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
                      <th className="pl-4 pr-3 py-2.5 font-medium">Time / ID</th>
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
                          <div className="font-mono-num text-xs text-(--e-muted)">
                            #{ord.broker_order_id || ord.id}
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

      {/* Edit Strategy Drawer */}
      <StrategyDrawer
        open={drawerOpen}
        strategy={strategy}
        isSaving={saveStrategyMutation.isPending}
        errorMessage={
          saveStrategyMutation.isError ? (saveStrategyMutation.error as Error).message : null
        }
        onClose={() => setDrawerOpen(false)}
        onSave={(payload) => saveStrategyMutation.mutate(payload)}
      />

      {/* Position Close / Mark Modals */}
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

      {deploymentModalOpen && (
        <DeploymentModal
          initialStrategyId={strategy.id}
          onClose={() => setDeploymentModalOpen(false)}
        />
      )}

      {backtestModalOpen && (
        <NewExperimentModal
          initialStrategy={strategy}
          onCreated={(exp) => {
            setBacktestModalOpen(false)
            navigate(`/experiments/${exp.id}`)
          }}
          onClose={() => setBacktestModalOpen(false)}
        />
      )}
    </div>
  )
}
