import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Copy, Loader2, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { api } from '../../lib/api'
import { formatCurrency, statusBadgeClass } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, parsePositiveInt } from '../../lib/routing'
import { EquityCurveChart } from './EquityCurveChart'
import {
  ExperimentConfigSnapshot,
  ExperimentLedgerTable,
  ExperimentOrdersTable,
  ExperimentSignalsTable,
} from './ExperimentTables'
import { NewExperimentModal } from './NewExperimentModal'

const DETAIL_TABS = ['orders', 'ledger', 'signals', 'config'] as const
type DetailTab = (typeof DETAIL_TABS)[number]

export function ExperimentDetailView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { experimentId: experimentIdParam } = useParams<{ experimentId: string }>()
  const expId = parsePositiveInt(experimentIdParam)
  const [searchParams, setSearchParams] = useSearchParams()
  const detailTab = parseEnumParam<DetailTab>(searchParams.get('tab'), DETAIL_TABS, 'orders')
  const [cloneOpen, setCloneOpen] = useState(false)

  const setDetailTab = (tab: DetailTab) => {
    setSearchParams((prev) => mergeSearchParams(prev, { tab: tab === 'orders' ? null : tab }), {
      replace: false,
    })
  }

  const expQuery = useQuery({
    queryKey: queryKeys.experiment(expId ?? 0),
    queryFn: () => api.getExperiment(expId as number),
    enabled: expId !== null,
    refetchInterval: (query) => (query.state.data?.status === 'running' ? 1500 : false),
  })

  const experiment = expQuery.data ?? null
  const expCompleted = Boolean(expId && experiment?.status === 'completed')

  const expOrdersQuery = useQuery({
    queryKey: queryKeys.experimentOrders(expId ?? undefined, experiment?.status),
    queryFn: () => api.getExperimentOrders(expId as number),
    enabled: expCompleted,
  })

  const expSignalsQuery = useQuery({
    queryKey: queryKeys.experimentSignals(expId ?? undefined, experiment?.status),
    queryFn: () => api.getExperimentSignals(expId as number),
    enabled: expCompleted,
  })

  const expLedgerQuery = useQuery({
    queryKey: queryKeys.experimentLedger(expId ?? undefined, experiment?.status),
    queryFn: () => api.getExperimentLedger(expId as number),
    enabled: expCompleted,
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      navigate('/experiments', { replace: true })
    },
  })

  if (expId === null) {
    return (
      <div className="space-y-4">
        <Link
          to="/experiments"
          className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          <ArrowLeft className="w-4 h-4" />
          <span>Back to Experiments</span>
        </Link>
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center text-sm text-(--e-muted)">
          Invalid experiment ID.
        </div>
      </div>
    )
  }

  if (expQuery.isLoading) {
    return (
      <div className="space-y-4">
        <Link
          to="/experiments"
          className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          <ArrowLeft className="w-4 h-4" />
          <span>Back to Experiments</span>
        </Link>
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>Loading experiment...</span>
        </div>
      </div>
    )
  }

  if (expQuery.isError || !experiment) {
    return (
      <div className="space-y-4">
        <Link
          to="/experiments"
          className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          <ArrowLeft className="w-4 h-4" />
          <span>Back to Experiments</span>
        </Link>
        <div className="rounded-(--r-md) border border-(--e-loss)/35 bg-(--e-loss-fill) p-6 text-sm text-(--e-loss)">
          {expQuery.isError
            ? `Failed to load experiment: ${(expQuery.error as Error).message}`
            : 'Experiment not found.'}
        </div>
      </div>
    )
  }

  const ordersCount = expOrdersQuery.data?.length
  const ledgerCount = expLedgerQuery.data?.length
  const signalsCount = expSignalsQuery.data?.signals.length

  return (
    <div className="space-y-6">
      {/* Breadcrumb */}
      <div>
        <Link
          to="/experiments"
          className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
        >
          <ArrowLeft className="w-4 h-4" />
          <span>Experiments</span>
        </Link>
      </div>

      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2.5">
            <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
              {experiment.name}
            </h2>
            <span
              className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                experiment.status,
              )}`}
            >
              {experiment.status === 'running' && <Loader2 className="w-3 h-3 animate-spin" />}
              {experiment.status}
            </span>
          </div>
          <div className="font-mono-num text-xs text-(--e-muted) mt-1.5">
            #{experiment.id} · {experiment.from_date} → {experiment.to_date} ·{' '}
            {experiment.fill_model} fill · {experiment.elapsed_ms} ms · Created{' '}
            {experiment.created_at}
          </div>
          {experiment.status === 'failed' && experiment.error_msg && (
            <div className="mt-3 rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
              {experiment.error_msg}
            </div>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => setCloneOpen(true)}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) transition-colors"
          >
            <Copy className="w-4 h-4 text-(--e-secondary)" />
            <span>Clone &amp; Re-run</span>
          </button>

          <button
            type="button"
            disabled={deleteMutation.isPending}
            onClick={() => deleteMutation.mutate(experiment.id)}
            className="inline-flex items-center gap-1.5 px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-loss)/50 hover:text-(--e-loss) text-sm text-(--e-secondary) disabled:opacity-50 transition-colors"
            title="Delete experiment"
          >
            <Trash2 className="w-4 h-4" />
            <span>Delete</span>
          </button>
        </div>
      </div>

      {experiment.status === 'running' && (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center text-sm text-(--e-secondary) flex items-center justify-center gap-2.5">
          <Loader2 className="w-4 h-4 animate-spin text-(--e-ink)" />
          <span>Replay is running. Results will appear automatically when completed.</span>
        </div>
      )}

      {experiment.status === 'completed' && (
        <>
          {/* 6 KPI Summary Cards */}
          <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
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

          {/* Full-Width Equity Curve */}
          <EquityCurveChart
            points={experiment.equity_curve}
            initialEquity={experiment.initial_equity}
          />
        </>
      )}

      {/* Sub-tabs for complete records */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 border-b border-(--e-hairline) flex items-center gap-5 overflow-x-auto">
          {(
            [
              ['orders', 'Orders', ordersCount],
              ['ledger', 'Ledger', ledgerCount],
              ['signals', 'Signals', signalsCount],
              ['config', 'Config & Snapshot', undefined],
            ] as [DetailTab, string, number | undefined][]
          ).map(([tabId, label, count]) => {
            const active = detailTab === tabId
            return (
              <button
                key={tabId}
                type="button"
                onClick={() => setDetailTab(tabId)}
                className={`py-3 text-sm border-b-2 whitespace-nowrap inline-flex items-center gap-1.5 transition-colors ${
                  active
                    ? 'border-(--e-ink) text-(--e-ink) font-medium'
                    : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <span>{label}</span>
                {count !== undefined && (
                  <span className="font-mono-num text-xs text-(--e-muted)">({count})</span>
                )}
              </button>
            )
          })}
        </div>

        <div className="p-4 overflow-x-auto">
          {detailTab === 'orders' && (
            <ExperimentOrdersTable
              loading={expOrdersQuery.isLoading}
              error={expOrdersQuery.isError ? expOrdersQuery.error : undefined}
              onRetry={() => void expOrdersQuery.refetch()}
              orders={expOrdersQuery.data ?? []}
            />
          )}
          {detailTab === 'ledger' && (
            <ExperimentLedgerTable
              loading={expLedgerQuery.isLoading}
              error={expLedgerQuery.isError ? expLedgerQuery.error : undefined}
              onRetry={() => void expLedgerQuery.refetch()}
              events={expLedgerQuery.data ?? []}
            />
          )}
          {detailTab === 'signals' && (
            <ExperimentSignalsTable
              loading={expSignalsQuery.isLoading}
              error={expSignalsQuery.isError ? expSignalsQuery.error : undefined}
              onRetry={() => void expSignalsQuery.refetch()}
              signals={expSignalsQuery.data?.signals ?? []}
            />
          )}
          {detailTab === 'config' && <ExperimentConfigSnapshot exp={experiment} />}
        </div>
      </div>

      {cloneOpen && (
        <NewExperimentModal
          initialExperiment={experiment}
          onCreated={(created) => navigate(`/experiments/${created.id}`)}
          onClose={() => setCloneOpen(false)}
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
    tone === 'profit' ? 'text-(--e-profit)' : tone === 'loss' ? 'text-(--e-loss)' : 'text-(--e-ink)'

  return (
    <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) px-4 py-3.5">
      <div className="text-xs text-(--e-muted)">{label}</div>
      <div className={`font-mono-num text-lg font-medium mt-1 ${valueClass}`}>{value}</div>
      <div className="font-mono-num text-xs text-(--e-secondary) mt-0.5">{sub}</div>
    </div>
  )
}
