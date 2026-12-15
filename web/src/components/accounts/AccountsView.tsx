import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Plus, RefreshCw, Settings, Trash2, XCircle } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  type BrokerAccount,
  type ClaimPositionPayload,
  type CloseTradeGroupPayload,
  type Deployment,
  type MarkTradeGroupPayload,
  type TradeGroup,
  type TradeOrder,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  STRATEGY_META,
  statusBadgeClass,
} from '../../lib/format'
import { formatTriggerSourceLabel } from '../../lib/glossary'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, parsePositiveInt } from '../../lib/routing'
import { DeploymentModal } from '../signals/DeploymentModal'
import { formatSpecSchedule } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { ClaimPositionModal, CloseTradeGroupModal, MarkTradeGroupModal } from './TradeGroupModals'

interface AccountsViewProps {
  onOpenSettings: () => void
}

const ORDER_STATUS_OPTIONS = [
  { value: '', label: 'All Statuses' },
  { value: 'open', label: 'Open' },
  { value: 'filled', label: 'Filled' },
  { value: 'canceled', label: 'Canceled' },
  { value: 'rejected', label: 'Rejected' },
] as const

const ORDER_STATUS_VALUES = ['', 'open', 'filled', 'canceled', 'rejected'] as const
const LEDGER_SUB_TABS = ['strategy', 'broker', 'reconciliation'] as const
const GROUP_STATUS_VALUES = ['open', 'closed', 'expired', 'assigned', 'all'] as const

const OCC_OPTION_RE = /^[A-Z]{1,6}\d{6}[CP]\d{8}$/

function isOptionSymbol(symbol: string): boolean {
  return OCC_OPTION_RE.test(symbol.trim().toUpperCase())
}

function isCancelableStatus(status: string): boolean {
  const s = status.toLowerCase()
  return s === 'open' || s === 'pending' || s === 'partially_filled'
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

type LedgerSubTab = (typeof LEDGER_SUB_TABS)[number]

export function AccountsView({ onOpenSettings }: AccountsViewProps) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { accountId: accountIdParam } = useParams<{ accountId?: string }>()
  const [searchParams, setSearchParams] = useSearchParams()

  const selectedAccountId = parsePositiveInt(accountIdParam)
  const selectedStrategyId = parsePositiveInt(searchParams.get('strategy'))
  const statusFilter = parseEnumParam(searchParams.get('status'), ORDER_STATUS_VALUES, '')
  const ledgerTab = parseEnumParam<LedgerSubTab>(
    searchParams.get('tab'),
    LEDGER_SUB_TABS,
    'strategy',
  )
  const groupStatusFilter = parseEnumParam(
    searchParams.get('group_status'),
    GROUP_STATUS_VALUES,
    'open',
  )

  const updateUrlParams = (updates: Record<string, string | null | undefined>, replace = true) => {
    setSearchParams((prev) => mergeSearchParams(prev, updates), { replace })
  }

  const setSelectedStrategyId = (id: number | null) => {
    updateUrlParams({ strategy: id !== null ? String(id) : null })
  }
  const setStatusFilter = (status: string) => {
    updateUrlParams({ status: status || null })
  }
  const setLedgerTab = (tab: LedgerSubTab) => {
    updateUrlParams({ tab: tab === 'strategy' ? null : tab }, false)
  }
  const setGroupStatusFilter = (status: string) => {
    updateUrlParams({ group_status: status === 'open' ? null : status })
  }

  const [closingGroup, setClosingGroup] = useState<TradeGroup | null>(null)
  const [markingGroup, setMarkingGroup] = useState<TradeGroup | null>(null)
  const [claimingItem, setClaimingItem] = useState<{
    contractSymbol: string
    deltaQty: number
  } | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const accounts = accountsQuery.data ?? []

  // Redirect malformed or non-existent account URLs back to /accounts.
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

  const perfQuery = useQuery({
    queryKey: queryKeys.strategyPerformance,
    queryFn: api.getStrategyPerformance,
  })

  const ordersQuery = useQuery({
    queryKey: queryKeys.orders(selectedAccountId, selectedStrategyId, statusFilter),
    queryFn: () =>
      api.getOrders({
        broker_account_id: selectedAccountId,
        strategy_id: selectedStrategyId,
        status: statusFilter || undefined,
      }),
  })

  // Unfiltered orders for All Accounts summary metrics (only fetched in All Accounts view).
  const allOrdersForOverviewQuery = useQuery({
    queryKey: queryKeys.orders(null, null, ''),
    queryFn: () => api.getOrders({}),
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

  const reconciliationQuery = useQuery({
    queryKey: queryKeys.accountReconciliation(selectedAccountId ?? 0),
    queryFn: () => api.getAccountReconciliation(selectedAccountId as number),
    enabled: selectedAccountId !== null,
    staleTime: 45_000,
    retry: false,
  })

  const syncMutation = useMutation({
    mutationFn: async (accountId: number | null) => {
      const synced = await api.syncOrders(accountId)
      if (accountId !== null) {
        await Promise.all([
          queryClient.refetchQueries({ queryKey: queryKeys.accountPortfolio(accountId) }),
          queryClient.refetchQueries({ queryKey: queryKeys.accountReconciliation(accountId) }),
        ])
      }
      return synced
    },
    onSuccess: (_data, accountId) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      setBanner({
        type: 'ok',
        text:
          accountId !== null
            ? 'Account portfolio, sub-ledger & order statuses synced.'
            : 'All brokerage order statuses synced.',
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to sync with broker.' })
    },
  })

  const closeGroupMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: CloseTradeGroupPayload }) =>
      api.closeTradeGroup(id, payload),
    onSuccess: (ord) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
      if (selectedAccountId !== null) {
        queryClient.invalidateQueries({
          queryKey: queryKeys.accountReconciliation(selectedAccountId),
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

  const claimPositionMutation = useMutation({
    mutationFn: ({ accountId, payload }: { accountId: number; payload: ClaimPositionPayload }) =>
      api.claimBrokerPosition(accountId, payload),
    onSuccess: (created) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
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

  const cancelMutation = useMutation({
    mutationFn: (id: number) => api.cancelOrder(id),
    onSuccess: (ord) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      setBanner({
        type: 'ok',
        text: `Order #${ord.broker_order_id} canceled.`,
      })
    },
    onError: (err) => {
      setBanner({ type: 'err', text: (err as Error).message || 'Failed to cancel order.' })
    },
  })

  const [deployModalOpen, setDeployModalOpen] = useState(false)

  const deploymentsQuery = useQuery({
    queryKey: queryKeys.deployments(),
    queryFn: () => api.getDeployments(),
  })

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

  const allDeployments = deploymentsQuery.data ?? []
  const perfList = perfQuery.data ?? []
  const orders = ordersQuery.data ?? []

  // Per-account overview rows (computed locally without summing balances across Live & Sandbox).
  const accountOverviewRows = useMemo(() => {
    const allOrders = allOrdersForOverviewQuery.data ?? []
    return accounts.map((acc) => {
      const accDeps = allDeployments.filter((d) => d.broker_account_id === acc.id)
      const runningCount = accDeps.filter((d) => d.enabled).length
      const accOrders = allOrders.filter((o) => o.broker_account_id === acc.id)

      let filled = 0
      let open = 0
      let credit = 0
      let collateral = 0
      for (const o of accOrders) {
        const s = o.status.toLowerCase()
        if (s === 'filled') {
          filled++
          const price = o.avg_fill_price > 0 ? o.avg_fill_price : o.limit_price
          credit += price * 100 * o.quantity
          collateral += o.collateral
        } else if (s === 'open' || s === 'pending' || s === 'partially_filled') {
          open++
          collateral += o.collateral
        }
      }

      return {
        account: acc,
        deploymentCount: accDeps.length,
        runningCount,
        totalOrders: accOrders.length,
        filledOrders: filled,
        openOrders: open,
        creditCollected: credit,
        collateralDeployed: collateral,
      }
    })
  }, [accounts, allDeployments, allOrdersForOverviewQuery.data])

  // Deployments bound to the selected single account.
  const accountDeployments = useMemo(() => {
    if (!selectedAccount) return []
    return allDeployments.filter((d) => d.broker_account_id === selectedAccount.id)
  }, [allDeployments, selectedAccount])

  const strategyById = useMemo(() => {
    return new Map((strategiesQuery.data ?? []).map((s) => [s.id, s]))
  }, [strategiesQuery.data])

  const perfByStrategyId = useMemo(() => {
    return new Map(perfList.map((p) => [p.strategy_id, p]))
  }, [perfList])

  const handleSelectAccountTab = (id: number) => {
    navigate(`/accounts/${id}`)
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
                  </Link>
                )
              })}
            </div>
          )}

          {/* VIEW A: All Accounts Overview */}
          {selectedAccountId === null && (
            <div className="space-y-6">
              {/* Accounts Overview Table */}
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-2">
                  <div>
                    <h3 className="font-serif-editorial text-lg text-(--e-ink)">
                      Accounts Overview
                    </h3>
                    <p className="text-sm text-(--e-muted) mt-0.5">
                      Select an account to inspect live balances, open positions, and active
                      deployments.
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
                        <th className="px-3 py-2.5 font-medium text-right">Deployments</th>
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
                            <span>{row.account.name}</span>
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
                            {row.deploymentCount}
                            {row.runningCount > 0 && (
                              <span className="text-(--e-profit) ml-1">
                                ({row.runningCount} running)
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
                onCancelOrder={(id) => cancelMutation.mutate(id)}
                isCanceling={cancelMutation.isPending}
              />
            </div>
          )}

          {/* VIEW B: Single Account Detail */}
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

              {/* Portfolio Fetch Error Banner (non-blocking for local tables) */}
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
                      : portfolioQuery.isLoading
                        ? '—'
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
                      ? formatCurrency(portfolioQuery.data.balance.unrealized_pl)
                      : '—'}
                  </p>
                  <p className="text-xs text-(--e-secondary) mt-0.5 font-mono-num">
                    {portfolioQuery.data
                      ? `Mkt Val: ${formatCurrency(portfolioQuery.data.balance.market_value, 0)}`
                      : 'Open positions P&L'}
                  </p>
                </div>
              </div>

              {/* 2. Positions & Sub-Ledger (3-Tab Card) */}
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                <div className="px-4 pt-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <h3 className="font-serif-editorial text-lg text-(--e-ink)">Positions</h3>
                    <div className="flex items-center gap-1 mt-2 -mb-px overflow-x-auto">
                      <button
                        type="button"
                        onClick={() => setLedgerTab('strategy')}
                        className={`px-3 py-2 text-sm whitespace-nowrap border-b-2 transition-colors ${
                          ledgerTab === 'strategy'
                            ? 'border-(--e-ink) text-(--e-ink) font-medium'
                            : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                        }`}
                      >
                        Strategy
                        <span className="ml-1.5 font-mono-num text-xs text-(--e-muted)">
                          ({(tradeGroupsQuery.data ?? []).length})
                        </span>
                      </button>

                      <button
                        type="button"
                        onClick={() => setLedgerTab('broker')}
                        className={`px-3 py-2 text-sm whitespace-nowrap border-b-2 transition-colors ${
                          ledgerTab === 'broker'
                            ? 'border-(--e-ink) text-(--e-ink) font-medium'
                            : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                        }`}
                      >
                        Broker
                        <span className="ml-1.5 font-mono-num text-xs text-(--e-muted)">
                          ({portfolioQuery.data?.positions.length ?? 0})
                        </span>
                      </button>

                      <button
                        type="button"
                        onClick={() => setLedgerTab('reconciliation')}
                        className={`inline-flex items-center gap-1.5 px-3 py-2 text-sm whitespace-nowrap border-b-2 transition-colors ${
                          ledgerTab === 'reconciliation'
                            ? 'border-(--e-ink) text-(--e-ink) font-medium'
                            : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                        }`}
                      >
                        <span>Reconciliation</span>
                        {reconciliationQuery.data &&
                          (reconciliationQuery.data.drift_count === 0 ? (
                            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/35 bg-(--e-profit-fill) font-mono-num text-xs text-(--e-profit)">
                              Synced
                            </span>
                          ) : (
                            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution)">
                              {reconciliationQuery.data.drift_count} Drift
                            </span>
                          ))}
                      </button>
                    </div>
                  </div>

                  {ledgerTab === 'strategy' && (
                    <div className="pb-2">
                      <select
                        value={groupStatusFilter}
                        onChange={(e) => setGroupStatusFilter(e.target.value)}
                        aria-label="Filter trade groups by status"
                        className="px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
                      >
                        <option value="open">Open Lots</option>
                        <option value="closed">Closed</option>
                        <option value="expired">Expired</option>
                        <option value="assigned">Assigned</option>
                        <option value="all">All Lots</option>
                      </select>
                    </div>
                  )}
                </div>

                {/* Sub-Tab 1: Strategy Positions (Virtual Sub-Ledger) */}
                {ledgerTab === 'strategy' && (
                  <>
                    {tradeGroupsQuery.isLoading ? (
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
                              const meta = STRATEGY_META[tg.structure]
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
                                    {meta ? meta.shortLabel : tg.structure}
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
                                    ${tg.entry_credit.toFixed(2)}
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
                                    {isOpen && tg.remaining_quantity > 0 ? (
                                      <div className="inline-flex items-center gap-1.5">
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
                                      </div>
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
                    )}
                  </>
                )}

                {/* Sub-Tab 2: Broker Positions (Raw) */}
                {ledgerTab === 'broker' && (
                  <>
                    {portfolioQuery.isLoading ? (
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
                              <th className="px-3 py-2.5 font-medium">Type</th>
                              <th className="px-3 py-2.5 font-medium text-right">Quantity</th>
                              <th className="px-3 py-2.5 font-medium text-right">Cost Basis</th>
                              <th className="pl-3 pr-4 py-2.5 font-medium text-right">
                                Date Acquired
                              </th>
                            </tr>
                          </thead>
                          <tbody>
                            {portfolioQuery.data?.positions.map((pos) => {
                              const opt = isOptionSymbol(pos.symbol)
                              return (
                                <tr
                                  key={`${pos.symbol}-${pos.date_acquired}`}
                                  className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active) transition-colors"
                                >
                                  <td className="pl-4 pr-3 py-2.5 font-mono-num font-medium text-(--e-ink) whitespace-nowrap">
                                    {pos.symbol}
                                  </td>
                                  <td className="px-3 py-2.5 whitespace-nowrap">
                                    <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary)">
                                      {opt ? 'OPT' : 'STK'}
                                    </span>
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
                                    {formatCurrency(pos.cost_basis)}
                                  </td>
                                  <td className="pl-3 pr-4 py-2.5 text-right font-mono-num text-(--e-muted) whitespace-nowrap">
                                    {pos.date_acquired || '—'}
                                  </td>
                                </tr>
                              )
                            })}
                          </tbody>
                        </table>
                      </div>
                    )}
                  </>
                )}

                {/* Sub-Tab 3: Reconciliation */}
                {ledgerTab === 'reconciliation' && (
                  <>
                    {reconciliationQuery.isLoading ? (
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
                                      onClick={() => setLedgerTab('strategy')}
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
                    )}
                  </>
                )}
              </div>

              {/* 3. Deployments on this Account */}
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
                <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <h3 className="font-serif-editorial text-lg text-(--e-ink) inline-flex items-center gap-1.5">
                      Deployments <InfoTip term="deployment" />
                    </h3>
                    <p className="text-sm text-(--e-muted) mt-0.5">
                      Strategies deployed to {selectedAccount.name}. Click a row to filter order
                      history below.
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
                      onClick={() => setDeployModalOpen(true)}
                      className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
                    >
                      <Plus className="w-3.5 h-3.5" />
                      Deploy Strategy
                    </button>
                  </div>
                </div>

                {deploymentsQuery.isLoading ? (
                  <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                    <Loader2 className="w-4 h-4 animate-spin" />
                    Loading deployments...
                  </div>
                ) : accountDeployments.length === 0 ? (
                  <div className="p-8 text-center text-sm text-(--e-muted)">
                    No strategies are deployed to this account yet.
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-sm text-left border-collapse">
                      <thead>
                        <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                          <th className="pl-4 pr-3 py-2.5 font-medium">Strategy</th>
                          <th className="px-3 py-2.5 font-medium">Structure</th>
                          <th className="px-3 py-2.5 font-medium">Schedule</th>
                          <th className="px-3 py-2.5 font-medium">Status</th>
                          <th className="px-3 py-2.5 font-medium text-right">Orders</th>
                          <th className="px-3 py-2.5 font-medium text-right">Filled</th>
                          <th className="px-3 py-2.5 font-medium text-right">Open</th>
                          <th className="px-3 py-2.5 font-medium text-right">Credit</th>
                          <th className="pl-3 pr-4 py-2.5 font-medium text-right">Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {accountDeployments.map((dep) => {
                          const firstStrategyId = dep.strategy_ids[0] ?? null
                          const active =
                            firstStrategyId != null && selectedStrategyId === firstStrategyId
                          const firstStrat =
                            firstStrategyId != null ? strategyById.get(firstStrategyId) : undefined
                          const agg = dep.strategy_ids.reduce(
                            (acc, sid) => {
                              const p = perfByStrategyId.get(sid)
                              if (p) {
                                acc.total += p.total_orders
                                acc.filled += p.filled_orders
                                acc.open += p.open_orders
                                acc.credit += p.credit_collected
                              }
                              return acc
                            },
                            { total: 0, filled: 0, open: 0, credit: 0 },
                          )
                          const structLabel =
                            dep.strategies.length > 1
                              ? `${dep.strategies.length} strategies`
                              : (() => {
                                  const struct =
                                    dep.strategies[0]?.structure ??
                                    firstStrat?.structure ??
                                    'custom'
                                  return STRATEGY_META[struct]?.shortLabel ?? struct
                                })()
                          return (
                            <tr
                              key={dep.id}
                              onClick={() =>
                                firstStrategyId != null &&
                                setSelectedStrategyId(active ? null : firstStrategyId)
                              }
                              className={`cursor-pointer border-b last:border-b-0 border-(--e-hairline) transition-colors ${
                                active
                                  ? 'bg-(--e-row-active) shadow-[inset_2px_0_0_var(--e-ink)]'
                                  : 'hover:bg-(--e-row-active)'
                              }`}
                            >
                              <td className="pl-4 pr-3 py-2.5 font-medium text-(--e-ink)">
                                {dep.strategies.length === 1 && firstStrategyId != null ? (
                                  <Link
                                    to={`/strategies/${firstStrategyId}`}
                                    onClick={(e) => e.stopPropagation()}
                                    className="hover:underline"
                                  >
                                    {dep.name || dep.strategies[0].name}
                                  </Link>
                                ) : (
                                  <div>
                                    <div>{dep.name || `Deployment #${dep.id}`}</div>
                                    <div className="flex flex-wrap gap-1 mt-0.5 text-xs font-normal text-(--e-muted)">
                                      {dep.strategies.map((sRef) => (
                                        <Link
                                          key={sRef.id}
                                          to={`/strategies/${sRef.id}`}
                                          onClick={(e) => e.stopPropagation()}
                                          className="hover:text-(--e-ink) hover:underline"
                                        >
                                          {sRef.name}
                                        </Link>
                                      ))}
                                    </div>
                                  </div>
                                )}
                              </td>
                              <td className="px-3 py-2.5 text-(--e-secondary) whitespace-nowrap">
                                {structLabel}
                              </td>
                              <td className="px-3 py-2.5 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                                {firstStrat ? formatSpecSchedule(firstStrat.spec) : '—'}
                              </td>
                              <td className="px-3 py-2.5 whitespace-nowrap">
                                <button
                                  type="button"
                                  disabled={toggleDeploymentMutation.isPending}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    toggleDeploymentMutation.mutate(dep)
                                  }}
                                  className={`px-2.5 py-0.5 rounded-(--r-sm) text-xs font-medium border transition-colors ${
                                    dep.enabled
                                      ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                                      : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                                  }`}
                                >
                                  {dep.enabled ? 'Running' : 'Paused'}
                                </button>
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                                {agg.total}
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                                {agg.filled}
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-caution)">
                                {agg.open}
                              </td>
                              <td className="px-3 py-2.5 text-right font-mono-num text-(--e-profit)">
                                {formatCurrency(agg.credit)}
                              </td>
                              <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                                <button
                                  type="button"
                                  disabled={deleteDeploymentMutation.isPending}
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    if (
                                      window.confirm(
                                        `Remove "${dep.name || `#${dep.id}`}" deployment from ${selectedAccount.name}?`,
                                      )
                                    ) {
                                      deleteDeploymentMutation.mutate(dep.id)
                                    }
                                  }}
                                  className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                                  title="Unbind deployment"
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

              {/* 4. Account Order History */}
              <OrderHistorySection
                orders={orders}
                isLoading={ordersQuery.isLoading}
                showAccountColumn={false}
                statusFilter={statusFilter}
                onStatusFilterChange={setStatusFilter}
                onCancelOrder={(id) => cancelMutation.mutate(id)}
                isCanceling={cancelMutation.isPending}
              />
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

      {deployModalOpen && selectedAccount && (
        <DeploymentModal
          initialBrokerAccountId={selectedAccount.id}
          onClose={() => setDeployModalOpen(false)}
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

      {isLoading ? (
        <div className="p-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin" />
          Loading orders...
        </div>
      ) : orders.length === 0 ? (
        <div className="p-8 text-center text-sm text-(--e-muted)">
          No orders match the current filter.
        </div>
      ) : (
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
                      const cfTag =
                        ord.order_intent === 'close' || ord.order_type?.toLowerCase() === 'debit'
                          ? 'DB'
                          : 'CR'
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
      )}
    </div>
  )
}
