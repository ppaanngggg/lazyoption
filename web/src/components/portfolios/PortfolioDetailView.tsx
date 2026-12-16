import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { Copy, Loader2, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { api } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { parsePositiveInt, resolveParentListTo } from '../../lib/routing'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { NewPortfolioModal } from './NewPortfolioModal'

function fmtOptNum(v: number | null | undefined, digits = 2, suffix = ''): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return `${v.toFixed(digits)}${suffix}`
}

function fmtSignedPct(v: number | null | undefined): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return `${v >= 0 ? '+' : ''}${v.toFixed(2)}%`
}

export function PortfolioDetailView() {
  const { portfolioId } = useParams<{ portfolioId: string }>()
  const navigate = useNavigate()
  const location = useLocation()
  const parentTo = resolveParentListTo('/portfolios', location.state, 'portfolios')
  const queryClient = useQueryClient()
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const id = parsePositiveInt(portfolioId)
  const [benchmarkOverride, setBenchmarkOverride] = useState('')
  const [appliedBenchmark, setAppliedBenchmark] = useState('')
  const [cloneOpen, setCloneOpen] = useState(false)

  const detailQuery = useQuery({
    queryKey: queryKeys.portfolio(id ?? 0, appliedBenchmark),
    queryFn: () => api.getPortfolio(id ?? 0, appliedBenchmark || undefined),
    enabled: id !== null,
  })

  const deleteMutation = useMutation({
    mutationFn: (pid: number) => api.deletePortfolio(pid),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
      navigate(parentTo, { replace: true })
    },
  })

  const data = detailQuery.data

  const chartOption = useMemo<EChartsOption>(() => {
    const pts = data?.equity_curve ?? []
    if (!data || pts.length === 0) return {}

    const dates = pts.map((p) => p.trading_date)
    const cumRets = pts.map((p) => p.cum_return_pct)
    const dds = pts.map((p) => p.drawdown_pct)
    const hasBench = pts.some(
      (p) => p.benchmark_cum_return_pct !== null && p.benchmark_cum_return_pct !== undefined,
    )

    return {
      animation: false,
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        textStyle: { color: palette.ink, fontSize: 12 },
        axisPointer: { type: 'cross', lineStyle: { color: palette.muted } },
      },
      legend: {
        top: 0,
        left: 0,
        textStyle: { color: palette.secondary, fontSize: 12 },
        data: [
          'Portfolio Return',
          ...(hasBench ? [`${data.benchmark_symbol} (Benchmark)`] : []),
          'Drawdown',
        ],
      },
      axisPointer: { link: [{ xAxisIndex: 'all' }] },
      grid: [
        { left: 56, right: 20, top: 40, height: '54%' },
        { left: 56, right: 20, top: '71%', height: '21%' },
      ],
      xAxis: [
        {
          type: 'category',
          gridIndex: 0,
          data: dates,
          axisLine: { lineStyle: { color: palette.hairline } },
          axisLabel: { show: false },
          axisTick: { show: false },
        },
        {
          type: 'category',
          gridIndex: 1,
          data: dates,
          axisLine: { lineStyle: { color: palette.hairline } },
          axisLabel: { color: palette.muted, fontSize: 12 },
        },
      ],
      yAxis: [
        {
          type: 'value',
          gridIndex: 0,
          axisLabel: { color: palette.muted, fontSize: 12, formatter: '{value}%' },
          splitLine: { lineStyle: { color: palette.hairline } },
        },
        {
          type: 'value',
          gridIndex: 1,
          max: 0,
          axisLabel: { color: palette.muted, fontSize: 12, formatter: '{value}%' },
          splitLine: { lineStyle: { color: palette.hairline } },
        },
      ],
      series: [
        {
          name: 'Portfolio Return',
          type: 'line',
          xAxisIndex: 0,
          yAxisIndex: 0,
          data: cumRets,
          showSymbol: false,
          lineStyle: { color: palette.ink, width: 2.2 },
          itemStyle: { color: palette.ink },
        },
        ...(hasBench
          ? [
              {
                name: `${data.benchmark_symbol} (Benchmark)`,
                type: 'line' as const,
                xAxisIndex: 0,
                yAxisIndex: 0,
                data: pts.map((p) => p.benchmark_cum_return_pct ?? null),
                showSymbol: false,
                lineStyle: { color: palette.muted, width: 1.5, type: 'dashed' as const },
                itemStyle: { color: palette.muted },
              },
            ]
          : []),
        {
          name: 'Drawdown',
          type: 'line',
          xAxisIndex: 1,
          yAxisIndex: 1,
          data: dds,
          showSymbol: false,
          lineStyle: { color: palette.loss, width: 1.5 },
          itemStyle: { color: palette.loss },
          areaStyle: { color: palette.loss, opacity: 0.14 },
        },
      ],
    }
  }, [data, palette])

  if (id === null) {
    return <div className="text-sm text-(--e-loss)">Invalid portfolio ID.</div>
  }

  if (detailQuery.isLoading) {
    return (
      <div className="py-16 flex items-center justify-center gap-2 text-sm text-(--e-muted)">
        <Loader2 className="w-4 h-4 animate-spin" /> Loading portfolio…
      </div>
    )
  }

  if (detailQuery.isError || !data) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Portfolios" parentTo={parentTo} currentLabel={`#${id}`} />
        <div className="rounded-(--r-sm) border border-(--e-loss)/40 bg-(--e-loss)/10 px-4 py-3 text-sm text-(--e-loss)">
          {detailQuery.error instanceof Error ? detailQuery.error.message : 'Portfolio not found'}
        </div>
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
                className="w-20 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num uppercase text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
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
                if (window.confirm(`Delete saved portfolio #${data.id} (${data.name})?`)) {
                  deleteMutation.mutate(data.id)
                }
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
            {data.weighting_mode === 'inverse_vol'
              ? 'Inverse Vol'
              : data.weighting_mode === 'equal'
                ? 'Equal Weight'
                : data.weighting_mode === 'lots'
                  ? 'Lot Multipliers'
                  : 'Manual Weights'}
          </span>
          <span className="inline-flex items-center gap-1 text-xs font-mono-num px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary)">
            {data.allocation_mode === 'margin_normalized'
              ? 'Margin-Normalized'
              : data.allocation_mode === 'lot_multipliers'
                ? 'Lot Multipliers Basis'
                : 'Account Equity'}
            <InfoTip term="allocation_mode" />
          </span>
          <span className="text-xs font-mono-num px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary)">
            {data.date_alignment === 'overlap' ? 'Overlap Window' : 'Union Window'}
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
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted)">Total Return</div>
          <div
            className={`mt-1 text-xl font-mono-num font-medium ${
              s.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
            }`}
          >
            {fmtSignedPct(s.total_return_pct)}
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            CAGR {fmtSignedPct(s.annualized_return_pct)}
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted)">Max Drawdown</div>
          <div className="mt-1 text-xl font-mono-num font-medium text-(--e-loss)">
            −{s.max_drawdown_pct.toFixed(2)}%
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {formatCurrency(s.max_drawdown_usd ?? 0)} · RoMaD {(s.romad ?? 0).toFixed(1)}x ·{' '}
            {s.longest_drawdown_days}d
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted)">Sharpe / Calmar</div>
          <div className="mt-1 text-xl font-mono-num font-medium text-(--e-ink)">
            {s.sharpe_ratio.toFixed(2)} / {s.calmar_ratio.toFixed(2)}
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            Sortino {s.sortino_ratio.toFixed(2)}
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
            Beta vs {data.benchmark_symbol} <InfoTip term="beta" />
          </div>
          <div className="mt-1 text-xl font-mono-num font-medium text-(--e-ink)">
            {bm?.available ? fmtOptNum(bm.beta, 2) : 'N/A'}
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {bm?.available
              ? `Down β ${fmtOptNum(bm.downside_beta, 2)} · Corr ${fmtOptNum(bm.correlation, 2)}`
              : `No local ${data.benchmark_symbol} bars`}
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
            Annualized Alpha <InfoTip term="alpha" />
          </div>
          <div
            className={`mt-1 text-xl font-mono-num font-medium ${
              bm?.available && (bm.alpha_pct ?? 0) >= 0
                ? 'text-(--e-profit)'
                : bm?.available
                  ? 'text-(--e-loss)'
                  : 'text-(--e-muted)'
            }`}
          >
            {bm?.available ? fmtSignedPct(bm.alpha_pct) : 'N/A'}
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {bm?.available
              ? `${data.benchmark_symbol} ${fmtSignedPct(bm.total_return_pct)}`
              : 'Requires benchmark cache'}
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3.5">
          <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
            Stress Days (≤ −1%) <InfoTip term="stress_day" />
          </div>
          <div
            className={`mt-1 text-xl font-mono-num font-medium ${
              bm?.available && bm.stress_day_count > 0
                ? (bm.stress_day_avg_return_pct ?? 0) >= 0
                  ? 'text-(--e-profit)'
                  : 'text-(--e-loss)'
                : 'text-(--e-muted)'
            }`}
          >
            {bm?.available && bm.stress_day_count > 0
              ? fmtSignedPct(bm.stress_day_avg_return_pct)
              : '—'}
          </div>
          <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">
            {bm?.available && bm.stress_day_count > 0
              ? `${bm.stress_day_count}d (${data.benchmark_symbol} ${fmtSignedPct(bm.stress_day_bench_avg_pct)})`
              : `CVaR95 ${formatCurrency(s.cvar_95)}`}
          </div>
        </div>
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
        <div className="h-[360px] w-full">
          <EChart option={chartOption} className="h-full w-full" />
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
                  {fmtSignedPct(item.total_return_pct)}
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
                  {item.benchmark?.available ? fmtOptNum(item.benchmark.beta, 2) : '—'}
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
        <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4 overflow-x-auto">
          <h2 className="text-base font-medium text-(--e-ink) mb-3">
            Constituent Correlation Matrix
          </h2>
          {data.correlation.labels && data.correlation.labels.length > 0 ? (
            <table className="text-sm font-mono-num">
              <thead>
                <tr>
                  <th className="text-left pr-3 py-1.5 text-xs text-(--e-muted) font-sans">
                    Experiment
                  </th>
                  {data.correlation.labels.map((lbl) => (
                    <th
                      key={lbl}
                      className="px-2.5 py-1.5 text-xs text-(--e-muted) font-normal text-center max-w-[110px] truncate"
                      title={lbl}
                    >
                      {lbl}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {data.correlation.labels.map((rowLbl, i) => (
                  <tr key={rowLbl} className="border-t border-(--e-hairline)">
                    <td className="pr-3 py-2 text-xs text-(--e-ink) font-sans max-w-[160px] truncate">
                      {rowLbl}
                    </td>
                    {data.correlation.matrix[i].map((val, j) => {
                      const abs = Math.abs(val)
                      const tone =
                        i === j
                          ? 'text-(--e-muted)'
                          : abs >= 0.7
                            ? 'text-(--e-caution) font-medium'
                            : val <= 0.2
                              ? 'text-(--e-profit)'
                              : 'text-(--e-ink)'
                      return (
                        <td
                          key={data.correlation.labels[j]}
                          className={`px-2.5 py-2 text-center ${tone}`}
                          title={`${data.correlation.overlap_days[i][j]} overlapping days`}
                        >
                          {val.toFixed(2)}
                        </td>
                      )
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <p className="text-sm text-(--e-muted)">No correlation data.</p>
          )}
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
                      {fmtSignedPct(m.return_pct)}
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
