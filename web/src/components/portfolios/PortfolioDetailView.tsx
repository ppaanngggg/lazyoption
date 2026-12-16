import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { api } from '../../lib/api'
import { formatCurrency, formatOptNum } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { parsePositiveInt, resolveParentListTo } from '../../lib/routing'
import { CorrelationMatrix } from '../charts/CorrelationMatrix'
import { PortfolioReturnChart, type PortfolioReturnSeries } from '../charts/PortfolioReturnChart'
import { ConfirmModal } from '../ui/ConfirmModal'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { KpiCard } from '../ui/KpiCard'
import { StatePanel } from '../ui/StatePanel'
import { NewPortfolioModal } from './NewPortfolioModal'
import { alignmentLabel, allocationLabel, formatPctPoints, weightingLabel } from './portfolioLabels'

export function PortfolioDetailView() {
  const { portfolioId } = useParams<{ portfolioId: string }>()
  return <PortfolioDetailContent key={portfolioId ?? 'invalid'} portfolioId={portfolioId} />
}

function PortfolioDetailContent({ portfolioId }: { portfolioId: string | undefined }) {
  const navigate = useNavigate()
  const location = useLocation()
  const parentTo = resolveParentListTo('/portfolios', location.state, 'portfolios')
  const queryClient = useQueryClient()

  const id = parsePositiveInt(portfolioId)
  const [benchmarkOverride, setBenchmarkOverride] = useState('')
  const [appliedBenchmark, setAppliedBenchmark] = useState('')
  const [cloneOpen, setCloneOpen] = useState(false)
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)

  const detailQuery = useQuery({
    queryKey: queryKeys.portfolio(id ?? 0, appliedBenchmark),
    queryFn: () => api.getPortfolio(id ?? 0, appliedBenchmark || undefined),
    enabled: id !== null,
  })

  const deleteMutation = useMutation({
    mutationFn: (pid: number) => api.deletePortfolio(pid),
    onSuccess: () => {
      setConfirmDeleteOpen(false)
      queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
      navigate(parentTo, { replace: true })
    },
  })

  const data = detailQuery.data

  const chartData = useMemo(() => {
    const pts = data?.equity_curve ?? []
    if (!data || pts.length === 0) {
      return { dates: [] as string[], series: [] as PortfolioReturnSeries[], benchmark: undefined }
    }
    const dates = pts.map((p) => p.trading_date)
    const series: PortfolioReturnSeries[] = [
      {
        name: 'Portfolio Return',
        drawdownName: 'Drawdown',
        returnsPct: pts.map((p) => p.cum_return_pct),
        drawdownsPct: pts.map((p) => p.drawdown_pct),
        fillDrawdown: true,
      },
    ]
    const benchmark = {
      symbol: data.benchmark_symbol,
      returnsPct: pts.map((p) => p.benchmark_cum_return_pct ?? null),
    }
    return { dates, series, benchmark }
  }, [data])

  if (id === null) {
    return <StatePanel kind="error" message="Invalid portfolio ID." />
  }

  if (detailQuery.isLoading) {
    return <StatePanel kind="loading" message="Loading portfolio…" />
  }

  if (detailQuery.isError || !data) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Portfolios" parentTo={parentTo} currentLabel={`#${id}`} />
        <StatePanel
          kind="error"
          message={
            detailQuery.error instanceof Error ? detailQuery.error.message : 'Portfolio not found'
          }
          onRetry={() => detailQuery.refetch()}
        />
      </div>
    )
  }

  const s = data.summary
  const bm = s.benchmark

  const cloneWeights: Record<number, string> = {}
  for (const item of data.items) {
    cloneWeights[item.id] = (item.weight * 100).toFixed(1)
  }

  return (
    <div className="space-y-6">
      <DetailTopBar
        parentLabel="Portfolios"
        parentTo={parentTo}
        currentLabel={`#${data.id} ${data.name}`}
        actions={
          <>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                setAppliedBenchmark(benchmarkOverride.trim().toUpperCase())
              }}
              className="inline-flex items-center gap-1.5"
            >
              <label htmlFor="detail-bench-input" className="text-xs text-(--e-muted)">
                Benchmark
              </label>
              <input
                id="detail-bench-input"
                type="text"
                value={benchmarkOverride}
                onChange={(e) => setBenchmarkOverride(e.target.value.toUpperCase())}
                placeholder={data.benchmark_symbol}
                className="w-20 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num uppercase text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
              />
              <button
                type="submit"
                className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              >
                Apply
              </button>
            </form>

            <button
              type="button"
              onClick={() => setCloneOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
            >
              <Copy className="w-3.5 h-3.5" />
              Clone as New
            </button>

            <button
              type="button"
              disabled={deleteMutation.isPending}
              onClick={() => {
                deleteMutation.reset()
                setConfirmDeleteOpen(true)
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-loss) hover:border-(--e-loss)/50 transition-colors"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Delete
            </button>
          </>
        }
      />

      {/* Title & Metadata */}
      <div>
        <div className="flex flex-wrap items-baseline gap-3">
          <h1 className="font-serif-editorial text-2xl sm:text-3xl text-(--e-ink)">{data.name}</h1>
          <span className="text-xs font-mono-num px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary)">
            {weightingLabel(data.weighting_mode)}
          </span>
          <span className="inline-flex items-center gap-1 text-xs font-mono-num px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary)">
            {data.allocation_mode === 'lot_multipliers'
              ? 'Lot Multipliers Basis'
              : allocationLabel(data.allocation_mode)}
            <InfoTip term="allocation_mode" />
          </span>
          <span className="text-xs font-mono-num px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary)">
            {alignmentLabel(data.date_alignment)} Window
          </span>
        </div>
        {data.notes && <p className="text-sm text-(--e-secondary) mt-1.5">{data.notes}</p>}
        <p className="text-xs font-mono-num text-(--e-muted) mt-1.5">
          {data.from_date} → {data.to_date} · {s.trading_days} trading days · Initial Capital{' '}
          {formatCurrency(data.initial_capital)} · {data.constituent_count} experiments
          {(s.estimated_peak_margin ?? 0) > 0 &&
            ` · Est. Peak Margin ${formatCurrency(s.estimated_peak_margin ?? 0)} (${(s.margin_utilization_pct ?? 0).toFixed(0)}% of capital)`}
          {s.dates_truncated ? ' · truncated to common overlap' : ''}
        </p>
      </div>

      {/* Primary KPI Strip */}
      <section className="grid grid-cols-2 sm:grid-cols-4 lg:grid-cols-6 gap-3">
        <KpiCard
          label="Total Return"
          value={formatPctPoints(s.total_return_pct)}
          subValue={`CAGR ${formatPctPoints(s.annualized_return_pct)}`}
          tone={s.total_return_pct >= 0 ? 'profit' : 'loss'}
        />

        <KpiCard
          label="Max Drawdown"
          value={`−${s.max_drawdown_pct.toFixed(2)}%`}
          subValue={`${formatCurrency(s.max_drawdown_usd ?? 0)} · RoMaD ${(s.romad ?? 0).toFixed(1)}x · ${s.longest_drawdown_days}d`}
          tone="loss"
        />

        <KpiCard
          label="Sharpe / Calmar"
          value={`${s.sharpe_ratio.toFixed(2)} / ${s.calmar_ratio.toFixed(2)}`}
          subValue={`Sortino ${s.sortino_ratio.toFixed(2)}`}
        />

        <KpiCard
          label={`Beta vs ${data.benchmark_symbol}`}
          tipTerm="beta"
          value={bm?.available ? formatOptNum(bm.beta, 2) : 'N/A'}
          subValue={
            bm?.available
              ? `Down β ${formatOptNum(bm.downside_beta, 2)} · Corr ${formatOptNum(bm.correlation, 2)}`
              : `No local ${data.benchmark_symbol} bars`
          }
        />

        <KpiCard
          label="Annualized Alpha"
          tipTerm="alpha"
          value={bm?.available ? formatPctPoints(bm.alpha_pct) : 'N/A'}
          subValue={
            bm?.available
              ? `${data.benchmark_symbol} ${formatPctPoints(bm.total_return_pct)}`
              : 'Requires benchmark cache'
          }
          tone={bm?.available ? ((bm.alpha_pct ?? 0) >= 0 ? 'profit' : 'loss') : 'muted'}
        />

        <KpiCard
          label="Stress Days (≤ −1%)"
          tipTerm="stress_day"
          value={
            bm?.available && bm.stress_day_count > 0
              ? formatPctPoints(bm.stress_day_avg_return_pct)
              : '—'
          }
          subValue={
            bm?.available && bm.stress_day_count > 0
              ? `${bm.stress_day_count}d (${data.benchmark_symbol} ${formatPctPoints(bm.stress_day_bench_avg_pct)})`
              : `CVaR95 ${formatCurrency(s.cvar_95)}`
          }
          tone={
            bm?.available && bm.stress_day_count > 0
              ? (bm.stress_day_avg_return_pct ?? 0) >= 0
                ? 'profit'
                : 'loss'
              : 'muted'
          }
        />
      </section>

      {/* Equity & Drawdown Chart */}
      <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-base font-medium text-(--e-ink)">
            Portfolio Equity vs {data.benchmark_symbol} &amp; Drawdown
          </h2>
          <span className="text-xs font-mono-num text-(--e-muted)">
            Final Equity: {formatCurrency(s.final_equity)} ({s.net_pl >= 0 ? '+' : ''}
            {formatCurrency(s.net_pl)})
          </span>
        </div>
        <div className="h-96 w-full">
          <PortfolioReturnChart
            dates={chartData.dates}
            series={chartData.series}
            benchmark={chartData.benchmark}
            height="100%"
            className="h-full w-full"
          />
        </div>
      </section>

      {/* Constituent Attribution & Risk Contribution Table */}
      <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
        <div className="px-4 py-3 border-b border-(--e-hairline)">
          <h2 className="text-base font-medium text-(--e-ink)">
            Constituent Allocation, Return &amp; Risk Contribution
          </h2>
        </div>
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
              <th className="text-left px-4 py-2.5 font-medium">Experiment</th>
              <th className="text-right px-3 py-2.5 font-medium">Weight</th>
              <th className="text-right px-3 py-2.5 font-medium">
                <span className="inline-flex items-center gap-1">
                  {data.allocation_mode === 'lot_multipliers' ? 'Lots' : 'Capital / Lots'}
                  <InfoTip term="implied_lots" />
                </span>
              </th>
              <th className="text-right px-3 py-2.5 font-medium">Return</th>
              <th className="text-right px-3 py-2.5 font-medium">Ann Vol</th>
              <th className="text-right px-3 py-2.5 font-medium">Max DD</th>
              <th className="text-right px-3 py-2.5 font-medium">Sharpe</th>
              <th className="text-right px-3 py-2.5 font-medium">Beta</th>
              <th className="text-right px-3 py-2.5 font-medium">
                <span className="inline-flex items-center gap-1">
                  Ret Contrib <InfoTip term="return_contribution" />
                </span>
              </th>
              <th className="text-right px-4 py-2.5 font-medium">
                <span className="inline-flex items-center gap-1">
                  Risk Share <InfoTip term="risk_contribution" />
                </span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-(--e-hairline)">
            {data.items.map((item) => (
              <tr key={item.id} className="hover:bg-(--e-row-active) transition-colors">
                <td className="px-4 py-2.5">
                  <div className="text-(--e-ink) font-medium">
                    <span className="font-mono-num text-(--e-muted) mr-1">#{item.id}</span>
                    {item.name}
                  </div>
                  <div className="text-xs font-mono-num text-(--e-muted)">
                    {item.from_date} → {item.to_date}
                    {item.truncated_days > 0 ? ` (−${item.truncated_days}d)` : ''}
                  </div>
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                  {(item.weight * 100).toFixed(1)}%
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                  {data.allocation_mode === 'lot_multipliers'
                    ? `${item.lot_multiplier ?? 1}× · ${formatCurrency(item.allocated_capital)}`
                    : item.implied_lots
                      ? `${formatCurrency(item.allocated_capital)} · ${item.implied_lots} lots`
                      : formatCurrency(item.allocated_capital)}
                </td>
                <td
                  className={`px-3 py-2.5 text-right font-mono-num ${
                    item.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                  }`}
                >
                  {formatPctPoints(item.total_return_pct)}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                  {item.annualized_vol_pct.toFixed(2)}%
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-loss)">
                  −{item.max_drawdown_pct.toFixed(2)}%
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                  {item.sharpe_ratio.toFixed(2)}
                </td>
                <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                  {item.benchmark?.available ? formatOptNum(item.benchmark.beta, 2) : '—'}
                </td>
                <td
                  className={`px-3 py-2.5 text-right font-mono-num ${
                    item.return_contribution_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                  }`}
                >
                  {item.return_contribution_pct >= 0 ? '+' : ''}
                  {item.return_contribution_pct.toFixed(2)}pp
                </td>
                <td className="px-4 py-2.5 text-right font-mono-num text-(--e-ink)">
                  {item.risk_contribution_pct.toFixed(1)}%
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      {/* Bottom Grid: Correlation Matrix & Monthly Returns */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4">
          <h2 className="text-base font-medium text-(--e-ink) mb-3">
            Constituent Correlation Matrix
          </h2>
          <CorrelationMatrix data={data.correlation} entityLabel="Experiment" />
        </section>

        <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4 overflow-x-auto">
          <h2 className="text-base font-medium text-(--e-ink) mb-3">Monthly Returns</h2>
          {s.monthly_returns && s.monthly_returns.length > 0 ? (
            <table className="w-full text-sm font-mono-num">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted) font-sans">
                  <th className="text-left py-1.5 font-medium">Month</th>
                  <th className="text-right py-1.5 font-medium">Return</th>
                  <th className="text-right py-1.5 font-medium">Win Days</th>
                  <th className="text-right py-1.5 font-medium">Trading Days</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-(--e-hairline)">
                {s.monthly_returns.map((m) => (
                  <tr key={m.month}>
                    <td className="py-1.5 text-(--e-ink)">{m.month}</td>
                    <td
                      className={`py-1.5 text-right ${
                        m.return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                      }`}
                    >
                      {formatPctPoints(m.return_pct)}
                    </td>
                    <td className="py-1.5 text-right text-(--e-secondary)">
                      {m.win_days} ({Math.round((m.win_days / Math.max(1, m.trading_days)) * 100)}%)
                    </td>
                    <td className="py-1.5 text-right text-(--e-muted)">{m.trading_days}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <p className="text-sm text-(--e-muted)">No monthly breakdown available.</p>
          )}
        </section>
      </div>

      {confirmDeleteOpen && (
        <ConfirmModal
          title="Delete Saved Portfolio"
          description={
            <>
              Permanently delete saved portfolio{' '}
              <span className="font-mono-num text-(--e-ink)">#{data.id}</span> (
              <span className="text-(--e-ink) font-medium">{data.name}</span>)? The underlying
              backtest experiments will not be affected.
            </>
          }
          confirmLabel="Delete Portfolio"
          tone="danger"
          isPending={deleteMutation.isPending}
          error={
            deleteMutation.error instanceof Error
              ? deleteMutation.error.message
              : deleteMutation.error
                ? String(deleteMutation.error)
                : null
          }
          onConfirm={() => deleteMutation.mutate(data.id)}
          onClose={() => {
            deleteMutation.reset()
            setConfirmDeleteOpen(false)
          }}
        />
      )}

      {cloneOpen && (
        <NewPortfolioModal
          initial={{
            name: `${data.name} (Copy)`,
            notes: data.notes,
            experimentIds: data.items.map((it) => it.id),
            weights: cloneWeights,
            weightingMode: data.weighting_mode === 'lots' ? 'equal' : data.weighting_mode,
            allocationMode: data.allocation_mode,
            lotMultipliers: Object.fromEntries(
              data.items.map((it) => [it.id, String(it.lot_multiplier ?? 1)]),
            ),
            dateAlignment: data.date_alignment,
            benchmarkSymbol: data.benchmark_symbol,
            capital: data.initial_capital,
          }}
          onClose={() => setCloneOpen(false)}
          onCreated={(created) => {
            setCloneOpen(false)
            navigate(`/portfolios/${created.id}`)
          }}
        />
      )}
    </div>
  )
}
