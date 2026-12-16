import type { EChartsOption, SeriesOption } from 'echarts'
import { useMemo } from 'react'
import {
  buildAxisLabel,
  buildAxisLine,
  buildChartLegend,
  buildChartTooltip,
  buildSplitLine,
  getSeriesColors,
  useChartPalette,
} from '../../lib/chartTheme'
import { useTheme } from '../../lib/theme'
import { EChart } from '../EChart'

export interface PortfolioReturnSeries {
  name: string
  returnsPct: Array<number | null>
  drawdownsPct: Array<number | null>
  color?: string
  drawdownName?: string
  fillDrawdown?: boolean
}

export interface PortfolioReturnChartProps {
  dates: string[]
  series: PortfolioReturnSeries[]
  benchmark?: {
    symbol: string
    returnsPct: Array<number | null>
  }
  height?: number | string
  className?: string
  emptyMessage?: string
}

/**
 * Shared dual-grid Cumulative Return + Drawdown ECharts component used by both
 * PortfolioDetailView (single portfolio) and PortfolioComparePanel (multi-portfolio comparison).
 */
export function PortfolioReturnChart({
  dates,
  series,
  benchmark,
  height = 380,
  className = '',
  emptyMessage = 'No equity curve points available.',
}: PortfolioReturnChartProps) {
  const { theme } = useTheme()
  const palette = useChartPalette()

  const option = useMemo<EChartsOption>(() => {
    if (dates.length === 0 || series.length === 0) return {}

    const colors = getSeriesColors(theme)
    const isSingle = series.length === 1
    const hasBench =
      Boolean(benchmark) &&
      (benchmark?.returnsPct.some((v) => v !== null && v !== undefined) ?? false)

    const echartsSeries: SeriesOption[] = []

    series.forEach((s, idx) => {
      const returnColor = s.color ?? (isSingle ? palette.ink : colors[idx % colors.length])
      echartsSeries.push({
        name: s.name,
        type: 'line',
        xAxisIndex: 0,
        yAxisIndex: 0,
        data: s.returnsPct,
        showSymbol: false,
        lineStyle: { color: returnColor, width: isSingle ? 2.2 : 2 },
        itemStyle: { color: returnColor },
      })
    })

    if (hasBench && benchmark) {
      echartsSeries.push({
        name: `${benchmark.symbol} (Benchmark)`,
        type: 'line',
        xAxisIndex: 0,
        yAxisIndex: 0,
        data: benchmark.returnsPct,
        showSymbol: false,
        lineStyle: { color: palette.muted, width: 1.5, type: 'dashed' },
        itemStyle: { color: palette.muted },
      })
    }

    series.forEach((s, idx) => {
      const ddColor = s.color ?? (isSingle ? palette.loss : colors[idx % colors.length])
      const ddName = s.drawdownName ?? (isSingle ? 'Drawdown' : `${s.name} DD`)
      echartsSeries.push({
        name: ddName,
        type: 'line',
        xAxisIndex: 1,
        yAxisIndex: 1,
        data: s.drawdownsPct,
        showSymbol: false,
        lineStyle: { color: ddColor, width: 1.5 },
        itemStyle: { color: ddColor },
        ...(s.fillDrawdown ? { areaStyle: { color: ddColor, opacity: 0.14 } } : {}),
      })
    })

    const legendData = [
      ...series.map((s) => s.name),
      ...(hasBench && benchmark ? [`${benchmark.symbol} (Benchmark)`] : []),
      ...(isSingle ? [series[0].drawdownName ?? 'Drawdown'] : []),
    ]

    return {
      animation: false,
      tooltip: buildChartTooltip(palette, {
        axisPointer: { type: 'cross', lineStyle: { color: palette.muted } },
      }),
      legend: buildChartLegend(palette, { data: legendData }),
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
          axisLine: buildAxisLine(palette),
          axisLabel: { show: false },
          axisTick: { show: false },
        },
        {
          type: 'category',
          gridIndex: 1,
          data: dates,
          axisLine: buildAxisLine(palette),
          axisLabel: buildAxisLabel(palette),
        },
      ],
      yAxis: [
        {
          type: 'value',
          gridIndex: 0,
          axisLabel: buildAxisLabel(palette, { formatter: '{value}%' }),
          splitLine: buildSplitLine(palette),
        },
        {
          type: 'value',
          gridIndex: 1,
          max: 0,
          axisLabel: buildAxisLabel(palette, { formatter: '{value}%' }),
          splitLine: buildSplitLine(palette),
        },
      ],
      series: echartsSeries,
    }
  }, [dates, series, benchmark, palette, theme])

  if (dates.length === 0 || series.length === 0) {
    return (
      <div
        className={`flex items-center justify-center text-sm text-(--e-muted) ${className}`}
        style={
          height !== undefined
            ? { height: typeof height === 'number' ? `${height}px` : height }
            : undefined
        }
      >
        {emptyMessage}
      </div>
    )
  }

  return <EChart option={option} height={height} className={className} />
}
