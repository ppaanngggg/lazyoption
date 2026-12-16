import { useQuery } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { ArrowLeft, Loader2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { api, type DateAlignment, type PortfolioListItem } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'
import { InfoTip } from '../ui/InfoTip'

interface PortfolioComparePanelProps {
  portfolios: PortfolioListItem[]
  onBack: () => void
  onOpenPortfolio: (id: number) => void
}

const SERIES_COLORS = [
  '#3b82f6',
  '#f59e0b',
  '#8b5cf6',
  '#ec4899',
  '#14b8a6',
  '#f97316',
  '#6366f1',
  '#84cc16',
  '#06b6d4',
  '#eab308',
]

function fmtOptNum(v: number | null | undefined, digits = 2, suffix = ''): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return `${v.toFixed(digits)}${suffix}`
}

function fmtSignedPct(v: number | null | undefined): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return `${v >= 0 ? '+' : ''}${v.toFixed(2)}%`
}

export function PortfolioComparePanel({
  portfolios,
  onBack,
  onOpenPortfolio,
}: PortfolioComparePanelProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const ids = useMemo(() => portfolios.map((p) => p.id), [portfolios])
  const [dateAlignment, setDateAlignment] = useState<DateAlignment>('overlap')
  const [benchmarkInput, setBenchmarkInput] = useState(portfolios[0]?.benchmark_symbol || 'SPY')

  const benchmarkSym = benchmarkInput.trim().toUpperCase() || 'SPY'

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

  const chartOption = useMemo<EChartsOption>(() => {
    const seriesPts = data?.series ?? []
    if (!data || seriesPts.length === 0) return {}

    const dates = seriesPts.map((p) => p.date)
    const hasBench = seriesPts.some(
      (p) => p.benchmark_return_pct !== null && p.benchmark_return_pct !== undefined,
    )

    const series: EChartsOption['series'] = [
      ...data.items.map((item, idx) => {
        const color = SERIES_COLORS[idx % SERIES_COLORS.length]
        const key = String(item.id)
        return {
          name: `#${item.id} ${item.name}`,
          type: 'line' as const,
          xAxisIndex: 0,
          yAxisIndex: 0,
          data: seriesPts.map((p) => p.returns_pct[key] ?? 0),
          showSymbol: false,
          lineStyle: { color, width: 2 },
          itemStyle: { color },
        }
      }),
      ...(hasBench
        ? [
            {
              name: `${data.benchmark_symbol} (Benchmark)`,
              type: 'line' as const,
              xAxisIndex: 0,
              yAxisIndex: 0,
              data: seriesPts.map((p) => p.benchmark_return_pct ?? null),
              showSymbol: false,
              lineStyle: { color: palette.muted, width: 1.5, type: 'dashed' as const },
              itemStyle: { color: palette.muted },
            },
          ]
        : []),
      ...data.items.map((item, idx) => {
        const color = SERIES_COLORS[idx % SERIES_COLORS.length]
        const key = String(item.id)
        return {
          name: `#${item.id} DD`,
          type: 'line' as const,
          xAxisIndex: 1,
          yAxisIndex: 1,
          data: seriesPts.map((p) => p.drawdowns_pct[key] ?? 0),
          showSymbol: false,
          lineStyle: { color, width: 1.5 },
          itemStyle: { color },
        }
      }),
    ]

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
          ...data.items.map((i) => `#${i.id} ${i.name}`),
          ...(hasBench ? [`${data.benchmark_symbol} (Benchmark)`] : []),
        ],
      },
      axisPointer: { link: [{ xAxisIndex: 'all' }] },
      grid: [
        { left: 56, right: 20, top: 42, height: '52%' },
        { left: 56, right: 20, top: '70%', height: '22%' },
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
      series,
    }
  }, [data, palette])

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
                {data.date_alignment}){data.dates_truncated ? ' · rebased to common window' : ''}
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
            <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) overflow-hidden">
              {(['overlap', 'union'] as const).map((m) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => setDateAlignment(m)}
                  className={`px-2.5 py-1 text-xs transition-colors ${
                    dateAlignment === m
                      ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                      : 'text-(--e-secondary) hover:text-(--e-ink)'
                  }`}
                >
                  {m === 'overlap' ? 'Overlap' : 'Union'}
                </button>
              ))}
            </div>
          </div>

          <div className="flex items-center gap-1.5">
            <label htmlFor="cmp-port-bench" className="text-xs text-(--e-muted)">
              Benchmark
            </label>
            <input
              id="cmp-port-bench"
              type="text"
              value={benchmarkInput}
              onChange={(e) => setBenchmarkInput(e.target.value.toUpperCase())}
              className="w-20 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-mono-num uppercase text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
            />
          </div>
        </div>
      </div>

      {compareQuery.isError && (
        <div className="rounded-(--r-sm) border border-(--e-loss)/40 bg-(--e-loss)/10 px-4 py-3 text-sm text-(--e-loss)">
          {compareQuery.error instanceof Error
            ? compareQuery.error.message
            : 'Failed to compare portfolios'}
        </div>
      )}

      {compareQuery.isLoading && !data ? (
        <div className="py-12 flex items-center justify-center gap-2 text-sm text-(--e-muted)">
          <Loader2 className="w-4 h-4 animate-spin" /> Comparing portfolios…
        </div>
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
            <div className="h-[380px] w-full">
              <EChart option={chartOption} className="h-full w-full" />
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
                  const color = SERIES_COLORS[idx % SERIES_COLORS.length]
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
                        {fmtSignedPct(item.total_return_pct)}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-ink)">
                        {fmtSignedPct(item.annualized_return_pct)}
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
                        {bm?.available ? fmtOptNum(bm.beta, 2) : '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono-num text-(--e-secondary)">
                        {bm?.available ? fmtOptNum(bm.downside_beta, 2) : '—'}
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
                        {bm?.available ? fmtSignedPct(bm.alpha_pct) : '—'}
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
          <section className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-4 overflow-x-auto">
            <h2 className="text-base font-medium text-(--e-ink) mb-3">
              Daily Return Correlation Matrix
            </h2>
            <table className="text-sm font-mono-num">
              <thead>
                <tr>
                  <th className="text-left pr-4 py-1.5 text-xs text-(--e-muted) font-sans">
                    Portfolio
                  </th>
                  {data.correlation.labels.map((lbl) => (
                    <th
                      key={lbl}
                      className="px-3 py-1.5 text-xs text-(--e-muted) font-normal text-center max-w-[140px] truncate"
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
                    <td className="pr-4 py-2 text-xs text-(--e-ink) font-sans max-w-[200px] truncate">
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
                          className={`px-3 py-2 text-center ${tone}`}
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
          </section>
        </>
      ) : null}
    </div>
  )
}
