import { useMemo } from 'react'
import type { EChartsOption } from 'echarts'
import type { EquityPoint } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'

interface EquityCurveChartProps {
  points: EquityPoint[]
  initialEquity: number
}

export function EquityCurveChart({ points, initialEquity }: EquityCurveChartProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const option = useMemo<EChartsOption>(() => {
    const dates = points.map((p) => p.timestamp.slice(0, 10))
    const values = points.map((p) => Number(p.total_equity.toFixed(2)))
    const finalEquity = values.length > 0 ? values[values.length - 1] : initialEquity
    const lineColor = finalEquity >= initialEquity ? palette.profit : palette.loss

    return {
      animation: false,
      backgroundColor: 'transparent',
      grid: {
        top: 20,
        right: 20,
        bottom: 28,
        left: 72,
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        borderWidth: 1,
        textStyle: {
          color: palette.ink,
          fontSize: 11,
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
        },
        formatter: (params: unknown) => {
          const arr = Array.isArray(params) ? params : []
          const first = arr[0] as { dataIndex?: number } | undefined
          if (!first || typeof first.dataIndex !== 'number') return ''
          const pt = points[first.dataIndex]
          if (!pt) return ''
          return [
            `<div style="margin-bottom:4px;font-weight:600">${pt.timestamp.slice(0, 10)}</div>`,
            `Equity: ${formatCurrency(pt.total_equity)}`,
            `Cash: ${formatCurrency(pt.total_cash)}`,
            `Option BP: ${formatCurrency(pt.option_bp)}`,
            `Realized P&L: ${formatCurrency(pt.realized_pl)}`,
            `Unrealized P&L: ${formatCurrency(pt.unrealized_pl)}`,
          ].join('<br/>')
        },
      },
      xAxis: {
        type: 'category',
        data: dates,
        boundaryGap: false,
        axisLine: { lineStyle: { color: palette.hairline } },
        axisTick: { show: false },
        axisLabel: {
          color: palette.muted,
          fontSize: 10,
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
        },
      },
      yAxis: {
        type: 'value',
        scale: true,
        splitLine: { lineStyle: { color: palette.hairline } },
        axisLabel: {
          color: palette.muted,
          fontSize: 10,
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
          formatter: (val: number) => `$${Math.round(val).toLocaleString()}`,
        },
      },
      series: [
        {
          name: 'Total Equity',
          type: 'line',
          data: values,
          showSymbol: points.length <= 2,
          symbolSize: 5,
          lineStyle: { color: lineColor, width: 1.75 },
          itemStyle: { color: lineColor },
          markLine:
            initialEquity > 0
              ? {
                  silent: true,
                  symbol: 'none',
                  lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
                  label: {
                    show: true,
                    position: 'insideEndTop',
                    formatter: `Start ${formatCurrency(initialEquity)}`,
                    color: palette.muted,
                    fontSize: 10,
                  },
                  data: [{ yAxis: initialEquity }],
                }
              : undefined,
        },
      ],
    }
  }, [points, initialEquity, palette])

  if (points.length === 0) {
    return (
      <div className="h-56 flex items-center justify-center border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-canvas)] text-xs text-[var(--e-muted)]">
        No equity curve snapshots recorded for this experiment.
      </div>
    )
  }

  return (
    <div className="border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-canvas)] p-3">
      <EChart option={option} height={224} />
    </div>
  )
}
