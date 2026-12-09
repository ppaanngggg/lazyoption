import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Database, Loader2, Plus, Trash2 } from 'lucide-react'
import { api, type Experiment, type SignalLeg } from '../../lib/api'
import { formatCurrency, formatPct, STRATEGY_META } from '../signals/constants'
import { EquityCurveChart } from './EquityCurveChart'
import { MarketDataModal } from './MarketDataModal'
import { NewExperimentModal } from './NewExperimentModal'

type DetailTab = 'orders' | 'ledger' | 'signals' | 'config'

function formatLegsSummary(legs: SignalLeg[]): string {
  if (!legs || legs.length === 0) return '—'
  return legs
    .map((leg) => {
      const action = leg.action === 'sell' ? 'Sell' : 'Buy'
      const typeChar = leg.option_type === 'put' ? 'P' : 'C'
      const strikeStr = Number.isInteger(leg.strike) ? String(leg.strike) : leg.strike.toFixed(1)
      return `${action} ${strikeStr}${typeChar}`
    })
    .join(' / ')
}

function statusPillClass(status: string): string {
  const s = status.toLowerCase()
  if (s === 'completed' || s === 'filled') {
    return 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
  }
  if (s === 'running' || s === 'open' || s === 'pending') {
    return 'border-[var(--e-caution)]/35 bg-[var(--e-caution-fill)] text-[var(--e-caution)]'
  }
  if (s === 'failed' || s === 'rejected' || s === 'error') {
    return 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
  }
  return 'border-[var(--e-hairline)] bg-[var(--e-subtle)] text-[var(--e-muted)]'
}

export function ExperimentsView() {
  const queryClient = useQueryClient()
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [detailTab, setDetailTab] = useState<DetailTab>('orders')
  const [marketModalOpen, setMarketModalOpen] = useState(false)
  const [newExpOpen, setNewExpOpen] = useState(false)
  const [cloneSource, setCloneSource] = useState<Experiment | null>(null)

  const marketStatusQuery = useQuery({
    queryKey: ['market-data-status'],
    queryFn: api.getMarketDataStatus,
  })

  const experimentsQuery = useQuery({
    queryKey: ['experiments'],
    queryFn: api.getExperiments,
    refetchInterval: (query) => {
      const list = query.state.data ?? []
      return list.some((e) => e.status === 'running') ? 1500 : false
    },
  })

  const experiments = experimentsQuery.data ?? []

  useEffect(() => {
    if (experiments.length === 0) {
      setSelectedId(null)
      return
    }
    if (selectedId == null || !experiments.some((e) => e.id === selectedId)) {
      setSelectedId(experiments[0].id)
    }
  }, [experiments, selectedId])

  const selectedExp = useMemo(
    () => experiments.find((e) => e.id === selectedId) ?? null,
    [experiments, selectedId],
  )

  const expOrdersQuery = useQuery({
    queryKey: ['experiment-orders', selectedExp?.id, selectedExp?.status],
    queryFn: () => api.getExperimentOrders(selectedExp!.id),
    enabled: Boolean(selectedExp && selectedExp.status === 'completed'),
  })

  const expSignalsQuery = useQuery({
    queryKey: ['experiment-signals', selectedExp?.id, selectedExp?.status],
    queryFn: () => api.getExperimentSignals(selectedExp!.id),
    enabled: Boolean(selectedExp && selectedExp.status === 'completed'),
  })

  const expLedgerQuery = useQuery({
    queryKey: ['experiment-ledger', selectedExp?.id, selectedExp?.status],
    queryFn: () => api.getExperimentLedger(selectedExp!.id),
    enabled: Boolean(selectedExp && selectedExp.status === 'completed'),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: (_void, deletedId) => {
      queryClient.invalidateQueries({ queryKey: ['experiments'] })
      if (selectedId === deletedId) {
        setSelectedId(null)
      }
    },
  })

  const mStatus = marketStatusQuery.data

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-[var(--e-ink)]">
            Experiments &amp; Replay
          </h2>
          <p className="text-xs text-[var(--e-secondary)] mt-1">
            Accelerated offline strategy replay over Databento 1-minute OPRA data with full config &amp; trade history snapshots.
          </p>
        </div>

        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={() => setMarketModalOpen(true)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-surface)] hover:border-[var(--e-hairline-strong)] text-xs text-[var(--e-ink)] transition-colors"
          >
            <Database className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
            <span>Market Data</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setCloneSource(null)
              setNewExpOpen(true)
            }}
            className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>New Experiment</span>
          </button>
        </div>
      </div>

      {/* Market Lake Status Strip */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] px-4 py-2.5 flex flex-wrap items-center justify-between gap-3 text-xs">
        <div className="flex items-center gap-3 min-w-0">
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              mStatus?.exists ? 'bg-[var(--e-profit)]' : 'bg-[var(--e-caution)]'
            }`}
          />
          {mStatus?.exists ? (
            <span className="text-[var(--e-secondary)] truncate">
              Offline Lake:{' '}
              <span className="font-mono-num text-[var(--e-ink)]">
                {mStatus.symbols.join(', ')}
              </span>{' '}
              ·{' '}
              <span className="font-mono-num text-[var(--e-ink)]">
                {mStatus.min_date} → {mStatus.max_date}
              </span>{' '}
              ·{' '}
              <span className="font-mono-num text-[var(--e-muted)]">
                {mStatus.option_quote_files} option / {mStatus.underlying_files} equity files
              </span>
            </span>
          ) : (
            <span className="text-[var(--e-muted)]">
              No offline Databento Parquet data cached yet. Click <strong>Market Data</strong> to download or enable auto-download in a new experiment.
            </span>
          )}
        </div>
      </div>

      {/* Master-Detail Workspace */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        {/* Left: Saved Experiments List */}
        <div className="lg:col-span-4 rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
          <div className="px-4 py-3 border-b border-[var(--e-hairline)] flex items-center justify-between text-xs">
            <span className="font-medium text-[var(--e-ink)]">Saved Experiments</span>
            <span className="font-mono-num text-[var(--e-muted)]">{experiments.length}</span>
          </div>

          {experimentsQuery.isLoading ? (
            <div className="p-6 text-center text-xs text-[var(--e-muted)]">
              Loading experiments...
            </div>
          ) : experiments.length === 0 ? (
            <div className="p-6 text-center text-xs text-[var(--e-muted)] space-y-2">
              <p>No replay experiments saved yet.</p>
              <p>Run your first experiment to compare strategy configs &amp; equity curves.</p>
            </div>
          ) : (
            <div className="divide-y divide-[var(--e-hairline)] max-h-[72vh] overflow-y-auto">
              {experiments.map((exp) => {
                const active = exp.id === selectedExp?.id
                const retPositive = exp.total_return_pct >= 0
                return (
                  <div
                    key={exp.id}
                    onClick={() => setSelectedId(exp.id)}
                    className={`px-4 py-3 cursor-pointer transition-colors ${
                      active
                        ? 'bg-[var(--e-row-active)] shadow-[inset_2px_0_0_var(--e-ink)]'
                        : 'hover:bg-[var(--e-row-active)]'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-[var(--e-ink)] truncate">
                          {exp.name}
                        </div>
                        <div className="font-mono-num text-[11px] text-[var(--e-muted)] mt-0.5">
                          {exp.from_date} → {exp.to_date}
                        </div>
                      </div>
                      <span
                        className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase shrink-0 ${statusPillClass(
                          exp.status,
                        )}`}
                      >
                        {exp.status === 'running' && (
                          <Loader2 className="w-2.5 h-2.5 animate-spin" />
                        )}
                        {exp.status}
                      </span>
                    </div>

                    <div className="mt-2 flex items-center justify-between text-[11px] font-mono-num">
                      {exp.status === 'completed' ? (
                        <>
                          <span
                            className={
                              retPositive ? 'text-[var(--e-profit)]' : 'text-[var(--e-loss)]'
                            }
                          >
                            {retPositive ? '+' : ''}
                            {exp.total_return_pct.toFixed(2)}%
                          </span>
                          <span className="text-[var(--e-muted)]">
                            DD {exp.max_drawdown_pct.toFixed(2)}% · {exp.orders_filled} fills
                          </span>
                        </>
                      ) : (
                        <span className="text-[var(--e-muted)]">
                          {exp.strategies_snapshot.length} strategies · {exp.fill_model}
                        </span>
                      )}

                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          deleteMutation.mutate(exp.id)
                        }}
                        className="p-1 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-loss)] hover:bg-[var(--e-loss-fill)] transition-colors"
                        title="Delete experiment"
                      >
                        <Trash2 className="w-3 h-3" />
                      </button>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>

        {/* Right: Selected Experiment Detail */}
        <div className="lg:col-span-8 space-y-5">
          {!selectedExp ? (
            <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-10 text-center text-xs text-[var(--e-muted)]">
              Select an experiment from the left or click <strong>+ New Experiment</strong> to run a replay.
            </div>
          ) : (
            <>
              {/* Experiment Header Card */}
              <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-5 flex flex-wrap items-start justify-between gap-4">
                <div>
                  <div className="flex items-center gap-2.5">
                    <h3 className="font-serif-editorial text-xl font-normal text-[var(--e-ink)]">
                      {selectedExp.name}
                    </h3>
                    <span
                      className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase ${statusPillClass(
                        selectedExp.status,
                      )}`}
                    >
                      {selectedExp.status === 'running' && (
                        <Loader2 className="w-2.5 h-2.5 animate-spin" />
                      )}
                      {selectedExp.status}
                    </span>
                  </div>
                  <div className="font-mono-num text-[11px] text-[var(--e-muted)] mt-1">
                    {selectedExp.from_date} → {selectedExp.to_date} · {selectedExp.fill_model} fill ·{' '}
                    {selectedExp.elapsed_ms} ms · Created {selectedExp.created_at}
                  </div>
                  {selectedExp.status === 'failed' && selectedExp.error_msg && (
                    <div className="mt-2.5 rounded-[var(--r-sm)] border border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] px-3 py-2 text-xs text-[var(--e-loss)]">
                      {selectedExp.error_msg}
                    </div>
                  )}
                </div>

                <button
                  type="button"
                  onClick={() => {
                    setCloneSource(selectedExp)
                    setNewExpOpen(true)
                  }}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs text-[var(--e-ink)] transition-colors"
                >
                  <Copy className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
                  <span>Clone &amp; Re-run</span>
                </button>
              </div>

              {selectedExp.status === 'completed' && (
                <>
                  {/* 6 KPI Summary Cards */}
                  <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
                    <KpiCard
                      label="Final Equity"
                      value={formatCurrency(selectedExp.final_equity)}
                      sub={`Start ${formatCurrency(selectedExp.initial_equity)}`}
                    />
                    <KpiCard
                      label="Total / Annualized"
                      value={`${selectedExp.total_return_pct >= 0 ? '+' : ''}${selectedExp.total_return_pct.toFixed(2)}%`}
                      sub={`Ann. ${selectedExp.annualized_return_pct.toFixed(2)}%`}
                      tone={selectedExp.total_return_pct >= 0 ? 'profit' : 'loss'}
                    />
                    <KpiCard
                      label="Max Drawdown"
                      value={`-${selectedExp.max_drawdown_pct.toFixed(2)}%`}
                      sub={`${selectedExp.scan_runs} scan runs`}
                      tone={selectedExp.max_drawdown_pct > 0 ? 'loss' : 'neutral'}
                    />
                    <KpiCard
                      label="Realized / Unrealized"
                      value={formatCurrency(selectedExp.realized_pl)}
                      sub={`Unreal. ${formatCurrency(selectedExp.unrealized_pl)}`}
                      tone={selectedExp.realized_pl >= 0 ? 'profit' : 'loss'}
                    />
                    <KpiCard
                      label="Orders (P / F / E)"
                      value={`${selectedExp.orders_placed} / ${selectedExp.orders_filled} / ${selectedExp.orders_expired}`}
                      sub={`Fees ${formatCurrency(selectedExp.total_commissions)}`}
                    />
                    <KpiCard
                      label="Settled (Exp / Asgn)"
                      value={`${selectedExp.expirations} / ${selectedExp.assignments}`}
                      sub={`${selectedExp.total_signals} signals`}
                    />
                  </div>

                  {/* Equity Curve */}
                  <EquityCurveChart
                    points={selectedExp.equity_curve}
                    initialEquity={selectedExp.initial_equity}
                  />
                </>
              )}

              {/* Sub-tabs for complete records */}
              <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden">
                <div className="px-4 border-b border-[var(--e-hairline)] flex items-center gap-4">
                  {(
                    [
                      ['orders', 'Orders'],
                      ['ledger', 'Ledger'],
                      ['signals', 'Signals'],
                      ['config', 'Config & Snapshot'],
                    ] as [DetailTab, string][]
                  ).map(([tabId, label]) => {
                    const active = detailTab === tabId
                    return (
                      <button
                        key={tabId}
                        type="button"
                        onClick={() => setDetailTab(tabId)}
                        className={`py-2.5 text-xs border-b-2 transition-colors ${
                          active
                            ? 'border-[var(--e-ink)] text-[var(--e-ink)] font-medium'
                            : 'border-transparent text-[var(--e-muted)] hover:text-[var(--e-ink)]'
                        }`}
                      >
                        {label}
                      </button>
                    )
                  })}
                </div>

                <div className="p-4 overflow-x-auto">
                  {detailTab === 'orders' && (
                    <OrdersTable
                      loading={expOrdersQuery.isLoading}
                      orders={expOrdersQuery.data ?? []}
                    />
                  )}
                  {detailTab === 'ledger' && (
                    <LedgerTable
                      loading={expLedgerQuery.isLoading}
                      events={expLedgerQuery.data ?? []}
                    />
                  )}
                  {detailTab === 'signals' && (
                    <SignalsTable
                      loading={expSignalsQuery.isLoading}
                      signals={expSignalsQuery.data?.signals ?? []}
                    />
                  )}
                  {detailTab === 'config' && <ConfigSnapshotPanel exp={selectedExp} />}
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {marketModalOpen && (
        <MarketDataModal status={mStatus} onClose={() => setMarketModalOpen(false)} />
      )}
      {newExpOpen && (
        <NewExperimentModal
          marketStatus={mStatus}
          initialExperiment={cloneSource}
          onCreated={(exp) => setSelectedId(exp.id)}
          onClose={() => setNewExpOpen(false)}
        />
      )}
    </div>
  )
}

function KpiCard({
  label,
  value,
  sub,
  tone = 'neutral',
}: {
  label: string
  value: string
  sub: string
  tone?: 'neutral' | 'profit' | 'loss'
}) {
  const valueClass =
    tone === 'profit'
      ? 'text-[var(--e-profit)]'
      : tone === 'loss'
        ? 'text-[var(--e-loss)]'
        : 'text-[var(--e-ink)]'

  return (
    <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] px-3.5 py-3">
      <div className="text-[11px] text-[var(--e-muted)]">{label}</div>
      <div className={`font-mono-num text-base font-medium mt-1 ${valueClass}`}>{value}</div>
      <div className="font-mono-num text-[11px] text-[var(--e-secondary)] mt-0.5">{sub}</div>
    </div>
  )
}

function OrdersTable({
  loading,
  orders,
}: {
  loading: boolean
  orders: Awaited<ReturnType<typeof api.getExperimentOrders>>
}) {
  if (loading) return <div className="text-xs text-[var(--e-muted)] py-4">Loading orders...</div>
  if (orders.length === 0) {
    return <div className="text-xs text-[var(--e-muted)] py-4">No orders placed in this experiment.</div>
  }
  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-[var(--e-hairline)] text-[11px] text-[var(--e-muted)]">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Strategy</th>
          <th className="py-2 pr-3 font-medium">Symbol / Legs</th>
          <th className="py-2 pr-3 font-medium">Exp</th>
          <th className="py-2 pr-3 font-medium text-right">Limit / Fill</th>
          <th className="py-2 pr-3 font-medium text-right">Collateral</th>
          <th className="py-2 font-medium">Status</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--e-hairline)]">
        {orders.map((o) => (
          <tr key={o.id} className="hover:bg-[var(--e-row-active)]">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-[var(--e-muted)] whitespace-nowrap">
              {o.created_at}
            </td>
            <td className="py-2 pr-3 text-[var(--e-ink)]">{o.strategy_name || '—'}</td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-ink)]">
              {o.symbol} · {formatLegsSummary(o.legs)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-secondary)]">{o.expiration}</td>
            <td className="py-2 pr-3 font-mono-num text-right text-[var(--e-ink)]">
              ${o.limit_price.toFixed(2)} / ${o.avg_fill_price.toFixed(2)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-[var(--e-secondary)]">
              {formatCurrency(o.collateral)}
            </td>
            <td className="py-2">
              <span
                className={`inline-block px-1.5 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase ${statusPillClass(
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
  )
}

function SignalsTable({
  loading,
  signals,
}: {
  loading: boolean
  signals: Awaited<ReturnType<typeof api.getExperimentSignals>>['signals']
}) {
  if (loading) return <div className="text-xs text-[var(--e-muted)] py-4">Loading signals...</div>
  if (signals.length === 0) {
    return <div className="text-xs text-[var(--e-muted)] py-4">No signals generated in this experiment.</div>
  }
  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-[var(--e-hairline)] text-[11px] text-[var(--e-muted)]">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Symbol</th>
          <th className="py-2 pr-3 font-medium">Structure</th>
          <th className="py-2 pr-3 font-medium">Legs</th>
          <th className="py-2 pr-3 font-medium">Exp (DTE)</th>
          <th className="py-2 pr-3 font-medium text-right">Credit</th>
          <th className="py-2 font-medium text-right">Ann. Return</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--e-hairline)]">
        {signals.map((sig) => (
          <tr key={sig.id} className="hover:bg-[var(--e-row-active)]">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-[var(--e-muted)] whitespace-nowrap">
              {sig.created_at}
            </td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-ink)]">
              {sig.symbol}{' '}
              <span className="text-[var(--e-muted)]">@ ${sig.underlying_price.toFixed(2)}</span>
            </td>
            <td className="py-2 pr-3 text-[var(--e-secondary)]">
              {STRATEGY_META[sig.structure]?.label ?? sig.structure}
            </td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-ink)]">
              {formatLegsSummary(sig.legs)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-secondary)]">
              {sig.expiration} ({sig.dte}d)
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-[var(--e-ink)]">
              ${sig.net_credit.toFixed(2)}
            </td>
            <td className="py-2 font-mono-num text-right text-[var(--e-profit)]">
              {formatPct(sig.annual_return)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function ConfigSnapshotPanel({ exp }: { exp: Experiment }) {
  return (
    <div className="space-y-5 text-xs">
      <div>
        <h4 className="font-medium text-[var(--e-ink)] mb-2">Experiment Parameters</h4>
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 font-mono-num text-[11px]">
          <div className="p-2.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)]">
            <div className="text-[var(--e-muted)]">Initial Cash</div>
            <div className="text-[var(--e-ink)] mt-0.5">{formatCurrency(exp.initial_cash)}</div>
          </div>
          <div className="p-2.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)]">
            <div className="text-[var(--e-muted)]">Fill / Step</div>
            <div className="text-[var(--e-ink)] mt-0.5">
              {exp.fill_model} / {exp.step_mode}
            </div>
          </div>
          <div className="p-2.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)]">
            <div className="text-[var(--e-muted)]">Comm / Slippage</div>
            <div className="text-[var(--e-ink)] mt-0.5">
              ${exp.commission.toFixed(2)} / ${exp.slippage.toFixed(2)}
            </div>
          </div>
          <div className="p-2.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)]">
            <div className="text-[var(--e-muted)]">Cron / Rate</div>
            <div className="text-[var(--e-ink)] mt-0.5">
              {exp.cron_spec} · {(exp.risk_free_rate * 100).toFixed(2)}%
            </div>
          </div>
        </div>
      </div>

      <div>
        <h4 className="font-medium text-[var(--e-ink)] mb-2">
          Frozen Strategy Snapshot ({exp.strategies_snapshot.length})
        </h4>
        <table className="w-full text-left text-xs border-collapse">
          <thead>
            <tr className="border-b border-[var(--e-hairline)] text-[11px] text-[var(--e-muted)]">
              <th className="py-2 pr-3 font-medium">Name</th>
              <th className="py-2 pr-3 font-medium">Structure</th>
              <th className="py-2 pr-3 font-medium">Symbols</th>
              <th className="py-2 pr-3 font-medium">DTE</th>
              <th className="py-2 pr-3 font-medium">Delta</th>
              <th className="py-2 font-medium">Min Ann. Return</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--e-hairline)]">
            {exp.strategies_snapshot.map((st, idx) => (
              <tr key={`${st.id}-${idx}`}>
                <td className="py-2 pr-3 text-[var(--e-ink)]">{st.name}</td>
                <td className="py-2 pr-3 font-mono-num uppercase text-[var(--e-secondary)]">
                  {st.structure}
                </td>
                <td className="py-2 pr-3 font-mono-num text-[var(--e-ink)]">
                  {st.symbols.join(', ') || 'Auto CC'}
                </td>
                <td className="py-2 pr-3 font-mono-num text-[var(--e-secondary)]">
                  {st.min_dte}–{st.max_dte}d
                </td>
                <td className="py-2 pr-3 font-mono-num text-[var(--e-secondary)]">
                  {st.min_delta.toFixed(2)}–{st.max_delta.toFixed(2)}
                </td>
                <td className="py-2 font-mono-num text-[var(--e-profit)]">
                  {formatPct(st.min_annual_return)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {exp.final_positions.length > 0 && (
        <div>
          <h4 className="font-medium text-[var(--e-ink)] mb-2">
            Ending Positions ({exp.final_positions.length})
          </h4>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono-num text-[11px]">
            {exp.final_positions.map((pos) => (
              <div
                key={pos.symbol}
                className="p-2.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] flex items-center justify-between"
              >
                <span className="text-[var(--e-ink)]">{pos.symbol}</span>
                <span className="text-[var(--e-secondary)]">
                  Qty {pos.quantity} · Basis {formatCurrency(pos.cost_basis)}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function LedgerTable({
  loading,
  events,
}: {
  loading: boolean
  events: Awaited<ReturnType<typeof api.getExperimentLedger>>
}) {
  if (loading) return <div className="text-xs text-[var(--e-muted)] py-4">Loading ledger...</div>
  if (events.length === 0) {
    return (
      <div className="text-xs text-[var(--e-muted)] py-4">
        No settlement or cashflow events recorded in this experiment.
      </div>
    )
  }

  const eventPill = (eventType: string) => {
    switch (eventType) {
      case 'expire_otm':
        return 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
      case 'assign_put':
      case 'assign_call':
      case 'spread_settle':
        return 'border-[var(--e-caution)]/35 bg-[var(--e-caution-fill)] text-[var(--e-caution)]'
      default:
        return 'border-[var(--e-hairline)] bg-[var(--e-subtle)] text-[var(--e-secondary)]'
    }
  }

  const formatSignedCurrency = (val: number) => {
    if (Math.abs(val) < 0.005) return '—'
    return `${val > 0 ? '+' : '-'}${formatCurrency(Math.abs(val))}`
  }

  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-[var(--e-hairline)] text-[11px] text-[var(--e-muted)]">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Event</th>
          <th className="py-2 pr-3 font-medium">Contract</th>
          <th className="py-2 pr-3 font-medium text-right">Spot</th>
          <th className="py-2 pr-3 font-medium text-right">Cash Δ</th>
          <th className="py-2 pr-3 font-medium text-right">Realized P&amp;L Δ</th>
          <th className="py-2 pr-3 font-medium text-right">Cash After</th>
          <th className="py-2 font-medium">Note</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--e-hairline)]">
        {events.map((ev) => (
          <tr key={ev.id} className="hover:bg-[var(--e-row-active)]">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-[var(--e-muted)] whitespace-nowrap">
              {ev.timestamp}
            </td>
            <td className="py-2 pr-3">
              <span
                className={`inline-block px-1.5 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase ${eventPill(
                  ev.event_type,
                )}`}
              >
                {ev.event_type}
              </span>
            </td>
            <td className="py-2 pr-3 font-mono-num text-[var(--e-ink)] whitespace-nowrap">
              {ev.contract_symbol || ev.symbol}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-[var(--e-secondary)]">
              {ev.underlying_price > 0 ? `$${ev.underlying_price.toFixed(2)}` : '—'}
            </td>
            <td
              className={`py-2 pr-3 font-mono-num text-right ${
                ev.cash_delta > 0
                  ? 'text-[var(--e-profit)]'
                  : ev.cash_delta < 0
                    ? 'text-[var(--e-loss)]'
                    : 'text-[var(--e-muted)]'
              }`}
            >
              {formatSignedCurrency(ev.cash_delta)}
            </td>
            <td
              className={`py-2 pr-3 font-mono-num text-right ${
                ev.realized_pl_delta > 0
                  ? 'text-[var(--e-profit)]'
                  : ev.realized_pl_delta < 0
                    ? 'text-[var(--e-loss)]'
                    : 'text-[var(--e-muted)]'
              }`}
            >
              {formatSignedCurrency(ev.realized_pl_delta)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-[var(--e-ink)]">
              {formatCurrency(ev.cash_after)}
            </td>
            <td className="py-2 text-[11px] text-[var(--e-secondary)]">{ev.note}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
