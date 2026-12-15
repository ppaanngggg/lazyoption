import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useState } from 'react'
import {
  api,
  type CreateDeploymentPayload,
  type DeployExperimentPayload,
  type Deployment,
  type DeploymentMode,
  type Experiment,
  type PortfolioRiskSpec,
  type UpdateDeploymentPayload,
} from '../../lib/api'
import { getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface DeploymentModalProps {
  initialStrategyId?: number | null
  initialBrokerAccountId?: number | null
  sourceExperiment?: Experiment | null
  editingDeployment?: Deployment | null
  onCreated?: (deployment: Deployment) => void
  onClose: () => void
}

export function DeploymentModal({
  initialStrategyId = null,
  initialBrokerAccountId = null,
  sourceExperiment = null,
  editingDeployment = null,
  onCreated,
  onClose,
}: DeploymentModalProps) {
  const queryClient = useQueryClient()
  const isEditing = editingDeployment != null
  const lockAccount = !isEditing && initialBrokerAccountId != null
  const isExperimentDeploy = !isEditing && sourceExperiment != null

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

  const [name, setName] = useState<string>(editingDeployment?.name ?? sourceExperiment?.name ?? '')
  const [selectedStrategyIds, setSelectedStrategyIds] = useState<number[]>(
    editingDeployment
      ? editingDeployment.strategy_ids
      : initialStrategyId != null
        ? [initialStrategyId]
        : [],
  )
  const [mode, setMode] = useState<DeploymentMode>(
    editingDeployment?.mode ?? (lockAccount ? 'auto' : 'signal_only'),
  )
  const [brokerAccountId, setBrokerAccountId] = useState<string>(
    editingDeployment?.broker_account_id != null
      ? String(editingDeployment.broker_account_id)
      : initialBrokerAccountId != null
        ? String(initialBrokerAccountId)
        : '',
  )
  const [maxOpenPositions, setMaxOpenPositions] = useState<string>(
    editingDeployment?.risk_policy?.max_open_positions
      ? String(editingDeployment.risk_policy.max_open_positions)
      : sourceExperiment?.risk_policy?.max_open_positions
        ? String(sourceExperiment.risk_policy.max_open_positions)
        : '',
  )
  const [maxTradesPerDay, setMaxTradesPerDay] = useState<string>(
    editingDeployment?.risk_policy?.max_trades_per_day
      ? String(editingDeployment.risk_policy.max_trades_per_day)
      : sourceExperiment?.risk_policy?.max_trades_per_day
        ? String(sourceExperiment.risk_policy.max_trades_per_day)
        : '',
  )
  const [enabled, setEnabled] = useState(editingDeployment ? editingDeployment.enabled : true)
  const [formError, setFormError] = useState<string | null>(null)

  const invalidateAll = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
    queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
  }

  const createMutation = useMutation({
    mutationFn: (payload: CreateDeploymentPayload) => api.createDeployment(payload),
    onSuccess: (created) => {
      invalidateAll()
      onCreated?.(created)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to create deployment.')
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: UpdateDeploymentPayload }) =>
      api.updateDeployment(id, payload),
    onSuccess: (updated) => {
      invalidateAll()
      onCreated?.(updated)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to update deployment.')
    },
  })

  const deployExpMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: DeployExperimentPayload }) =>
      api.deployExperiment(id, payload),
    onSuccess: (result) => {
      invalidateAll()
      onCreated?.(result.deployment)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to deploy experiment.')
    },
  })

  const isPending =
    createMutation.isPending || updateMutation.isPending || deployExpMutation.isPending

  const effectiveStrategyIds =
    selectedStrategyIds.length > 0
      ? selectedStrategyIds
      : !isEditing && strategies.length > 0
        ? [strategies[0].id]
        : []

  const effectiveAccountId =
    brokerAccountId || (mode === 'auto' && accounts.length > 0 ? String(accounts[0].id) : '')

  const toggleStrategy = (id: number) => {
    setSelectedStrategyIds((prev) => {
      const base = prev.length > 0 ? prev : effectiveStrategyIds
      if (base.includes(id)) {
        return base.filter((x) => x !== id)
      }
      return [...base, id]
    })
  }

  const parseRiskPolicy = (): PortfolioRiskSpec | undefined => {
    const maxOpen = maxOpenPositions.trim() === '' ? 0 : Number(maxOpenPositions)
    const maxDaily = maxTradesPerDay.trim() === '' ? 0 : Number(maxTradesPerDay)
    if (!Number.isInteger(maxOpen) || maxOpen < 0) {
      setFormError('Bundle Max Open Positions must be a non-negative integer.')
      return undefined
    }
    if (!Number.isInteger(maxDaily) || maxDaily < 0) {
      setFormError('Bundle Max Trades / Day must be a non-negative integer.')
      return undefined
    }
    return {
      max_open_positions: maxOpen,
      max_trades_per_day: maxDaily,
    }
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setFormError(null)

    const riskPolicy = parseRiskPolicy()
    if (!riskPolicy) return

    let parsedAccountId: number | null = null
    if (mode === 'auto') {
      const id = Number(effectiveAccountId)
      if (!Number.isInteger(id) || id <= 0) {
        setFormError('Auto deployments require a configured Broker Account.')
        return
      }
      parsedAccountId = id
    }

    if (editingDeployment != null) {
      if (effectiveStrategyIds.length === 0) {
        setFormError('Please select at least one strategy.')
        return
      }
      updateMutation.mutate({
        id: editingDeployment.id,
        payload: {
          name: name.trim() || editingDeployment.name || undefined,
          strategy_ids: effectiveStrategyIds,
          mode,
          broker_account_id: parsedAccountId,
          risk_policy: riskPolicy,
          enabled,
        },
      })
      return
    }

    if (sourceExperiment != null) {
      deployExpMutation.mutate({
        id: sourceExperiment.id,
        payload: {
          name: name.trim() || undefined,
          mode,
          broker_account_id: parsedAccountId,
          risk_policy: riskPolicy,
          enabled,
        },
      })
      return
    }

    if (effectiveStrategyIds.length === 0) {
      setFormError('Please select at least one strategy.')
      return
    }

    createMutation.mutate({
      name: name.trim() || undefined,
      strategy_ids: effectiveStrategyIds,
      mode,
      broker_account_id: parsedAccountId,
      risk_policy: riskPolicy,
      enabled,
    })
  }

  const snapshotStrategies = sourceExperiment?.strategies_snapshot ?? []

  return (
    <Modal
      title={
        isEditing
          ? `Edit Deployment #${editingDeployment.id}`
          : isExperimentDeploy
            ? `Deploy Experiment #${sourceExperiment.id}`
            : lockAccount
              ? 'Deploy Strategies to Account'
              : 'Create Deployment'
      }
      subtitle={
        isEditing
          ? 'Update the strategies, mode, account binding, or bundle risk limits for this deployment.'
          : isExperimentDeploy
            ? 'Promote all frozen strategies from this backtest into a single scheduled Deployment bundle.'
            : 'Attach one or more strategy templates to run together on schedule in Signal Only or Auto mode.'
      }
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-5">
        {formError && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
            {formError}
          </div>
        )}

        <label className="block text-sm">
          <span className="text-(--e-secondary) font-medium">Deployment Name</span>
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Optional — auto-derived from selected strategies"
            className={INPUT_CLASS}
          />
        </label>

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
              Backtest-only or modified snapshots are automatically saved to your Strategies library
              before creating the deployment.
            </p>
          </div>
        ) : (
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-sm text-(--e-secondary) font-medium">
                Strategies ({effectiveStrategyIds.length} selected)
              </span>
              {strategies.length > 1 && (
                <span className="text-xs text-(--e-muted)">
                  Select one or more to run as a bundle
                </span>
              )}
            </div>
            {strategies.length === 0 ? (
              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 text-sm text-(--e-muted)">
                No strategies available
              </div>
            ) : (
              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline) max-h-44 overflow-y-auto">
                {strategies.map((st) => {
                  const checked = effectiveStrategyIds.includes(st.id)
                  const meta = getStrategyMeta(st.structure)
                  return (
                    <label
                      key={st.id}
                      className="px-3 py-2 flex items-center justify-between gap-2 text-sm cursor-pointer hover:bg-(--e-row-active)"
                    >
                      <span className="inline-flex items-center gap-2.5 min-w-0">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleStrategy(st.id)}
                          className="accent-(--e-ink)"
                        />
                        <span className="text-(--e-ink) font-medium truncate">{st.name}</span>
                      </span>
                      <span
                        className={`inline-flex px-1.5 py-0.5 rounded-(--r-sm) text-xs border whitespace-nowrap ${meta.badgeClass}`}
                      >
                        {meta.shortLabel}
                      </span>
                    </label>
                  )
                })}
              </div>
            )}
          </div>
        )}

        <div className="space-y-1.5">
          <span className="inline-flex items-center gap-1.5 text-sm text-(--e-secondary) font-medium">
            Execution Mode <InfoTip term="deployment_mode" />
          </span>
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              disabled={lockAccount}
              onClick={() => {
                setMode('signal_only')
                setFormError(null)
              }}
              className={`px-3 py-2.5 rounded-(--r-sm) border text-left transition-colors disabled:opacity-45 ${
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
                Automatically submit orders to a broker account
              </div>
            </button>
          </div>
        </div>

        {mode === 'auto' ? (
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Broker Account</span>
            <select
              value={effectiveAccountId}
              disabled={lockAccount || accounts.length === 0}
              onChange={(e) => setBrokerAccountId(e.target.value)}
              className={INPUT_CLASS}
            >
              {accounts.length === 0 ? (
                <option value="">No broker accounts configured (add one in Settings)</option>
              ) : (
                accounts.map((acc) => (
                  <option key={acc.id} value={String(acc.id)}>
                    {acc.name} ({acc.env === 'production' ? 'Live' : 'Sandbox'})
                  </option>
                ))
              )}
            </select>
          </label>
        ) : (
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 text-xs text-(--e-muted)">
            Uses the read-only{' '}
            <span className="text-(--e-secondary) font-medium">Live Quote Source Account</span>{' '}
            configured in Settings to fetch option quotes. Never places orders.
          </div>
        )}

        {/* Bundle Risk Policy */}
        <div className="grid grid-cols-2 gap-3">
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Bundle Max Open</span>
            <input
              type="number"
              min={0}
              step={1}
              value={maxOpenPositions}
              onChange={(e) => setMaxOpenPositions(e.target.value)}
              placeholder="0 = unlimited"
              className={INPUT_CLASS}
            />
          </label>
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Bundle Max Trades / Day</span>
            <input
              type="number"
              min={0}
              step={1}
              value={maxTradesPerDay}
              onChange={(e) => setMaxTradesPerDay(e.target.value)}
              placeholder="0 = unlimited"
              className={INPUT_CLASS}
            />
          </label>
        </div>

        <label className="inline-flex items-center gap-2 text-sm text-(--e-ink) cursor-pointer">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => setEnabled(e.target.checked)}
            className="accent-(--e-ink)"
          />
          Start immediately (Running)
        </label>

        <div className="pt-3 border-t border-(--e-hairline) flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={
              isPending ||
              (!isExperimentDeploy && strategies.length === 0) ||
              (isExperimentDeploy && snapshotStrategies.length === 0) ||
              (mode === 'auto' && accounts.length === 0)
            }
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {isPending && <Loader2 className="w-4 h-4 animate-spin" />}
            {isEditing
              ? 'Save Changes'
              : isExperimentDeploy
                ? 'Deploy Experiment'
                : 'Create Deployment'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
