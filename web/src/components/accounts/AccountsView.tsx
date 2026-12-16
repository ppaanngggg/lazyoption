import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Loader2, Plus, RefreshCw, Settings, Trash2, XCircle } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  type AccountStrategy,
  type AccountStrategyMode,
  api,
  type BrokerAccount,
  type BrokerAccountOrder,
  type ClaimPositionPayload,
  type CloseTradeGroupPayload,
  type MarkTradeGroupPayload,
  type ScanRun,
  type Signal,
  type TradeGroup,
  type TradeOrder,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  getStrategyMeta,
  statusBadgeClass,
} from '../../lib/format'
import { formatTriggerSourceLabel } from '../../lib/glossary'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, parsePositiveInt } from '../../lib/routing'
import { SignalDetailPanel } from '../signals/SignalDetailPanel'
import {
  buildSignalExecutionMap,
  formatShortDateTime,
  formatSpecSchedule,
} from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { AccountEquityChart } from './AccountEquityChart'
import { AttachStrategyModal } from './AttachStrategyModal'
import { ClaimPositionModal, CloseTradeGroupModal, MarkTradeGroupModal } from './TradeGroupModals'

interface AccountsViewProps {
  onOpenSettings: () => void
}

const WORKSPACE_TABS = ['positions', 'signals', 'orders', 'equity'] as const
type WorkspaceTab = (typeof WORKSPACE_TABS)[number]

const POSITION_SUB_TABS = ['strategy', 'broker', 'reconciliation'] as const
type PositionSubTab = (typeof POSITION_SUB_TABS)[number]

const ORDER_SUB_TABS = ['strategy', 'broker'] as const
type OrderSubTab = (typeof ORDER_SUB_TABS)[number]

const ORDER_STATUS_OPTIONS = [
  { value: '', label: 'All Statuses' },
  { value: 'open', label: 'Open' },
  { value: 'filled', label: 'Filled' },
  { value: 'canceled', label: 'Canceled' },
  { value: 'rejected', label: 'Rejected' },
] as const

const ORDER_STATUS_VALUES = ['', 'open', 'filled', 'canceled', 'rejected'] as const
const GROUP_STATUS_VALUES = ['open', 'closed', 'expired', 'assigned', 'all'] as const
const SIGNAL_SORT_OPTIONS = ['newest', 'strategy', 'risk_adjusted', 'pop', 'annual_return'] as const
type SignalSortBy = (typeof SIGNAL_SORT_OPTIONS)[number]

const OCC_OPTION_RE = /^[A-Z]{1,6}\d{6}[CP]\d{8}$/

const WORKING_ORDER_STATUSES = new Set([
  'open',
  'partially_filled',
  'pending',
  'pending_new',
  'pending_cancel',
  'submitting',
  'accepted',
  'new',
  'held',
])

const DEBIT_STRUCTURES = new Set(['long_call', 'long_put', 'bull_call_spread', 'bear_put_spread'])

function isOptionSymbol(symbol: string): boolean {
  return OCC_OPTION_RE.test(symbol.trim().toUpperCase())
}

function isWorkingOrderStatus(status: string): boolean {
  return WORKING_ORDER_STATUSES.has(status.trim().toLowerCase())
}

function isCancelableStatus(status: string): boolean {
  const s = status.trim().toLowerCase()
  return (
    s === 'open' ||
    s === 'new' ||
    s === 'accepted' ||
    s === 'pending' ||
    s === 'pending_new' ||
    s === 'partially_filled' ||
    s === 'held'
  )
}

function isOpeningCreditOrder(ord: TradeOrder): boolean {
  if ((ord.order_intent || 'open').trim().toLowerCase() === 'close') {
    return false
  }
  const ot = (ord.order_type || '').trim().toLowerCase()
  if (ot === 'debit') return false
  if (ot === 'credit') return true
  if (DEBIT_STRUCTURES.has((ord.structure || '').trim().toLowerCase())) {
    return false
  }
  if (ord.legs && ord.legs.length === 1) {
    const act = (ord.legs[0].action || '').trim().toLowerCase()
    return act === 'sell' || act === 'sell_to_open'
  }
  if (ord.legs && ord.legs.length > 1) {
    let netMid = 0
    for (const leg of ord.legs) {
      const sign = (leg.action || '').trim().toLowerCase().startsWith('sell') ? 1 : -1
      const mid = leg.mid > 0 ? leg.mid : (leg.bid + leg.ask) / 2
      netMid += sign * mid * Math.max(1, leg.quantity || 1)
    }
    if (Math.abs(netMid) > 1e-9) {
      return netMid > 0
    }
  }
  return true
}

function openingOrderCreditCollected(ord: TradeOrder): number {
  if (!isOpeningCreditOrder(ord)) return 0
  const status = ord.status.trim().toLowerCase()
  const filledQty =
    (ord.filled_quantity ?? 0) > 0
      ? (ord.filled_quantity as number)
      : status === 'filled'
        ? ord.quantity
        : 0
  if (filledQty <= 0) return 0
  const ot = (ord.order_type || '').trim().toLowerCase()
  const price = ord.avg_fill_price > 0 ? ord.avg_fill_price : ot !== 'market' ? ord.limit_price : 0
  if (price <= 0) return 0
  return price * 100 * filledQty
}

function inferOrderCashflowTag(ord: TradeOrder): 'CR' | 'DB' {
  const ot = (ord.order_type || '').trim().toLowerCase()
  if (ot === 'debit') return 'DB'
  if (ot === 'credit') return 'CR'
  if (ord.legs && ord.legs.length === 1) {
    const act = (ord.legs[0].action || '').trim().toLowerCase()
    return act.startsWith('buy') ? 'DB' : 'CR'
  }
  const isDebitStruct = DEBIT_STRUCTURES.has((ord.structure || '').trim().toLowerCase())
  if ((ord.order_intent || 'open').trim().toLowerCase() === 'close') {
    return isDebitStruct ? 'CR' : 'DB'
  }
  return isDebitStruct ? 'DB' : 'CR'
}

function formatFetchedTime(iso: string): string {
  if (!iso) return ''
  const dt = new Date(iso)
  if (Number.isNaN(dt.getTime())) return ''
  return dt.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function calcDTE(expiration: string): string {
  if (!expiration) return '—'
  const expMs = Date.parse(`${expiration}T16:00:00Z`)
  if (Number.isNaN(expMs)) return '—'
  const diffDays = Math.ceil((expMs - Date.now()) / (1000 * 60 * 60 * 24))
  return `${diffDays}d`
}

function reconciliationBadgeClass(status: string): string {
  switch (status) {
    case 'matched':
      return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
    case 'local_excess':
    case 'broker_excess':
      return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
    default:
      return 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
  }
}

function formatRunLabel(run: ScanRun): string {
  const time = formatShortDateTime(run.started_at)
  const strat = run.strategy_name ? `${run.strategy_name} · ` : ''
  const mode = run.mode ? run.mode.toUpperCase() : 'SCAN'
  return `#${run.id} · ${strat}${time} · ${mode}`
}

function formatSignedCurrency(val: number): string {
  const normalized = Object.is(val, -0) || Math.abs(val) < 1e-9 ? 0 : val
  const sign = normalized > 0 ? '+' : ''
  return `${sign}${formatCurrency(normalized)}`
}

function formatSignedPct(decimalRatio: number): string {
  const rawPct = decimalRatio * 100
  const pct = Object.is(rawPct, -0) || Math.abs(rawPct) < 1e-9 ? 0 : rawPct
  const sign = pct >= 0 ? '+' : ''
  return `${sign}${pct.toFixed(2)}%`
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
  const [cancelingOrderId, setCancelingOrderId] = useState<number | null>(null)
  const [cancelingBrokerOrderId, setCancelingBrokerOrderId] = useState<string | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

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
    if (accountsQuery.isLoading || selectedAccountId === null) return
    if (!accounts.some((a) => a.id === selectedAccountId)) {
      navigate('/accounts', { replace: true })
    }
  }, [accountIdParam, accountsQuery.isLoading, accounts, selectedAccountId, navigate])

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

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(selectedAccountId, selectedStrategyId, backendStatusFilter ?? ''),
    queryFn: () =>
      api.getOrders({
        broker_account_id: selectedAccountId,
        strategy_id: selectedStrategyId,
        status: backendStatusFilter,
      }),
  })

  // Unfiltered account orders for linking signals <-> execution and per-account strategy stats
  const accountAllOrdersQuery = useQuery({
    queryKey: queryKeys.orders(selectedAccountId, null, ''),
    queryFn: () => api.getOrders({ broker_account_id: selectedAccountId }),
    enabled: selectedAccountId !== null,
  })

  const allOrdersForOverviewQuery = useQuery({
    queryKey: queryKeys.orders(null, null, ''),
    queryFn: () => api.getOrders({}),
    enabled: selectedAccountId === null,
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

  const reconciliationQuery = useQuery({
    queryKey: queryKeys.accountReconciliation(selectedAccountId ?? 0),
    queryFn: () => api.getAccountReconciliation(selectedAccountId as number),
    enabled: selectedAccountId !== null,
    staleTime: 45_000,
    retry: false,
  })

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
    enabled: selectedAccountId !== null,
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
          queryClient.refetchQueries({ queryKey: queryKeys.accountReconciliation(accountId) }),
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrders(accountId) }),
        ])
      }
      return synced
    },
    onSuccess: (_data, accountId) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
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
    }) =>
      api.upsertAccountStrategy(binding.broker_account_id, binding.strategy_id, {
        mode: mode ?? binding.mode,
        enabled: enabled ?? binding.enabled,
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to update strategy.' })
    },
  })

  const detachStrategyMutation = useMutation({
    mutationFn: (binding: AccountStrategy) =>
      api.deleteAccountStrategy(binding.broker_account_id, binding.strategy_id),
    onSuccess: (_data, binding) => {
      if (selectedStrategyId === binding.strategy_id) {
        setSelectedStrategyId(null)
      }
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to detach strategy.' })
    },
  })

  const closeGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: CloseTradeGroupPayload }) =>
      api.closeTradeGroup(id, payload),
    onSuccess: (ord) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountPortfolio(selectedAccountId),
        })
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountReconciliation(selectedAccountId),
        })
        queryClient.invalidateQueries({
          queryKey: queryKeys.brokerAccountOrders(selectedAccountId),
        })
      }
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
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountReconciliation(selectedAccountId),
        })
      }
      setMarkingGroup(null)
      setBanner({
        type: 'ok',
        text: `Trade group #${updated.id} (${updated.symbol}) marked ${updated.status}.`,
      })
    },
  })

  const deleteGroupMutation = useMutation({
    mutationFn: (id: number) => api.deleteTradeGroup(id),
    onSuccess: (_data, id) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountReconciliation(selectedAccountId),
        })
      }
      setBanner({
        type: 'ok',
        text: `Trade group #${id} deleted.`,
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to delete trade group.' })
    },
  })

  const claimPositionMutation = useMutation({
    mutationFn: ({ accountId, payload }: { accountId: number; payload: ClaimPositionPayload }) =>
      api.claimBrokerPosition(accountId, payload),
    onSuccess: (created) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountReconciliation(selectedAccountId),
        })
      }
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
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.brokerAccountOrders(selectedAccountId),
        })
      }
      setBanner({
        type: 'ok',
        text: `Order #${ord.broker_order_id} canceled.`,
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to cancel order.' })
    },
    onSettled: () => setCancelingOrderId(null),
  })

  const cancelBrokerOrderMutation = useMutation({
    mutationFn: ({ accountId, brokerOrderId }: { accountId: number; brokerOrderId: string }) => {
      setCancelingBrokerOrderId(brokerOrderId)
      return api.cancelBrokerAccountOrder(accountId, brokerOrderId)
    },
    onSuccess: (res, vars) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrders(vars.accountId) })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      setBanner({
        type: 'ok',
        text: `Broker order ${res.broker_order_id} canceled at brokerage.`,
      })
    },
    onError: (err) => {
      setBanner({
        type: 'err',
        text: (err as Error).message || 'Failed to cancel live broker order.',
      })
    },
    onSettled: () => setCancelingBrokerOrderId(null),
  })

  const allBindings = accountStrategiesQuery.data ?? []
  const orders = useMemo(() => {
    const raw = ordersQuery.data ?? []
    if (statusFilter === 'open') {
      return raw.filter((o) => isWorkingOrderStatus(o.status))
    }
    return raw
  }, [ordersQuery.data, statusFilter])
  const rawSignals = signalsQuery.data?.signals ?? []
  const accountRuns = scanRunsQuery.data ?? []

  // Per-account overview rows
  const accountOverviewRows = useMemo(() => {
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

  // Per-strategy stats scoped strictly to the selected account's tradeGroups and orders
  const accountStrategyStatsById = useMemo(() => {
    const map = new Map<
      number,
      { openPositions: number; filledOrders: number; creditCollected: number }
    >()
    const ensure = (strategyId: number) => {
      let cur = map.get(strategyId)
      if (!cur) {
        cur = { openPositions: 0, filledOrders: 0, creditCollected: 0 }
        map.set(strategyId, cur)
      }
      return cur
    }

    for (const tg of accountAllTradeGroupsQuery.data ?? []) {
      if (tg.strategy_id == null) continue
      if (tg.status.toLowerCase() === 'open' && tg.remaining_quantity > 0) {
        ensure(tg.strategy_id).openPositions += 1
      }
    }

    for (const ord of accountAllOrdersQuery.data ?? []) {
      if (ord.strategy_id == null) continue
      const stats = ensure(ord.strategy_id)
      if (ord.status.trim().toLowerCase() === 'filled' || (ord.filled_quantity ?? 0) > 0) {
        stats.filledOrders += 1
      }
      stats.creditCollected += openingOrderCreditCollected(ord)
    }

    return map
  }, [accountAllTradeGroupsQuery.data, accountAllOrdersQuery.data])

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

  const openGroupsCount = useMemo(
    () => (accountAllTradeGroupsQuery.data ?? []).filter((g) => g.status === 'open').length,
    [accountAllTradeGroupsQuery.data],
  )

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

      {/* Empty State when no accounts configured */}
      {!accountsQuery.isLoading && accounts.length === 0 ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center space-y-3">
          <p className="font-serif-editorial text-lg text-(--e-ink)">No accounts configured</p>
          <div>
            <button
              type="button"
              onClick={onOpenSettings}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
            >
              Add Account
            </button>
          </div>
        </div>
      ) : (
        <>
          {/* Account Switcher Tab Bar */}
          {accounts.length > 0 && (
            <div className="border-b border-(--e-hairline) flex items-center gap-1 overflow-x-auto">
              <Link
                to="/accounts"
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
            </div>
          )}

          {/* VIEW A: All Accounts Overview */}
          {selectedAccountId === null && (
            <div className="space-y-6">
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-2">
                  <div>
                    <h3 className="font-serif-editorial text-lg text-(--e-ink)">
                      Accounts Overview
                    </h3>
                    <p className="text-sm text-(--e-muted) mt-0.5">
                      Select an account to monitor live balances, positions, signals, orders, and
                      attached strategies.
                    </p>
                  </div>
                </div>

                <div className="overflow-x-auto">
                  <table className="w-full text-sm text-left border-collapse">
                    <thead>
                      <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                        <th className="pl-4 pr-3 py-2.5 font-medium">Account</th>
                        <th className="px-3 py-2.5 font-medium">Provider / Env</th>
                        <th className="px-3 py-2.5 font-medium">Account ID</th>
                        <th className="px-3 py-2.5 font-medium text-right">Strategies</th>
                        <th className="px-3 py-2.5 font-medium text-right">
                          Filled / Open / Total
                        </th>
                        <th className="px-3 py-2.5 font-medium text-right">Credit Collected</th>
                        <th className="pl-3 pr-4 py-2.5 font-medium text-right">
                          <span className="inline-flex items-center gap-1">
                            Collateral <InfoTip term="collateral" />
                          </span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {accountOverviewRows.map((row) => (
                        <tr
                          key={row.account.id}
                          onClick={() => handleSelectAccountTab(row.account.id)}
                          className="cursor-pointer border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                        >
                          <td className="pl-4 pr-3 py-2.5 font-medium text-(--e-ink) whitespace-nowrap">
                            <div className="inline-flex items-center gap-2">
                              <span>{row.account.name}</span>
                              {row.driftCount > 0 && (
                                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                                  <AlertTriangle className="w-3 h-3" />
                                  {row.driftCount} Drift
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-3 py-2.5 whitespace-nowrap">
                            <span
                              className={`inline-flex px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                                row.account.env === 'production'
                                  ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
                                  : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              }`}
                            >
                              {row.account.provider} ·{' '}
                              {row.account.env === 'production' ? 'Live' : 'Sandbox'}
                            </span>
                          </td>
                          <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                            {row.account.account_id}
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                            {row.strategyCount}
                            {row.runningCount > 0 && (
                              <span className="text-(--e-profit) ml-1">
                                ({row.runningCount} running
                                {row.autoCount > 0 ? `, ${row.autoCount} auto` : ''})
                              </span>
                            )}
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                            <span className="text-(--e-profit)">{row.filledOrders}</span>
                            <span className="text-(--e-muted)"> / </span>
                            <span className="text-(--e-caution)">{row.openOrders}</span>
                            <span className="text-(--e-muted)"> / {row.totalOrders}</span>
                          </td>
                          <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit) whitespace-nowrap">
                            {formatCurrency(row.creditCollected)}
                          </td>
                          <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                            {formatCurrency(row.collateralDeployed, 0)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>

              {/* Global Order History */}
              <OrderHistorySection
                orders={orders}
                isLoading={ordersQuery.isLoading}
                showAccountColumn
                accounts={accounts}
                statusFilter={statusFilter}
                onStatusFilterChange={setStatusFilter}
                onJumpToAccount={handleSelectAccountTab}
                onCancelOrder={(id) => cancelOrderMutation.mutate(id)}
                isCanceling={cancelOrderMutation.isPending}
              />
            </div>
          )}

          {/* VIEW B: Single Account Detail (Unified Live Monitoring Hub) */}
          {selectedAccount && (
            <div className="space-y-6">
              {/* Account Identity Strip */}
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-4 py-3 text-sm">
                <div className="flex items-center gap-2.5 flex-wrap">
                  <span className="font-medium text-(--e-ink)">{selectedAccount.name}</span>
                  <span
                    className={`inline-flex px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                      selectedAccount.env === 'production'
                        ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
                        : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                    }`}
                  >
                    {selectedAccount.provider} ·{' '}
                    {selectedAccount.env === 'production' ? 'Live' : 'Sandbox'}
                  </span>
                  <span className="font-mono-num text-xs text-(--e-muted)">
                    ID: {selectedAccount.account_id}
                  </span>
                </div>

                <div className="font-mono-num text-xs text-(--e-muted)">
                  {portfolioQuery.isFetching ? (
                    <span className="inline-flex items-center gap-1.5">
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      Fetching live portfolio...
                    </span>
                  ) : portfolioQuery.data?.fetched_at ? (
                    <span>Updated {formatFetchedTime(portfolioQuery.data.fetched_at)}</span>
                  ) : null}
                </div>
              </div>

              {/* Prominent Drift Alert Banner */}
              {activeDriftCount > 0 && (
                <div className="rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-caution-fill) px-4 py-3 text-sm text-(--e-caution) flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <AlertTriangle className="w-4 h-4 shrink-0" />
                    <span>
                      <strong className="font-semibold">
                        Reconciliation Drift Detected ({activeDriftCount}{' '}
                        {activeDriftCount === 1 ? 'contract' : 'contracts'}):
                      </strong>{' '}
                      Local strategy positions do not match live broker holdings. Automated close
                      orders for mismatched contracts are paused until resolved.
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => setPosSubTab('reconciliation')}
                    className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-surface) text-(--e-ink) hover:border-(--e-hairline-strong) text-xs font-medium whitespace-nowrap transition-colors"
                  >
                    Inspect Reconciliation
                  </button>
                </div>
              )}

              {/* Portfolio Fetch Error Banner (non-blocking) */}
              {portfolioQuery.isError && (
                <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-4 py-2.5 text-sm text-(--e-loss) flex items-center justify-between gap-3">
                  <span>
                    Unable to load live balances/positions:{' '}
                    {(portfolioQuery.error as Error).message || 'Broker request failed.'}
                  </span>
                  <button
                    type="button"
                    onClick={() => portfolioQuery.refetch()}
                    className="px-3 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-(--e-loss) hover:bg-(--e-surface) transition-colors shrink-0"
                  >
                    Retry
                  </button>
                </div>
              )}

              {/* 1. Live Balance KPIs */}
              <div className="grid grid-cols-2 lg:grid-cols-4 border border-(--e-hairline) rounded-(--r-md) bg-(--e-surface)">
                <div className="p-4 border-(--e-hairline)">
                  <p className="text-xs font-medium text-(--e-muted)">Total Equity</p>
                  <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
                    {portfolioQuery.data
                      ? formatCurrency(portfolioQuery.data.balance.total_equity)
                      : '—'}
                  </p>
                  <p className="text-xs text-(--e-secondary) mt-0.5">Live account equity</p>
                </div>

                <div className="p-4 border-l border-(--e-hairline)">
                  <p className="inline-flex items-center gap-1 text-xs font-medium text-(--e-muted)">
                    Option Buying Power <InfoTip term="option_bp" />
                  </p>
                  <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
                    {portfolioQuery.data
                      ? formatCurrency(portfolioQuery.data.balance.option_buying_power)
                      : '—'}
                  </p>
                  <p className="text-xs text-(--e-secondary) mt-0.5">Available for collateral</p>
                </div>

                <div className="p-4 border-t lg:border-t-0 lg:border-l border-(--e-hairline)">
                  <p className="text-xs font-medium text-(--e-muted)">Total Cash</p>
                  <p className="font-mono-num text-2xl font-semibold mt-1 text-(--e-ink)">
                    {portfolioQuery.data
                      ? formatCurrency(portfolioQuery.data.balance.total_cash)
                      : '—'}
                  </p>
                  <p className="text-xs text-(--e-secondary) mt-0.5">Settled &amp; cash balance</p>
                </div>

                <div className="p-4 border-t lg:border-t-0 border-l border-(--e-hairline)">
                  <p className="inline-flex items-center gap-1 text-xs font-medium text-(--e-muted)">
                    Unrealized P&amp;L <InfoTip term="unrealized_pl" />
                  </p>
                  <p
                    className={`font-mono-num text-2xl font-semibold mt-1 ${
                      !portfolioQuery.data
                        ? 'text-(--e-ink)'
                        : portfolioQuery.data.balance.unrealized_pl >= 0
                          ? 'text-(--e-profit)'
                          : 'text-(--e-loss)'
                    }`}
                  >
                    {portfolioQuery.data
                      ? formatSignedCurrency(portfolioQuery.data.balance.unrealized_pl)
                      : '—'}
                  </p>
                  <p className="text-xs text-(--e-secondary) mt-0.5 font-mono-num">
                    {portfolioQuery.data
                      ? `Mkt Val: ${formatCurrency(portfolioQuery.data.balance.market_value, 0)}`
                      : 'Open positions P&L'}
                  </p>
                </div>
              </div>

              {/* 2. Attached Strategies Section */}
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <h3 className="font-serif-editorial text-lg text-(--e-ink) inline-flex items-center gap-1.5">
                      Attached Strategies <InfoTip term="account_strategy" />
                    </h3>
                    <p className="text-sm text-(--e-muted) mt-0.5">
                      Strategies running on {selectedAccount.name}. Click a row to filter positions,
                      signals, and orders below.
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    {selectedStrategyId !== null && (
                      <button
                        type="button"
                        onClick={() => setSelectedStrategyId(null)}
                        className="text-sm text-(--e-secondary) hover:text-(--e-ink) underline"
                      >
                        Show All Strategies
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => setAttachModalOpen(true)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
                    >
                      <Plus className="w-3.5 h-3.5" />
                      Attach Strategy
                    </button>
                  </div>
                </div>

                {accountStrategiesQuery.isLoading ? (
                  <div className="p-6 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                    <Loader2 className="w-4 h-4 animate-spin" />
                    Loading attached strategies...
                  </div>
                ) : accountBindings.length === 0 ? (
                  <div className="p-6 text-center text-sm text-(--e-muted)">
                    No strategies attached to this account yet. Click{' '}
                    <span className="text-(--e-ink) font-medium">Attach Strategy</span> to start
                    scanning or auto-trading.
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm text-left border-collapse">
                      <thead>
                        <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                          <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                          <th className="px-3 py-2.5 font-medium">Structure</th>
                          <th className="px-3 py-2.5 font-medium">Schedule</th>
                          <th className="px-3 py-2.5 font-medium">
                            <span className="inline-flex items-center gap-1">
                              Mode <InfoTip term="execution_mode" />
                            </span>
                          </th>
                          <th className="px-3 py-2.5 font-medium">Status</th>
                          <th className="px-3 py-2.5 font-medium text-right">Open</th>
                          <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                          <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                          <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {accountBindings.map((binding) => {
                          const active = selectedStrategyId === binding.strategy_id
                          const strat = strategyById.get(binding.strategy_id)
                          const stats = accountStrategyStatsById.get(binding.strategy_id)
                          const structKey =
                            binding.strategy_structure ?? strat?.structure ?? 'custom'
                          const structLabel = getStrategyMeta(structKey).shortLabel
                          const stratName =
                            binding.strategy_name ||
                            strat?.name ||
                            `Strategy #${binding.strategy_id}`
                          const nextMode: AccountStrategyMode =
                            binding.mode === 'auto' ? 'signal_only' : 'auto'

                          return (
                            <tr
                              key={`${binding.broker_account_id}-${binding.strategy_id}`}
                              onClick={() =>
                                setSelectedStrategyId(active ? null : binding.strategy_id)
                              }
                              className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) transition-colors ${
                                active
                                  ? 'bg-(--e-row-active) shadow-[inset_2px_0_0_var(--e-ink)]'
                                  : 'hover:bg-(--e-row-active)'
                              }`}
                            >
                              <td className="pl-4 pr-3 py-2.5 font-medium text-(--e-ink) whitespace-nowrap">
                                <Link
                                  to={`/strategies/${binding.strategy_id}`}
                                  onClick={(e) => e.stopPropagation()}
                                  className="hover:underline"
                                >
                                  {stratName}
                                </Link>
                              </td>
                              <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                                {structLabel}
                              </td>
                              <td className="px-3 py-2.5 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                                {strat ? formatSpecSchedule(strat.spec) : '—'}
                              </td>
                              <td className="px-3 py-2.5 whitespace-nowrap">
                                <button
                                  type="button"
                                  disabled={updateBindingMutation.isPending}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    updateBindingMutation.mutate({ binding, mode: nextMode })
                                  }}
                                  title={`Switch to ${nextMode === 'auto' ? 'Auto' : 'Signal Only'} mode`}
                                  className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border transition-colors disabled:opacity-50 ${
                                    binding.mode === 'auto'
                                      ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                      : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary) hover:text-(--e-ink)'
                                  }`}
                                >
                                  {binding.mode === 'auto' ? 'Auto' : 'Signal Only'}
                                </button>
                              </td>
                              <td className="px-3 py-2.5 whitespace-nowrap">
                                <button
                                  type="button"
                                  disabled={updateBindingMutation.isPending}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    updateBindingMutation.mutate({
                                      binding,
                                      enabled: !binding.enabled,
                                    })
                                  }}
                                  className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors disabled:opacity-50 ${
                                    binding.enabled
                                      ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                                      : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                                  }`}
                                >
                                  {binding.enabled ? 'Running' : 'Paused'}
                                </button>
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                                {stats?.openPositions ?? 0}
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                                {stats?.filledOrders ?? 0}
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                                {formatCurrency(stats?.creditCollected ?? 0)}
                              </td>
                              <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                                <button
                                  type="button"
                                  disabled={detachStrategyMutation.isPending}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    if (
                                      window.confirm(
                                        `Detach "${stratName}" from ${selectedAccount.name}?`,
                                      )
                                    ) {
                                      detachStrategyMutation.mutate(binding)
                                    }
                                  }}
                                  className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                                  title="Detach strategy"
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

              {/* 3. Main 4-Tab Workspace: Positions | Signals | Orders | Equity */}
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                {/* Workspace Primary Tab Bar */}
                <div className="px-4 pt-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-6 overflow-x-auto whitespace-nowrap">
                    <button
                      type="button"
                      onClick={() => setWorkspaceTab('positions')}
                      className={`pb-2.5 text-sm font-medium border-b-2 transition-colors inline-flex items-center gap-1.5 ${
                        workspaceTab === 'positions'
                          ? 'border-(--e-ink) text-(--e-ink)'
                          : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
                      }`}
                    >
                      <span>Positions</span>
                      <span className="font-mono-num text-xs text-(--e-muted)">
                        ({openGroupsCount})
                      </span>
                      {activeDriftCount > 0 && (
                        <span className="w-1.5 h-1.5 rounded-full bg-(--e-caution)" />
                      )}
                    </button>

                    <button
                      type="button"
                      onClick={() => setWorkspaceTab('signals')}
                      className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                        workspaceTab === 'signals'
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
                      onClick={() => setWorkspaceTab('orders')}
                      className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                        workspaceTab === 'orders'
                          ? 'border-(--e-ink) text-(--e-ink)'
                          : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
                      }`}
                    >
                      Orders{' '}
                      <span className="font-mono-num text-xs text-(--e-muted) ml-1">
                        ({orders.length})
                      </span>
                    </button>

                    <button
                      type="button"
                      onClick={() => setWorkspaceTab('equity')}
                      className={`pb-2.5 text-sm font-medium border-b-2 transition-colors ${
                        workspaceTab === 'equity'
                          ? 'border-(--e-ink) text-(--e-ink)'
                          : 'border-transparent text-(--e-muted) hover:text-(--e-secondary)'
                      }`}
                    >
                      Equity
                    </button>
                  </div>

                  {/* Contextual Controls per Primary Tab */}
                  {workspaceTab === 'signals' && (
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
                        value={signalSortBy}
                        onChange={(e) => setSignalSortBy(e.target.value as SignalSortBy)}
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
                        {accountRuns.map((run) => (
                          <option key={run.id} value={String(run.id)}>
                            {formatRunLabel(run)}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                </div>

                {/* WORKSPACE TAB 1: POSITIONS */}
                {workspaceTab === 'positions' && (
                  <>
                    {/* Positions Sub-Tab Strip */}
                    <div className="px-4 py-2.5 border-b border-(--e-hairline) bg-(--e-canvas)/40 flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-center gap-1.5 overflow-x-auto">
                        <button
                          type="button"
                          onClick={() => setPosSubTab('strategy')}
                          className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
                            posSubTab === 'strategy'
                              ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                              : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                          }`}
                        >
                          Strategy Positions
                          <span className="ml-1.5 font-mono-num">
                            ({(tradeGroupsQuery.data ?? []).length})
                          </span>
                        </button>

                        <button
                          type="button"
                          onClick={() => setPosSubTab('broker')}
                          className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
                            posSubTab === 'broker'
                              ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                              : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                          }`}
                        >
                          Broker Positions (Live)
                          <span className="ml-1.5 font-mono-num">
                            ({portfolioQuery.data?.positions.length ?? 0})
                          </span>
                        </button>

                        <button
                          type="button"
                          onClick={() => setPosSubTab('reconciliation')}
                          className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors whitespace-nowrap ${
                            posSubTab === 'reconciliation'
                              ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                              : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                          }`}
                        >
                          <span>Reconciliation</span>
                          {reconciliationQuery.data &&
                            (reconciliationQuery.data.drift_count === 0 ? (
                              <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                                Synced
                              </span>
                            ) : (
                              <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                                {reconciliationQuery.data.drift_count} Drift
                              </span>
                            ))}
                        </button>
                      </div>

                      {posSubTab === 'strategy' && (
                        <select
                          value={groupStatusFilter}
                          onChange={(e) => setGroupStatusFilter(e.target.value)}
                          aria-label="Filter trade groups by status"
                          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                        >
                          <option value="open">Open Lots</option>
                          <option value="closed">Closed</option>
                          <option value="expired">Expired</option>
                          <option value="assigned">Assigned</option>
                          <option value="all">All Lots</option>
                        </select>
                      )}
                    </div>

                    {/* Sub-Tab 1a: Strategy Positions */}
                    {posSubTab === 'strategy' &&
                      (tradeGroupsQuery.isLoading ? (
                        <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                          <Loader2 className="w-4 h-4 animate-spin" />
                          Loading strategy positions...
                        </div>
                      ) : (tradeGroupsQuery.data ?? []).length === 0 ? (
                        <div className="p-8 text-center text-sm text-(--e-muted)">
                          No {groupStatusFilter === 'all' ? '' : `${groupStatusFilter} `}strategy
                          positions in this account. Filled opening orders automatically create
                          tracked lots here.
                        </div>
                      ) : (
                        <div className="overflow-x-auto">
                          <table className="w-full text-sm text-left border-collapse">
                            <thead>
                              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                                <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                                <th className="px-3 py-2.5 font-medium">Structure</th>
                                <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
                                <th className="px-3 py-2.5 font-medium">
                                  <span className="inline-flex items-center gap-1">
                                    Exp / DTE <InfoTip term="dte" />
                                  </span>
                                </th>
                                <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                                <th className="px-3 py-2.5 font-medium text-right">Entry</th>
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
                                <th className="px-3 py-2.5 font-medium">Status</th>
                                <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                              </tr>
                            </thead>
                            <tbody>
                              {(tradeGroupsQuery.data ?? []).map((tg) => {
                                const meta = getStrategyMeta(tg.structure)
                                const isOpen = tg.status.toLowerCase() === 'open'
                                return (
                                  <tr
                                    key={tg.id}
                                    className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                                  >
                                    <td className="pl-4 pr-3 py-2.5 text-(--e-ink) font-medium whitespace-nowrap">
                                      <span>{tg.strategy_name || 'Manual'}</span>
                                      {tg.source === 'claimed' && (
                                        <span className="ml-1.5 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-normal text-(--e-muted)">
                                          Claimed
                                        </span>
                                      )}
                                    </td>
                                    <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                                      {meta.shortLabel}
                                    </td>
                                    <td className="px-3 py-2.5 whitespace-nowrap">
                                      <span className="font-semibold text-(--e-ink)">
                                        {tg.symbol}
                                      </span>{' '}
                                      <span className="font-mono-num text-(--e-muted)">
                                        {formatLegsSummary(tg.legs)}
                                      </span>
                                    </td>
                                    <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {tg.expiration || '—'}
                                      {tg.expiration && (
                                        <span className="text-(--e-muted) ml-1.5">
                                          ({calcDTE(tg.expiration)})
                                        </span>
                                      )}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                                      {tg.remaining_quantity} / {tg.open_quantity}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {formatCurrency(tg.entry_credit)}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {formatCurrency(tg.collateral, 0)}
                                    </td>
                                    <td
                                      className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${
                                        tg.realized_pl > 0
                                          ? 'text-(--e-profit)'
                                          : tg.realized_pl < 0
                                            ? 'text-(--e-loss)'
                                            : 'text-(--e-muted)'
                                      }`}
                                    >
                                      {formatCurrency(tg.realized_pl)}
                                    </td>
                                    <td className="px-3 py-2.5 whitespace-nowrap">
                                      <span
                                        className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                                          tg.status,
                                        )}`}
                                        title={tg.notes || tg.close_reason || undefined}
                                      >
                                        {tg.status}
                                      </span>
                                    </td>
                                    <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                                      <div className="inline-flex items-center gap-1.5">
                                        {isOpen && tg.remaining_quantity > 0 && (
                                          <>
                                            <button
                                              type="button"
                                              onClick={() => {
                                                closeGroupMutation.reset()
                                                setClosingGroup(tg)
                                              }}
                                              className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                                            >
                                              Close
                                            </button>
                                            <button
                                              type="button"
                                              onClick={() => {
                                                markGroupMutation.reset()
                                                setMarkingGroup(tg)
                                              }}
                                              className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                                            >
                                              Mark
                                            </button>
                                          </>
                                        )}
                                        <button
                                          type="button"
                                          disabled={deleteGroupMutation.isPending}
                                          onClick={() => {
                                            if (
                                              window.confirm(
                                                `Delete trade group #${tg.id} (${tg.symbol})? This removes the local ledger entry without placing a broker order.`,
                                              )
                                            ) {
                                              deleteGroupMutation.mutate(tg.id)
                                            }
                                          }}
                                          className="p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                                          title="Delete local trade group"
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
                      ))}

                    {/* Sub-Tab 1b: Broker Positions (Live) */}
                    {posSubTab === 'broker' &&
                      (portfolioQuery.isLoading ? (
                        <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                          <Loader2 className="w-4 h-4 animate-spin" />
                          Loading live positions...
                        </div>
                      ) : portfolioQuery.isError ? (
                        <div className="p-6 text-center text-sm text-(--e-muted)">
                          Live positions unavailable. Check account credentials or retry above.
                        </div>
                      ) : (portfolioQuery.data?.positions.length ?? 0) === 0 ? (
                        <div className="p-8 text-center text-sm text-(--e-muted)">
                          No open positions in this account.
                        </div>
                      ) : (
                        <div className="overflow-x-auto">
                          <table className="w-full text-sm text-left border-collapse">
                            <thead>
                              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                                <th className="pl-4 pr-3 py-2.5 font-medium">Symbol</th>
                                <th className="px-3 py-2.5 font-medium">Type / Side</th>
                                <th className="px-3 py-2.5 font-medium text-right">Qty</th>
                                <th className="px-3 py-2.5 font-medium text-right">Avg Entry</th>
                                <th className="px-3 py-2.5 font-medium text-right">
                                  Current Price
                                </th>
                                <th className="px-3 py-2.5 font-medium text-right">Market Value</th>
                                <th className="px-3 py-2.5 font-medium text-right">
                                  <span className="inline-flex items-center gap-1">
                                    Unrealized P&amp;L <InfoTip term="unrealized_pl" />
                                  </span>
                                </th>
                                <th className="pl-3 pr-4 py-2.5 font-medium text-right">
                                  Cost Basis
                                </th>
                              </tr>
                            </thead>
                            <tbody>
                              {portfolioQuery.data?.positions.map((pos) => {
                                const opt = isOptionSymbol(pos.symbol)
                                const sideLabel = pos.side || (pos.quantity < 0 ? 'short' : 'long')
                                const plVal = pos.unrealized_pl ?? 0
                                const plPctVal = pos.unrealized_pl_pct ?? 0
                                const mktVal = pos.market_value ?? 0
                                const plClass =
                                  plVal > 0
                                    ? 'text-(--e-profit)'
                                    : plVal < 0
                                      ? 'text-(--e-loss)'
                                      : 'text-(--e-muted)'

                                return (
                                  <tr
                                    key={`${pos.symbol}-${pos.date_acquired}`}
                                    className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                                  >
                                    <td className="pl-4 pr-3 py-2.5 font-mono-num font-medium text-(--e-ink) whitespace-nowrap">
                                      {pos.symbol}
                                    </td>
                                    <td className="px-3 py-2.5 whitespace-nowrap">
                                      <div className="inline-flex items-center gap-1.5">
                                        <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)">
                                          {opt ? 'OPT' : 'STK'}
                                        </span>
                                        <span
                                          className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                                            sideLabel === 'short'
                                              ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                                              : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                                          }`}
                                        >
                                          {sideLabel}
                                        </span>
                                      </div>
                                    </td>
                                    <td
                                      className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${
                                        pos.quantity > 0
                                          ? 'text-(--e-profit)'
                                          : pos.quantity < 0
                                            ? 'text-(--e-caution)'
                                            : 'text-(--e-ink)'
                                      }`}
                                    >
                                      {pos.quantity > 0 ? `+${pos.quantity}` : pos.quantity}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {pos.avg_entry_price != null
                                        ? formatCurrency(Math.abs(pos.avg_entry_price))
                                        : '—'}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                                      {pos.current_price != null
                                        ? formatCurrency(Math.abs(pos.current_price))
                                        : formatCurrency(0)}
                                    </td>
                                    <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                                      {formatCurrency(mktVal)}
                                    </td>
                                    <td
                                      className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${plClass}`}
                                    >
                                      <div>
                                        <div className="font-medium">
                                          {formatSignedCurrency(plVal)}
                                        </div>
                                        <div className="text-xs opacity-85">
                                          {formatSignedPct(plPctVal)}
                                        </div>
                                      </div>
                                    </td>
                                    <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {formatCurrency(pos.cost_basis)}
                                    </td>
                                  </tr>
                                )
                              })}
                            </tbody>
                          </table>
                        </div>
                      ))}

                    {/* Sub-Tab 1c: Reconciliation */}
                    {posSubTab === 'reconciliation' &&
                      (reconciliationQuery.isLoading ? (
                        <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                          <Loader2 className="w-4 h-4 animate-spin" />
                          Reconciling sub-ledger with broker positions...
                        </div>
                      ) : reconciliationQuery.isError ? (
                        <div className="p-6 text-center text-sm text-(--e-muted)">
                          Reconciliation unavailable:{' '}
                          {(reconciliationQuery.error as Error).message || 'Broker request failed.'}
                        </div>
                      ) : (reconciliationQuery.data?.items.length ?? 0) === 0 ? (
                        <div className="p-8 text-center text-sm text-(--e-muted)">
                          No open option contracts in either local Strategy Positions or Broker
                          Positions.
                        </div>
                      ) : (
                        <div className="overflow-x-auto">
                          <table className="w-full text-sm text-left border-collapse">
                            <thead>
                              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                                <th className="pl-4 pr-3 py-2.5 font-medium">OCC Contract</th>
                                <th className="px-3 py-2.5 font-medium text-right">Local Net</th>
                                <th className="px-3 py-2.5 font-medium text-right">Broker Net</th>
                                <th className="px-3 py-2.5 font-medium text-right">
                                  <span className="inline-flex items-center gap-1">
                                    Diff <InfoTip term="reconciliation_diff" />
                                  </span>
                                </th>
                                <th className="px-3 py-2.5 font-medium">Status</th>
                                <th className="px-3 py-2.5 font-medium">Contributing Groups</th>
                                <th className="pl-3 pr-4 py-2.5 font-medium text-right">Resolve</th>
                              </tr>
                            </thead>
                            <tbody>
                              {(reconciliationQuery.data?.items ?? []).map((item) => (
                                <tr
                                  key={item.contract_symbol}
                                  className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                                >
                                  <td className="pl-4 pr-3 py-2.5 font-mono-num font-medium text-(--e-ink) whitespace-nowrap">
                                    {item.contract_symbol}
                                  </td>
                                  <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary) whitespace-nowrap">
                                    {item.local_qty > 0 ? `+${item.local_qty}` : item.local_qty}
                                  </td>
                                  <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                                    {item.broker_qty > 0 ? `+${item.broker_qty}` : item.broker_qty}
                                  </td>
                                  <td
                                    className={`px-3 py-2.5 text-right font-mono-num whitespace-nowrap ${
                                      item.delta === 0 ? 'text-(--e-muted)' : 'text-(--e-caution)'
                                    }`}
                                  >
                                    {item.delta > 0 ? `+${item.delta}` : item.delta}
                                  </td>
                                  <td className="px-3 py-2.5 whitespace-nowrap">
                                    <span
                                      className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${reconciliationBadgeClass(
                                        item.status,
                                      )}`}
                                    >
                                      {item.status.replace('_', ' ')}
                                    </span>
                                  </td>
                                  <td className="px-3 py-2.5 text-(--e-secondary)">
                                    {item.trade_groups.length === 0 ? (
                                      <span className="text-(--e-muted)">None (Unattributed)</span>
                                    ) : (
                                      <div className="flex flex-wrap gap-1.5">
                                        {item.trade_groups.map((ref) => (
                                          <span
                                            key={`${ref.trade_group_id}-${ref.signed_leg_qty}`}
                                            className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs"
                                          >
                                            #{ref.trade_group_id} {ref.strategy_name} (
                                            {ref.signed_leg_qty > 0
                                              ? `+${ref.signed_leg_qty}`
                                              : ref.signed_leg_qty}
                                            )
                                          </span>
                                        ))}
                                      </div>
                                    )}
                                  </td>
                                  <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                                    {item.status === 'broker_excess' ? (
                                      <button
                                        type="button"
                                        onClick={() => {
                                          claimPositionMutation.reset()
                                          setClaimingItem({
                                            contractSymbol: item.contract_symbol,
                                            deltaQty: item.delta,
                                          })
                                        }}
                                        className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                                      >
                                        Claim
                                      </button>
                                    ) : item.status === 'local_excess' ||
                                      item.status === 'mismatch' ? (
                                      <button
                                        type="button"
                                        onClick={() => setPosSubTab('strategy')}
                                        className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                                      >
                                        Mark Lot
                                      </button>
                                    ) : (
                                      <span className="text-(--e-muted)">—</span>
                                    )}
                                  </td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      ))}
                  </>
                )}

                {/* WORKSPACE TAB 2: SIGNALS */}
                {workspaceTab === 'signals' && (
                  <div className="grid grid-cols-1 xl:grid-cols-12 items-start">
                    <div
                      className={`${selectedSignal ? 'xl:col-span-7' : 'xl:col-span-12'} min-w-0`}
                    >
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
                          <p className="font-serif-editorial text-lg text-(--e-ink)">
                            No signals yet
                          </p>
                          <p className="text-sm text-(--e-muted)">
                            Signals delivered to this account during scheduled scans will appear
                            here.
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
                                    className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) transition-colors ${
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
                                          <span className="truncate max-w-[160px]">
                                            · {stratLabel}
                                          </span>
                                        )}
                                      </div>
                                    </td>
                                    <td className="px-3 py-2.5 whitespace-nowrap">
                                      <div className="font-semibold text-(--e-ink)">
                                        {sig.symbol}
                                      </div>
                                      <div className="text-xs text-(--e-muted) font-mono-num">
                                        ${sig.underlying_price.toFixed(2)}
                                      </div>
                                    </td>
                                    <td className="px-3 py-2.5 whitespace-nowrap">
                                      <div className="text-(--e-ink) font-mono-num">
                                        {sig.expiration}
                                      </div>
                                      <div className="text-xs font-mono-num">
                                        {sig.dte === 0 ? (
                                          <span className="text-(--e-caution) font-semibold">
                                            0DTE
                                          </span>
                                        ) : (
                                          <span className="text-(--e-muted)">{sig.dte}d</span>
                                        )}
                                      </div>
                                    </td>
                                    <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                                      {formatLegsSummary(sig.legs)}
                                    </td>
                                    <td
                                      className={`px-3 py-2.5 text-right font-mono-num font-medium whitespace-nowrap ${
                                        sig.net_credit < 0
                                          ? 'text-(--e-secondary)'
                                          : 'text-(--e-profit)'
                                      }`}
                                    >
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
                                            className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(
                                              primaryGroup.status,
                                            )}`}
                                          >
                                            {primaryGroup.status} ·{' '}
                                            {primaryGroup.remaining_quantity}/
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
                                                P&amp;L{' '}
                                                {formatSignedCurrency(primaryGroup.realized_pl)}
                                              </span>
                                            )}
                                          </div>
                                        </div>
                                      ) : primaryOrder ? (
                                        <div className="space-y-0.5">
                                          <span
                                            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border capitalize ${statusBadgeClass(
                                              primaryOrder.status,
                                            )}`}
                                          >
                                            Order {primaryOrder.status}
                                          </span>
                                          <div className="text-xs font-mono-num text-(--e-muted)">
                                            {primaryOrder.quantity}x @{' '}
                                            {formatCurrency(
                                              primaryOrder.avg_fill_price ||
                                                primaryOrder.limit_price,
                                            )}
                                          </div>
                                        </div>
                                      ) : (
                                        <span className="text-xs text-(--e-muted)">
                                          Not executed
                                        </span>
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

                {/* WORKSPACE TAB 3: ORDERS */}
                {workspaceTab === 'orders' && (
                  <>
                    <div className="px-4 py-2.5 border-b border-(--e-hairline) bg-(--e-canvas)/40 flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => setOrdSubTab('strategy')}
                          className={`px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                            ordSubTab === 'strategy'
                              ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                              : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                          }`}
                        >
                          Strategy Orders
                          <span className="ml-1.5 font-mono-num">({orders.length})</span>
                        </button>

                        <button
                          type="button"
                          onClick={() => setOrdSubTab('broker')}
                          className={`inline-flex items-center gap-1 px-3 py-1 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                            ordSubTab === 'broker'
                              ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                              : 'border-(--e-hairline) text-(--e-muted) hover:text-(--e-ink)'
                          }`}
                        >
                          <span>Broker Orders (Live)</span>
                          <InfoTip term="broker_orders" />
                          {brokerOrdersQuery.data && (
                            <span className="ml-0.5 font-mono-num">
                              ({brokerOrdersQuery.data.length})
                            </span>
                          )}
                        </button>
                      </div>

                      {ordSubTab === 'strategy' ? (
                        <select
                          value={statusFilter}
                          onChange={(e) => setStatusFilter(e.target.value)}
                          aria-label="Filter by status"
                          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                        >
                          {ORDER_STATUS_OPTIONS.map((opt) => (
                            <option key={opt.value} value={opt.value}>
                              {opt.label}
                            </option>
                          ))}
                        </select>
                      ) : (
                        <button
                          type="button"
                          onClick={() => brokerOrdersQuery.refetch()}
                          disabled={brokerOrdersQuery.isFetching}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) disabled:opacity-50 transition-colors"
                        >
                          <RefreshCw
                            className={`w-3.5 h-3.5 ${brokerOrdersQuery.isFetching ? 'animate-spin' : ''}`}
                          />
                          Refresh Live Orders
                        </button>
                      )}
                    </div>

                    {ordSubTab === 'strategy' ? (
                      <OrderTableBody
                        orders={orders}
                        isLoading={ordersQuery.isLoading}
                        showAccountColumn={false}
                        onCancelOrder={(id) => cancelOrderMutation.mutate(id)}
                        isCanceling={cancelOrderMutation.isPending}
                      />
                    ) : (
                      <BrokerOrdersTable
                        orders={brokerOrdersQuery.data ?? []}
                        isLoading={brokerOrdersQuery.isLoading}
                        error={
                          brokerOrdersQuery.isError
                            ? (brokerOrdersQuery.error as Error).message
                            : null
                        }
                        cancelingBrokerOrderId={cancelingBrokerOrderId}
                        onCancelBrokerOrder={(brokerOrderId) => {
                          if (
                            window.confirm(
                              `Cancel live broker order ${brokerOrderId} directly at the brokerage?`,
                            )
                          ) {
                            cancelBrokerOrderMutation.mutate({
                              accountId: selectedAccount.id,
                              brokerOrderId,
                            })
                          }
                        }}
                      />
                    )}
                  </>
                )}

                {/* WORKSPACE TAB 4: EQUITY */}
                {workspaceTab === 'equity' &&
                  (equitySnapshotsQuery.isLoading ? (
                    <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                      <Loader2 className="w-4 h-4 animate-spin" />
                      Loading account equity history...
                    </div>
                  ) : equitySnapshotsQuery.isError ? (
                    <div className="p-8 text-center text-sm text-(--e-loss)">
                      {(equitySnapshotsQuery.error as Error).message ||
                        'Failed to load equity snapshots.'}
                    </div>
                  ) : (
                    <AccountEquityChart snapshots={equitySnapshotsQuery.data?.snapshots ?? []} />
                  ))}
              </div>
            </div>
          )}
        </>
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

interface OrderHistorySectionProps {
  orders: TradeOrder[]
  isLoading: boolean
  showAccountColumn: boolean
  accounts?: BrokerAccount[]
  statusFilter: string
  onStatusFilterChange: (status: string) => void
  onJumpToAccount?: (accountId: number) => void
  onCancelOrder: (id: number) => void
  isCanceling: boolean
}

function OrderHistorySection({
  orders,
  isLoading,
  showAccountColumn,
  accounts,
  statusFilter,
  onStatusFilterChange,
  onJumpToAccount,
  onCancelOrder,
  isCanceling,
}: OrderHistorySectionProps) {
  return (
    <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
      <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <h3 className="font-serif-editorial text-lg text-(--e-ink)">Orders</h3>
          <span className="text-xs font-mono-num text-(--e-muted)">
            {orders.length} order{orders.length === 1 ? '' : 's'}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {showAccountColumn && accounts && accounts.length > 0 && onJumpToAccount && (
            <select
              value=""
              onChange={(e) => {
                const val = Number(e.target.value)
                if (val > 0) onJumpToAccount(val)
              }}
              aria-label="Jump to account"
              className="px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) focus:outline-none focus:border-(--e-hairline-strong)"
            >
              <option value="">Jump to Account...</option>
              {accounts.map((acc) => (
                <option key={acc.id} value={acc.id}>
                  {acc.name} ({acc.env === 'production' ? 'Live' : 'Sandbox'})
                </option>
              ))}
            </select>
          )}

          <select
            value={statusFilter}
            onChange={(e) => onStatusFilterChange(e.target.value)}
            aria-label="Filter by status"
            className="px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
          >
            {ORDER_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      <OrderTableBody
        orders={orders}
        isLoading={isLoading}
        showAccountColumn={showAccountColumn}
        onJumpToAccount={onJumpToAccount}
        onCancelOrder={onCancelOrder}
        isCanceling={isCanceling}
      />
    </div>
  )
}

function OrderTableBody({
  orders,
  isLoading,
  showAccountColumn,
  onJumpToAccount,
  onCancelOrder,
  isCanceling,
}: {
  orders: TradeOrder[]
  isLoading: boolean
  showAccountColumn: boolean
  onJumpToAccount?: (accountId: number) => void
  onCancelOrder: (id: number) => void
  isCanceling: boolean
}) {
  if (isLoading) {
    return (
      <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
        <Loader2 className="w-4 h-4 animate-spin" />
        Loading orders...
      </div>
    )
  }

  if (orders.length === 0) {
    return (
      <div className="p-8 text-center text-sm text-(--e-muted)">
        No orders match the current filter.
      </div>
    )
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm text-left border-collapse">
        <thead>
          <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
            <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID</th>
            {showAccountColumn && <th className="px-3 py-2.5 font-medium">Account</th>}
            <th className="px-3 py-2.5 font-medium">Strategy</th>
            <th className="px-3 py-2.5 font-medium">Ticker / Legs</th>
            <th className="px-3 py-2.5 font-medium">Exp</th>
            <th className="px-3 py-2.5 font-medium text-right">Qty</th>
            <th className="px-3 py-2.5 font-medium text-right">Price / Fill</th>
            <th className="px-3 py-2.5 font-medium">
              <span className="inline-flex items-center gap-1">
                Trigger <InfoTip term="order_trigger" />
              </span>
            </th>
            <th className="px-3 py-2.5 font-medium">Status</th>
            <th className="pl-3 pr-4 py-2.5 font-medium text-right">Action</th>
          </tr>
        </thead>
        <tbody>
          {orders.map((ord: TradeOrder) => (
            <tr
              key={ord.id}
              className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
            >
              <td className="pl-4 pr-3 py-2.5 font-mono-num text-(--e-ink) whitespace-nowrap">
                {ord.broker_order_id || '—'}
              </td>
              {showAccountColumn && (
                <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                  {ord.broker_account_id != null && onJumpToAccount ? (
                    <button
                      type="button"
                      onClick={() => onJumpToAccount(ord.broker_account_id as number)}
                      className="hover:text-(--e-ink) hover:underline text-left"
                    >
                      {ord.broker_account_name || `Account #${ord.broker_account_id}`}
                    </button>
                  ) : (
                    ord.broker_account_name || '—'
                  )}
                </td>
              )}
              <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                {ord.strategy_name || 'Manual'}
              </td>
              <td className="px-3 py-2.5 whitespace-nowrap">
                <span className="font-semibold text-(--e-ink)">{ord.symbol}</span>{' '}
                {ord.order_intent === 'close' && (
                  <span className="inline-flex px-1.5 py-0.5 mr-1 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs uppercase text-(--e-caution)">
                    CLOSE
                  </span>
                )}
                <span className="font-mono-num text-(--e-muted)">
                  {formatLegsSummary(ord.legs)}
                </span>
              </td>
              <td className="px-3 py-2.5 font-mono-num text-(--e-secondary) whitespace-nowrap">
                {ord.expiration || '—'}
              </td>
              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                {(ord.filled_quantity ?? 0) > 0 && (ord.filled_quantity ?? 0) < ord.quantity
                  ? `${ord.filled_quantity} / ${ord.quantity}`
                  : ord.quantity}
              </td>
              <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                {(() => {
                  const cfTag = inferOrderCashflowTag(ord)
                  const isMarket = ord.order_type?.toLowerCase() === 'market'
                  return (
                    <>
                      <span className="text-(--e-secondary)">
                        {isMarket ? 'Market' : `$${ord.limit_price.toFixed(2)} ${cfTag}`}
                      </span>
                      {ord.avg_fill_price > 0 && (
                        <span className="text-(--e-profit) ml-1.5">
                          / ${ord.avg_fill_price.toFixed(2)} {cfTag}
                        </span>
                      )}
                    </>
                  )
                })()}
              </td>
              <td className="px-3 py-2.5 text-(--e-muted) whitespace-nowrap">
                {formatTriggerSourceLabel(ord.trigger_source)}
              </td>
              <td className="px-3 py-2.5 whitespace-nowrap">
                <span
                  className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                    ord.status,
                  )}`}
                  title={ord.error_msg || undefined}
                >
                  {ord.status}
                </span>
              </td>
              <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                {isCancelableStatus(ord.status) && ord.broker_order_id ? (
                  <button
                    type="button"
                    onClick={() => onCancelOrder(ord.id)}
                    disabled={isCanceling}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 transition-colors"
                  >
                    <XCircle className="w-3.5 h-3.5" />
                    Cancel
                  </button>
                ) : (
                  <span className="text-(--e-muted)">—</span>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function BrokerOrdersTable({
  orders,
  isLoading,
  error,
  cancelingBrokerOrderId,
  onCancelBrokerOrder,
}: {
  orders: BrokerAccountOrder[]
  isLoading: boolean
  error: string | null
  cancelingBrokerOrderId: string | null
  onCancelBrokerOrder: (brokerOrderId: string) => void
}) {
  if (isLoading) {
    return (
      <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
        <Loader2 className="w-4 h-4 animate-spin" />
        Fetching live orders from brokerage...
      </div>
    )
  }

  if (error) {
    return (
      <div className="p-8 text-center text-sm text-(--e-loss)">
        Unable to load live broker orders: {error}
      </div>
    )
  }

  if (orders.length === 0) {
    return (
      <div className="p-8 text-center text-sm text-(--e-muted)">
        No recent broker orders returned by the brokerage for this account.
      </div>
    )
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm text-left border-collapse">
        <thead>
          <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
            <th className="pl-4 pr-3 py-2.5 font-medium">Broker ID / Time</th>
            <th className="px-3 py-2.5 font-medium">Source</th>
            <th className="px-3 py-2.5 font-medium">Symbol / Legs</th>
            <th className="px-3 py-2.5 font-medium">Type / TIF</th>
            <th className="px-3 py-2.5 font-medium text-right">Qty</th>
            <th className="px-3 py-2.5 font-medium text-right">Limit / Fill</th>
            <th className="px-3 py-2.5 font-medium">Status</th>
            <th className="pl-3 pr-4 py-2.5 font-medium text-right">Action</th>
          </tr>
        </thead>
        <tbody>
          {orders.map((ord) => {
            const isLinked = ord.local_order_id != null && ord.local_order_id > 0
            const cancelable = isCancelableStatus(ord.status)
            const displaySymbol = ord.option_symbol || ord.symbol || 'Multi-Leg'
            return (
              <tr
                key={ord.id}
                className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors align-top"
              >
                <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                  <div
                    className="font-mono-num text-xs text-(--e-ink) max-w-[140px] truncate"
                    title={ord.id}
                  >
                    {ord.id}
                  </div>
                  <div className="font-mono-num text-xs text-(--e-muted)">
                    {formatShortDateTime(ord.create_date || ord.transaction_date)}
                  </div>
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  {isLinked ? (
                    <div className="space-y-0.5">
                      <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                        LazyOption #{ord.local_order_id}
                      </span>
                      {ord.local_strategy_name && (
                        <div className="text-xs text-(--e-secondary) truncate max-w-[160px]">
                          {ord.local_strategy_name}
                        </div>
                      )}
                    </div>
                  ) : (
                    <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                      External / Manual
                    </span>
                  )}
                </td>
                <td className="px-3 py-2.5">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="font-mono-num font-medium text-(--e-ink)">
                      {displaySymbol}
                    </span>
                    {ord.side && (
                      <span className="inline-flex px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs uppercase text-(--e-secondary)">
                        {ord.side}
                      </span>
                    )}
                    {ord.class && (
                      <span className="text-xs font-mono-num uppercase text-(--e-muted)">
                        {ord.class}
                      </span>
                    )}
                  </div>
                  {ord.legs && ord.legs.length > 0 && (
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {ord.legs.map((leg, idx) => (
                        <span
                          key={leg.id || `${leg.symbol}-${idx}`}
                          className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)"
                        >
                          <span className="uppercase">{leg.side}</span>
                          <span>{leg.quantity}x</span>
                          <span className="text-(--e-ink)">{leg.symbol}</span>
                          {leg.avg_fill_price != null && leg.avg_fill_price > 0 && (
                            <span className="text-(--e-profit)">
                              @${leg.avg_fill_price.toFixed(2)}
                            </span>
                          )}
                        </span>
                      ))}
                    </div>
                  )}
                </td>
                <td className="px-3 py-2.5 font-mono-num text-xs uppercase text-(--e-secondary) whitespace-nowrap">
                  {ord.type || '—'}
                  {ord.duration ? ` · ${ord.duration}` : ''}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink) whitespace-nowrap">
                  {ord.exec_quantity > 0 && ord.exec_quantity < ord.quantity
                    ? `${ord.exec_quantity} / ${ord.quantity}`
                    : ord.quantity}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num whitespace-nowrap">
                  <span className="text-(--e-secondary)">
                    {ord.price > 0
                      ? `$${ord.price.toFixed(2)}`
                      : ord.type === 'market'
                        ? 'Market'
                        : '—'}
                  </span>
                  {ord.avg_fill_price > 0 && (
                    <span className="text-(--e-profit) ml-1.5">
                      / ${ord.avg_fill_price.toFixed(2)}
                    </span>
                  )}
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <span
                    className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num uppercase border ${statusBadgeClass(
                      ord.status,
                    )}`}
                    title={ord.reason || undefined}
                  >
                    {ord.status}
                  </span>
                </td>
                <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                  {cancelable ? (
                    <button
                      type="button"
                      disabled={cancelingBrokerOrderId === ord.id}
                      onClick={() => onCancelBrokerOrder(ord.id)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors"
                    >
                      {cancelingBrokerOrderId === ord.id ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <XCircle className="w-3.5 h-3.5" />
                      )}
                      Cancel
                    </button>
                  ) : (
                    <span className="text-(--e-muted)">—</span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
