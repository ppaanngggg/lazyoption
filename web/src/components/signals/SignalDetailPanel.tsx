import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import { Loader2, Send, X } from 'lucide-react'
import { EChart } from '../EChart'
import { api, type Signal } from '../../lib/api'
import { formatCurrency, formatPct, STRATEGY_META } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { getChartPalette, useTheme } from '../../lib/theme'

interface SignalDetailPanelProps {
  signal: Signal
  onClose: () => void
}

export function SignalDetailPanel({ signal, onClose }: SignalDetailPanelProps) {
  const queryClient = useQueryClient()
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])
  const [execNotice, setExecNotice] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const payoffQuery = useQuery({
    queryKey: queryKeys.signalPayoff(signal.id),
    queryFn: () => api.getSignalPayoff(signal.id),
  })

  const executeMutation = useMutation({
    mutationFn: () => api.executeSignal(signal.id, { quantity: 1 }),
    onSuccess: (order) => {
      setExecNotice({
        type: 'ok',
        text: `Submitted Sandbox order #${order.broker_order_id} (${order.status}).`,
      })
      queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
    onError: (err) => {
      setExecNotice({
        type: 'err',
        text: (err as Error).message || 'Failed to execute order.',
      })
    },
  })

  const strategyMeta = STRATEGY_META[signal.structure]

  const payoffOption = useMemo<EChartsOption>(() => {
    const payoff = payoffQuery.data
    const points = payoff?.series ?? []
    const spot = payoff?.underlying_price ?? signal.underlying_price
    const breakevens = payoff?.breakevens ?? signal.breakevens ?? []

    const markLineData: Array<Record<string, unknown>> = [
      {
        yAxis: 0,
        lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
        label: { show: false },
      },
      {
        xAxis: spot,
        lineStyle: { color: palette.spot, type: 'dotted', width: 1.2 },
        label: {
          show: true,
          formatter: `Spot $${spot.toFixed(2)}`,
          color: palette.secondary,
          fontSize: 11,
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
          fontSize: 11,
          position: 'insideStartTop',
        },
      })),
    ]

    return {
      backgroundColor: 'transparent',
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        textStyle: { color: palette.ink, fontSize: 12 },
        formatter: (params: unknown) => {
          const arr = Array.isArray(params) ? params : [params]
          const first = arr[0] as { data?: [number, number] } | undefined
          if (!first?.data) return ''
          const [price, pnl] = first.data
          return `Price at Exp: <b>$${price.toFixed(2)}</b><br/>P&L: <b>${pnl >= 0 ? '+' : ''}$${pnl.toFixed(0)}</b>`
        },
      },
      visualMap: {
        show: false,
        dimension: 1,
        pieces: [
          { gte: 0, color: palette.profit },
          { lt: 0, color: palette.loss },
        ],
      },
      grid: { left: 54, right: 18, top: 28, bottom: 28 },
      xAxis: {
        type: 'value',
        scale: true,
        axisLabel: { color: palette.muted, formatter: '${value}', fontSize: 11 },
        axisLine: { lineStyle: { color: palette.hairline } },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      yAxis: {
        type: 'value',
        axisLabel: { color: palette.muted, formatter: '${value}', fontSize: 11 },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      series: [
        {
          name: 'Expiration P&L',
          type: 'line',
          smooth: false,
          symbol: 'none',
          lineStyle: { width: 2 },
          areaStyle: { opacity: 0.12 },
          markLine: {
            silent: true,
            symbol: 'none',
            data: markLineData as never,
          },
          data: points.map((p) => [p.price, p.pnl]),
        },
      ],
    }
  }, [payoffQuery.data, signal.underlying_price, signal.breakevens, palette])

  const breakevensList = payoffQuery.data?.breakevens ?? signal.breakevens ?? []

  return (
    <div className="flex flex-col">
      {/* Header */}
      <div className="px-5 py-4 border-b border-[var(--e-hairline)] flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-baseline gap-2.5">
            <h3 className="font-serif-editorial text-xl font-normal text-[var(--e-ink)]">
              {signal.symbol}
            </h3>
            <span className="text-xs text-[var(--e-secondary)] font-mono-num">
              ${signal.underlying_price.toFixed(2)}
            </span>
            <span
              className={`inline-flex items-center px-2 py-0.5 rounded-[var(--r-sm)] text-xs font-medium border ${strategyMeta.badgeClass}`}
            >
              {strategyMeta.shortLabel}
            </span>
            {!signal.sufficient_bp && (
              <span className="text-xs font-mono-num font-medium text-[var(--e-loss)]">
                Insufficient BP
              </span>
            )}
          </div>
          <p className="text-xs text-[var(--e-muted)] font-mono-num mt-1">
            Exp {signal.expiration} ({signal.dte} DTE) · Pricing:{' '}
            <span className="capitalize text-[var(--e-secondary)]">{signal.pricing_mode}</span>
          </p>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => {
              setExecNotice(null)
              executeMutation.mutate()
            }}
            disabled={executeMutation.isPending}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            title="Submit 1x limit order to Tradier Sandbox"
          >
            {executeMutation.isPending ? (
              <Loader2 className="w-3 h-3 animate-spin" />
            ) : (
              <Send className="w-3 h-3" />
            )}
            Execute on Sandbox
          </button>

          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
            title="Close detail panel"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </div>

      <div className="p-5 space-y-5">
        {execNotice && (
          <div
            className={`rounded-[var(--r-sm)] border px-3 py-2 text-xs ${
              execNotice.type === 'ok'
                ? 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
                : 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
            }`}
          >
            {execNotice.text}
          </div>
        )}
        {/* Compact 2x2 Key-Value Ledger */}
        <div className="grid grid-cols-2 border border-[var(--e-hairline)] rounded-[var(--r-sm)]">
          <div className="p-3 border-b border-r border-[var(--e-hairline)]">
            <p className="text-xs text-[var(--e-muted)]">Net Credit</p>
            <p className="font-mono-num text-sm font-semibold text-[var(--e-profit)] mt-0.5">
              {formatCurrency(signal.net_credit)}
            </p>
          </div>
          <div className="p-3 border-b border-[var(--e-hairline)]">
            <p className="text-xs text-[var(--e-muted)]">Annualized Yield</p>
            <p className="font-mono-num text-sm font-semibold text-[var(--e-ink)] mt-0.5">
              {formatPct(signal.annual_return)}
            </p>
          </div>
          <div className="p-3 border-r border-[var(--e-hairline)]">
            <p className="text-xs text-[var(--e-muted)]">Max Loss / Collat.</p>
            <p className="font-mono-num text-sm font-semibold text-[var(--e-ink)] mt-0.5">
              {formatCurrency(signal.max_loss || signal.collateral, 0)}
            </p>
          </div>
          <div className="p-3">
            <p className="text-xs text-[var(--e-muted)]">Net Delta / Theta</p>
            <p className="font-mono-num text-sm font-semibold text-[var(--e-ink)] mt-0.5">
              {signal.net_delta.toFixed(2)}Δ · +{signal.net_theta.toFixed(2)}θ
            </p>
          </div>
        </div>

        {/* Expiration Payoff Curve */}
        <div className="space-y-1.5">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium text-[var(--e-secondary)]">Expiration Payoff</span>
            <span className="font-mono-num text-[var(--e-muted)]">
              BE{breakevensList.length > 1 ? 's' : ''}{' '}
              {breakevensList.length > 0
                ? breakevensList.map((b) => `$${b.toFixed(2)}`).join(' / ')
                : '—'}
            </span>
          </div>

          <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-2">
            {payoffQuery.isLoading ? (
              <div className="h-[230px] flex items-center justify-center text-xs text-[var(--e-muted)] gap-2">
                <Loader2 className="w-4 h-4 animate-spin text-[var(--e-secondary)]" />
                Loading payoff curve...
              </div>
            ) : payoffQuery.isError ? (
              <div className="h-[180px] flex items-center justify-center text-xs text-[var(--e-loss)]">
                {(payoffQuery.error as Error).message}
              </div>
            ) : (
              <EChart option={payoffOption} height={230} />
            )}
          </div>
        </div>

        {/* Multi-Leg Breakdown Table */}
        <div className="space-y-2">
          <h4 className="text-xs font-medium text-[var(--e-secondary)]">
            Option Legs ({signal.legs.length})
          </h4>
          <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] overflow-x-auto">
            <table className="w-full text-xs text-left border-collapse">
              <thead>
                <tr className="border-b border-[var(--e-hairline)] text-[var(--e-muted)]">
                  <th className="px-3 py-2 font-medium">Side</th>
                  <th className="px-3 py-2 font-medium">Type</th>
                  <th className="px-3 py-2 font-medium text-right">Strike</th>
                  <th className="px-3 py-2 font-medium text-right">Bid / Ask / Mid</th>
                  <th className="px-3 py-2 font-medium text-right">Delta</th>
                  <th className="px-3 py-2 font-medium text-right">OI</th>
                  <th className="px-3 py-2 font-medium text-right">Spread</th>
                </tr>
              </thead>
              <tbody>
                {signal.legs.map((leg) => (
                  <tr
                    key={leg.leg_index}
                    className="border-b last:border-b-0 border-[var(--e-hairline)]"
                  >
                    <td className="px-3 py-2 font-mono-num uppercase">
                      <span
                        className={
                          leg.action === 'sell'
                            ? 'text-[var(--e-profit)] font-semibold'
                            : 'text-[var(--e-secondary)] font-semibold'
                        }
                      >
                        {leg.action}
                      </span>
                    </td>
                    <td className="px-3 py-2 uppercase text-[var(--e-secondary)] font-mono-num">
                      {leg.option_type}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-[var(--e-ink)]">
                      ${leg.strike.toFixed(2)}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-[var(--e-muted)] whitespace-nowrap">
                      {leg.bid.toFixed(2)} / {leg.ask.toFixed(2)} /{' '}
                      <span className="text-[var(--e-ink)]">{leg.mid.toFixed(2)}</span>
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-[var(--e-secondary)]">
                      {leg.delta.toFixed(2)}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-[var(--e-secondary)]">
                      {leg.open_interest.toLocaleString()}
                    </td>
                    <td className="px-3 py-2 text-right font-mono-num text-[var(--e-secondary)]">
                      {formatPct(leg.spread_pct, 1)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  )
}
