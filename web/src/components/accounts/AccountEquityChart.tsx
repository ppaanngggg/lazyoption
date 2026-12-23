import type { EChartsOption } from 'echarts'
import { useMemo } from 'react'
import type { AccountEquitySnapshot } from '../../lib/api'
import {
  buildAxisLabel,
  buildAxisLine,
  buildChartTooltip,
  buildSplitLine,
  useChartPalette,
} from '../../lib/chartTheme'
import {
  formatCurrency,
  formatETTimeSeconds,
  formatSignedCurrency,
  formatSignedPct,
  formatUsdAxisTick,
  pnlToneClass,
} from '../../lib/format'
import { EChart } from '../EChart'
import { StatePanel } from '../ui/StatePanel'

interface AccountEquityChartProps {
  snapshots: AccountEquitySnapshot[]
}

export function AccountEquityChart({ snapshots }: AccountEquityChartProps) {
  const palette = useChartPalette()

  const sorted = useMemo(
    () =>
      [...snapshots].sort((a, b) => (a.trading_date || a.ts).localeCompare(b.trading_date || b.ts)),
    [snapshots],
  )

  const summary = useMemo(() => {
    if (sorted.length === 0) return null
    const first = sorted[0]
    const last = sorted[sorted.length - 1]
    const change = last.total_equity - first.total_equity
    const changeRatio = first.total_equity > 0 ? change / first.total_equity : 0
    let peak = first.total_equity
    let maxDDRatio = 0
    for (const s of sorted) {
      if (s.total_equity > peak) peak = s.total_equity
      if (peak > 0) {
        const dd = (s.total_equity - peak) / peak
        if (dd < maxDDRatio) maxDDRatio = dd
      }
    }
    return {
      first,
      last,
      change,
      changeRatio,
      peak,
      maxDDRatio,
    }
  }, [sorted])

  const option = useMemo<EChartsOption>(() => {
    if (sorted.length === 0) return {}
    const labels = sorted.map((s) => s.trading_date || s.ts.slice(0, 10))
    const equities = sorted.map((s) => Number(s.total_equity.toFixed(2)))
    const firstEq = equities[0] ?? 0
    const lastEq = equities[equities.length - 1] ?? firstEq
    const minEq = Math.min(...equities)
    const maxEq = Math.max(...equities)
    const span = maxEq - minEq
    const isFlat = span < 1
    const flatPad = Math.max(100, Math.abs(firstEq) * 0.005)
    const lineColor = lastEq >= firstEq ? palette.profit : palette.loss

    const colorForValue = (val: number) =>
      Math.abs(val) < 1e-9 ? palette.muted : val > 0 ? palette.profit : palette.loss

    const formatYAxis = (v: number) => {
      if (span < 5000 && !isFlat) {
        return formatCurrency(v, 0)
      }
      if (isFlat) {
        return formatCurrency(v, 0)
      }
      return formatUsdAxisTick(v)
    }

    return {
      backgroundColor: 'transparent',
      animationDuration: 300,
      grid: { left: 82, right: 48, top: 20, bottom: 32 },
      tooltip: buildChartTooltip(palette, {
        axisPointer: {
          type: 'line',
          lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
        },
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const first = list[0] as { dataIndex?: number } | undefined
          const idx = first?.dataIndex ?? 0
          const pt = sorted[idx]
          if (!pt) return ''
          const delta = pt.total_equity - firstEq
          const deltaRatio = firstEq > 0 ? delta / firstEq : 0
          const deltaColor = colorForValue(delta)
          const unrealColor = colorForValue(pt.unrealized_pl)
          const realColor = colorForValue(pt.realized_pl)
          const captured = pt.ts ? ` · Captured ${formatETTimeSeconds(pt.ts)}` : ''
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.55;">`,
            `<div style="color:${palette.muted};margin-bottom:4px;">${pt.trading_date || pt.ts.slice(0, 10)}${captured}</div>`,
            `<div>Equity: <b>${formatCurrency(pt.total_equity)}</b> <span style="color:${deltaColor};">(${formatSignedPct(deltaRatio, 2)})</span></div>`,
            `<div>Cash: ${formatCurrency(pt.total_cash)} · BP: ${formatCurrency(pt.option_bp)}</div>`,
            `<div>Unrealized P&amp;L: <span style="color:${unrealColor};">${formatSignedCurrency(pt.unrealized_pl)}</span> · Realized P&amp;L: <span style="color:${realColor};">${formatSignedCurrency(pt.realized_pl)}</span></div>`,
            `</div>`,
          ].join('')
        },
      }),
      xAxis: {
        type: 'category',
        data: labels,
        boundaryGap: false,
        axisLine: buildAxisLine(palette),
        axisTick: { show: false },
        axisLabel: buildAxisLabel(palette),
      },
      yAxis: {
        type: 'value',
        scale: !isFlat,
        min: isFlat ? Math.floor(firstEq - flatPad) : undefined,
        max: isFlat ? Math.ceil(firstEq + flatPad) : undefined,
        splitNumber: 4,
        axisLabel: buildAxisLabel(palette, {
          formatter: formatYAxis,
        }),
        splitLine: buildSplitLine(palette),
      },
      series: [
        {
          name: 'Total Equity',
          type: 'line',
          data: equities,
          showSymbol: sorted.length <= 14,
          symbolSize: 5,
          lineStyle: { color: lineColor, width: 2 },
          itemStyle: { color: lineColor },
          areaStyle: {
            color: lineColor,
            opacity: 0.08,
          },
        },
      ],
    }
  }, [sorted, palette])

  if (!summary) {
    return (
      <div className="p-4">
        <StatePanel
          kind="empty"
          title="No equity snapshots yet"
          message="Daily end-of-day account equity snapshots are captured automatically during active market sessions and scans."
        />
      </div>
    )
  }

  const latestDate = summary.last.trading_date || summary.last.ts.slice(0, 10) || '—'
  const ptsLabel = `${sorted.length} ${sorted.length === 1 ? 'pt' : 'pts'}`

  return (
    <div className="p-4 space-y-4">
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Latest Equity</div>
          <div className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
            {formatCurrency(summary.last.total_equity)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">{latestDate}</div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Period Change</div>
          <div
            className={`font-mono-num text-base font-semibold mt-0.5 ${pnlToneClass(summary.change)}`}
          >
            {formatSignedCurrency(summary.change)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            {formatSignedPct(summary.changeRatio, 2)} ({ptsLabel})
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Peak Equity</div>
          <div className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
            {formatCurrency(summary.peak)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            Max DD: {formatSignedPct(summary.maxDDRatio, 2)}
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Realized P&amp;L (Latest)</div>
          <div
            className={`font-mono-num text-base font-semibold mt-0.5 ${pnlToneClass(summary.last.realized_pl)}`}
          >
            {formatSignedCurrency(summary.last.realized_pl)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            Unrealized: {formatSignedCurrency(summary.last.unrealized_pl)}
          </div>
        </div>
      </div>

      <EChart option={option} height={300} />
    </div>
  )
}
