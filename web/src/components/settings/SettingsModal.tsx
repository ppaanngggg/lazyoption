import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, type UpdateSettingsPayload } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { BTN_PRIMARY_CLASS } from '../ui/formStyles'
import { Modal, ModalBody, ModalFooter } from '../ui/Modal'
import { StatePanel } from '../ui/StatePanel'
import { AppearanceSection } from './AppearanceSection'
import { BrokerAccountsSection } from './BrokerAccountsSection'
import { EventCalendarSection } from './EventCalendarSection'
import { MarketDataSection, type MutatingSourceState } from './MarketDataSection'
import { RiskFreeRateSection } from './RiskFreeRateSection'

interface SettingsModalProps {
  version?: string
  onClose: () => void
}

type SettingsMutationVars =
  | { kind: 'global'; payload: UpdateSettingsPayload }
  | {
      kind: 'source'
      provider: string
      action: 'set' | 'reset'
      payload: UpdateSettingsPayload
      onDone?: () => void
    }

export function SettingsModal({ version, onClose }: SettingsModalProps) {
  const queryClient = useQueryClient()

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  // Global settings form state (Live Quote Account + Risk-Free Rate)
  const [marketDataAccountId, setMarketDataAccountId] = useState('')
  const [riskFreeRateMode, setRiskFreeRateMode] = useState<'auto' | 'manual'>('auto')
  const [riskFreeRatePct, setRiskFreeRatePct] = useState('4.50')
  const [riskFreeRateError, setRiskFreeRateError] = useState<string | null>(null)
  const [isDirty, setIsDirty] = useState(false)

  const [savedNotice, setSavedNotice] = useState(false)
  const savedTimerRef = useRef<number | null>(null)
  const [mutatingSource, setMutatingSource] = useState<MutatingSourceState | null>(null)
  const [sourceError, setSourceError] = useState<string | null>(null)
  const [globalError, setGlobalError] = useState<string | null>(null)

  useEffect(() => {
    return () => {
      if (savedTimerRef.current !== null) {
        window.clearTimeout(savedTimerRef.current)
      }
    }
  }, [])

  // Hydrate local form state from server data only when there are no unsaved edits
  useEffect(() => {
    if (!settingsQuery.data || isDirty) return
    setRiskFreeRateMode(settingsQuery.data.risk_free_rate_mode || 'auto')
    const pct = ((settingsQuery.data.risk_free_rate_manual ?? 0.045) * 100).toFixed(2)
    setRiskFreeRatePct(pct)
    setMarketDataAccountId(
      settingsQuery.data.market_data_account_id != null
        ? String(settingsQuery.data.market_data_account_id)
        : '',
    )
  }, [settingsQuery.data, isDirty])

  const updateSettingsMutation = useMutation({
    mutationFn: (vars: SettingsMutationVars) => api.updateSettings(vars.payload),
    onMutate: (vars) => {
      if (vars.kind === 'source') {
        setSourceError(null)
        setMutatingSource({ provider: vars.provider, action: vars.action })
      } else {
        setGlobalError(null)
      }
    },
    onSuccess: (_data, vars) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      queryClient.invalidateQueries({ queryKey: queryKeys.health })
      if (vars.kind === 'source') {
        vars.onDone?.()
      } else {
        setIsDirty(false)
        setSavedNotice(true)
        if (savedTimerRef.current !== null) {
          window.clearTimeout(savedTimerRef.current)
        }
        savedTimerRef.current = window.setTimeout(() => {
          setSavedNotice(false)
          savedTimerRef.current = null
        }, 3000)
      }
    },
    onError: (err, vars) => {
      const msg = err instanceof Error ? err.message : 'Failed to update settings'
      if (vars.kind === 'source') {
        setSourceError(msg)
      } else {
        setGlobalError(msg)
      }
    },
    onSettled: (_data, _err, vars) => {
      if (vars.kind === 'source') {
        setMutatingSource(null)
      }
    },
  })

  // Build base payload from persisted server data so market data key changes
  // never silently save unsaved edits to Risk-Free Rate or Live Quote Source Account.
  const buildServerBasePayload = (): UpdateSettingsPayload => {
    const server = settingsQuery.data
    return {
      risk_free_rate_mode: server?.risk_free_rate_mode || 'auto',
      risk_free_rate_manual: server?.risk_free_rate_manual ?? 0.045,
      ...(server?.market_data_account_id != null
        ? { market_data_account_id: server.market_data_account_id }
        : { clear_market_data_account_id: true }),
    }
  }

  const handleSetSourceKey = (provider: string, apiKey: string, onDone: () => void) => {
    updateSettingsMutation.mutate({
      kind: 'source',
      provider,
      action: 'set',
      onDone,
      payload: {
        ...buildServerBasePayload(),
        market_data: {
          sources: [{ provider, api_key: apiKey }],
        },
      },
    })
  }

  const handleResetSourceKey = (provider: string) => {
    updateSettingsMutation.mutate({
      kind: 'source',
      provider,
      action: 'reset',
      payload: {
        ...buildServerBasePayload(),
        market_data: {
          sources: [{ provider, clear_key: true }],
        },
      },
    })
  }

  const handleSaveGlobalSettings = () => {
    setGlobalError(null)
    const trimmed = riskFreeRatePct.trim()
    const parsedPct = Number(trimmed)
    if (!trimmed || !Number.isFinite(parsedPct) || parsedPct < 0 || parsedPct > 50) {
      setRiskFreeRateError('Enter a valid rate between 0% and 50%.')
      return
    }
    setRiskFreeRateError(null)

    const parsedMdAcc = marketDataAccountId.trim() ? Number(marketDataAccountId) : null
    updateSettingsMutation.mutate({
      kind: 'global',
      payload: {
        risk_free_rate_mode: riskFreeRateMode,
        risk_free_rate_manual: parsedPct / 100,
        ...(parsedMdAcc != null && Number.isInteger(parsedMdAcc) && parsedMdAcc > 0
          ? { market_data_account_id: parsedMdAcc }
          : { clear_market_data_account_id: true }),
      },
    })
  }

  const isGlobalSaving =
    updateSettingsMutation.isPending && updateSettingsMutation.variables?.kind === 'global'

  return (
    <Modal
      title="Settings"
      subtitle="Accounts, market data, and risk-free rate. Stored locally."
      preventClose={updateSettingsMutation.isPending}
      onClose={onClose}
    >
      <ModalBody className="space-y-6">
        {settingsQuery.isError && (
          <StatePanel
            kind="error"
            title="Failed to load settings"
            error={settingsQuery.error}
            onRetry={() => settingsQuery.refetch()}
          />
        )}

        <BrokerAccountsSection
          accounts={accountsQuery.data ?? []}
          isLoading={accountsQuery.isLoading}
          isError={accountsQuery.isError}
          error={accountsQuery.error}
          onRetry={() => accountsQuery.refetch()}
        />

        <hr className="border-(--e-hairline)" />

        <MarketDataSection
          accounts={accountsQuery.data ?? []}
          sources={settingsQuery.data?.market_data?.sources ?? []}
          marketDataAccountId={marketDataAccountId}
          onMarketDataAccountIdChange={(v) => {
            setMarketDataAccountId(v)
            setIsDirty(true)
          }}
          mutatingSource={mutatingSource}
          sourceError={sourceError}
          onSetSourceKey={handleSetSourceKey}
          onResetSourceKey={handleResetSourceKey}
        />

        <hr className="border-(--e-hairline)" />

        <RiskFreeRateSection
          mode={riskFreeRateMode}
          ratePct={riskFreeRatePct}
          rateError={riskFreeRateError}
          treasuryCurve={settingsQuery.data?.treasury_curve}
          onModeChange={(m) => {
            setRiskFreeRateMode(m)
            setIsDirty(true)
          }}
          onRatePctChange={(v) => {
            setRiskFreeRatePct(v)
            setIsDirty(true)
            if (riskFreeRateError) setRiskFreeRateError(null)
          }}
          onSubmitGlobal={handleSaveGlobalSettings}
        />

        <hr className="border-(--e-hairline)" />

        <EventCalendarSection calendar={settingsQuery.data?.event_calendar} />

        <AppearanceSection />
      </ModalBody>

      <ModalFooter className="justify-between">
        <div className="flex items-center gap-3 text-sm min-w-0">
          {version && (
            <span className="font-mono-num text-xs text-(--e-muted) shrink-0">
              LazyOption v{version}
            </span>
          )}
          {savedNotice && (
            <span className="inline-flex items-center gap-1.5 text-(--e-profit)">
              <CheckCircle2 className="w-4 h-4" />
              Settings saved
            </span>
          )}
          {globalError && <span className="text-(--e-loss)">{globalError}</span>}
        </div>

        <button
          type="button"
          onClick={handleSaveGlobalSettings}
          disabled={isGlobalSaving}
          className={BTN_PRIMARY_CLASS}
        >
          {isGlobalSaving ? 'Saving...' : 'Save Settings'}
        </button>
      </ModalFooter>
    </Modal>
  )
}
