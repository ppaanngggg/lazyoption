import type { EChartsOption } from 'echarts'
import { useMemo } from 'react'
import type { EquityPoint } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'

interface EquityDrawdownChartProps {
  points: EquityPoint[]
  initialEquity: number
}

export function EquityDrawdownChart({ points, initialEquity }: EquityDrawdownChartProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const option = useMemo<EChartsOption>(() => {
    if (!points || points.length === 0) return {}

    const labels = points.map((p) => p.timestamp.slice(0, 10))
    const equities = points.map((p) => Number(p.total_equity.toFixed(2)))
    let peak = initialEquity > 0 ? initialEquity : equities[0]
    const drawdowns = equities.map((eq) => {
      if (eq > peak) peak = eq
      if (peak <= 0) return 0
      return Number((-((peak - eq) / peak) * 100).toFixed(2))
    })

    const finalEq = equities[equities.length - 1] ?? initialEquity
    const isProfit = finalEq >= initialEquity
    const lineColor = isProfit ? palette.profit : palette.loss

    return {
      backgroundColor: 'transparent',
      animationDuration: 300,
      axisPointer: {
        link: [{ xAxisIndex: 'all' }],
      },
      grid: [
        { left: 72, right: 20, top: 20, height: '54%' },
        { left: 72, right: 20, top: '72%', height: '20%' },
      ],
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        borderWidth: 1,
        textStyle: { color: palette.ink, fontSize: 12 },
        axisPointer: {
          type: 'line',
          lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
        },
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as { dataIndex?: number } | undefined
          const idx = first?.dataIndex ?? 0
          const pt = points[idx]
          if (!pt) return ''
          const dd = drawdowns[idx] ?? 0
          const delta = pt.total_equity - initialEquity
          const deltaPct = initialEquity > 0 ? (delta / initialEquity) * 100 : 0
          const sign = delta >= 0 ? '+' : ''
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.55;">`,
            `<div style="color:${palette.muted};margin-bottom:4px;">${pt.timestamp.slice(0, 10)}</div>`,
            `<div>Equity: <b>${formatCurrency(pt.total_equity)}</b> (${sign}${deltaPct.toFixed(2)}%)</div>`,
            `<div>Drawdown: <span style="color:${dd < 0 ? palette.loss : palette.muted};">${dd.toFixed(2)}%</span></div>`,
            `<div>Realized P&amp;L: ${formatCurrency(pt.realized_pl)}</div>`,
            `</div>`,
          ].join('')
        },
      },
      xAxis: [
        {
          type: 'category',
          gridIndex: 0,
          data: labels,
          boundaryGap: false,
          axisLine: { lineStyle: { color: palette.hairline } },
          axisTick: { show: false },
          axisLabel: { show: false },
        },
        {
          type: 'category',
          gridIndex: 1,
          data: labels,
          boundaryGap: false,
          axisLine: { lineStyle: { color: palette.hairline } },
          axisTick: { show: false },
          axisLabel: { color: palette.muted, fontSize: 12 },
        },
      ],
      yAxis: [
        {
          type: 'value',
          gridIndex: 0,
          scale: true,
          splitNumber: 4,
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `$${Math.round(v).toLocaleString()}`,
          },
          splitLine: { lineStyle: { color: palette.hairline } },
        },
        {
          type: 'value',
          gridIndex: 1,
          max: 0,
          splitNumber: 2,
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `${v.toFixed(1)}%`,
          },
          splitLine: { lineStyle: { color: palette.hairline } },
        },
      ],
      series: [
        {
          name: 'Equity',
          type: 'line',
          xAxisIndex: 0,
          yAxisIndex: 0,
          data: equities,
          showSymbol: equities.length <= 25,
          symbolSize: 4,
          smooth: false,
          lineStyle: { color: lineColor, width: 2 },
          itemStyle: { color: lineColor },
          areaStyle: { color: lineColor, opacity: 0.08 },
          markLine: {
            silent: true,
            symbol: 'none',
            lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
            label: { show: false },
            data: [{ yAxis: initialEquity }],
          },
        },
        {
          name: 'Drawdown',
          type: 'line',
          xAxisIndex: 1,
          yAxisIndex: 1,
          data: drawdowns,
          showSymbol: false,
          smooth: false,
          lineStyle: { color: palette.loss, width: 1.25 },
          itemStyle: { color: palette.loss },
          areaStyle: { color: palette.loss, opacity: 0.16 },
        },
      ],
    }
  }, [points, initialEquity, palette])

  if (!points || points.length === 0) {
    return (
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-6 text-center text-sm text-(--e-muted)">
        No equity points recorded for this experiment.
      </div>
    )
  }

  return (
    <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
      <div className="flex items-center justify-between mb-2">
        <span className="text-sm font-medium text-(--e-ink)">Equity Curve &amp; Drawdown</span>
        <span className="font-mono-num text-xs text-(--e-muted)">
          {points.length} sessions · Start {formatCurrency(initialEquity)}
        </span>
      </div>
      <EChart option={option} height={310} />
    </div>
  )
}
