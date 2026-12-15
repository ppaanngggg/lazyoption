import type { EChartsOption } from 'echarts'
import { useMemo } from 'react'
import type { AccountEquitySnapshot } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { getChartPalette, useTheme } from '../../lib/theme'
import { EChart } from '../EChart'

interface AccountEquityChartProps {
  snapshots: AccountEquitySnapshot[]
}

export function AccountEquityChart({ snapshots }: AccountEquityChartProps) {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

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
    const changePct = first.total_equity > 0 ? (change / first.total_equity) * 100 : 0
    let peak = first.total_equity
    let maxDD = 0
    for (const s of sorted) {
      if (s.total_equity > peak) peak = s.total_equity
      if (peak > 0) {
        const dd = ((s.total_equity - peak) / peak) * 100
        if (dd < maxDD) maxDD = dd
      }
    }
    return {
      first,
      last,
      change,
      changePct,
      peak,
      maxDD,
    }
  }, [sorted])

  const option = useMemo<EChartsOption>(() => {
    if (sorted.length === 0) return {}
    const labels = sorted.map((s) => s.trading_date || s.ts.slice(0, 10))
    const equities = sorted.map((s) => Number(s.total_equity.toFixed(2)))
    const firstEq = equities[0] ?? 0
    const lastEq = equities[equities.length - 1] ?? firstEq
    const lineColor = lastEq >= firstEq ? palette.profit : palette.loss

    return {
      backgroundColor: 'transparent',
      animationDuration: 300,
      grid: { left: 76, right: 20, top: 20, bottom: 32 },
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
          const pt = sorted[idx]
          if (!pt) return ''
          const delta = pt.total_equity - firstEq
          const deltaPct = firstEq > 0 ? (delta / firstEq) * 100 : 0
          const sign = delta >= 0 ? '+' : ''
          return [
            `<div style="font-family: ui-monospace, monospace; font-size: 12px; line-height: 1.55;">`,
            `<div style="color:${palette.muted};margin-bottom:4px;">${pt.trading_date || pt.ts.slice(0, 10)}</div>`,
            `<div>Equity: <b>${formatCurrency(pt.total_equity)}</b> (${sign}${deltaPct.toFixed(2)}%)</div>`,
            `<div>Cash: ${formatCurrency(pt.total_cash)} · BP: ${formatCurrency(pt.option_bp)}</div>`,
            `<div>Unrealized P&amp;L: ${formatCurrency(pt.unrealized_pl)} · Realized P&amp;L: ${formatCurrency(pt.realized_pl)}</div>`,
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
      yAxis: {
        type: 'value',
        scale: true,
        splitNumber: 4,
        axisLabel: {
          color: palette.muted,
          fontSize: 12,
          formatter: (v: number) => `$${Math.round(v).toLocaleString()}`,
        },
        splitLine: { lineStyle: { color: palette.hairline } },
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
      <div className="p-10 text-center space-y-1">
        <p className="font-serif-editorial text-lg text-(--e-ink)">No equity snapshots yet</p>
        <p className="text-sm text-(--e-muted)">
          Daily end-of-day account equity snapshots are captured automatically during active market
          sessions and scans.
        </p>
      </div>
    )
  }

  return (
    <div className="p-4 space-y-4">
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Latest Equity</div>
          <div className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
            {formatCurrency(summary.last.total_equity)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">{summary.last.trading_date}</div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Period Change</div>
          <div
            className={`font-mono-num text-base font-semibold mt-0.5 ${
              summary.change >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
            }`}
          >
            {summary.change >= 0 ? '+' : ''}
            {formatCurrency(summary.change)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            {summary.changePct >= 0 ? '+' : ''}
            {summary.changePct.toFixed(2)}% ({sorted.length}d)
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Peak Equity</div>
          <div className="font-mono-num text-base font-semibold text-(--e-ink) mt-0.5">
            {formatCurrency(summary.peak)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            Max DD: {summary.maxDD.toFixed(2)}%
          </div>
        </div>

        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5">
          <div className="text-xs text-(--e-muted)">Realized P&amp;L (Latest)</div>
          <div
            className={`font-mono-num text-base font-semibold mt-0.5 ${
              summary.last.realized_pl >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
            }`}
          >
            {summary.last.realized_pl >= 0 ? '+' : ''}
            {formatCurrency(summary.last.realized_pl)}
          </div>
          <div className="font-mono-num text-xs text-(--e-muted)">
            Unrealized: {formatCurrency(summary.last.unrealized_pl)}
          </div>
        </div>
      </div>

      <EChart option={option} height={300} />
    </div>
  )
}
