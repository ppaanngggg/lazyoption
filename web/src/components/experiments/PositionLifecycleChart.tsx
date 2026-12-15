import { useQuery } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { Loader2 } from 'lucide-react'
import { useMemo } from 'react'
import { api } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'
import { formatExitReason } from './ExperimentOverviewCharts'

interface PositionLifecycleChartProps {
  experimentId: number
  tradeGroupId: number
  height?: number
}

const etTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

const etDateTimeFmt = new Intl.DateTimeFormat('en-US', {
  timeZone: 'America/New_York',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

function formatAxisET(iso: string, multiDay: boolean): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return multiDay ? etDateTimeFmt.format(d) : etTimeFmt.format(d)
}

function niceStep(rawStep: number): number {
  if (!Number.isFinite(rawStep) || rawStep <= 0) return 1
  const exp = Math.floor(Math.log10(rawStep))
  const base = 10 ** exp
  const frac = rawStep / base
  if (frac <= 1) return 1 * base
  if (frac <= 2) return 2 * base
  if (frac <= 2.5) return 2.5 * base
  if (frac <= 5) return 5 * base
  return 10 * base
}

function computeSpotAxisBounds(values: number[]): {
  min: number
  max: number
  interval: number
  decimals: number
} | null {
  const finite = values.filter((v) => Number.isFinite(v))
  if (finite.length === 0) return null

  const rawMin = Math.min(...finite)
  const rawMax = Math.max(...finite)
  const span = rawMax - rawMin
  const pad =
    span === 0
      ? Math.max(Math.abs(rawMax) * 0.002, 0.5)
      : Math.max(span * 0.14, Math.abs(rawMax) * 0.0005, 0.05)

  const paddedMin = rawMin - pad
  const paddedMax = rawMax + pad
  const interval = niceStep((paddedMax - paddedMin) / 4)
  const min = Number((Math.floor(paddedMin / interval) * interval).toFixed(6))
  const max = Number((Math.ceil(paddedMax / interval) * interval).toFixed(6))
  const decimals =
    interval >= 1 && Number.isInteger(interval)
      ? 0
      : Number.isInteger(Number((interval * 10).toFixed(4)))
        ? 1
        : 2

  return { min, max, interval, decimals }
}

export function PositionLifecycleChart({
  experimentId,
  tradeGroupId,
  height = 260,
}: PositionLifecycleChartProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const trackQuery = useQuery({
    queryKey: queryKeys.experimentTradeTrack(experimentId, tradeGroupId),
    queryFn: () => api.getExperimentTradeGroupTrack(experimentId, tradeGroupId),
  })

  const track = trackQuery.data

  const option = useMemo<EChartsOption>(() => {
    if (!track || track.points.length === 0) return {}

    const pts = track.points
    const firstDate = pts[0].timestamp.slice(0, 10)
    const lastDate = pts[pts.length - 1].timestamp.slice(0, 10)
    const multiDay = firstDate !== lastDate

    const labels = pts.map((p) => formatAxisET(p.timestamp, multiDay))
    const pnlSeries = pts.map((p) => p.unrealized_pl)
    const spotSeries = pts.map((p) => p.underlying_price)

    const pnlMarkLines: Array<{
      yAxis: number
      lineStyle: { color: string; type: 'dashed' | 'solid'; width?: number }
      label: {
        show: boolean
        formatter?: string
        color?: string
        fontSize?: number
        position?: 'insideEndTop' | 'insideEndBottom'
      }
    }> = [
      {
        yAxis: 0,
        lineStyle: { color: palette.muted, type: 'solid', width: 1 },
        label: { show: false },
      },
    ]

    if (track.tp_target_pl != null && track.tp_target_pl > 0) {
      pnlMarkLines.push({
        yAxis: track.tp_target_pl,
        lineStyle: { color: palette.profit, type: 'dashed', width: 1 },
        label: {
          show: true,
          formatter: `TP +$${track.tp_target_pl.toFixed(0)}`,
          color: palette.profit,
          fontSize: 12,
          position: 'insideEndTop',
        },
      })
    }
    if (track.sl_target_pl != null && track.sl_target_pl < 0) {
      pnlMarkLines.push({
        yAxis: track.sl_target_pl,
        lineStyle: { color: palette.loss, type: 'dashed', width: 1 },
        label: {
          show: true,
          formatter: `SL -$${Math.abs(track.sl_target_pl).toFixed(0)}`,
          color: palette.loss,
          fontSize: 12,
          position: 'insideEndBottom',
        },
      })
    }

    const shortStrikes = Array.from(
      new Set((track.short_strikes ?? []).filter((k) => Number.isFinite(k))),
    ).sort((a, b) => a - b)

    const spotBounds = computeSpotAxisBounds([
      ...spotSeries,
      ...shortStrikes,
      ...(track.entry_spot > 0 ? [track.entry_spot] : []),
    ])

    const spotMarkLines = shortStrikes.map((k) => ({
      yAxis: k,
      lineStyle: { color: palette.caution, type: 'dashed' as const, width: 1 },
      label: {
        show: true,
        formatter: `Short $${k}`,
        color: palette.caution,
        fontSize: 12,
        position: 'insideStartTop' as const,
      },
    }))

    return {
      backgroundColor: 'transparent',
      animationDuration: 240,
      grid: { left: 64, right: 64, top: 36, bottom: 28 },
      legend: {
        top: 0,
        left: 'center',
        textStyle: { color: palette.secondary, fontSize: 12 },
        itemWidth: 14,
        itemHeight: 8,
      },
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
          const pt = pts[first?.dataIndex ?? -1]
          if (!pt) return ''
          const plColor = pt.unrealized_pl >= 0 ? palette.profit : palette.loss
          const sign = pt.unrealized_pl >= 0 ? '+' : ''
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.55;">`,
            `<div style="color:${palette.muted};margin-bottom:3px;">${formatAxisET(pt.timestamp, true)} ET</div>`,
            `<div>P&amp;L: <b style="color:${plColor};">${sign}${formatCurrency(pt.unrealized_pl)}</b> (${(pt.pl_pct * 100).toFixed(1)}%)</div>`,
            `<div>${track.symbol} Spot: <b>$${pt.underlying_price.toFixed(2)}</b></div>`,
            `<div>Mark Close: $${pt.mark_close_cost.toFixed(2)} (Entry $${track.entry_credit.toFixed(2)})</div>`,
            `</div>`,
          ].join('')
        },
      },
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
        axisLine: { lineStyle: { color: palette.hairline } },
        axisTick: { show: false },
        axisLabel: { color: palette.muted, fontSize: 12 },
      },
      yAxis: [
        {
          type: 'value',
          name: 'P&L ($)',
          nameTextStyle: { color: palette.muted, fontSize: 12 },
          scale: true,
          splitNumber: 4,
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `$${Math.round(v)}`,
          },
          splitLine: { lineStyle: { color: palette.hairline } },
        },
        {
          type: 'value',
          name: track.symbol,
          nameTextStyle: { color: palette.muted, fontSize: 12 },
          scale: true,
          min: spotBounds?.min,
          max: spotBounds?.max,
          interval: spotBounds?.interval,
          splitNumber: 4,
          axisLabel: {
            color: palette.muted,
            fontSize: 12,
            formatter: (v: number) => `$${v.toFixed(spotBounds?.decimals ?? 1)}`,
          },
          splitLine: { show: false },
        },
      ],
      visualMap: {
        type: 'piecewise',
        show: false,
        seriesIndex: 0,
        dimension: 1,
        pieces: [
          { min: 0, max: 1e9, color: palette.profit },
          { min: -1e9, max: 0, color: palette.loss },
        ],
      },
      series: [
        {
          name: 'Position P&L',
          type: 'line',
          yAxisIndex: 0,
          data: pnlSeries,
          showSymbol: pts.length <= 20,
          symbolSize: 4,
          lineStyle: { width: 2 },
          itemStyle: { color: palette.profit },
          areaStyle: { opacity: 0.08 },
          markLine: {
            silent: true,
            symbol: 'none',
            data: pnlMarkLines,
          },
        },
        {
          name: `${track.symbol} Spot`,
          type: 'line',
          yAxisIndex: 1,
          data: spotSeries,
          showSymbol: false,
          lineStyle: { color: palette.spot, width: 1.5, type: 'solid' },
          itemStyle: { color: palette.spot },
          markLine:
            spotMarkLines.length > 0
              ? {
                  silent: true,
                  symbol: 'none',
                  data: spotMarkLines,
                }
              : undefined,
        },
      ],
    }
  }, [track, palette])

  return (
    <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="text-sm font-medium text-(--e-ink)">
          Position Lifecycle: Mark-to-Market P&amp;L vs {track?.symbol ?? 'Underlying'} Spot
        </span>
        {track && (
          <div className="flex flex-wrap items-center gap-3 font-mono-num">
            {track.entry_spot > 0 && (
              <span className="text-(--e-secondary)">
                Entry Spot ${track.entry_spot.toFixed(2)}
              </span>
            )}
            {track.short_strikes.length > 0 && (
              <span className="text-(--e-caution)">
                Short {track.short_strikes.map((k) => `$${k}`).join(' / ')}
              </span>
            )}
            <span className={track.realized_pl >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
              Realized {track.realized_pl >= 0 ? '+' : ''}
              {formatCurrency(track.realized_pl)} ({formatExitReason(track.close_reason)})
            </span>
          </div>
        )}
      </div>

      {trackQuery.isLoading ? (
        <div
          className="flex items-center justify-center gap-2 text-sm text-(--e-muted)"
          style={{ height }}
        >
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>Reconstructing minute-by-minute P&amp;L &amp; spot trajectory...</span>
        </div>
      ) : trackQuery.isError ? (
        <div className="text-sm text-(--e-loss) py-4">
          Failed to load position track: {(trackQuery.error as Error).message}
        </div>
      ) : !track || track.points.length === 0 ? (
        <div className="text-sm text-(--e-muted) py-6 text-center">
          No cached 1-minute market data available for this position window.
        </div>
      ) : (
        <EChart option={option} height={height} />
      )}
    </div>
  )
}
