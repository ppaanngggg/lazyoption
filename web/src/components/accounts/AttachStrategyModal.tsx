import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useState } from 'react'
import {
  type AccountStrategyMode,
  api,
  type DeployExperimentPayload,
  type Experiment,
} from '../../lib/api'
import { getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface AttachStrategyModalProps {
  initialStrategyId?: number | null
  initialBrokerAccountId?: number | null
  sourceExperiment?: Experiment | null
  attachedStrategyIds?: number[]
  attachedAccountIds?: number[]
  onAttached?: (brokerAccountId: number) => void
  onClose: () => void
}

export function AttachStrategyModal({
  initialStrategyId = null,
  initialBrokerAccountId = null,
  sourceExperiment = null,
  attachedStrategyIds = [],
  attachedAccountIds = [],
  onAttached,
  onClose,
}: AttachStrategyModalProps) {
  const queryClient = useQueryClient()
  const isExperimentDeploy = sourceExperiment != null
  const lockAccount = !isExperimentDeploy && initialBrokerAccountId != null
  const lockStrategy = !isExperimentDeploy && initialStrategyId != null

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
    enabled: !isExperimentDeploy,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const strategies = strategiesQuery.data ?? []
  const accounts = accountsQuery.data ?? []

  const hasExpRiskPolicy = Boolean(
    sourceExperiment?.risk_policy &&
      ((sourceExperiment.risk_policy.max_open_positions ?? 0) > 0 ||
        (sourceExperiment.risk_policy.max_trades_per_day ?? 0) > 0),
  )

  const [selectedStrategyId, setSelectedStrategyId] = useState<string>(
    initialStrategyId != null ? String(initialStrategyId) : '',
  )
  const [selectedAccountId, setSelectedAccountId] = useState<string>(
    initialBrokerAccountId != null ? String(initialBrokerAccountId) : '',
  )
  const [mode, setMode] = useState<AccountStrategyMode>('signal_only')
  const [enabled, setEnabled] = useState<boolean>(true)
  const [applyRiskPolicy, setApplyRiskPolicy] = useState<boolean>(hasExpRiskPolicy)
  const [formError, setFormError] = useState<string | null>(null)

  const defaultStrategy =
    strategies.find((s) => !attachedStrategyIds.includes(s.id)) ?? strategies[0]
  const effectiveStrategyId =
    selectedStrategyId || (defaultStrategy ? String(defaultStrategy.id) : '')

  const defaultAccount = accounts.find((a) => !attachedAccountIds.includes(a.id)) ?? accounts[0]
  const effectiveAccountId = selectedAccountId || (defaultAccount ? String(defaultAccount.id) : '')

  const invalidateAll = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
    queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
  }

  const attachMutation = useMutation({
    mutationFn: ({ accountId, strategyId }: { accountId: number; strategyId: number }) =>
      api.upsertAccountStrategy(accountId, strategyId, { mode, enabled }),
    onSuccess: (saved) => {
      invalidateAll()
      onAttached?.(saved.broker_account_id)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to attach strategy.')
    },
  })

  const deployExpMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: DeployExperimentPayload }) =>
      api.deployExperiment(id, payload),
    onSuccess: (result) => {
      invalidateAll()
      onAttached?.(result.broker_account_id)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to deploy experiment.')
    },
  })

  const isPending = attachMutation.isPending || deployExpMutation.isPending

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setFormError(null)

    const accountId = Number(effectiveAccountId)
    if (!Number.isInteger(accountId) || accountId <= 0) {
      setFormError('Please select a Broker Account.')
      return
    }

    if (sourceExperiment != null) {
      deployExpMutation.mutate({
        id: sourceExperiment.id,
        payload: {
          broker_account_id: accountId,
          mode,
          enabled,
          apply_risk_policy: applyRiskPolicy,
        },
      })
      return
    }

    const strategyId = Number(effectiveStrategyId)
    if (!Number.isInteger(strategyId) || strategyId <= 0) {
      setFormError('Please select a Strategy.')
      return
    }

    attachMutation.mutate({ accountId, strategyId })
  }

  const snapshotStrategies = sourceExperiment?.strategies_snapshot ?? []
  const lockedAccount = accounts.find((a) => a.id === initialBrokerAccountId)
  const lockedStrategy = strategies.find((s) => s.id === initialStrategyId)

  return (
    <Modal
      title={
        isExperimentDeploy
          ? `Deploy Experiment #${sourceExperiment.id} to Account`
          : lockStrategy
            ? 'Attach Strategy to Account'
            : 'Attach Strategy'
      }
      subtitle={
        isExperimentDeploy
          ? 'Promote all frozen strategies from this backtest directly onto a Broker Account.'
          : 'Bind a strategy template directly to a Broker Account in Signal Only or Auto mode.'
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-5">
        {formError && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
            {formError}
          </div>
        )}

        {/* Strategy Selection or Experiment Snapshot Preview */}
        {isExperimentDeploy ? (
          <div className="space-y-1.5">
            <span className="text-sm text-(--e-secondary) font-medium">
              Included Strategies ({snapshotStrategies.length})
            </span>
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline) max-h-44 overflow-y-auto">
              {snapshotStrategies.map((st) => {
                const meta = getStrategyMeta(st.structure)
                const isBacktestOnly = !st.id || st.id <= 0
                return (
                  <div
                    key={`${st.id}-${st.name}-${st.structure}`}
                    className="px-3 py-2 flex items-center justify-between gap-2 text-sm"
                  >
                    <div className="min-w-0 flex items-center gap-2">
                      <span className="text-(--e-ink) font-medium truncate">{st.name}</span>
                      <span
                        className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) text-xs border ${meta.badgeClass}`}
                      >
                        {meta.shortLabel}
                      </span>
                    </div>
                    <span className="text-xs text-(--e-muted) whitespace-nowrap">
                      {isBacktestOnly ? 'Auto-save as Strategy' : `Strategy #${st.id}`}
                    </span>
                  </div>
                )
              })}
            </div>
            <p className="text-xs text-(--e-muted)">
              Backtest-only or diverged snapshots are automatically saved to your Strategies library
              before attaching to the account.
            </p>
          </div>
        ) : lockStrategy ? (
          <div className="space-y-1">
            <span className="text-sm text-(--e-secondary) font-medium">Strategy</span>
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3 py-2 text-sm text-(--e-ink) flex items-center justify-between gap-2">
              <span className="font-medium truncate">
                {lockedStrategy?.name ?? `Strategy #${initialStrategyId}`}
              </span>
              {lockedStrategy && (
                <span
                  className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) text-xs border ${getStrategyMeta(lockedStrategy.structure).badgeClass}`}
                >
                  {getStrategyMeta(lockedStrategy.structure).shortLabel}
                </span>
              )}
            </div>
          </div>
        ) : (
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Strategy</span>
            <select
              value={effectiveStrategyId}
              disabled={strategies.length === 0}
              onChange={(e) => setSelectedStrategyId(e.target.value)}
              className={INPUT_CLASS}
            >
              {strategies.length === 0 ? (
                <option value="">No strategies available (create one first)</option>
              ) : (
                strategies.map((st) => {
                  const meta = getStrategyMeta(st.structure)
                  const alreadyAttached = attachedStrategyIds.includes(st.id)
                  return (
                    <option key={st.id} value={String(st.id)}>
                      {st.name} ({meta.shortLabel}){alreadyAttached ? ' · Already attached' : ''}
                    </option>
                  )
                })
              )}
            </select>
          </label>
        )}

        {/* Broker Account Selection */}
        {lockAccount ? (
          <div className="space-y-1">
            <span className="text-sm text-(--e-secondary) font-medium">Broker Account</span>
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3 py-2 text-sm text-(--e-ink) flex items-center justify-between gap-2">
              <span className="font-medium truncate">
                {lockedAccount?.name ?? `Account #${initialBrokerAccountId}`}
              </span>
              {lockedAccount && (
                <span
                  className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                    lockedAccount.env === 'production'
                      ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
                      : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                  }`}
                >
                  {lockedAccount.env === 'production' ? 'Live' : 'Sandbox'}
                </span>
              )}
            </div>
          </div>
        ) : (
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Broker Account</span>
            <select
              value={effectiveAccountId}
              disabled={accounts.length === 0}
              onChange={(e) => setSelectedAccountId(e.target.value)}
              className={INPUT_CLASS}
            >
              {accounts.length === 0 ? (
                <option value="">No broker accounts configured (add one in Settings)</option>
              ) : (
                accounts.map((acc) => {
                  const alreadyAttached = attachedAccountIds.includes(acc.id)
                  return (
                    <option key={acc.id} value={String(acc.id)}>
                      {acc.name} ({acc.env === 'production' ? 'Live' : 'Sandbox'})
                      {alreadyAttached ? ' · Already attached' : ''}
                    </option>
                  )
                })
              )}
            </select>
          </label>
        )}

        {/* Execution Mode */}
        <div className="space-y-1.5">
          <span className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) font-medium">
            Execution Mode <InfoTip term="execution_mode" />
          </span>
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => {
                setMode('signal_only')
                setFormError(null)
              }}
              className={`px-3 py-2.5 rounded-(--r-sm) border text-left transition-colors ${
                mode === 'signal_only'
                  ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                  : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:border-(--e-hairline-strong)'
              }`}
            >
              <div className="text-sm font-medium">Signal Only</div>
              <div className="text-xs text-(--e-muted) mt-0.5">
                Scan &amp; record signals without placing orders
              </div>
            </button>
            <button
              type="button"
              onClick={() => {
                setMode('auto')
                setFormError(null)
              }}
              className={`px-3 py-2.5 rounded-(--r-sm) border text-left transition-colors ${
                mode === 'auto'
                  ? 'border-(--e-ink) bg-(--e-row-active) text-(--e-ink)'
                  : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:border-(--e-hairline-strong)'
              }`}
            >
              <div className="text-sm font-medium">Auto</div>
              <div className="text-xs text-(--e-muted) mt-0.5">
                Automatically submit orders to this account
              </div>
            </button>
          </div>
        </div>

        {/* Optional Experiment Risk Policy Application */}
        {isExperimentDeploy && (
          <label className="flex items-start gap-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 text-sm text-(--e-secondary) cursor-pointer select-none">
            <input
              type="checkbox"
              checked={applyRiskPolicy}
              onChange={(e) => setApplyRiskPolicy(e.target.checked)}
              className="accent-(--e-ink) mt-0.5"
            />
            <span className="space-y-0.5">
              <span className="block text-(--e-ink) font-medium">
                Apply experiment risk policy to account
              </span>
              <span className="block text-xs text-(--e-muted) font-mono-num">
                Max Open: {sourceExperiment.risk_policy?.max_open_positions || 'Unlimited'} · Max
                Trades/Day: {sourceExperiment.risk_policy?.max_trades_per_day || 'Unlimited'}
              </span>
            </span>
          </label>
        )}

        {/* Enabled Checkbox */}
        <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer select-none">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => setEnabled(e.target.checked)}
            className="accent-(--e-ink)"
          />
          <span>Start running immediately on schedule</span>
        </label>

        {/* Actions */}
        <div className="pt-2 border-t border-(--e-hairline) flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={
              isPending || accounts.length === 0 || (!isExperimentDeploy && strategies.length === 0)
            }
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            {isExperimentDeploy ? 'Deploy to Account' : 'Attach Strategy'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
