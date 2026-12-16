import { useQuery } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { ArrowLeft, BookmarkPlus, Loader2, RotateCcw } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router'
import {
  type AllocationMode,
  api,
  type DateAlignment,
  type Experiment,
  type WeightingMode,
} from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'
import { NewPortfolioModal } from '../portfolios/NewPortfolioModal'
import { InfoTip } from '../ui/InfoTip'

interface ExperimentComparePanelProps {
  experiments: Experiment[]
  onBack: () => void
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

export function ExperimentComparePanel({ experiments, onBack }: ExperimentComparePanelProps) {
  const navigate = useNavigate()
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const ids = useMemo(() => experiments.map((e) => e.id), [experiments])
  const defaultCapital = experiments[0]?.initial_cash || 100000
  const [capitalInput, setCapitalInput] = useState(String(defaultCapital))
  const [dateAlignment, setDateAlignment] = useState<DateAlignment>('overlap')
  const [weightingMode, setWeightingMode] = useState<WeightingMode>('equal')
  const [allocationMode, setAllocationMode] = useState<AllocationMode | 'auto'>('auto')
  const [lotInputs, setLotInputs] = useState<Record<number, string>>({})
  const lotsMode = allocationMode === 'lot_multipliers'
  const [benchmarkInput, setBenchmarkInput] = useState('SPY')
  const [saveModalOpen, setSaveModalOpen] = useState(false)
  const [weightInputs, setWeightInputs] = useState<Record<number, string>>(() => {
    const eq = (100 / Math.max(1, experiments.length)).toFixed(1)
    const init: Record<number, string> = {}
    for (const exp of experiments) {
      init[exp.id] = eq
    }
    return init
  })

  const benchmarkSym = benchmarkInput.trim().toUpperCase() || 'SPY'

  const parsedCapital = useMemo(() => {
    const n = Number(capitalInput)
    return Number.isFinite(n) && n > 0 ? n : defaultCapital
  }, [capitalInput, defaultCapital])

  const parsedWeights = useMemo(() => {
    const raw = ids.map((id) => {
      const n = Number(weightInputs[id])
      return Number.isFinite(n) && n >= 0 ? n : 0
    })
    const sum = raw.reduce((a, b) => a + b, 0)
    if (sum <= 0) return ids.map(() => 1)
    return raw
  }, [ids, weightInputs])

  const parsedLots = useMemo(
    () =>
      ids.map((id) => {
        const n = Number(lotInputs[id] ?? '1')
        return Number.isFinite(n) && n >= 0 ? n : 1
      }),
    [ids, lotInputs],
  )

  const compareQuery = useQuery({
    queryKey: [
      'experiments-compare',
      ids,
      allocationMode,
      lotsMode ? parsedLots : [],
      weightingMode,
      weightingMode === 'manual' ? parsedWeights : [],
      parsedCapital,
      dateAlignment,
      benchmarkSym,
    ],
    queryFn: () =>
      api.compareExperiments({
        ids,
        weights: !lotsMode && weightingMode === 'manual' ? parsedWeights : undefined,
        weighting_mode: lotsMode ? undefined : weightingMode,
        allocation_mode: allocationMode === 'auto' ? undefined : allocationMode,
        lot_multipliers: lotsMode ? parsedLots : undefined,
        date_alignment: dateAlignment,
        benchmark_symbol: benchmarkSym,
        capital: parsedCapital,
        include_series: true,
      }),
    enabled: ids.length >= 2,
    placeholderData: (prev) => prev,
  })

  const data = compareQuery.data

  const handleEqualWeights = () => {
    setWeightingMode('equal')
    const eq = (100 / Math.max(1, ids.length)).toFixed(1)
    const next: Record<number, string> = {}
    for (const id of ids) next[id] = eq
    setWeightInputs(next)
  }

  const chartOption = useMemo<EChartsOption>(() => {
    const seriesPts = data?.series ?? []
    if (!data || seriesPts.length === 0) return {}

    const dates = seriesPts.map((p) => p.date)
    const blendedReturns = seriesPts.map((p) => p.blended_return_pct)
    const blendedDD = seriesPts.map((p) => p.blended_drawdown_pct)
    const hasBench = seriesPts.some(
      (p) => p.benchmark_return_pct !== null && p.benchmark_return_pct !== undefined,
    )

    const lineSeries: EChartsOption['series'] = [
      {
        name: 'Blended Portfolio',
        type: 'line',
        xAxisIndex: 0,
        yAxisIndex: 0,
        data: blendedReturns,
        showSymbol: false,
        smooth: false,
        lineStyle: { color: palette.ink, width: 2.5 },
        itemStyle: { color: palette.ink },
        z: 10,
      },
      ...(hasBench
        ? [
            {
              name: `${data.benchmark_symbol} (Benchmark)`,
              type: 'line' as const,
              xAxisIndex: 0,
              yAxisIndex: 0,
              data: seriesPts.map((p) => p.benchmark_return_pct ?? null),
              showSymbol: false,
              smooth: false,
              lineStyle: { color: palette.muted, width: 1.5, type: 'dashed' as const },
              itemStyle: { color: palette.muted },
            },
          ]
        : []),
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
          smooth: false,
          lineStyle: { color, width: 1.5, opacity: 0.85 },
          itemStyle: { color },
        }
      }),
      {
        name: 'Blended Drawdown',
        type: 'line',
        xAxisIndex: 1,
        yAxisIndex: 1,
        data: blendedDD,
        showSymbol: false,
        smooth: false,
        lineStyle: { color: palette.loss, width: 1.5 },
        areaStyle: { color: palette.loss, opacity: 0.14 },
        itemStyle: { color: palette.loss },
      },
    ]

    return {
      backgroundColor: 'transparent',
      animationDuration: 250,
      legend: {
        top: 0,
        left: 0,
        textStyle: { color: palette.secondary, fontSize: 12 },
        data: [
          'Blended Portfolio',
          ...(hasBench ? [`${data.benchmark_symbol} (Benchmark)`] : []),
          ...data.items.map((i) => `#${i.id} ${i.name}`),
        ],
      },
      axisPointer: { link: [{ xAxisIndex: 'all' }] },
      grid: [
        { left: 64, right: 20, top: 44, height: '50%' },
        { left: 64, right: 20, top: '72%', height: '20%' },
      ],
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        borderWidth: 1,
        textStyle: { color: palette.ink, fontSize: 12 },
      },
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
          splitLine: { lineStyle: { color: palette.hairline, type: 'dashed' } },
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `${v >= 0 ? '+' : ''}${v.toFixed(1)}%`,
          },
        },
        {
          type: 'value',
          gridIndex: 1,
          max: 0,
          splitNumber: 2,
          splitLine: { lineStyle: { color: palette.hairline, type: 'dashed' } },
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `${v.toFixed(1)}%`,
          },
        },
      ],
      series: lineSeries,
    }
  }, [data, palette])

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="space-y-1">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1.5 text-sm text-(--e-muted) hover:text-(--e-ink) transition-colors"
          >
            <ArrowLeft className="w-4 h-4" />
            <span>Back to Experiments</span>
          </button>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Portfolio Comparison &amp; Allocation
          </h2>
          <p className="text-sm text-(--e-muted)">
            Comparing {experiments.length} completed experiments from daily equity curves
            {data?.blended.from_date &&
              ` · ${data.blended.from_date} → ${data.blended.to_date} (${data.blended.trading_days} trading days, ${data.date_alignment})`}
            {data?.blended.dates_truncated ? ' · rebased to common overlap' : ''}
          </p>
        </div>

        <button
          type="button"
          disabled={!data}
          onClick={() => setSaveModalOpen(true)}
          className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-45 hover:opacity-90 transition-opacity"
        >
          <BookmarkPlus className="w-4 h-4" />
          <span>Save as Portfolio</span>
        </button>
      </div>

      {/* Capital & Weight Allocation Bar */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-base font-medium text-(--e-ink)">
            <span>Capital Allocation</span>
            <InfoTip term="blended_portfolio" />
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <div className="inline-flex items-center gap-1.5">
              <span className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                Basis <InfoTip term="allocation_mode" />
              </span>
              <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) overflow-hidden">
                {(
                  [
                    ['auto', 'Auto'],
                    ['margin_normalized', 'Margin'],
                    ['lot_multipliers', 'Lots'],
                    ['account_equity', 'Account'],
                  ] as const
                ).map(([m, label]) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setAllocationMode(m)}
                    className={`px-2 py-1 text-xs transition-colors ${
                      allocationMode === m
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                        : 'text-(--e-secondary) hover:text-(--e-ink)'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
            <div className="inline-flex items-center gap-1.5">
              <span className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                Align <InfoTip term="date_alignment" />
              </span>
              <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) overflow-hidden">
                {(['overlap', 'union'] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setDateAlignment(m)}
                    className={`px-2 py-1 text-xs transition-colors ${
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
            <label className="inline-flex items-center gap-1.5 text-xs text-(--e-muted)">
              <span>Bench</span>
              <input
                type="text"
                value={benchmarkInput}
                onChange={(e) => setBenchmarkInput(e.target.value.toUpperCase())}
                className="w-16 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-sm uppercase text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
              />
            </label>
            <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
              <span>Capital ($)</span>
              <input
                type="number"
                min={1000}
                step={10000}
                value={capitalInput}
                onChange={(e) => setCapitalInput(e.target.value)}
                className="w-28 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) font-mono-num text-sm text-(--e-ink) text-right focus:outline-none focus:border-(--e-ink)"
              />
            </label>
            <button
              type="button"
              hidden={lotsMode}
              onClick={handleEqualWeights}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border text-sm transition-colors ${
                weightingMode === 'equal'
                  ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink) font-medium'
                  : 'border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>Equal</span>
            </button>
            <button
              type="button"
              hidden={lotsMode}
              onClick={() => setWeightingMode('inverse_vol')}
              className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border text-sm transition-colors ${
                weightingMode === 'inverse_vol'
                  ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink) font-medium'
                  : 'border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              <span>Inv-Vol</span>
              <InfoTip term="inverse_vol" />
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
          {experiments.map((exp, idx) => {
            const item = data?.items.find((i) => i.id === exp.id)
            const color = SERIES_COLORS[idx % SERIES_COLORS.length]
            return (
              <div
                key={exp.id}
                className="flex items-center justify-between gap-3 px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)"
              >
                <div className="min-w-0 flex items-center gap-2">
                  <span
                    className="w-2.5 h-2.5 rounded-full shrink-0"
                    style={{ backgroundColor: color }}
                  />
                  <div className="min-w-0">
                    <div className="text-sm font-medium text-(--e-ink) truncate">
                      #{exp.id} {exp.name}
                    </div>
                    <div className="text-xs font-mono-num text-(--e-muted)">
                      {item
                        ? `${(item.weight * 100).toFixed(1)}% · ${formatCurrency(item.allocated_capital)}`
                        : '—'}
                      {item && (item.peak_collateral ?? 0) > 0 && (
                        <>
                          {' '}
                          · Peak {formatCurrency(item.peak_collateral ?? 0)}
                          {item.implied_lots ? ` · ${item.implied_lots} lots` : ''}
                        </>
                      )}
                      {item && (item.peak_collateral ?? 0) <= 0 && (
                        <span className="text-(--e-caution)"> · no Peak Margin (legacy run)</span>
                      )}
                    </div>
                  </div>
                </div>
                {lotsMode ? (
                  <div className="flex items-center gap-1 shrink-0">
                    <input
                      type="number"
                      min={0}
                      step={1}
                      value={lotInputs[exp.id] ?? '1'}
                      onChange={(e) =>
                        setLotInputs((prev) => ({ ...prev, [exp.id]: e.target.value }))
                      }
                      aria-label={`Lots for experiment ${exp.id}`}
                      className="w-16 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) font-mono-num text-sm text-(--e-ink) text-right focus:outline-none focus:border-(--e-ink)"
                    />
                    <span className="text-xs text-(--e-muted)">× lots</span>
                  </div>
                ) : (
                  <input
                    type="number"
                    min={0}
                    step={5}
                    value={
                      weightingMode === 'manual'
                        ? (weightInputs[exp.id] ?? '0')
                        : item
                          ? (item.weight * 100).toFixed(1)
                          : '0'
                    }
                    onChange={(e) => {
                      setWeightingMode('manual')
                      setWeightInputs((prev) => ({ ...prev, [exp.id]: e.target.value }))
                    }}
                    aria-label={`Weight for experiment ${exp.id}`}
                    className="w-20 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) font-mono-num text-sm text-(--e-ink) text-right focus:outline-none focus:border-(--e-ink)"
                  />
                )}
              </div>
            )
          })}
        </div>
      </div>

      {compareQuery.isLoading && !data ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>Computing portfolio blend &amp; correlation matrix…</span>
        </div>
      ) : compareQuery.isError ? (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-6 text-sm text-(--e-loss)">
          Comparison failed: {(compareQuery.error as Error).message}
        </div>
      ) : (
        data && (
          <>
            {/* Blended KPI Strip */}
            <div className="grid grid-cols-2 md:grid-cols-6 gap-3">
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted)">Blended Return</div>
                <div
                  className={`font-mono-num text-xl mt-1 ${
                    data.blended.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                  }`}
                >
                  {data.blended.total_return_pct >= 0 ? '+' : ''}
                  {data.blended.total_return_pct.toFixed(2)}%
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  Net {formatCurrency(data.blended.net_pl)}
                  {(data.blended.estimated_peak_margin ?? 0) > 0 &&
                    ` · Margin ${formatCurrency(data.blended.estimated_peak_margin ?? 0)} (${(data.blended.margin_utilization_pct ?? 0).toFixed(0)}%)`}
                </div>
              </div>
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted)">Blended Max DD</div>
                <div className="font-mono-num text-xl mt-1 text-(--e-loss)">
                  -{data.blended.max_drawdown_pct.toFixed(2)}%
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  {formatCurrency(data.blended.max_drawdown_usd ?? 0)} · RoMaD{' '}
                  {(data.blended.romad ?? 0).toFixed(1)}x
                </div>
              </div>
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                  <span>Sharpe Ratio</span>
                  <InfoTip term="sharpe_sortino" />
                </div>
                <div className="font-mono-num text-xl mt-1 text-(--e-ink)">
                  {data.blended.sharpe_ratio.toFixed(2)}
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  Sortino {data.blended.sortino_ratio.toFixed(2)}
                </div>
              </div>
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                  <span>Calmar Ratio</span>
                  <InfoTip term="calmar_ratio" />
                </div>
                <div className="font-mono-num text-xl mt-1 text-(--e-ink)">
                  {data.blended.calmar_ratio.toFixed(2)}
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  Ann. {data.blended.annualized_return_pct.toFixed(2)}%
                </div>
              </div>
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                  <span>Tail Risk (CVaR 95%)</span>
                  <InfoTip term="tail_risk" />
                </div>
                <div className="font-mono-num text-xl mt-1 text-(--e-loss)">
                  {formatCurrency(data.blended.cvar_95)}
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  Worst day {formatCurrency(data.blended.worst_day_pl)}
                </div>
              </div>
              <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
                <div className="text-xs text-(--e-muted) inline-flex items-center gap-1">
                  <span>Beta vs {data.benchmark_symbol}</span>
                  <InfoTip term="beta" />
                </div>
                <div className="font-mono-num text-xl mt-1 text-(--e-ink)">
                  {data.blended.benchmark?.available && data.blended.benchmark.beta != null
                    ? data.blended.benchmark.beta.toFixed(2)
                    : 'N/A'}
                </div>
                <div className="text-xs font-mono-num text-(--e-muted) mt-1">
                  {data.blended.benchmark?.available && data.blended.benchmark.alpha_pct != null
                    ? `Alpha ${data.blended.benchmark.alpha_pct >= 0 ? '+' : ''}${data.blended.benchmark.alpha_pct.toFixed(1)}%`
                    : `No local ${data.benchmark_symbol} bars`}
                </div>
              </div>
            </div>

            {/* Overlaid Return + Blended Drawdown Chart */}
            <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
              <div className="text-base font-medium text-(--e-ink) mb-3">
                Cumulative Return Overlay &amp; Blended Drawdown
              </div>
              <EChart option={chartOption} className="w-full h-[380px]" />
            </div>

            {/* Correlation Matrix */}
            <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
              <div className="px-5 py-3.5 border-b border-(--e-hairline) flex items-center gap-2">
                <h3 className="text-base font-medium text-(--e-ink)">
                  Daily Return Correlation Matrix
                </h3>
                <InfoTip term="correlation_matrix" />
              </div>
              <div className="overflow-x-auto">
                <table className="w-full text-sm border-collapse">
                  <thead>
                    <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                      <th className="py-2.5 pl-5 pr-4 text-left font-medium">Strategy</th>
                      {data.correlation.experiment_ids.map((id) => (
                        <th key={id} className="py-2.5 px-3 text-right font-mono-num font-medium">
                          #{id}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-(--e-hairline)">
                    {data.correlation.labels.map((label, rIdx) => (
                      <tr key={data.correlation.experiment_ids[rIdx]}>
                        <td className="py-2.5 pl-5 pr-4 text-(--e-ink) font-medium whitespace-nowrap">
                          {label}
                        </td>
                        {data.correlation.matrix[rIdx].map((val, cIdx) => {
                          const isDiag = rIdx === cIdx
                          const overlap = data.correlation.overlap_days[rIdx]?.[cIdx] ?? 0
                          const cellTone = isDiag
                            ? 'text-(--e-muted) bg-(--e-subtle)'
                            : val >= 0.7
                              ? 'text-(--e-loss) bg-(--e-loss-fill)'
                              : val <= 0.25
                                ? 'text-(--e-profit) bg-(--e-profit-fill)'
                                : 'text-(--e-ink)'
                          return (
                            <td
                              key={data.correlation.experiment_ids[cIdx]}
                              className={`py-2.5 px-3 text-right font-mono-num ${cellTone}`}
                              title={`${overlap} overlapping trading days`}
                            >
                              <div>{val.toFixed(2)}</div>
                              {!isDiag && (
                                <div className="text-xs text-(--e-muted)">{overlap}d</div>
                              )}
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            {/* Side-by-Side Metrics Comparison Table */}
            <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
              <div className="px-5 py-3.5 border-b border-(--e-hairline)">
                <h3 className="text-base font-medium text-(--e-ink)">
                  Side-by-Side Risk &amp; Allocation Summary
                </h3>
              </div>
              <div className="overflow-x-auto">
                <table className="w-full text-sm border-collapse">
                  <thead>
                    <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                      <th className="py-2.5 pl-5 pr-4 text-left font-medium">Experiment</th>
                      <th className="py-2.5 px-3 text-right font-medium">Weight</th>
                      <th className="py-2.5 px-3 text-right font-medium">Return</th>
                      <th className="py-2.5 px-3 text-right font-medium">Ann.</th>
                      <th className="py-2.5 px-3 text-right font-medium">Max DD</th>
                      <th className="py-2.5 px-3 text-right font-medium">Sharpe</th>
                      <th className="py-2.5 px-3 text-right font-medium">Sortino</th>
                      <th className="py-2.5 px-3 text-right font-medium">Calmar</th>
                      <th className="py-2.5 px-3 text-right font-medium">Longest DD</th>
                      <th className="py-2.5 pl-3 pr-5 text-right font-medium">CVaR 95%</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-(--e-hairline) font-mono-num">
                    {data.items.map((item) => (
                      <tr key={item.id}>
                        <td className="py-2.5 pl-5 pr-4 font-sans text-(--e-ink) whitespace-nowrap">
                          #{item.id} {item.name}
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-secondary)">
                          {(item.weight * 100).toFixed(1)}%
                        </td>
                        <td
                          className={`py-2.5 px-3 text-right ${
                            item.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                          }`}
                        >
                          {item.total_return_pct >= 0 ? '+' : ''}
                          {item.total_return_pct.toFixed(2)}%
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-secondary)">
                          {item.annualized_return_pct.toFixed(2)}%
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-loss)">
                          -{item.max_drawdown_pct.toFixed(2)}%
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-ink)">
                          {item.sharpe_ratio.toFixed(2)}
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-ink)">
                          {item.sortino_ratio.toFixed(2)}
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-ink)">
                          {item.calmar_ratio.toFixed(2)}
                        </td>
                        <td className="py-2.5 px-3 text-right text-(--e-secondary)">
                          {item.longest_drawdown_days}d
                        </td>
                        <td className="py-2.5 pl-3 pr-5 text-right text-(--e-loss)">
                          {formatCurrency(item.cvar_95)}
                        </td>
                      </tr>
                    ))}
                    <tr className="bg-(--e-subtle) font-medium">
                      <td className="py-2.5 pl-5 pr-4 font-sans text-(--e-ink)">
                        Blended Portfolio ({formatCurrency(data.blended.initial_capital)})
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">100.0%</td>
                      <td
                        className={`py-2.5 px-3 text-right ${
                          data.blended.total_return_pct >= 0
                            ? 'text-(--e-profit)'
                            : 'text-(--e-loss)'
                        }`}
                      >
                        {data.blended.total_return_pct >= 0 ? '+' : ''}
                        {data.blended.total_return_pct.toFixed(2)}%
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">
                        {data.blended.annualized_return_pct.toFixed(2)}%
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-loss)">
                        -{data.blended.max_drawdown_pct.toFixed(2)}%
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">
                        {data.blended.sharpe_ratio.toFixed(2)}
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">
                        {data.blended.sortino_ratio.toFixed(2)}
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">
                        {data.blended.calmar_ratio.toFixed(2)}
                      </td>
                      <td className="py-2.5 px-3 text-right text-(--e-ink)">
                        {data.blended.longest_drawdown_days}d
                      </td>
                      <td className="py-2.5 pl-3 pr-5 text-right text-(--e-loss)">
                        {formatCurrency(data.blended.cvar_95)}
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </>
        )
      )}

      {saveModalOpen && data && (
        <NewPortfolioModal
          initial={{
            name: experiments
              .map((e) => e.name)
              .join(' + ')
              .slice(0, 64),
            experimentIds: ids,
            weights: Object.fromEntries(
              data.items.map((it) => [it.id, (it.weight * 100).toFixed(1)]),
            ),
            weightingMode,
            allocationMode: data.allocation_mode,
            lotMultipliers: Object.fromEntries(ids.map((id, i) => [id, String(parsedLots[i])])),
            dateAlignment,
            benchmarkSymbol: benchmarkSym,
            capital: parsedCapital,
          }}
          onClose={() => setSaveModalOpen(false)}
          onCreated={(created) => {
            setSaveModalOpen(false)
            navigate(`/portfolios/${created.id}`)
          }}
        />
      )}
    </div>
  )
}
