import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useState } from 'react'
import {
  api,
  type CreateDeploymentPayload,
  type Deployment,
  type DeploymentMode,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface DeploymentModalProps {
  initialStrategyId?: number | null
  initialBrokerAccountId?: number | null
  onCreated?: (deployment: Deployment) => void
  onClose: () => void
}

export function DeploymentModal({
  initialStrategyId = null,
  initialBrokerAccountId = null,
  onCreated,
  onClose,
}: DeploymentModalProps) {
  const queryClient = useQueryClient()
  const lockStrategy = initialStrategyId != null
  const lockAccount = initialBrokerAccountId != null

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const strategies = strategiesQuery.data ?? []
  const accounts = accountsQuery.data ?? []

  const [strategyId, setStrategyId] = useState<string>(
    initialStrategyId != null ? String(initialStrategyId) : '',
  )
  const [mode, setMode] = useState<DeploymentMode>(lockAccount ? 'auto' : 'signal_only')
  const [brokerAccountId, setBrokerAccountId] = useState<string>(
    initialBrokerAccountId != null ? String(initialBrokerAccountId) : '',
  )
  const [enabled, setEnabled] = useState(true)
  const [formError, setFormError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: (payload: CreateDeploymentPayload) => api.createDeployment(payload),
    onSuccess: (created) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
      onCreated?.(created)
      onClose()
    },
    onError: (err) => {
      setFormError((err as Error).message || 'Failed to create deployment.')
    },
  })

  const effectiveStrategyId = strategyId || (strategies.length > 0 ? String(strategies[0].id) : '')
  const effectiveAccountId =
    brokerAccountId || (mode === 'auto' && accounts.length > 0 ? String(accounts[0].id) : '')

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setFormError(null)

    const parsedStrategyId = Number(effectiveStrategyId)
    if (!Number.isInteger(parsedStrategyId) || parsedStrategyId <= 0) {
      setFormError('Please select a strategy.')
      return
    }

    let parsedAccountId: number | null = null
    if (mode === 'auto') {
      const id = Number(effectiveAccountId)
      if (!Number.isInteger(id) || id <= 0) {
        setFormError('Auto deployments require a configured Broker Account.')
        return
      }
      parsedAccountId = id
    }

    createMutation.mutate({
      strategy_id: parsedStrategyId,
      mode,
      broker_account_id: parsedAccountId,
      enabled,
    })
  }

  return (
    <Modal
      title={lockAccount ? 'Deploy Strategy to Account' : 'Create Deployment'}
      subtitle="Attach a strategy template to run on schedule in Signal Only or Auto mode."
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-5">
        {formError && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
            {formError}
          </div>
        )}

        <label className="block text-sm">
          <span className="text-(--e-secondary) font-medium">Strategy</span>
          <select
            value={effectiveStrategyId}
            disabled={lockStrategy || strategies.length === 0}
            onChange={(e) => setStrategyId(e.target.value)}
            className={INPUT_CLASS}
          >
            {strategies.length === 0 ? (
              <option value="">No strategies available</option>
            ) : (
              strategies.map((st) => (
                <option key={st.id} value={String(st.id)}>
                  {st.name}
                </option>
              ))
            )}
          </select>
        </label>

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
              createMutation.isPending ||
              strategies.length === 0 ||
              (mode === 'auto' && accounts.length === 0)
            }
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {createMutation.isPending && <Loader2 className="w-4 h-4 animate-spin" />}
            Create Deployment
          </button>
        </div>
      </form>
    </Modal>
  )
}
