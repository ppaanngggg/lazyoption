import { useMutation, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { api, type YieldCurve } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { INPUT_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'

interface RiskFreeRateSectionProps {
  mode: 'auto' | 'manual'
  ratePct: string
  rateError: string | null
  treasuryCurve?: YieldCurve | null
  onModeChange: (mode: 'auto' | 'manual') => void
  onRatePctChange: (value: string) => void
  onSubmitGlobal: () => void
}

export function RiskFreeRateSection({
  mode,
  ratePct,
  rateError,
  treasuryCurve,
  onModeChange,
  onRatePctChange,
  onSubmitGlobal,
}: RiskFreeRateSectionProps) {
  const queryClient = useQueryClient()

  const syncRatesMutation = useMutation({
    mutationFn: api.syncTreasuryRates,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    },
  })

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <div>
          <h3 className="font-serif-editorial text-lg text-(--e-ink) inline-flex items-center gap-1.5">
            Risk-Free Rate (Black-Scholes) <InfoTip term="risk_free_rate" />
          </h3>
          <p className="text-sm text-(--e-muted) mt-0.5">
            Used by the local Black-Scholes IV &amp; Greeks calculator.
          </p>
        </div>
        {mode === 'auto' && (
          <button
            type="button"
            onClick={() => syncRatesMutation.mutate()}
            disabled={syncRatesMutation.isPending}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) disabled:opacity-50 transition-colors"
          >
            <RefreshCw
              className={`w-3.5 h-3.5 ${syncRatesMutation.isPending ? 'animate-spin' : ''}`}
            />
            {syncRatesMutation.isPending ? 'Syncing...' : 'Sync Now'}
          </button>
        )}
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <label className="block text-sm">
          <span className="text-(--e-secondary) font-medium">Rate Source</span>
          <select
            value={mode}
            onChange={(e) => onModeChange(e.target.value as 'auto' | 'manual')}
            className={INPUT_CLASS}
          >
            <option value="auto">Auto — US Treasury Curve (DTE Interpolated)</option>
            <option value="manual">Manual Override</option>
          </select>
        </label>

        <label className="block text-sm">
          <span className="text-(--e-secondary) font-medium">
            {mode === 'auto' ? 'Fallback Rate (%)' : 'Manual Rate (%)'}
          </span>
          <input
            type="number"
            step="0.01"
            min="0"
            max="50"
            value={ratePct}
            onChange={(e) => onRatePctChange(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault()
                onSubmitGlobal()
              }
            }}
            aria-invalid={Boolean(rateError)}
            className={`${INPUT_CLASS} font-mono-num`}
          />
          {rateError && <p className="text-xs text-(--e-loss) mt-1">{rateError}</p>}
        </label>
      </div>

      {mode === 'auto' && (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-3 text-sm space-y-1.5">
          {treasuryCurve ? (
            <>
              <div className="flex items-center justify-between text-(--e-secondary)">
                <span>Cached US Treasury Par Yield Curve</span>
                <span className="font-mono-num text-xs text-(--e-muted)">
                  As of {treasuryCurve.as_of}
                </span>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono-num text-(--e-ink)">
                {treasuryCurve.points
                  .filter((p) => [30, 90, 180, 365].includes(p.days))
                  .map((p) => (
                    <span key={p.days}>
                      <span className="text-(--e-muted)">
                        {p.days === 365 ? '1Y' : `${Math.round(p.days / 30)}M`}:
                      </span>{' '}
                      {(p.rate * 100).toFixed(2)}%
                    </span>
                  ))}
              </div>
            </>
          ) : (
            <p className="text-(--e-muted)">
              No cached Treasury curve yet. It will auto-sync on the next scan or click Sync Now.
            </p>
          )}
          {syncRatesMutation.isError && (
            <p className="text-(--e-loss)">
              {syncRatesMutation.error instanceof Error
                ? syncRatesMutation.error.message
                : 'Failed to sync Treasury rates'}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
