import type { EChartsOption } from 'echarts'
import { RotateCcw, ZoomIn, ZoomOut } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { PayoffPoint } from '../../lib/api'
import {
  buildAxisLabel,
  buildAxisLine,
  buildChartTooltip,
  buildSplitLine,
  useChartPalette,
} from '../../lib/chartTheme'
import { formatSignedCurrency, formatUsdAxisTick } from '../../lib/format'
import { EChart } from '../EChart'

export interface PayoffChartProps {
  points: PayoffPoint[]
  spot: number
  breakevens?: number[]
  height?: number | string
  className?: string
  showZoomControls?: boolean
  emptyMessage?: string
}

const ZOOM_LEVELS = [1, 0.7, 0.45, 0.25] as const

/**
 * Shared option expiration payoff diagram used by SignalDetailPanel and SignalPayoffChart.
 * Uses explicit zoom buttons (never `dataZoom: [{ type: 'inside' }]`) so page scroll is never hijacked.
 */
export function PayoffChart({
  points,
  spot,
  breakevens = [],
  height = 220,
  className = '',
  showZoomControls = false,
  emptyMessage = 'No payoff curve data available.',
}: PayoffChartProps) {
  const palette = useChartPalette()
  const [zoomIdx, setZoomIdx] = useState(0)

  const option = useMemo<EChartsOption>(() => {
    if (points.length === 0) return {}

    const rawMin = points[0].price
    const rawMax = points[points.length - 1].price
    const fullSpan = Math.max(rawMax - rawMin, 1)
    const zoomFactor = ZOOM_LEVELS[zoomIdx] ?? 1

    let minPrice = rawMin
    let maxPrice = rawMax
    if (zoomFactor < 1) {
      const halfSpan = (fullSpan * zoomFactor) / 2
      const center =
        Number.isFinite(spot) && spot >= rawMin && spot <= rawMax ? spot : (rawMin + rawMax) / 2
      minPrice = Math.max(rawMin, center - halfSpan)
      maxPrice = Math.min(rawMax, center + halfSpan)
    }

    const markLineData: Array<Record<string, unknown>> = [
      {
        yAxis: 0,
        lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
        label: { show: false },
      },
      {
        xAxis: spot,
        lineStyle: { color: palette.spot, type: 'dotted', width: 1.5 },
        label: {
          show: true,
          formatter: `Spot $${spot.toFixed(2)}`,
          color: palette.secondary,
          fontSize: 12,
          position: 'insideEndTop',
        },
      },
      ...breakevens.map((be, idx) => ({
        xAxis: be,
        lineStyle: { color: palette.caution, type: 'dashed', width: 1.2 },
        label: {
          show: true,
          formatter:
            breakevens.length > 1 ? `BE${idx + 1} $${be.toFixed(2)}` : `BE $${be.toFixed(2)}`,
          color: palette.caution,
          fontSize: 12,
          position: 'insideStartTop',
        },
      })),
    ]

    return {
      backgroundColor: 'transparent',
      animationDuration: 200,
      grid: { left: 60, right: 18, top: 28, bottom: 28 },
      tooltip: buildChartTooltip(palette, {
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as { data?: [number, number] } | undefined
          if (!first?.data) return ''
          const [px, pnl] = first.data
          const color = pnl >= 0 ? palette.profit : palette.loss
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.5;">`,
            `<div style="color:${palette.muted};">At Expiry: $${px.toFixed(2)}</div>`,
            `<div>P&amp;L: <b style="color:${color};">${formatSignedCurrency(pnl, 0)}</b></div>`,
            `</div>`,
          ].join('')
        },
      }),
      visualMap: {
        type: 'piecewise',
        show: false,
        dimension: 1,
        pieces: [
          { min: 0, max: 1e9, color: palette.profit },
          { min: -1e9, max: 0, color: palette.loss },
        ],
      },
      xAxis: {
        type: 'value',
        min: minPrice,
        max: maxPrice,
        axisLabel: buildAxisLabel(palette, {
          formatter: (v: number) => `$${Math.round(v)}`,
        }),
        axisLine: buildAxisLine(palette),
        splitLine: buildSplitLine(palette),
      },
      yAxis: {
        type: 'value',
        scale: true,
        splitNumber: 4,
        axisLabel: buildAxisLabel(palette, {
          formatter: (v: number) => formatUsdAxisTick(v),
        }),
        splitLine: buildSplitLine(palette),
      },
      series: [
        {
          name: 'Expiration P&L',
          type: 'line',
          smooth: false,
          symbol: 'none',
          lineStyle: { width: 2 },
          areaStyle: { opacity: 0.1 },
          markLine: {
            silent: true,
            symbol: 'none',
            data: markLineData as never,
          },
          data: points.map((p) => [p.price, p.pnl]),
        },
      ],
    }
  }, [points, spot, breakevens, palette, zoomIdx])

  if (points.length === 0) {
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

  return (
    <div className={`relative ${className}`}>
      {showZoomControls && (
        <div className="flex items-center justify-end gap-1 mb-1.5">
          <button
            type="button"
            disabled={zoomIdx >= ZOOM_LEVELS.length - 1}
            onClick={() => setZoomIdx((z) => Math.min(ZOOM_LEVELS.length - 1, z + 1))}
            className="p-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
            title="Zoom in around spot"
            aria-label="Zoom in"
          >
            <ZoomIn className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            disabled={zoomIdx <= 0}
            onClick={() => setZoomIdx((z) => Math.max(0, z - 1))}
            className="p-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-35 disabled:cursor-not-allowed transition-colors"
            title="Zoom out"
            aria-label="Zoom out"
          >
            <ZoomOut className="w-3.5 h-3.5" />
          </button>
          {zoomIdx > 0 && (
            <button
              type="button"
              onClick={() => setZoomIdx(0)}
              className="p-1 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              title="Reset zoom"
              aria-label="Reset zoom"
            >
              <RotateCcw className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      )}
      <EChart option={option} height={height} />
    </div>
  )
}
