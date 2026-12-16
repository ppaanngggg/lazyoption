import { useQuery } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { type FormEvent, useMemo, useState } from 'react'
import { api, type DateAlignment, type PortfolioListItem } from '../../lib/api'
import { getSeriesColors } from '../../lib/chartTheme'
import { formatCurrency, formatOptNum } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { useTheme } from '../../lib/theme'
import { CorrelationMatrix } from '../charts/CorrelationMatrix'
import { PortfolioReturnChart, type PortfolioReturnSeries } from '../charts/PortfolioReturnChart'
import { InfoTip } from '../ui/InfoTip'
import { SegmentedControl } from '../ui/SegmentedControl'
import { StatePanel } from '../ui/StatePanel'
import { alignmentLabel, formatPctPoints } from './portfolioLabels'

interface PortfolioComparePanelProps {
  portfolios: PortfolioListItem[]
  onBack: () => void
  onOpenPortfolio: (id: number) => void
}

const ALIGNMENT_OPTIONS = [
  { value: 'overlap' as const, label: 'Overlap' },
  { value: 'union' as const, label: 'Union' },
]

export function PortfolioComparePanel({
  portfolios,
  onBack,
  onOpenPortfolio,
}: PortfolioComparePanelProps) {
  const { theme } = useTheme()
  const seriesColors = useMemo(() => getSeriesColors(theme), [theme])

  const ids = useMemo(() => portfolios.map((p) => p.id), [portfolios])
  const defaultBenchmark = portfolios[0]?.benchmark_symbol || 'SPY'
  const [dateAlignment, setDateAlignment] = useState<DateAlignment>('overlap')
  const [benchmarkInput, setBenchmarkInput] = useState(defaultBenchmark)
  const [appliedBenchmark, setAppliedBenchmark] = useState(defaultBenchmark)

  const benchmarkSym = appliedBenchmark.trim().toUpperCase() || 'SPY'

  const compareQuery = useQuery({
    queryKey: queryKeys.portfoliosCompare(ids, dateAlignment, benchmarkSym),
    queryFn: () =>
      api.comparePortfolios({
        ids,
        date_alignment: dateAlignment,
        benchmark_symbol: benchmarkSym,
        include_series: true,
      }),
    enabled: ids.length >= 2,
    placeholderData: (prev) => prev,
  })

  const data = compareQuery.data

  const chartData = useMemo(() => {
    const seriesPts = data?.series ?? []
    if (!data || seriesPts.length === 0) {
      return { dates: [] as string[], series: [] as PortfolioReturnSeries[], benchmark: undefined }
    }
    const dates = seriesPts.map((p) => p.date)
    const series: PortfolioReturnSeries[] = data.items.map((item, idx) => {
      const key = String(item.id)
      return {
        name: `#${item.id} ${item.name}`,
        drawdownName: `#${item.id} DD`,
        color: seriesColors[idx % seriesColors.length],
        returnsPct: seriesPts.map((p) => p.returns_pct[key] ?? 0),
        drawdownsPct: seriesPts.map((p) => p.drawdowns_pct[key] ?? 0),
      }
    })
    const benchmark = {
      symbol: data.benchmark_symbol,
      returnsPct: seriesPts.map((p) => p.benchmark_return_pct ?? null),
    }
    return { dates, series, benchmark }
  }, [data, seriesColors])

  const handleApplyBenchmark = (e: FormEvent) => {
    e.preventDefault()
    const normalized = benchmarkInput.trim().toUpperCase() || 'SPY'
    setBenchmarkInput(normalized)
    setAppliedBenchmark(normalized)
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-(--e-hairline) pb-4">
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
          >
            <ArrowLeft className="w-4 h-4" />
            Portfolios
          </button>
          <div>
            <h1 className="font-serif-editorial text-2xl text-(--e-ink)">
              Compare {portfolios.length} Portfolios
            </h1>
            {data && (
              <p className="text-xs font-mono-num text-(--e-muted) mt-0.5">
                {data.from_date} → {data.to_date} · {data.trading_days} trading days (
                {alignmentLabel(data.date_alignment)})
                {data.dates_truncated ? ' · rebased to common window' : ''}
              </p>
            )}
          </div>
        </div>

        {/* Alignment & Benchmark Controls */}
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-1.5">
            <span className="text-xs text-(--e-muted) inline-flex items-center gap-1">
              Alignment <InfoTip term="date_alignment" />
            </span>
            <SegmentedControl
              value={dateAlignment}
              options={ALIGNMENT_OPTIONS}
              onChange={setDateAlignment}
              ariaLabel="Date alignment"
            />
          </div>

          <form onSubmit={handleApplyBenchmark} className="inline-flex items-center gap-1.5">
            <label htmlFor="cmp-port-bench" className="text-xs text-(--e-muted)">
              Benchmark
            </label>
            <input
              id="cmp-port-bench"
              type="text"
              value={benchmarkInput}
              onChange={(e) => setBenchmarkInput(e.target.value.toUpperCase())}
              placeholder="SPY"
              className="w-20 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num uppercase text-(--e-ink) focus:outline-none focus:border-(--e-hairline-strong)"
            />
            <button
              type="submit"
              className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
            >
              Apply
            </button>
          </form>
        </div>
      </div>

      {compareQuery.isError && (
        <StatePanel
          kind="error"
          title="Failed to compare portfolios"
          error={compareQuery.error}
          onRetry={() => compareQuery.refetch()}
        />
      )}

      {compareQuery.isLoading && !data ? (
        <StatePanel kind="loading" message="Comparing portfolios…" />
      ) : data ? (
        <>
          {/* Overlaid Return + Drawdown Chart */}
          <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4">
            <div className="flex items-center justify-between mb-3">
              <h2 className="text-base font-medium text-(--e-ink)">
                Cumulative Return &amp; Drawdown (Rebased to 0%)
              </h2>
              <span className="text-xs text-(--e-muted) font-mono-num">
                Benchmark: {data.benchmark_symbol}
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

          {/* Side-by-Side Metrics Table */}
          <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
            <div className="px-4 py-3 border-b border-(--e-hairline)">
              <h2 className="text-base font-medium text-(--e-ink)">
                Side-by-Side Risk &amp; Benchmark Metrics
              </h2>
            </div>
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="text-left px-4 py-2.5 font-medium">Portfolio</th>
                  <th className="text-right px-3 py-2.5 font-medium">Return</th>
                  <th className="text-right px-3 py-2.5 font-medium">CAGR</th>
                  <th className="text-right px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Vol <InfoTip term="annualized_vol" />
                    </span>
                  </th>
                  <th className="text-right px-3 py-2.5 font-medium">Max DD</th>
                  <th className="text-right px-3 py-2.5 font-medium">Sharpe</th>
                  <th className="text-right px-3 py-2.5 font-medium">Calmar</th>
                  <th className="text-right px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Beta <InfoTip term="beta" />
                    </span>
                  </th>
                  <th className="text-right px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Down β <InfoTip term="downside_beta" />
                    </span>
                  </th>
                  <th className="text-right px-3 py-2.5 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Alpha <InfoTip term="alpha" />
                    </span>
                  </th>
                  <th className="text-right px-4 py-2.5 font-medium">CVaR 95%</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-(--e-hairline)">
                {data.items.map((item, idx) => {
                  const color = seriesColors[idx % seriesColors.length]
                  const bm = item.benchmark
                  return (
                    <tr
                      key={item.id}
                      onClick={() => onOpenPortfolio(item.id)}
                      className="hover:bg-(--e-row-active) cursor-pointer transition-colors"
                    >
                      <td className="px-4 py-2.5">
                        <div className="flex items-center gap-2">
                          <span
                            className="w-2.5 h-2.5 rounded-full shrink-0"
                            style={{ backgroundColor: color }}
                          />
                          <div>
                            <div className="text-(--e-ink) font-medium">
                              <span className="font-mono-num text-(--e-muted) mr-1">
                                #{item.id}
                              </span>
                              {item.name}
                            </div>
                            <div className="text-xs font-mono-num text-(--e-muted)">
                              {item.constituent_count} runs · {item.orig_from_date} →{' '}
                              {item.orig_to_date}
                              {item.truncated_days > 0 ? ` (−${item.truncated_days}d)` : ''}
                            </div>
                          </div>
                        </div>
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num ${
                          item.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                        }`}
                      >
                        {formatPctPoints(item.total_return_pct)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                        {formatPctPoints(item.annualized_return_pct)}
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
                        {item.calmar_ratio.toFixed(2)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                        {bm?.available ? formatOptNum(bm.beta, 2) : '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                        {bm?.available ? formatOptNum(bm.downside_beta, 2) : '—'}
                      </td>
                      <td
                        className={`px-3 py-2.5 text-right font-mono-num ${
                          bm?.available && (bm.alpha_pct ?? 0) >= 0
                            ? 'text-(--e-profit)'
                            : bm?.available
                              ? 'text-(--e-loss)'
                              : 'text-(--e-muted)'
                        }`}
                      >
                        {bm?.available ? formatPctPoints(bm.alpha_pct) : '—'}
                      </td>
                      <td className="px-4 py-2.5 text-right font-mono-num text-(--e-loss)">
                        {formatCurrency(item.cvar_95)}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </section>

          {/* Portfolio-to-Portfolio Correlation Matrix */}
          <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4">
            <h2 className="text-base font-medium text-(--e-ink) mb-3">
              Daily Return Correlation Matrix
            </h2>
            <CorrelationMatrix data={data.correlation} entityLabel="Portfolio" />
          </section>
        </>
      ) : null}
    </div>
  )
}
