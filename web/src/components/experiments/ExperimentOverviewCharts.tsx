import type { EChartsOption } from 'echarts'
import { useMemo } from 'react'
import type { ExperimentChartTrade, ExperimentExitStat } from '../../lib/api'
import {
  buildAxisLabel,
  buildAxisLine,
  buildChartTooltip,
  buildSplitLine,
  useChartPalette,
} from '../../lib/chartTheme'
import {
  formatSignedCurrency,
  formatSignedPct,
  formatUsdAxisTick,
  pnlToneClass,
} from '../../lib/format'
import { formatExitReason, formatHoldMinutes } from '../../lib/strategyMeta'
import { EChart } from '../EChart'

interface ExperimentOverviewChartsProps {
  trades: ExperimentChartTrade[]
  exitBreakdown: ExperimentExitStat[]
  onSelectTrade?: (tradeGroupId: number) => void
}

export function ExperimentOverviewCharts({
  trades,
  exitBreakdown,
  onSelectTrade,
}: ExperimentOverviewChartsProps) {
  const palette = useChartPalette()
  const canInspect = Boolean(onSelectTrade)

  const pnlBarOption = useMemo<EChartsOption>(() => {
    if (trades.length === 0) return {}

    const labels = trades.map((t, idx) => {
      const exp = t.expiration
      return exp ? exp.slice(5) : `#${idx + 1}`
    })
    const values = trades.map((t) => {
      const pl = Number(t.realized_pl.toFixed(2))
      return {
        value: pl,
        itemStyle: {
          color: pl >= 0 ? palette.profit : palette.loss,
          borderRadius: pl >= 0 ? [2, 2, 0, 0] : [0, 0, 2, 2],
        },
      }
    })

    return {
      backgroundColor: 'transparent',
      animationDuration: 250,
      grid: { left: 60, right: 16, top: 16, bottom: 28 },
      tooltip: buildChartTooltip(palette, {
        axisPointer: { type: 'shadow' },
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as { dataIndex?: number } | undefined
          const item = trades[first?.dataIndex ?? -1]
          if (!item) return ''
          const pl = item.realized_pl
          const color = pl >= 0 ? palette.profit : palette.loss
          const lines = [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.55;">`,
            `<div style="color:${palette.muted};margin-bottom:3px;">${item.expiration} · ${item.symbol} ${item.legs_summary}</div>`,
            `<div>P&amp;L: <b style="color:${color};">${formatSignedCurrency(pl)}</b> (${formatSignedPct(item.pl_pct)})</div>`,
            `<div>Exit: ${formatExitReason(item.close_reason)} · Hold: ${formatHoldMinutes(item.hold_minutes)}</div>`,
          ]
          if (canInspect) {
            lines.push(
              `<div style="color:${palette.muted};margin-top:3px;">Click bar to inspect lifecycle</div>`,
            )
          }
          lines.push(`</div>`)
          return lines.join('')
        },
      }),
      xAxis: {
        type: 'category',
        data: labels,
        axisLine: buildAxisLine(palette),
        axisTick: { show: false },
        axisLabel: buildAxisLabel(palette),
      },
      yAxis: {
        type: 'value',
        splitNumber: 4,
        axisLabel: buildAxisLabel(palette, {
          formatter: (v: number) => formatUsdAxisTick(v),
        }),
        splitLine: buildSplitLine(palette),
      },
      series: [
        {
          type: 'bar',
          data: values,
          barMaxWidth: 24,
          markLine: {
            silent: true,
            symbol: 'none',
            lineStyle: { color: palette.muted, width: 1 },
            label: { show: false },
            data: [{ yAxis: 0 }],
          },
        },
      ],
    }
  }, [trades, palette, canInspect])

  const maxAbsExitPL = useMemo(() => {
    let m = 0
    for (const s of exitBreakdown) {
      if (Math.abs(s.total_pl) > m) m = Math.abs(s.total_pl)
    }
    return m
  }, [exitBreakdown])

  const totalExitCount = useMemo(
    () => exitBreakdown.reduce((acc, s) => acc + s.count, 0),
    [exitBreakdown],
  )

  return (
    <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
      {/* Left: Trade-by-Trade P&L Bar Chart */}
      <div className="lg:col-span-7 rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
        <div className="flex items-center justify-between gap-2 mb-2">
          <span className="text-sm font-medium text-(--e-ink)">Trade-by-Trade P&amp;L</span>
          <span className="font-mono-num text-xs text-(--e-muted)">
            {trades.length} {trades.length === 1 ? 'trade' : 'trades'}
            {canInspect ? ' · Click bar to inspect' : ''}
          </span>
        </div>
        {trades.length === 0 ? (
          <div className="h-[220px] flex items-center justify-center text-sm text-(--e-muted)">
            No filled trades in this experiment.
          </div>
        ) : (
          <EChart
            option={pnlBarOption}
            height={220}
            onClick={
              onSelectTrade
                ? ({ dataIndex }) => {
                    if (dataIndex !== undefined && trades[dataIndex]) {
                      onSelectTrade(trades[dataIndex].trade_group_id)
                    }
                  }
                : undefined
            }
          />
        )}
      </div>

      {/* Right: Exit Attribution */}
      <div className="lg:col-span-5 rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 flex flex-col">
        <div className="flex items-center justify-between gap-2 mb-3">
          <span className="text-sm font-medium text-(--e-ink)">Exit Attribution</span>
          <span className="font-mono-num text-xs text-(--e-muted)">{totalExitCount} total</span>
        </div>

        {exitBreakdown.length === 0 ? (
          <div className="flex-1 flex items-center justify-center text-sm text-(--e-muted)">
            No exits recorded.
          </div>
        ) : (
          <div className="space-y-3 my-auto">
            {exitBreakdown.map((stat) => {
              const pct = totalExitCount > 0 ? (stat.count / totalExitCount) * 100 : 0
              const barWidth = maxAbsExitPL > 0 ? (Math.abs(stat.total_pl) / maxAbsExitPL) * 100 : 0
              const isProfit = stat.total_pl >= 0
              return (
                <div key={stat.reason} className="space-y-1">
                  <div className="flex items-center justify-between gap-2 text-sm">
                    <div className="flex items-center gap-2 min-w-0">
                      <span className="text-(--e-ink) font-medium truncate">
                        {formatExitReason(stat.reason)}
                      </span>
                      <span className="font-mono-num text-xs text-(--e-muted)">
                        {stat.count} ({pct.toFixed(0)}%)
                      </span>
                    </div>
                    <span
                      className={`font-mono-num font-medium shrink-0 ${pnlToneClass(stat.total_pl)}`}
                    >
                      {formatSignedCurrency(stat.total_pl)}
                    </span>
                  </div>
                  <div className="h-1.5 w-full rounded-(--r-sm) bg-(--e-subtle) overflow-hidden">
                    <div
                      className={`h-full rounded-(--r-sm) ${
                        isProfit ? 'bg-(--e-profit)' : 'bg-(--e-loss)'
                      }`}
                      style={{ width: `${Math.max(4, barWidth)}%` }}
                    />
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
