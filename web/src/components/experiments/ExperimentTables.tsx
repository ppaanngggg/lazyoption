import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BookmarkPlus, Check, ChevronRight } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, type Experiment, type Strategy } from '../../lib/api'
import {
  formatCurrency,
  formatETDateTime,
  formatLegsSummary,
  formatPct,
  formatSignedCurrency,
  getStrategyMeta,
  pnlToneClass,
  statusBadgeClass,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import {
  formatExitChip,
  formatFilterChip,
  formatSpecDTE,
  formatSpecShortDelta,
} from '../../lib/strategyMeta'
import { StrategyDrawer } from '../signals/StrategyDrawer'
import { formatSpecSchedule, formatSpecSizing } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { PaginationBar } from '../ui/PaginationBar'
import { SegmentedControl, type SegmentedOption } from '../ui/SegmentedControl'
import { StatePanel } from '../ui/StatePanel'

const PAGE_SIZE = 50

const ORDER_STATUS_OPTIONS: readonly SegmentedOption<string>[] = [
  { value: 'all', label: 'All' },
  { value: 'filled', label: 'Filled' },
  { value: 'canceled', label: 'Canceled' },
  { value: 'expired', label: 'Expired' },
  { value: 'rejected', label: 'Rejected' },
]

const SIGNAL_SORT_OPTIONS: readonly SegmentedOption<'time' | 'annual_return' | 'net_credit'>[] = [
  { value: 'time', label: 'Time' },
  { value: 'net_credit', label: 'Credit' },
  { value: 'annual_return', label: 'Ann. Return' },
]

const LEDGER_EVENT_OPTIONS: readonly SegmentedOption<string>[] = [
  { value: 'all', label: 'All' },
  { value: 'fill', label: 'Fill' },
  { value: 'spread_settle', label: 'Spread Settle' },
  { value: 'expire_otm', label: 'Expire OTM' },
  { value: 'assign_put', label: 'Assign Put' },
  { value: 'assign_call', label: 'Assign Call' },
]

export function ExperimentOrdersTable({
  experimentId,
  experimentStatus,
}: {
  experimentId: number
  experimentStatus: string
}) {
  const [statusFilter, setStatusFilter] = useState('all')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')
  const [offset, setOffset] = useState(0)

  const ordersParams = {
    status: statusFilter,
    sort_dir: sortDir,
    limit: PAGE_SIZE,
    offset,
  }
  const ordersQuery = useQuery({
    queryKey: queryKeys.experimentOrders(experimentId, experimentStatus, ordersParams),
    queryFn: () => api.getExperimentOrders(experimentId, ordersParams),
    enabled: experimentStatus === 'completed',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const orders = ordersQuery.data?.items ?? []
  const total = ordersQuery.data?.total ?? 0
  const limit = ordersQuery.data?.limit ?? PAGE_SIZE
  const currentOffset = ordersQuery.data?.offset ?? offset
  const hasMore = ordersQuery.data?.has_more ?? false

  return (
    <div
      className={`space-y-3 ${
        ordersQuery.isPlaceholderData ? 'opacity-60 transition-opacity' : 'transition-opacity'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SegmentedControl
          value={statusFilter}
          options={ORDER_STATUS_OPTIONS}
          onChange={(next) => {
            setStatusFilter(next)
            setOffset(0)
          }}
          size="xs"
          ariaLabel="Filter experiment orders by status"
          className="flex-wrap"
        />

        <div className="inline-flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))
              setOffset(0)
            }}
            className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
          >
            Time: {sortDir === 'desc' ? 'Newest ↓' : 'Oldest ↑'}
          </button>
        </div>
      </div>

      {ordersQuery.isLoading && !ordersQuery.data ? (
        <StatePanel kind="loading" compact message="Loading orders…" />
      ) : ordersQuery.isError && !ordersQuery.data ? (
        <StatePanel
          kind="error"
          title="Failed to load orders"
          error={ordersQuery.error}
          onRetry={() => void ordersQuery.refetch()}
        />
      ) : orders.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">No orders match this filter.</div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (ET)</th>
                <th className="py-2 pr-3 font-medium">Strategy</th>
                <th className="py-2 pr-3 font-medium">Symbol / Legs</th>
                <th className="py-2 pr-3 font-medium">Exp</th>
                <th className="py-2 pr-3 font-medium text-right">Price / Fill</th>
                <th className="py-2 pr-3 font-medium text-right">Collateral</th>
                <th className="py-2 font-medium">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {orders.map((o) => (
                <tr key={o.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {formatETDateTime(o.created_at)}
                  </td>
                  <td className="py-2 pr-3 text-(--e-ink)">{o.strategy_name || '—'}</td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {o.symbol} · {formatLegsSummary(o.legs)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">{o.expiration}</td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink) whitespace-nowrap">
                    {(() => {
                      const cfTag =
                        o.order_intent === 'close' || o.order_type?.toLowerCase() === 'debit'
                          ? 'DB'
                          : 'CR'
                      const isMarket = o.order_type?.toLowerCase() === 'market'
                      return (
                        <>
                          <span>
                            {isMarket ? 'Market' : `$${o.limit_price.toFixed(2)} ${cfTag}`}
                          </span>
                          {o.avg_fill_price > 0 && (
                            <span className="text-(--e-profit) ml-1.5">
                              / ${o.avg_fill_price.toFixed(2)} {cfTag}
                            </span>
                          )}
                        </>
                      )
                    })()}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
                    {formatCurrency(o.collateral)}
                  </td>
                  <td className="py-2">
                    <span
                      className={`inline-block px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                        o.status,
                      )}`}
                    >
                      {o.status}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={currentOffset}
            hasMore={hasMore}
            itemLabel="orders"
            onOffsetChange={setOffset}
          />
        </>
      )}
    </div>
  )
}

export function ExperimentSignalsTable({
  experimentId,
  experimentStatus,
}: {
  experimentId: number
  experimentStatus: string
}) {
  const [sortBy, setSortBy] = useState<'time' | 'annual_return' | 'net_credit'>('time')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')
  const [offset, setOffset] = useState(0)

  const signalsParams = {
    sort_by: sortBy,
    sort_dir: sortDir,
    limit: PAGE_SIZE,
    offset,
  }
  const signalsQuery = useQuery({
    queryKey: queryKeys.experimentSignals(experimentId, experimentStatus, signalsParams),
    queryFn: () => api.getExperimentSignals(experimentId, signalsParams),
    enabled: experimentStatus === 'completed',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const signals = signalsQuery.data?.items ?? []
  const total = signalsQuery.data?.total ?? 0
  const limit = signalsQuery.data?.limit ?? PAGE_SIZE
  const currentOffset = signalsQuery.data?.offset ?? offset
  const hasMore = signalsQuery.data?.has_more ?? false

  return (
    <div
      className={`space-y-3 ${
        signalsQuery.isPlaceholderData ? 'opacity-60 transition-opacity' : 'transition-opacity'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SegmentedControl
          value={sortBy}
          options={SIGNAL_SORT_OPTIONS}
          onChange={(next) => {
            setSortBy(next)
            setOffset(0)
          }}
          size="xs"
          ariaLabel="Sort experiment signals"
        />
        <button
          type="button"
          onClick={() => {
            setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))
            setOffset(0)
          }}
          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          {sortDir === 'desc' ? 'Desc ↓' : 'Asc ↑'}
        </button>
      </div>

      {signalsQuery.isLoading && !signalsQuery.data ? (
        <StatePanel kind="loading" compact message="Loading signals…" />
      ) : signalsQuery.isError && !signalsQuery.data ? (
        <StatePanel
          kind="error"
          title="Failed to load signals"
          error={signalsQuery.error}
          onRetry={() => void signalsQuery.refetch()}
        />
      ) : signals.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">
          No signals generated in this experiment.
        </div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (ET)</th>
                <th className="py-2 pr-3 font-medium">Symbol</th>
                <th className="py-2 pr-3 font-medium">Structure</th>
                <th className="py-2 pr-3 font-medium">Legs</th>
                <th className="py-2 pr-3 font-medium">Exp (DTE)</th>
                <th className="py-2 pr-3 font-medium text-right">Credit</th>
                <th className="py-2 font-medium text-right">Ann. Return</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {signals.map((sig) => (
                <tr key={sig.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {formatETDateTime(sig.created_at)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {sig.symbol}{' '}
                    <span className="text-(--e-muted)">@ ${sig.underlying_price.toFixed(2)}</span>
                  </td>
                  <td className="py-2 pr-3 text-(--e-secondary)">
                    {getStrategyMeta(sig.structure).label}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                    {formatLegsSummary(sig.legs)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">
                    {sig.expiration} ({sig.dte}d)
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
                    {formatCurrency(sig.net_credit)}
                  </td>
                  <td className="py-2 font-mono-num text-right text-(--e-profit)">
                    {formatPct(sig.annual_return)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={currentOffset}
            hasMore={hasMore}
            itemLabel="signals"
            onOffsetChange={setOffset}
          />
        </>
      )}
    </div>
  )
}

export function ExperimentConfigSnapshot({ exp }: { exp: Experiment }) {
  const queryClient = useQueryClient()
  const [savedKeys, setSavedKeys] = useState<Record<string, boolean>>({})
  const [inspectingKey, setInspectingKey] = useState<string | null>(null)

  const promoteMutation = useMutation({
    mutationFn: async ({ key, st }: { key: string; st: Strategy }) => {
      await api.createStrategy({
        name: st.name,
        structure: st.structure,
        spec: st.spec,
      })
      return key
    },
    onSuccess: (key) => {
      setSavedKeys((prev) => ({ ...prev, [key]: true }))
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
  })

  // Reset local state when navigating between experiments.
  const resetPromote = promoteMutation.reset
  useEffect(() => {
    void exp.id
    setSavedKeys({})
    setInspectingKey(null)
    resetPromote()
  }, [exp.id, resetPromote])

  const inspectingStrategy = inspectingKey
    ? (exp.strategies_snapshot.find(
        (st) => `${st.id}-${st.name}-${st.structure}` === inspectingKey,
      ) ?? null)
    : null

  return (
    <>
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <span className="text-sm font-medium text-(--e-ink)">
              Setup &amp; Frozen Strategies
            </span>
            <span className="font-mono-num text-xs text-(--e-muted)">
              ({exp.strategies_snapshot.length})
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono-num text-xs text-(--e-secondary)">
            <span className="inline-flex items-center gap-1">
              <span>Initial Cash</span>
              <strong className="text-(--e-ink) font-medium">
                {formatCurrency(exp.initial_cash)}
              </strong>
              <InfoTip term="initial_cash" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Commission</span>
              <strong className="text-(--e-ink) font-medium">${exp.commission.toFixed(2)}</strong>
              <InfoTip term="commission" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Slippage</span>
              <strong className="text-(--e-ink) font-medium">
                {(exp.slippage ?? 0).toFixed(2)}
              </strong>
              <InfoTip term="slippage" />
            </span>
            <span className="inline-flex items-center gap-1">
              <span>Risk-Free Rate</span>
              <strong className="text-(--e-ink) font-medium">
                {(exp.risk_free_rate * 100).toFixed(2)}%
              </strong>
              <InfoTip term="risk_free_rate" />
            </span>
            {((exp.risk_policy?.max_open_positions ?? 0) > 0 ||
              (exp.risk_policy?.max_trades_per_day ?? 0) > 0) && (
              <span className="inline-flex items-center gap-1">
                <span>Portfolio Caps</span>
                <strong className="text-(--e-ink) font-medium">
                  {[
                    exp.risk_policy?.max_open_positions
                      ? `Max ${exp.risk_policy.max_open_positions} open`
                      : null,
                    exp.risk_policy?.max_trades_per_day
                      ? `${exp.risk_policy.max_trades_per_day}/day`
                      : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </strong>
                <InfoTip term="portfolio_risk" />
              </span>
            )}
          </div>
        </div>

        {promoteMutation.isError && (
          <div className="px-4 pt-3">
            <StatePanel
              kind="error"
              title="Failed to save strategy"
              error={promoteMutation.error}
            />
          </div>
        )}

        <div className="divide-y divide-(--e-hairline)">
          {exp.strategies_snapshot.map((st) => {
            const rowKey = `${st.id}-${st.name}-${st.structure}`
            const saved = Boolean(savedKeys[rowKey])
            const shortDelta = formatSpecShortDelta(st.spec)
            const deltaLabel =
              shortDelta === '—' || shortDelta === 'ATM' ? shortDelta : `Δ ${shortDelta}`
            return (
              <div
                key={rowKey}
                className="px-4 py-3 flex flex-wrap items-center justify-between gap-3 hover:bg-(--e-row-active) transition-colors"
              >
                <button
                  type="button"
                  onClick={() => setInspectingKey(rowKey)}
                  className="flex-1 min-w-0 text-left space-y-1 cursor-pointer"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium text-(--e-ink)">{st.name}</span>
                    {st.id < 0 && (
                      <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-muted)">
                        Backtest-only
                      </span>
                    )}
                    <span className="font-mono-num text-xs uppercase text-(--e-secondary)">
                      {getStrategyMeta(st.structure).label}
                    </span>
                    <span className="font-mono-num text-xs text-(--e-ink)">
                      {(st.spec?.symbols ?? []).join(', ') || 'No symbols'}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono-num text-xs text-(--e-muted)">
                    <span>{formatSpecDTE(st.spec)}</span>
                    <span>{deltaLabel}</span>
                    <span>{formatSpecSizing(st.spec)}</span>
                    <span>{formatSpecSchedule(st.spec)}</span>
                    {(st.spec?.filters ?? []).map((f) => {
                      const label = formatFilterChip(f)
                      return <span key={label}>{label}</span>
                    })}
                    {(st.spec?.exits?.length ?? 0) > 0 && (
                      <span>Exits: {(st.spec.exits ?? []).map(formatExitChip).join(' · ')}</span>
                    )}
                  </div>
                </button>

                <div className="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    disabled={saved || promoteMutation.isPending}
                    onClick={() => promoteMutation.mutate({ key: rowKey, st })}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs text-(--e-ink) disabled:opacity-60 transition-colors"
                    title="Save a copy to global Strategies (disabled & manual by default for safety)"
                  >
                    {saved ? (
                      <>
                        <Check className="w-3.5 h-3.5 text-(--e-profit)" />
                        <span>Saved</span>
                      </>
                    ) : (
                      <>
                        <BookmarkPlus className="w-3.5 h-3.5 text-(--e-secondary)" />
                        <span>Save to Strategies</span>
                      </>
                    )}
                  </button>

                  <button
                    type="button"
                    onClick={() => setInspectingKey(rowKey)}
                    className="inline-flex items-center gap-0.5 px-2 py-1.5 rounded-(--r-sm) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                  >
                    <span>Details</span>
                    <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>

        {exp.final_positions.length > 0 && (
          <div className="px-4 py-3 border-t border-(--e-hairline) bg-(--e-canvas) space-y-2">
            <div className="text-xs font-medium text-(--e-muted)">
              Ending Positions ({exp.final_positions.length})
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono-num text-xs">
              {exp.final_positions.map((pos) => (
                <div
                  key={pos.symbol}
                  className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) flex items-center justify-between"
                >
                  <span className="text-(--e-ink)">{pos.symbol}</span>
                  <span className="text-(--e-secondary)">
                    Qty {pos.quantity} · Basis {formatCurrency(pos.cost_basis)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

      <StrategyDrawer
        open={Boolean(inspectingStrategy && inspectingKey)}
        strategy={inspectingStrategy}
        mode="backtest"
        readOnly
        onClose={() => setInspectingKey(null)}
        footerLeft={
          inspectingStrategy && inspectingKey ? (
            <button
              type="button"
              disabled={Boolean(savedKeys[inspectingKey]) || promoteMutation.isPending}
              onClick={() => promoteMutation.mutate({ key: inspectingKey, st: inspectingStrategy })}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) disabled:opacity-60 transition-colors"
            >
              {savedKeys[inspectingKey] ? (
                <>
                  <Check className="w-4 h-4 text-(--e-profit)" />
                  <span>Saved to Strategies</span>
                </>
              ) : (
                <>
                  <BookmarkPlus className="w-4 h-4 text-(--e-secondary)" />
                  <span>Save to Strategies</span>
                </>
              )}
            </button>
          ) : null
        }
      />
    </>
  )
}

export function ExperimentLedgerTable({
  experimentId,
  experimentStatus,
  onTotalLoaded,
}: {
  experimentId: number
  experimentStatus: string
  onTotalLoaded?: (total: number) => void
}) {
  const [eventTypeFilter, setEventTypeFilter] = useState('all')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('asc')
  const [offset, setOffset] = useState(0)

  const ledgerParams = {
    event_type: eventTypeFilter,
    sort_dir: sortDir,
    limit: PAGE_SIZE,
    offset,
  }
  const ledgerQuery = useQuery({
    queryKey: queryKeys.experimentLedger(experimentId, experimentStatus, ledgerParams),
    queryFn: () => api.getExperimentLedger(experimentId, ledgerParams),
    enabled: experimentStatus === 'completed',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const events = ledgerQuery.data?.items ?? []
  const total = ledgerQuery.data?.total ?? 0
  const limit = ledgerQuery.data?.limit ?? PAGE_SIZE
  const currentOffset = ledgerQuery.data?.offset ?? offset
  const hasMore = ledgerQuery.data?.has_more ?? false

  useEffect(() => {
    if (eventTypeFilter === 'all' && ledgerQuery.data?.total !== undefined) {
      onTotalLoaded?.(ledgerQuery.data.total)
    }
  }, [eventTypeFilter, ledgerQuery.data?.total, onTotalLoaded])

  const eventPill = (eventType: string) => {
    switch (eventType) {
      case 'expire_otm':
        return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
      case 'assign_put':
      case 'assign_call':
      case 'spread_settle':
        return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
      default:
        return 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
    }
  }

  const formatDelta = (val: number) => {
    if (Math.abs(val) < 0.005) return '—'
    return formatSignedCurrency(val)
  }

  return (
    <div
      className={`space-y-3 ${
        ledgerQuery.isPlaceholderData ? 'opacity-60 transition-opacity' : 'transition-opacity'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SegmentedControl
          value={eventTypeFilter}
          options={LEDGER_EVENT_OPTIONS}
          onChange={(next) => {
            setEventTypeFilter(next)
            setOffset(0)
          }}
          size="xs"
          ariaLabel="Filter ledger events by type"
          className="flex-wrap"
        />

        <button
          type="button"
          onClick={() => {
            setSortDir((d) => (d === 'desc' ? 'asc' : 'desc'))
            setOffset(0)
          }}
          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          Time: {sortDir === 'desc' ? 'Newest ↓' : 'Oldest ↑'}
        </button>
      </div>

      {ledgerQuery.isLoading && !ledgerQuery.data ? (
        <StatePanel kind="loading" compact message="Loading ledger…" />
      ) : ledgerQuery.isError && !ledgerQuery.data ? (
        <StatePanel
          kind="error"
          title="Failed to load ledger"
          error={ledgerQuery.error}
          onRetry={() => void ledgerQuery.refetch()}
        />
      ) : events.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-4">
          No settlement or cashflow events match this filter.
        </div>
      ) : (
        <>
          <table className="w-full text-left text-sm border-collapse">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="py-2 pr-3 font-medium">Time (ET)</th>
                <th className="py-2 pr-3 font-medium">Event</th>
                <th className="py-2 pr-3 font-medium">Contract</th>
                <th className="py-2 pr-3 font-medium text-right">Spot</th>
                <th className="py-2 pr-3 font-medium text-right">Cash Δ</th>
                <th className="py-2 pr-3 font-medium text-right">Realized P&amp;L Δ</th>
                <th className="py-2 pr-3 font-medium text-right">Cash After</th>
                <th className="py-2 font-medium">Note</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {events.map((ev) => (
                <tr key={ev.id} className="hover:bg-(--e-row-active)">
                  <td className="py-2.5 pr-3 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                    {formatETDateTime(ev.timestamp)}
                  </td>
                  <td className="py-2.5 pr-3">
                    <span
                      className={`inline-block px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${eventPill(
                        ev.event_type,
                      )}`}
                    >
                      {ev.event_type}
                    </span>
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-(--e-ink) whitespace-nowrap">
                    {ev.contract_symbol || ev.symbol}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
                    {ev.underlying_price > 0 ? `$${ev.underlying_price.toFixed(2)}` : '—'}
                  </td>
                  <td
                    className={`py-2 pr-3 font-mono-num text-right ${pnlToneClass(ev.cash_delta)}`}
                  >
                    {formatDelta(ev.cash_delta)}
                  </td>
                  <td
                    className={`py-2 pr-3 font-mono-num text-right ${pnlToneClass(ev.realized_pl_delta)}`}
                  >
                    {formatDelta(ev.realized_pl_delta)}
                  </td>
                  <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
                    {formatCurrency(ev.cash_after)}
                  </td>
                  <td className="py-2.5 text-xs text-(--e-secondary)">{ev.note}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <PaginationBar
            total={total}
            limit={limit}
            offset={currentOffset}
            hasMore={hasMore}
            itemLabel="events"
            onOffsetChange={setOffset}
          />
        </>
      )}
    </div>
  )
}
