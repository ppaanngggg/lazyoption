import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Copy, Loader2 } from 'lucide-react'
import { api, type Experiment } from '../../lib/api'
import { formatCurrency, statusBadgeClass } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { EquityCurveChart } from './EquityCurveChart'
import {
  ExperimentConfigSnapshot,
  ExperimentLedgerTable,
  ExperimentOrdersTable,
  ExperimentSignalsTable,
} from './ExperimentTables'

type DetailTab = 'orders' | 'ledger' | 'signals' | 'config'

interface ExperimentDetailProps {
  experiment: Experiment | null
  onClone: (exp: Experiment) => void
}

export function ExperimentDetail({ experiment, onClone }: ExperimentDetailProps) {
  const [detailTab, setDetailTab] = useState<DetailTab>('orders')

  const expOrdersQuery = useQuery({
    queryKey: queryKeys.experimentOrders(experiment?.id, experiment?.status),
    queryFn: () => api.getExperimentOrders(experiment!.id),
    enabled: Boolean(experiment && experiment.status === 'completed'),
  })

  const expSignalsQuery = useQuery({
    queryKey: queryKeys.experimentSignals(experiment?.id, experiment?.status),
    queryFn: () => api.getExperimentSignals(experiment!.id),
    enabled: Boolean(experiment && experiment.status === 'completed'),
  })

  const expLedgerQuery = useQuery({
    queryKey: queryKeys.experimentLedger(experiment?.id, experiment?.status),
    queryFn: () => api.getExperimentLedger(experiment!.id),
    enabled: Boolean(experiment && experiment.status === 'completed'),
  })

  if (!experiment) {
    return (
      <div className="lg:col-span-8 space-y-5">
        <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-10 text-center text-xs text-[var(--e-muted)]">
          Select an experiment from the left or click <strong>+ New Experiment</strong> to run a
          replay.
        </div>
      </div>
    )
  }

  return (
    <div className="lg:col-span-8 space-y-5">
      {/* Experiment Header Card */}
      <div className="rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-5 flex flex-wrap items-start justify-between gap-4">
        <div>
          <div className="flex items-center gap-2.5">
            <h3 className="font-serif-editorial text-xl font-normal text-[var(--e-ink)]">
              {experiment.name}
            </h3>
            <span
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase ${statusBadgeClass(
                experiment.status,
              )}`}
            >
              {experiment.status === 'running' && (
                <Loader2 className="w-2.5 h-2.5 animate-spin" />
              )}
              {experiment.status}
            </span>
          </div>
          <div className="font-mono-num text-[11px] text-[var(--e-muted)] mt-1">
            {experiment.from_date} → {experiment.to_date} · {experiment.fill_model} fill ·{' '}
            {experiment.elapsed_ms} ms · Created {experiment.created_at}
          </div>
          {experiment.status === 'failed' && experiment.error_msg && (
            <div className="mt-2.5 rounded-[var(--r-sm)] border border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] px-3 py-2 text-xs text-[var(--e-loss)]">
              {experiment.error_msg}
            </div>
          )}
        </div>

        <button
          type="button"
          onClick={() => onClone(experiment)}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs text-[var(--e-ink)] transition-colors"
        >
          <Copy className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
          <span>Clone &amp; Re-run</span>
        </button>
      </div>

      {experiment.status === 'completed' && (
        <>
          {/* 6 KPI Summary Cards */}
          <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
            <KpiCard
              label="Final Equity"
              value={formatCurrency(experiment.final_equity)}
              sub={`Start ${formatCurrency(experiment.initial_equity)}`}
            />
            <KpiCard
              label="Total / Annualized"
              value={`${experiment.total_return_pct >= 0 ? '+' : ''}${experiment.total_return_pct.toFixed(2)}%`}
              sub={`Ann. ${experiment.annualized_return_pct.toFixed(2)}%`}
              tone={experiment.total_return_pct >= 0 ? 'profit' : 'loss'}
            />
            <KpiCard
              label="Max Drawdown"
              value={`-${experiment.max_drawdown_pct.toFixed(2)}%`}
              sub={`${experiment.scan_runs} scan runs`}
              tone={experiment.max_drawdown_pct > 0 ? 'loss' : 'neutral'}
            />
            <KpiCard
              label="Realized / Unrealized"
              value={formatCurrency(experiment.realized_pl)}
              sub={`Unreal. ${formatCurrency(experiment.unrealized_pl)}`}
              tone={experiment.realized_pl >= 0 ? 'profit' : 'loss'}
            />
            <KpiCard
              label="Orders (P / F / E)"
              value={`${experiment.orders_placed} / ${experiment.orders_filled} / ${experiment.orders_expired}`}
              sub={`Fees ${formatCurrency(experiment.total_commissions)}`}
            />
            <KpiCard
              label="Settled (Exp / Asgn)"
              value={`${experiment.expirations} / ${experiment.assignments}`}
              sub={`${experiment.total_signals} signals`}
            />
          </div>

          {/* Equity Curve */}
          <EquityCurveChart
            points={experiment.equity_curve}
            initialEquity={experiment.initial_equity}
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
            <ExperimentOrdersTable
              loading={expOrdersQuery.isLoading}
              orders={expOrdersQuery.data ?? []}
            />
          )}
          {detailTab === 'ledger' && (
            <ExperimentLedgerTable
              loading={expLedgerQuery.isLoading}
              events={expLedgerQuery.data ?? []}
            />
          )}
          {detailTab === 'signals' && (
            <ExperimentSignalsTable
              loading={expSignalsQuery.isLoading}
              signals={expSignalsQuery.data?.signals ?? []}
            />
          )}
          {detailTab === 'config' && <ExperimentConfigSnapshot exp={experiment} />}
        </div>
      </div>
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
