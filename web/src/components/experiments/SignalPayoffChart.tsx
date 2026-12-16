import { useQuery } from '@tanstack/react-query'
import { api, type Signal } from '../../lib/api'
import { formatCurrency } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { PayoffChart } from '../charts/PayoffChart'
import { StatePanel } from '../ui/StatePanel'

interface SignalPayoffChartProps {
  signal: Signal
  height?: number
}

export function SignalPayoffChart({ signal, height = 220 }: SignalPayoffChartProps) {
  const payoffQuery = useQuery({
    queryKey: queryKeys.signalPayoff(signal.id),
    queryFn: () => api.getSignalPayoff(signal.id),
  })

  const payoff = payoffQuery.data
  const points = payoff?.series ?? []
  const spot = payoff?.underlying_price ?? signal.underlying_price
  const maxProfit = payoff?.max_profit ?? signal.max_profit
  const maxLoss = payoff?.max_loss ?? signal.max_loss
  const breakevens = payoff?.breakevens ?? signal.breakevens ?? []

  return (
    <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="text-sm font-medium text-(--e-ink)">Signal Expiration Payoff</span>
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
        <StatePanel kind="loading" compact message="Loading payoff curve…" />
      ) : payoffQuery.isError ? (
        <StatePanel
          kind="error"
          title="Failed to load payoff"
          error={payoffQuery.error}
          onRetry={() => payoffQuery.refetch()}
        />
      ) : (
        <PayoffChart
          points={points}
          spot={spot}
          breakevens={breakevens}
          height={height}
          showZoomControls
        />
      )}
    </div>
  )
}
