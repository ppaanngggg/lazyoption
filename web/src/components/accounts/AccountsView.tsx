import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw, Settings } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  type AccountStrategy,
  type AccountStrategyMode,
  api,
  type ClaimPositionPayload,
  type CloseTradeGroupPayload,
  type MarkTradeGroupPayload,
  type ReconciliationItem,
  type ScanRun,
  type Signal,
  type TradeGroup,
  type TradeOrder,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, parsePositiveInt } from '../../lib/routing'
import { buildSignalExecutionMap } from '../signals/strategyUtils'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BTN_PRIMARY_CLASS } from '../ui/formStyles'
import { MarketStatusBar } from '../ui/MarketStatusBar'
import { StatePanel } from '../ui/StatePanel'
import { AccountDetailView } from './AccountDetailView'
import { AccountsOverview } from './AccountsOverview'
import { AttachStrategyModal } from './AttachStrategyModal'
import {
  type AccountOverviewRow,
  type AccountStrategyStats,
  GROUP_STATUS_VALUES,
  invalidateAfterBindingChange,
  invalidateAfterOrderChange,
  invalidateAfterSync,
  invalidateAfterTradeGroupChange,
  isWorkingOrderStatus,
  ORDER_STATUS_VALUES,
  ORDER_SUB_TABS,
  type OrderSubTab,
  openingOrderCreditCollected,
  POSITION_SUB_TABS,
  type PositionSubTab,
  SIGNAL_SORT_OPTIONS,
  type SignalSortBy,
  WORKSPACE_TABS,
  type WorkspaceTab,
} from './accountUtils'
import { ClaimPositionModal, CloseTradeGroupModal, MarkTradeGroupModal } from './TradeGroupModals'

interface AccountsViewProps {
  onOpenSettings: () => void
}

type ConfirmAction =
  | {
      kind: 'detach_strategy'
      binding: AccountStrategy
      stratName: string
      accountName: string
    }
  | {
      kind: 'switch_live_auto'
      binding: AccountStrategy
      stratName: string
      accountName: string
    }
  | {
      kind: 'delete_group'
      group: TradeGroup
    }
  | {
      kind: 'cancel_order'
      orderId: number
      label: string
    }
  | {
      kind: 'cancel_broker_order'
      accountId: number
      brokerOrderId: string
    }

export function AccountsView({ onOpenSettings }: AccountsViewProps) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { accountId: accountIdParam } = useParams<{ accountId?: string }>()
  const [searchParams, setSearchParams] = useSearchParams()

  const selectedAccountId = parsePositiveInt(accountIdParam)
  const selectedStrategyId = parsePositiveInt(searchParams.get('strategy'))
  const workspaceTab = parseEnumParam<WorkspaceTab>(
    searchParams.get('workspace'),
    WORKSPACE_TABS,
    'positions',
  )
  const posSubTab = parseEnumParam<PositionSubTab>(
    searchParams.get('pos_tab'),
    POSITION_SUB_TABS,
    'strategy',
  )
  const ordSubTab = parseEnumParam<OrderSubTab>(
    searchParams.get('ord_tab'),
    ORDER_SUB_TABS,
    'strategy',
  )
  const statusFilter = parseEnumParam(searchParams.get('status'), ORDER_STATUS_VALUES, '')
  const groupStatusFilter = parseEnumParam(
    searchParams.get('group_status'),
    GROUP_STATUS_VALUES,
    'open',
  )
  const selectedRunId = searchParams.get('run') || 'all'
  const onlyAffordable = searchParams.get('affordable') === '1'
  const onlyExecuted = searchParams.get('executed') === '1'
  const signalSortBy = parseEnumParam<SignalSortBy>(
    searchParams.get('sort'),
    SIGNAL_SORT_OPTIONS,
    'newest',
  )
  const selectedSignalId = parsePositiveInt(searchParams.get('signal'))

  const updateUrlParams = (updates: Record<string, string | null | undefined>, replace = true) => {
    setSearchParams((prev) => mergeSearchParams(prev, updates), { replace })
  }

  const setSelectedStrategyId = (id: number | null) => {
    updateUrlParams({ strategy: id !== null ? String(id) : null })
  }
  const setWorkspaceTab = (tab: WorkspaceTab) => {
    updateUrlParams({ workspace: tab === 'positions' ? null : tab }, false)
  }
  const setPosSubTab = (tab: PositionSubTab) => {
    updateUrlParams({ workspace: null, pos_tab: tab === 'strategy' ? null : tab }, false)
  }
  const setOrdSubTab = (tab: OrderSubTab) => {
    updateUrlParams({ workspace: 'orders', ord_tab: tab === 'strategy' ? null : tab }, false)
  }
  const setStatusFilter = (status: string) => {
    updateUrlParams({ status: status || null })
  }
  const setGroupStatusFilter = (status: string) => {
    updateUrlParams({ group_status: status === 'open' ? null : status })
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
  const setSignalSortBy = (sort: SignalSortBy) => {
    updateUrlParams({ sort: sort === 'newest' ? null : sort })
  }
  const setSelectedSignalId = (id: number | null) => {
    updateUrlParams({ signal: id !== null ? String(id) : null }, false)
  }

  const [attachModalOpen, setAttachModalOpen] = useState(false)
  const [closingGroup, setClosingGroup] = useState<TradeGroup | null>(null)
  const [markingGroup, setMarkingGroup] = useState<TradeGroup | null>(null)
  const [claimingItem, setClaimingItem] = useState<{
    contractSymbol: string
    deltaQty: number
  } | null>(null)
  const [confirmAction, setConfirmAction] = useState<ConfirmAction | null>(null)
  const [confirmError, setConfirmError] = useState<string | null>(null)
  const [highlightState, setHighlightState] = useState<{ ids: number[]; scope: string } | null>(
    null,
  )

  // Per-row pending state
  const [mutatingBindingKey, setMutatingBindingKey] = useState<string | null>(null)
  const [detachingBindingKey, setDetachingBindingKey] = useState<string | null>(null)
  const [deletingGroupId, setDeletingGroupId] = useState<number | null>(null)
  const [cancelingOrderId, setCancelingOrderId] = useState<number | null>(null)
  const [cancelingBrokerOrderId, setCancelingBrokerOrderId] = useState<string | null>(null)
  const [bannerState, setBannerState] = useState<{
    type: 'ok' | 'err'
    text: string
    scope: string
  } | null>(null)

  const bannerScope = `${selectedAccountId ?? 'all'}:${workspaceTab}`
  const banner = bannerState && bannerState.scope === bannerScope ? bannerState : null
  const setBanner = (next: { type: 'ok' | 'err'; text: string } | null) => {
    setBannerState(next ? { ...next, scope: bannerScope } : null)
  }

  const highlightScope = `${selectedAccountId ?? 'all'}:${groupStatusFilter}`
  const highlightedGroupIds =
    highlightState && highlightState.scope === highlightScope ? highlightState.ids : []
  const setHighlightedGroupIds = (ids: number[], scopeOverride?: string) => {
    setHighlightState(ids.length > 0 ? { ids, scope: scopeOverride ?? highlightScope } : null)
  }

  const healthQuery = useQuery({
    queryKey: queryKeys.health,
    queryFn: api.getHealth,
    refetchInterval: 60_000,
    staleTime: 30_000,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const accounts = accountsQuery.data ?? []

  useEffect(() => {
    if (accountIdParam !== undefined && selectedAccountId === null) {
      navigate('/accounts', { replace: true })
      return
    }
    if (accountsQuery.isLoading || accountsQuery.isError || selectedAccountId === null) return
    if (!accounts.some((a) => a.id === selectedAccountId)) {
      navigate('/accounts', { replace: true })
    }
  }, [
    accountIdParam,
    accountsQuery.isLoading,
    accountsQuery.isError,
    accounts,
    selectedAccountId,
    navigate,
  ])

  const selectedAccount = useMemo(
    () => accounts.find((a) => a.id === selectedAccountId) ?? null,
    [accounts, selectedAccountId],
  )

  const reconciliationSummaryQuery = useQuery({
    queryKey: queryKeys.reconciliationSummary,
    queryFn: api.getReconciliationSummary,
    staleTime: 30_000,
    retry: false,
  })

  const driftCountByAccountId = useMemo(() => {
    const map = new Map<number, number>()
    for (const item of reconciliationSummaryQuery.data?.accounts ?? []) {
      map.set(item.broker_account_id, item.drift_count)
    }
    return map
  }, [reconciliationSummaryQuery.data])

  const accountStrategiesQuery = useQuery({
    queryKey: queryKeys.accountStrategies(),
    queryFn: () => api.getAccountStrategies(),
  })

  // Push down status=active to SQLite when filtering for "Open" orders so working GTC orders
  // older than the default 200-row window are never dropped, while keeping client-side
  // isWorkingOrderStatus in useMemo as defense-in-depth.
  const backendStatusFilter = statusFilter === 'open' ? 'active' : statusFilter || undefined

  // In overview mode with default unfiltered status (''), reuse allOrdersForOverviewQuery
  // so we never double-fetch orders.
  const allOrdersForOverviewQuery = useQuery({
    queryKey: queryKeys.orders(null, null, ''),
    queryFn: () => api.getOrders({}),
    enabled: selectedAccountId === null,
  })

  const shouldRunFilteredOrdersQuery = selectedAccountId !== null || statusFilter !== ''

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(selectedAccountId, selectedStrategyId, backendStatusFilter ?? ''),
    queryFn: () =>
      api.getOrders({
        broker_account_id: selectedAccountId,
        strategy_id: selectedStrategyId,
        status: backendStatusFilter,
      }),
    enabled: shouldRunFilteredOrdersQuery,
  })

  // Unfiltered account orders for linking signals <-> execution and per-account strategy stats
  const accountAllOrdersQuery = useQuery({
    queryKey: queryKeys.orders(selectedAccountId, null, ''),
    queryFn: () => api.getOrders({ broker_account_id: selectedAccountId }),
    enabled: selectedAccountId !== null,
  })

  const allOpenTradeGroupsForOverviewQuery = useQuery({
    queryKey: queryKeys.tradeGroups(null, null, 'open'),
    queryFn: () => api.getTradeGroups({ status: 'open' }),
    enabled: selectedAccountId === null,
  })

  const portfolioQuery = useQuery({
    queryKey: queryKeys.accountPortfolio(selectedAccountId ?? 0),
    queryFn: () => api.getAccountPortfolio(selectedAccountId as number),
    enabled: selectedAccountId !== null,
    staleTime: 45_000,
    retry: false,
  })

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
    enabled: selectedAccountId !== null,
  })

  const tradeGroupsQuery = useQuery({
    queryKey: queryKeys.tradeGroups(selectedAccountId, selectedStrategyId, groupStatusFilter),
    queryFn: () =>
      api.getTradeGroups({
        broker_account_id: selectedAccountId,
        strategy_id: selectedStrategyId,
        status: groupStatusFilter,
      }),
    enabled: selectedAccountId !== null,
  })

  const accountAllTradeGroupsQuery = useQuery({
    queryKey: queryKeys.tradeGroups(selectedAccountId, null, 'all'),
    queryFn: () => api.getTradeGroups({ broker_account_id: selectedAccountId, status: 'all' }),
    enabled: selectedAccountId !== null,
  })

  const accountStrategyPerformanceQuery = useQuery({
    queryKey: queryKeys.accountStrategyPerformance(selectedAccountId),
    queryFn: () => api.getAccountStrategyPerformance(selectedAccountId as number),
    enabled: selectedAccountId !== null,
  })

  // Only run live per-account reconciliation when viewing the Reconciliation sub-tab
  const reconciliationQuery = useQuery({
    queryKey: queryKeys.accountReconciliation(selectedAccountId ?? 0),
    queryFn: () => api.getAccountReconciliation(selectedAccountId as number),
    enabled:
      selectedAccountId !== null && workspaceTab === 'positions' && posSubTab === 'reconciliation',
    staleTime: 45_000,
    retry: false,
  })

  // Load scan runs eagerly for an open account so the Scan Runs tab badge and
  // Attached Strategies "Last Run (ET)" column stay populated across all tabs.
  const scanRunsQuery = useQuery({
    queryKey: queryKeys.accountScanRuns(selectedAccountId),
    queryFn: () => api.getScanRuns({ broker_account_id: selectedAccountId, limit: 100 }),
    enabled: selectedAccountId !== null,
  })

  const signalsQuery = useQuery({
    queryKey: queryKeys.accountSignals(
      selectedAccountId,
      selectedRunId,
      onlyAffordable,
      selectedStrategyId,
    ),
    queryFn: () =>
      api.getSignals({
        broker_account_id: selectedAccountId,
        run_id: selectedRunId,
        strategy_id: selectedStrategyId,
        only_affordable: onlyAffordable,
        limit: 200,
      }),
    enabled: selectedAccountId !== null && workspaceTab === 'signals',
  })

  const brokerOrdersQuery = useQuery({
    queryKey: queryKeys.brokerAccountOrders(selectedAccountId ?? 0),
    queryFn: () => api.getBrokerAccountOrders(selectedAccountId as number),
    enabled: selectedAccountId !== null && workspaceTab === 'orders' && ordSubTab === 'broker',
    staleTime: 30_000,
    retry: false,
  })

  const equitySnapshotsQuery = useQuery({
    queryKey: queryKeys.accountEquitySnapshots(selectedAccountId ?? 0),
    queryFn: () => api.getAccountEquitySnapshots(selectedAccountId as number, { limit: 365 }),
    enabled: selectedAccountId !== null && workspaceTab === 'equity',
    staleTime: 60_000,
  })

  // Mutations
  const syncMutation = useMutation({
    mutationFn: async (accountId: number | null) => {
      const synced = await api.syncOrders(accountId)
      if (accountId !== null) {
        await Promise.all([
          queryClient.refetchQueries({ queryKey: queryKeys.accountPortfolio(accountId) }),
          queryClient.invalidateQueries({ queryKey: queryKeys.accountReconciliation(accountId) }),
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrders(accountId) }),
        ])
      }
      return synced
    },
    onSuccess: (_data, accountId) => {
      invalidateAfterSync(queryClient)
      setBanner({
        type: 'ok',
        text:
          accountId !== null
            ? 'Account portfolio, positions, reconciliation & order statuses synced.'
            : 'All brokerage order statuses synced.',
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to sync with broker.' })
    },
  })

  const updateBindingMutation = useMutation({
    mutationFn: ({
      binding,
      mode,
      enabled,
    }: {
      binding: AccountStrategy
      mode?: AccountStrategyMode
      enabled?: boolean
    }) => {
      setMutatingBindingKey(`${binding.broker_account_id}-${binding.strategy_id}`)
      return api.upsertAccountStrategy(binding.broker_account_id, binding.strategy_id, {
        mode: mode ?? binding.mode,
        enabled: enabled ?? binding.enabled,
      })
    },
    onSuccess: () => {
      invalidateAfterBindingChange(queryClient)
      setConfirmAction(null)
      setConfirmError(null)
    },
    onError: (err) => {
      const msg = (err as Error).message || 'Failed to update strategy.'
      if (confirmAction?.kind === 'switch_live_auto') {
        setConfirmError(msg)
      } else {
        setBanner({ type: 'err', text: msg })
      }
    },
    onSettled: () => setMutatingBindingKey(null),
  })

  const detachStrategyMutation = useMutation({
    mutationFn: (binding: AccountStrategy) => {
      setDetachingBindingKey(`${binding.broker_account_id}-${binding.strategy_id}`)
      return api.deleteAccountStrategy(binding.broker_account_id, binding.strategy_id)
    },
    onSuccess: (_data, binding) => {
      if (selectedStrategyId === binding.strategy_id) {
        setSelectedStrategyId(null)
      }
      invalidateAfterBindingChange(queryClient, true)
      setConfirmAction(null)
      setConfirmError(null)
    },
    onError: (err) => {
      const msg = (err as Error).message || 'Failed to detach strategy.'
      setConfirmError(msg)
    },
    onSettled: () => setDetachingBindingKey(null),
  })

  const closeGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: CloseTradeGroupPayload }) =>
      api.closeTradeGroup(id, payload),
    onSuccess: (ord) => {
      invalidateAfterTradeGroupChange(queryClient, selectedAccountId, {
        includeOrders: true,
        includePortfolio: true,
      })
      setClosingGroup(null)
      setBanner({
        type: 'ok',
        text: `Closing order #${ord.broker_order_id} submitted (${ord.symbol}). Sync orders once filled to update Realized P&L.`,
      })
    },
  })

  const markGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: MarkTradeGroupPayload }) =>
      api.markTradeGroup(id, payload),
    onSuccess: (updated) => {
      invalidateAfterTradeGroupChange(queryClient, selectedAccountId)
      setMarkingGroup(null)
      setBanner({
        type: 'ok',
        text: `Trade group #${updated.id} (${updated.symbol}) marked ${updated.status}.`,
      })
    },
  })

  const deleteGroupMutation = useMutation({
    mutationFn: (id: number) => {
      setDeletingGroupId(id)
      return api.deleteTradeGroup(id)
    },
    onSuccess: (_data, id) => {
      invalidateAfterTradeGroupChange(queryClient, selectedAccountId)
      setConfirmAction(null)
      setConfirmError(null)
      setBanner({
        type: 'ok',
        text: `Trade group #${id} deleted.`,
      })
    },
    onError: (err) => {
      const msg = (err as Error).message || 'Failed to delete trade group.'
      setConfirmError(msg)
    },
    onSettled: () => setDeletingGroupId(null),
  })

  const claimPositionMutation = useMutation({
    mutationFn: ({ accountId, payload }: { accountId: number; payload: ClaimPositionPayload }) =>
      api.claimBrokerPosition(accountId, payload),
    onSuccess: (created) => {
      invalidateAfterTradeGroupChange(queryClient, selectedAccountId)
      setClaimingItem(null)
      setBanner({
        type: 'ok',
        text: `Claimed ${created.symbol} into Trade Group #${created.id}.`,
      })
    },
  })

  const cancelOrderMutation = useMutation({
    mutationFn: (id: number) => {
      setCancelingOrderId(id)
      return api.cancelOrder(id)
    },
    onSuccess: (ord) => {
      invalidateAfterOrderChange(queryClient, selectedAccountId)
      setConfirmAction(null)
      setConfirmError(null)
      setBanner({
        type: 'ok',
        text: `Order #${ord.broker_order_id} canceled.`,
      })
    },
    onError: (err) => {
      const msg = (err as Error).message || 'Failed to cancel order.'
      setConfirmError(msg)
    },
    onSettled: () => setCancelingOrderId(null),
  })

  const cancelBrokerOrderMutation = useMutation({
    mutationFn: ({ accountId, brokerOrderId }: { accountId: number; brokerOrderId: string }) => {
      setCancelingBrokerOrderId(brokerOrderId)
      return api.cancelBrokerAccountOrder(accountId, brokerOrderId)
    },
    onSuccess: (res, vars) => {
      invalidateAfterOrderChange(queryClient, vars.accountId)
      setConfirmAction(null)
      setConfirmError(null)
      setBanner({
        type: 'ok',
        text: `Broker order ${res.broker_order_id} canceled at brokerage.`,
      })
    },
    onError: (err) => {
      const msg = (err as Error).message || 'Failed to cancel live broker order.'
      setConfirmError(msg)
    },
    onSettled: () => setCancelingBrokerOrderId(null),
  })

  const allBindings = accountStrategiesQuery.data ?? []

  // Resolve active orders list without double-fetching in overview mode
  const activeOrdersSourceQuery = shouldRunFilteredOrdersQuery
    ? ordersQuery
    : allOrdersForOverviewQuery

  const orders = useMemo(() => {
    const raw = activeOrdersSourceQuery.data ?? []
    if (statusFilter === 'open') {
      return raw.filter((o) => isWorkingOrderStatus(o.status))
    }
    return raw
  }, [activeOrdersSourceQuery.data, statusFilter])

  const rawSignals = signalsQuery.data?.signals ?? []
  const accountRuns = scanRunsQuery.data ?? []

  // Per-account overview rows
  const accountOverviewRows = useMemo<AccountOverviewRow[]>(() => {
    const allOrders = allOrdersForOverviewQuery.data ?? []
    const allOpenGroups = allOpenTradeGroupsForOverviewQuery.data ?? []
    return accounts.map((acc) => {
      const accBindings = allBindings.filter((b) => b.broker_account_id === acc.id)
      const runningCount = accBindings.filter((b) => b.enabled).length
      const autoCount = accBindings.filter((b) => b.enabled && b.mode === 'auto').length
      const accOrders = allOrders.filter((o) => o.broker_account_id === acc.id)
      const accOpenGroups = allOpenGroups.filter(
        (tg) =>
          tg.broker_account_id === acc.id &&
          tg.status.toLowerCase() === 'open' &&
          tg.remaining_quantity > 0,
      )

      let filled = 0
      let open = 0
      let credit = 0
      for (const o of accOrders) {
        const s = o.status.trim().toLowerCase()
        if (s === 'filled') {
          filled++
        } else if (isWorkingOrderStatus(s)) {
          open++
        }
        credit += openingOrderCreditCollected(o)
      }

      let collateral = 0
      for (const tg of accOpenGroups) {
        collateral += Math.max(0, tg.collateral)
      }

      return {
        account: acc,
        strategyCount: accBindings.length,
        runningCount,
        autoCount,
        driftCount: driftCountByAccountId.get(acc.id) ?? 0,
        openPositions: accOpenGroups.length,
        totalOrders: accOrders.length,
        filledOrders: filled,
        openOrders: open,
        creditCollected: credit,
        collateralDeployed: collateral,
      }
    })
  }, [
    accounts,
    allBindings,
    allOrdersForOverviewQuery.data,
    allOpenTradeGroupsForOverviewQuery.data,
    driftCountByAccountId,
  ])

  // Strategies attached to the selected account
  const accountBindings = useMemo(() => {
    if (!selectedAccount) return []
    return allBindings.filter((b) => b.broker_account_id === selectedAccount.id)
  }, [allBindings, selectedAccount])

  const strategyById = useMemo(() => {
    return new Map((strategiesQuery.data ?? []).map((s) => [s.id, s]))
  }, [strategiesQuery.data])

  // Per-strategy stats scoped strictly to the selected account using uncapped SQL performance aggregation
  const accountStrategyStatsById = useMemo(() => {
    const map = new Map<number, AccountStrategyStats>()
    const ensure = (strategyId: number) => {
      let cur = map.get(strategyId)
      if (!cur) {
        cur = {
          openPositions: 0,
          filledOrders: 0,
          creditCollected: 0,
          realizedPL: 0,
          collateralDeployed: 0,
          estimatedROC: 0,
        }
        map.set(strategyId, cur)
      }
      return cur
    }

    for (const tg of accountAllTradeGroupsQuery.data ?? []) {
      if (tg.strategy_id == null) continue
      const stats = ensure(tg.strategy_id)
      stats.realizedPL += tg.realized_pl ?? 0
      if (tg.status.toLowerCase() === 'open' && tg.remaining_quantity > 0) {
        stats.openPositions += 1
      }
    }

    for (const perf of accountStrategyPerformanceQuery.data ?? []) {
      const stats = ensure(perf.strategy_id)
      stats.filledOrders = perf.filled_orders
      stats.creditCollected = perf.credit_collected
      stats.collateralDeployed = perf.collateral_deployed
      stats.estimatedROC = perf.estimated_roc
    }

    return map
  }, [accountAllTradeGroupsQuery.data, accountStrategyPerformanceQuery.data])

  const filteredScanRuns = useMemo(() => {
    if (selectedStrategyId === null) return accountRuns
    return accountRuns.filter((r) => r.strategy_id === selectedStrategyId)
  }, [accountRuns, selectedStrategyId])

  const { totalTradeGroupsCount, totalRealizedPL, totalCollateralDeployed } = useMemo(() => {
    const groups = accountAllTradeGroupsQuery.data ?? []
    let realized = 0
    let collateral = 0
    for (const tg of groups) {
      realized += tg.realized_pl ?? 0
      if (tg.status.toLowerCase() === 'open' && tg.remaining_quantity > 0) {
        collateral += Math.max(0, tg.collateral ?? 0)
      }
    }
    return {
      totalTradeGroupsCount: groups.length,
      totalRealizedPL: realized,
      totalCollateralDeployed: collateral,
    }
  }, [accountAllTradeGroupsQuery.data])

  const runById = useMemo(() => {
    const map = new Map<number, ScanRun>()
    for (const r of accountRuns) {
      map.set(r.id, r)
    }
    return map
  }, [accountRuns])

  const signalExecMap = useMemo(
    () =>
      buildSignalExecutionMap(
        rawSignals,
        accountAllOrdersQuery.data ?? [],
        accountAllTradeGroupsQuery.data ?? [],
      ),
    [rawSignals, accountAllOrdersQuery.data, accountAllTradeGroupsQuery.data],
  )

  const filteredAndSortedSignals = useMemo<Signal[]>(() => {
    let list = rawSignals
    if (onlyExecuted) {
      list = list.filter((sig) => {
        const link = signalExecMap.get(sig.id)
        return Boolean(link && (link.orders.length > 0 || link.tradeGroups.length > 0))
      })
    }
    if (signalSortBy === 'newest') return list
    if (signalSortBy === 'strategy') {
      return [...list].sort((a, b) => a.id - b.id)
    }
    return [...list].sort((a, b) => {
      if (signalSortBy === 'risk_adjusted') {
        return b.annual_return * (b.pop ?? 0) - a.annual_return * (a.pop ?? 0)
      }
      if (signalSortBy === 'pop') {
        const diff = (b.pop ?? 0) - (a.pop ?? 0)
        return Math.abs(diff) > 1e-9 ? diff : b.annual_return - a.annual_return
      }
      return b.annual_return - a.annual_return
    })
  }, [rawSignals, onlyExecuted, signalExecMap, signalSortBy])

  const selectedSignal = useMemo(
    () => filteredAndSortedSignals.find((s) => s.id === selectedSignalId) ?? null,
    [filteredAndSortedSignals, selectedSignalId],
  )

  const handleSelectAccountTab = (id: number) => {
    navigate(`/accounts/${id}`)
  }

  const activeDriftCount =
    reconciliationQuery.data?.drift_count ??
    (selectedAccount ? (driftCountByAccountId.get(selectedAccount.id) ?? 0) : 0)

  // Open trade groups count respecting selectedStrategyId
  const openGroupsCount = useMemo(
    () =>
      (accountAllTradeGroupsQuery.data ?? []).filter(
        (g) =>
          g.status.toLowerCase() === 'open' &&
          g.remaining_quantity > 0 &&
          (selectedStrategyId === null || g.strategy_id === selectedStrategyId),
      ).length,
    [accountAllTradeGroupsQuery.data, selectedStrategyId],
  )

  // Reconciliation "Mark Lot" handler
  const handleMarkReconciliationItem = (item: ReconciliationItem) => {
    const groupIds = item.trade_groups.map((ref) => ref.trade_group_id)
    const allGroups = accountAllTradeGroupsQuery.data ?? []
    const matchingOpenGroups = allGroups.filter(
      (tg) =>
        groupIds.includes(tg.id) && tg.status.toLowerCase() === 'open' && tg.remaining_quantity > 0,
    )

    // Switch to Strategy Positions sub-tab and ensure open/all lots are visible
    updateUrlParams(
      {
        workspace: null,
        pos_tab: null,
        group_status:
          groupStatusFilter !== 'open' && groupStatusFilter !== 'all' ? null : undefined,
        strategy:
          selectedStrategyId !== null &&
          matchingOpenGroups.some((g) => g.strategy_id !== selectedStrategyId)
            ? null
            : undefined,
      },
      false,
    )

    const targetGroupStatus =
      groupStatusFilter !== 'open' && groupStatusFilter !== 'all' ? 'open' : groupStatusFilter
    const targetHighlightScope = `${selectedAccountId ?? 'all'}:${targetGroupStatus}`

    if (matchingOpenGroups.length === 1) {
      markGroupMutation.reset()
      setMarkingGroup(matchingOpenGroups[0])
      setHighlightedGroupIds([matchingOpenGroups[0].id], targetHighlightScope)
    } else if (groupIds.length > 0) {
      setHighlightedGroupIds(groupIds, targetHighlightScope)
    }
  }

  const handleToggleBindingMode = (
    binding: AccountStrategy,
    nextMode: AccountStrategyMode,
    stratName: string,
  ) => {
    if (selectedAccount?.env === 'production' && nextMode === 'auto') {
      setConfirmError(null)
      setConfirmAction({
        kind: 'switch_live_auto',
        binding,
        stratName,
        accountName: selectedAccount.name,
      })
      return
    }
    updateBindingMutation.mutate({ binding, mode: nextMode })
  }

  const handleRequestCancelOrder = (order: TradeOrder) => {
    setConfirmError(null)
    setConfirmAction({
      kind: 'cancel_order',
      orderId: order.id,
      label: order.broker_order_id
        ? `#${order.broker_order_id} (${order.symbol})`
        : `Order #${order.id} (${order.symbol})`,
    })
  }

  const handleRequestCancelOrderById = (orderId: number) => {
    const found =
      (accountAllOrdersQuery.data ?? []).find((o) => o.id === orderId) ??
      orders.find((o) => o.id === orderId)
    setConfirmError(null)
    setConfirmAction({
      kind: 'cancel_order',
      orderId,
      label: found?.broker_order_id
        ? `#${found.broker_order_id} (${found.symbol})`
        : `Order #${orderId}`,
    })
  }

  const isConfirmPending =
    (confirmAction?.kind === 'detach_strategy' && detachStrategyMutation.isPending) ||
    (confirmAction?.kind === 'switch_live_auto' && updateBindingMutation.isPending) ||
    (confirmAction?.kind === 'delete_group' && deleteGroupMutation.isPending) ||
    (confirmAction?.kind === 'cancel_order' && cancelOrderMutation.isPending) ||
    (confirmAction?.kind === 'cancel_broker_order' && cancelBrokerOrderMutation.isPending)

  const handleConfirmAction = () => {
    if (!confirmAction) return
    setConfirmError(null)
    switch (confirmAction.kind) {
      case 'detach_strategy':
        detachStrategyMutation.mutate(confirmAction.binding)
        break
      case 'switch_live_auto':
        updateBindingMutation.mutate({ binding: confirmAction.binding, mode: 'auto' })
        break
      case 'delete_group':
        deleteGroupMutation.mutate(confirmAction.group.id)
        break
      case 'cancel_order':
        cancelOrderMutation.mutate(confirmAction.orderId)
        break
      case 'cancel_broker_order':
        cancelBrokerOrderMutation.mutate({
          accountId: confirmAction.accountId,
          brokerOrderId: confirmAction.brokerOrderId,
        })
        break
    }
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
          Accounts
        </h2>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={onOpenSettings}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
          >
            <Settings className="w-4 h-4 text-(--e-secondary)" />
            Manage
          </button>

          {accounts.length > 0 && (
            <button
              type="button"
              onClick={() => {
                setBanner(null)
                syncMutation.mutate(selectedAccountId)
              }}
              disabled={syncMutation.isPending}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              <RefreshCw className={`w-4 h-4 ${syncMutation.isPending ? 'animate-spin' : ''}`} />
              {selectedAccountId !== null ? 'Sync' : 'Sync All'}
            </button>
          )}
        </div>
      </div>

      {/* Live Market Clock & Runtime Status Strip */}
      <MarketStatusBar health={healthQuery.data} variant="strip" />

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

      {/* Loading / Error / Empty states for accounts */}
      {accountsQuery.isLoading ? (
        <StatePanel kind="loading" message="Loading broker accounts…" />
      ) : accountsQuery.isError ? (
        <StatePanel
          kind="error"
          title="Failed to load broker accounts"
          error={accountsQuery.error}
          onRetry={() => accountsQuery.refetch()}
        />
      ) : accounts.length === 0 ? (
        <StatePanel
          kind="empty"
          title="No accounts configured"
          message="Add a sandbox or live broker account in Settings to monitor positions, signals, and orders."
          action={
            <button type="button" onClick={onOpenSettings} className={BTN_PRIMARY_CLASS}>
              Add Account
            </button>
          }
        />
      ) : (
        <>
          {/* Account Switcher Tab Bar */}
          <nav
            aria-label="Broker accounts"
            className="border-b border-(--e-hairline) flex items-center gap-1 overflow-x-auto"
          >
            <Link
              to="/accounts"
              aria-current={selectedAccountId === null ? 'page' : undefined}
              className={`px-3.5 py-2.5 text-sm whitespace-nowrap border-b-2 transition-colors ${
                selectedAccountId === null
                  ? 'border-(--e-ink) text-(--e-ink) font-medium'
                  : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
              }`}
            >
              All Accounts
              <span className="ml-1.5 font-mono-num text-xs text-(--e-muted)">
                ({accounts.length})
              </span>
            </Link>

            {accounts.map((acc) => {
              const active = selectedAccountId === acc.id
              const drift = driftCountByAccountId.get(acc.id) ?? 0
              return (
                <Link
                  key={acc.id}
                  to={`/accounts/${acc.id}`}
                  aria-current={active ? 'page' : undefined}
                  className={`inline-flex items-center gap-2 px-3.5 py-2.5 text-sm whitespace-nowrap border-b-2 transition-colors ${
                    active
                      ? 'border-(--e-ink) text-(--e-ink) font-medium'
                      : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                  }`}
                >
                  <span
                    className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                      acc.env === 'production' ? 'bg-(--e-loss)' : 'bg-(--e-profit)'
                    }`}
                    title={acc.env === 'production' ? 'Live' : 'Sandbox'}
                  />
                  <span>{acc.name}</span>
                  <span
                    className={`font-mono-num text-xs uppercase ${
                      acc.env === 'production' ? 'text-(--e-loss)' : 'text-(--e-profit)'
                    }`}
                  >
                    {acc.env === 'production' ? 'Live' : 'Sandbox'}
                  </span>
                  {drift > 0 && (
                    <span
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)"
                      title={`${drift} reconciliation drift${drift === 1 ? '' : 's'}`}
                    >
                      {drift}
                    </span>
                  )}
                </Link>
              )
            })}
          </nav>

          {/* VIEW A: All Accounts Overview */}
          {selectedAccountId === null && (
            <AccountsOverview
              accounts={accounts}
              rows={accountOverviewRows}
              orders={orders}
              allOrders={allOrdersForOverviewQuery.data ?? orders}
              ordersLoading={activeOrdersSourceQuery.isLoading}
              ordersError={activeOrdersSourceQuery.isError}
              ordersErrorObj={activeOrdersSourceQuery.error}
              onRetryOrders={() => activeOrdersSourceQuery.refetch()}
              statusFilter={statusFilter}
              onStatusFilterChange={setStatusFilter}
              onSelectAccount={handleSelectAccountTab}
              onCancelOrder={handleRequestCancelOrder}
              cancelingOrderId={cancelingOrderId}
            />
          )}

          {/* VIEW B: Single Account Detail (Unified Live Monitoring Hub) */}
          {selectedAccount && (
            <AccountDetailView
              account={selectedAccount}
              selectedStrategyId={selectedStrategyId}
              onSelectStrategyId={setSelectedStrategyId}
              workspaceTab={workspaceTab}
              onWorkspaceTabChange={setWorkspaceTab}
              posSubTab={posSubTab}
              onPosSubTabChange={setPosSubTab}
              ordSubTab={ordSubTab}
              onOrdSubTabChange={setOrdSubTab}
              portfolio={portfolioQuery.data}
              portfolioLoading={portfolioQuery.isLoading}
              portfolioFetching={portfolioQuery.isFetching}
              portfolioError={portfolioQuery.isError}
              portfolioErrorObj={portfolioQuery.error}
              onRetryPortfolio={() => portfolioQuery.refetch()}
              accountBindings={accountBindings}
              accountStrategiesLoading={accountStrategiesQuery.isLoading}
              accountStrategiesError={accountStrategiesQuery.isError}
              accountStrategiesErrorObj={accountStrategiesQuery.error}
              onRetryAccountStrategies={() => accountStrategiesQuery.refetch()}
              strategyById={strategyById}
              accountStrategyStatsById={accountStrategyStatsById}
              mutatingBindingKey={mutatingBindingKey}
              detachingBindingKey={detachingBindingKey}
              onOpenAttachModal={() => setAttachModalOpen(true)}
              onToggleBindingMode={handleToggleBindingMode}
              onToggleBindingEnabled={(binding) =>
                updateBindingMutation.mutate({ binding, enabled: !binding.enabled })
              }
              onRequestDetachBinding={(binding, stratName) => {
                setConfirmError(null)
                setConfirmAction({
                  kind: 'detach_strategy',
                  binding,
                  stratName,
                  accountName: selectedAccount.name,
                })
              }}
              openGroupsCount={openGroupsCount}
              totalTradeGroupsCount={totalTradeGroupsCount}
              totalRealizedPL={totalRealizedPL}
              totalCollateralDeployed={totalCollateralDeployed}
              groupStatusFilter={groupStatusFilter}
              onGroupStatusFilterChange={setGroupStatusFilter}
              tradeGroups={tradeGroupsQuery.data ?? []}
              allOrders={accountAllOrdersQuery.data ?? orders}
              tradeGroupsLoading={tradeGroupsQuery.isLoading}
              tradeGroupsError={tradeGroupsQuery.isError}
              tradeGroupsErrorObj={tradeGroupsQuery.error}
              onRetryTradeGroups={() => tradeGroupsQuery.refetch()}
              highlightedGroupIds={highlightedGroupIds}
              onClearHighlight={() => setHighlightedGroupIds([])}
              deletingGroupId={deletingGroupId}
              onOpenCloseGroup={(tg) => {
                closeGroupMutation.reset()
                setClosingGroup(tg)
              }}
              onOpenMarkGroup={(tg) => {
                markGroupMutation.reset()
                setMarkingGroup(tg)
              }}
              onRequestDeleteGroup={(tg) => {
                setConfirmError(null)
                setConfirmAction({ kind: 'delete_group', group: tg })
              }}
              scanRuns={accountRuns}
              filteredScanRuns={filteredScanRuns}
              scanRunsLoading={scanRunsQuery.isLoading}
              scanRunsError={scanRunsQuery.isError}
              scanRunsErrorObj={scanRunsQuery.error}
              onRetryScanRuns={() => scanRunsQuery.refetch()}
              onInspectStrategyRuns={(strategyId) => {
                updateUrlParams({ strategy: String(strategyId), workspace: 'runs' }, false)
              }}
              onInspectRunSignals={(runId) => {
                updateUrlParams({ workspace: 'signals', run: String(runId), signal: null }, false)
              }}
              activeDriftCount={activeDriftCount}
              reconciliation={reconciliationQuery.data}
              reconciliationLoading={reconciliationQuery.isLoading}
              reconciliationError={reconciliationQuery.isError}
              reconciliationErrorObj={reconciliationQuery.error}
              onRetryReconciliation={() => reconciliationQuery.refetch()}
              onOpenClaimItem={(contractSymbol, deltaQty) => {
                claimPositionMutation.reset()
                setClaimingItem({ contractSymbol, deltaQty })
              }}
              onMarkReconciliationItem={handleMarkReconciliationItem}
              signalsLoaded={signalsQuery.data != null}
              filteredSignals={filteredAndSortedSignals}
              signalsLoading={signalsQuery.isLoading}
              signalsError={signalsQuery.isError}
              signalsErrorObj={signalsQuery.error}
              onRetrySignals={() => signalsQuery.refetch()}
              accountRuns={accountRuns}
              runById={runById}
              signalExecMap={signalExecMap}
              onlyExecuted={onlyExecuted}
              onOnlyExecutedChange={setOnlyExecuted}
              onlyAffordable={onlyAffordable}
              onOnlyAffordableChange={setOnlyAffordable}
              signalSortBy={signalSortBy}
              onSignalSortByChange={setSignalSortBy}
              selectedRunId={selectedRunId}
              onSelectedRunIdChange={setSelectedRunId}
              selectedSignalId={selectedSignalId}
              selectedSignal={selectedSignal}
              onSelectSignal={setSelectedSignalId}
              statusFilter={statusFilter}
              onStatusFilterChange={setStatusFilter}
              orders={orders}
              ordersLoading={ordersQuery.isLoading}
              ordersError={ordersQuery.isError}
              ordersErrorObj={ordersQuery.error}
              onRetryOrders={() => ordersQuery.refetch()}
              onRequestCancelOrder={handleRequestCancelOrder}
              onRequestCancelOrderById={handleRequestCancelOrderById}
              cancelingOrderId={cancelingOrderId}
              brokerOrders={brokerOrdersQuery.data}
              brokerOrdersLoading={brokerOrdersQuery.isLoading}
              brokerOrdersFetching={brokerOrdersQuery.isFetching}
              brokerOrdersError={
                brokerOrdersQuery.isError ? (brokerOrdersQuery.error as Error).message : null
              }
              onRefreshBrokerOrders={() => brokerOrdersQuery.refetch()}
              onRequestCancelBrokerOrder={(brokerOrderId) => {
                setConfirmError(null)
                setConfirmAction({
                  kind: 'cancel_broker_order',
                  accountId: selectedAccount.id,
                  brokerOrderId,
                })
              }}
              cancelingBrokerOrderId={cancelingBrokerOrderId}
              equitySnapshots={equitySnapshotsQuery.data?.snapshots ?? []}
              equityLoading={equitySnapshotsQuery.isLoading}
              equityError={equitySnapshotsQuery.isError}
              equityErrorObj={equitySnapshotsQuery.error}
              onRetryEquity={() => equitySnapshotsQuery.refetch()}
            />
          )}
        </>
      )}

      {/* Confirmation Modal for all destructive / high-risk actions */}
      {confirmAction && (
        <ConfirmModal
          title={
            confirmAction.kind === 'detach_strategy'
              ? 'Detach Strategy'
              : confirmAction.kind === 'switch_live_auto'
                ? 'Enable Auto Execution on Live Account'
                : confirmAction.kind === 'delete_group'
                  ? 'Delete Trade Group'
                  : confirmAction.kind === 'cancel_order'
                    ? 'Cancel Strategy Order'
                    : 'Cancel Live Broker Order'
          }
          description={
            confirmAction.kind === 'detach_strategy' ? (
              <>
                Detach <strong className="text-(--e-ink)">{confirmAction.stratName}</strong> from{' '}
                <strong className="text-(--e-ink)">{confirmAction.accountName}</strong>? Existing
                positions and order history remain intact, but scheduled scans and auto-trading for
                this binding will stop.
              </>
            ) : confirmAction.kind === 'switch_live_auto' ? (
              <>
                Switch <strong className="text-(--e-ink)">{confirmAction.stratName}</strong> on live
                production account{' '}
                <strong className="text-(--e-ink)">{confirmAction.accountName}</strong> from{' '}
                <span className="font-mono-num">Signal Only</span> to{' '}
                <span className="font-mono-num text-(--e-caution)">Auto</span> mode? Automated
                orders will be submitted directly to your brokerage using real capital.
              </>
            ) : confirmAction.kind === 'delete_group' ? (
              <>
                Delete trade group{' '}
                <strong className="font-mono-num text-(--e-ink)">
                  #{confirmAction.group.id} ({confirmAction.group.symbol})
                </strong>
                ? This removes the local ledger entry without placing a broker order.
              </>
            ) : confirmAction.kind === 'cancel_order' ? (
              <>
                Cancel working order{' '}
                <strong className="font-mono-num text-(--e-ink)">{confirmAction.label}</strong> at
                the brokerage?
              </>
            ) : (
              <>
                Cancel live broker order{' '}
                <strong className="font-mono-num text-(--e-ink)">
                  {confirmAction.brokerOrderId}
                </strong>{' '}
                directly at the brokerage?
              </>
            )
          }
          confirmLabel={
            confirmAction.kind === 'detach_strategy'
              ? 'Detach'
              : confirmAction.kind === 'switch_live_auto'
                ? 'Enable Auto Mode'
                : confirmAction.kind === 'delete_group'
                  ? 'Delete'
                  : 'Cancel Order'
          }
          tone={confirmAction.kind === 'switch_live_auto' ? 'caution' : 'danger'}
          isPending={isConfirmPending}
          error={confirmError}
          onConfirm={handleConfirmAction}
          onClose={() => {
            setConfirmAction(null)
            setConfirmError(null)
          }}
        />
      )}

      {closingGroup && selectedAccount && (
        <CloseTradeGroupModal
          group={closingGroup}
          isProduction={selectedAccount.env === 'production'}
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

      {claimingItem && selectedAccount && (
        <ClaimPositionModal
          contractSymbol={claimingItem.contractSymbol}
          deltaQty={claimingItem.deltaQty}
          strategies={strategiesQuery.data ?? []}
          isPending={claimPositionMutation.isPending}
          error={
            claimPositionMutation.isError ? (claimPositionMutation.error as Error).message : null
          }
          onClose={() => setClaimingItem(null)}
          onSubmit={(payload) =>
            claimPositionMutation.mutate({ accountId: selectedAccount.id, payload })
          }
        />
      )}

      {attachModalOpen && selectedAccount && (
        <AttachStrategyModal
          initialBrokerAccountId={selectedAccount.id}
          attachedStrategyIds={accountBindings.map((b) => b.strategy_id)}
          onClose={() => setAttachModalOpen(false)}
        />
      )}
    </div>
  )
}
