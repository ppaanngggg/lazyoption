import { useEffect, useRef } from 'react'
import * as echarts from 'echarts'
import type { EquityPoint } from '../../lib/api'
import { useTheme } from '../../lib/theme'
import { formatCurrency } from '../signals/constants'

interface EquityCurveChartProps {
  points: EquityPoint[]
  initialEquity: number
}

export function EquityCurveChart({ points, initialEquity }: EquityCurveChartProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)
  const { theme } = useTheme()

  useEffect(() => {
    if (!containerRef.current) return
    const chart = echarts.init(containerRef.current)
    chartRef.current = chart

    const onResize = () => chart.resize()
    window.addEventListener('resize', onResize)
    return () => {
      window.removeEventListener('resize', onResize)
      chart.dispose()
      chartRef.current = null
    }
  }, [])

  useEffect(() => {
    const chart = chartRef.current
    if (!chart) return

    const styles = getComputedStyle(document.documentElement)
    const ink = styles.getPropertyValue('--e-ink').trim() || '#F2EFE9'
    const muted = styles.getPropertyValue('--e-muted').trim() || '#736D65'
    const hairline = styles.getPropertyValue('--e-hairline').trim() || 'rgba(245, 240, 230, 0.1)'
    const surface = styles.getPropertyValue('--e-surface').trim() || '#171613'
    const profit = styles.getPropertyValue('--e-profit').trim() || '#34D399'
    const loss = styles.getPropertyValue('--e-loss').trim() || '#F87171'

    const dates = points.map((p) => p.timestamp.slice(0, 10))
    const values = points.map((p) => Number(p.total_equity.toFixed(2)))
    const finalEquity = values.length > 0 ? values[values.length - 1] : initialEquity
    const lineColor = finalEquity >= initialEquity ? profit : loss

    chart.setOption({
      animation: false,
      grid: {
        top: 20,
        right: 20,
        bottom: 28,
        left: 72,
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: surface,
        borderColor: hairline,
        borderWidth: 1,
        textStyle: {
          color: ink,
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
        axisLine: { lineStyle: { color: hairline } },
        axisTick: { show: false },
        axisLabel: {
          color: muted,
          fontSize: 10,
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
        },
      },
      yAxis: {
        type: 'value',
        scale: true,
        splitLine: { lineStyle: { color: hairline } },
        axisLabel: {
          color: muted,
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
                  lineStyle: { color: muted, type: 'dashed', width: 1 },
                  label: {
                    show: true,
                    position: 'insideEndTop',
                    formatter: `Start ${formatCurrency(initialEquity)}`,
                    color: muted,
                    fontSize: 10,
                  },
                  data: [{ yAxis: initialEquity }],
                }
              : undefined,
        },
      ],
    })
  }, [points, initialEquity, theme])

  if (points.length === 0) {
    return (
      <div className="h-56 flex items-center justify-center border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-canvas)] text-xs text-[var(--e-muted)]">
        No equity curve snapshots recorded for this experiment.
      </div>
    )
  }

  return (
    <div className="border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-canvas)] p-3">
      <div ref={containerRef} className="w-full h-56" />
    </div>
  )
}
