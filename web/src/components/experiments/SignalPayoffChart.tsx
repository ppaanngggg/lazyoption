import { useQuery } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { Loader2 } from 'lucide-react'
import { useMemo } from 'react'
import { api, type Signal } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'

interface SignalPayoffChartProps {
  signal: Signal
  height?: number
}

export function SignalPayoffChart({ signal, height = 220 }: SignalPayoffChartProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const payoffQuery = useQuery({
    queryKey: queryKeys.signalPayoff(signal.id),
    queryFn: () => api.getSignalPayoff(signal.id),
  })

  const option = useMemo<EChartsOption>(() => {
    const payoff = payoffQuery.data
    const points = payoff?.series ?? []
    const spot = payoff?.underlying_price ?? signal.underlying_price
    const breakevens = payoff?.breakevens ?? signal.breakevens ?? []

    if (points.length === 0) return {}

    const markLineData: Array<{
      xAxis?: number
      yAxis?: number
      lineStyle: { color: string; type: 'dashed' | 'solid'; width?: number }
      label: {
        show: boolean
        formatter?: string
        color?: string
        fontSize?: number
        position?: 'end' | 'start' | 'insideStartBottom' | 'insideEndTop'
      }
    }> = [
      {
        yAxis: 0,
        lineStyle: { color: palette.muted, type: 'solid', width: 1 },
        label: { show: false },
      },
      {
        xAxis: spot,
        lineStyle: { color: palette.spot, type: 'dashed', width: 1.5 },
        label: {
          show: true,
          formatter: `Spot $${spot.toFixed(2)}`,
          color: palette.ink,
          fontSize: 12,
          position: 'end',
        },
      },
    ]

    for (const be of breakevens) {
      markLineData.push({
        xAxis: be,
        lineStyle: { color: palette.caution, type: 'dashed', width: 1 },
        label: {
          show: true,
          formatter: `BE $${be.toFixed(2)}`,
          color: palette.caution,
          fontSize: 12,
          position: 'insideStartBottom',
        },
      })
    }

    const minPrice = points[0].price
    const maxPrice = points[points.length - 1].price

    return {
      backgroundColor: 'transparent',
      animationDuration: 220,
      grid: { left: 60, right: 18, top: 28, bottom: 28 },
      dataZoom: [
        {
          type: 'inside',
          xAxisIndex: 0,
          filterMode: 'none',
        },
      ],
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        borderWidth: 1,
        textStyle: { color: palette.ink, fontSize: 12 },
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as { data?: [number, number] } | undefined
          if (!first?.data) return ''
          const [px, pnl] = first.data
          const color = pnl >= 0 ? palette.profit : palette.loss
          const sign = pnl >= 0 ? '+' : ''
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.5;">`,
            `<div style="color:${palette.muted};">At Expiry: $${px.toFixed(2)}</div>`,
            `<div>P&amp;L: <b style="color:${color};">${sign}${formatCurrency(pnl)}</b></div>`,
            `</div>`,
          ].join('')
        },
      },
      xAxis: {
        type: 'value',
        min: minPrice,
        max: maxPrice,
        axisLine: { lineStyle: { color: palette.hairline } },
        axisLabel: {
          color: palette.muted,
          fontSize: 12,
          formatter: (v: number) => `$${v.toFixed(0)}`,
        },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      yAxis: {
        type: 'value',
        scale: true,
        splitNumber: 4,
        axisLabel: {
          color: palette.muted,
          fontSize: 12,
          formatter: (v: number) => `$${v}`,
        },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      visualMap: {
        type: 'piecewise',
        show: false,
        dimension: 1,
        pieces: [
          { min: 0, max: 1e9, color: palette.profit },
          { min: -1e9, max: 0, color: palette.loss },
        ],
      },
      series: [
        {
          type: 'line',
          data: points.map((p) => [p.price, p.pnl]),
          showSymbol: false,
          lineStyle: { width: 2 },
          areaStyle: { opacity: 0.08 },
          markLine: {
            silent: true,
            symbol: 'none',
            data: markLineData,
          },
        },
      ],
    }
  }, [payoffQuery.data, signal.underlying_price, signal.breakevens, palette])

  const maxProfit = payoffQuery.data?.max_profit ?? signal.max_profit
  const maxLoss = payoffQuery.data?.max_loss ?? signal.max_loss
  const breakevens = payoffQuery.data?.breakevens ?? signal.breakevens ?? []

  return (
    <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="text-sm font-medium text-(--e-ink)">
          Signal Expiration Payoff{' '}
          <span className="text-xs font-normal text-(--e-muted)">(scroll to zoom)</span>
        </span>
        <div className="flex flex-wrap items-center gap-3 font-mono-num">
          <span className="text-(--e-profit)">Max +{formatCurrency(maxProfit)}</span>
          <span className="text-(--e-loss)">Risk -{formatCurrency(maxLoss)}</span>
          {breakevens.length > 0 && (
            <span className="text-(--e-caution)">
              BE {breakevens.map((b) => `$${b.toFixed(2)}`).join(' / ')}
            </span>
          )}
        </div>
      </div>

      {payoffQuery.isLoading ? (
        <div
          className="flex items-center justify-center gap-2 text-sm text-(--e-muted)"
          style={{ height }}
        >
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>Loading payoff curve...</span>
        </div>
      ) : payoffQuery.isError ? (
        <div className="text-sm text-(--e-loss) py-4">
          Failed to load payoff: {(payoffQuery.error as Error).message}
        </div>
      ) : (
        <EChart option={option} height={height} />
      )}
    </div>
  )
}
