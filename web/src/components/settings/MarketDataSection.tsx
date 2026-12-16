import { CheckCircle2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import type { BrokerAccount, MarketDataSource } from '../../lib/api'
import { BTN_PRIMARY_CLASS, BTN_SECONDARY_CLASS, INPUT_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'

export interface MutatingSourceState {
  provider: string
  action: 'set' | 'reset'
}

interface MarketDataSectionProps {
  accounts: BrokerAccount[]
  sources: MarketDataSource[]
  marketDataAccountId: string
  onMarketDataAccountIdChange: (value: string) => void
  mutatingSource: MutatingSourceState | null
  sourceError: string | null
  onSetSourceKey: (provider: string, apiKey: string, onSuccess: () => void) => void
  onResetSourceKey: (provider: string) => void
}

export function MarketDataSection({
  accounts,
  sources,
  marketDataAccountId,
  onMarketDataAccountIdChange,
  mutatingSource,
  sourceError,
  onSetSourceKey,
  onResetSourceKey,
}: MarketDataSectionProps) {
  const [editingSource, setEditingSource] = useState<string | null>(null)
  const [sourceApiKey, setSourceApiKey] = useState('')

  const handleSubmitKey = (e: FormEvent, provider: string) => {
    e.preventDefault()
    const trimmed = sourceApiKey.trim()
    if (!trimmed) return
    onSetSourceKey(provider, trimmed, () => {
      setEditingSource(null)
      setSourceApiKey('')
    })
  }

  return (
    <div className="space-y-3">
      <div>
        <h3 className="font-serif-editorial text-lg text-(--e-ink)">Market Data</h3>
        <p className="text-sm text-(--e-muted) mt-0.5">
          Live quote source for scheduled strategy scans and historical sources for offline replay.
        </p>
      </div>

      <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2">
        <label className="block text-sm">
          <span className="inline-flex items-center gap-1.5 text-(--e-ink) font-medium">
            Live Quote Source Account <InfoTip term="market_data_account" />
          </span>
          <select
            value={marketDataAccountId}
            onChange={(e) => onMarketDataAccountIdChange(e.target.value)}
            className={INPUT_CLASS}
          >
            <option value="">None (Disabled)</option>
            {accounts.map((acc) => (
              <option key={acc.id} value={String(acc.id)}>
                {acc.name} ({acc.provider} · {acc.env === 'production' ? 'Live' : 'Sandbox'})
              </option>
            ))}
          </select>
        </label>
        <p className="text-xs text-(--e-muted)">
          Used strictly as a read-only quote feed for scheduled scans and exit supervision. Never
          used to place orders.
        </p>
      </div>

      <div className="space-y-2">
        {sources.map((src) => {
          const isEditing = editingSource === src.provider && !src.key_set
          const isRowMutating = mutatingSource?.provider === src.provider
          const isRowResetting = isRowMutating && mutatingSource?.action === 'reset'
          const isRowSaving = isRowMutating && mutatingSource?.action === 'set'

          return (
            <div
              key={src.provider}
              className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-3"
            >
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium text-(--e-ink)">{src.label}</span>
                    {src.key_set ? (
                      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/40 bg-(--e-profit-fill) text-xs font-mono-num text-(--e-profit)">
                        <CheckCircle2 className="w-3 h-3" />
                        SQLite
                      </span>
                    ) : src.env_set ? (
                      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-profit)/40 bg-(--e-profit-fill) text-xs font-mono-num text-(--e-profit)">
                        <CheckCircle2 className="w-3 h-3" />
                        Env
                      </span>
                    ) : (
                      <span className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-muted)">
                        Not configured
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-(--e-muted)">{src.description}</p>
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
                  {src.key_set && (
                    <button
                      type="button"
                      onClick={() => onResetSourceKey(src.provider)}
                      disabled={isRowMutating}
                      className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors"
                    >
                      {isRowResetting ? 'Resetting...' : 'Reset Key'}
                    </button>
                  )}
                  {!isEditing && !src.key_set && (
                    <button
                      type="button"
                      onClick={() => {
                        setEditingSource(src.provider)
                        setSourceApiKey('')
                      }}
                      className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                    >
                      {src.env_set ? 'Override' : 'Configure'}
                    </button>
                  )}
                </div>
              </div>

              {isEditing && (
                <form
                  onSubmit={(e) => handleSubmitKey(e, src.provider)}
                  className="pt-2 border-t border-(--e-hairline) space-y-2"
                >
                  <div className="flex items-center gap-2">
                    <input
                      type="password"
                      value={sourceApiKey}
                      onChange={(e) => setSourceApiKey(e.target.value)}
                      placeholder={`Enter ${src.label} API key`}
                      className="flex-1 min-w-0 rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-3 py-2 text-sm text-(--e-ink) font-mono-num placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)"
                    />
                    <button
                      type="submit"
                      disabled={!sourceApiKey.trim() || isRowMutating}
                      className={`${BTN_PRIMARY_CLASS} shrink-0`}
                    >
                      {isRowSaving ? 'Saving...' : 'Set Key'}
                    </button>
                    <button
                      type="button"
                      disabled={isRowMutating}
                      onClick={() => {
                        setEditingSource(null)
                        setSourceApiKey('')
                      }}
                      className={`${BTN_SECONDARY_CLASS} py-2 shrink-0`}
                    >
                      Cancel
                    </button>
                  </div>
                  {src.env_var && (
                    <p className="text-xs text-(--e-muted)">
                      Or set the{' '}
                      <code className="font-mono-num text-(--e-secondary)">{src.env_var}</code>{' '}
                      environment variable before starting LazyOption.
                    </p>
                  )}
                </form>
              )}
            </div>
          )
        })}
      </div>

      {sourceError && (
        <p role="alert" className="text-sm text-(--e-loss)">
          {sourceError}
        </p>
      )}
    </div>
  )
}
