import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Pencil, Plus, Trash2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { api, type BrokerAccount, type BrokerAccountPayload } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BTN_PRIMARY_CLASS, INPUT_BASE_CLASS, INPUT_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'

interface AccountFormState {
  name: string
  provider: string
  env: 'sandbox' | 'production'
  accountId: string
  token: string
  maxOpenPositions: string
  maxTradesPerDay: string
}

function emptyAccountForm(): AccountFormState {
  return {
    name: '',
    provider: 'alpaca',
    env: 'sandbox',
    accountId: '',
    token: '',
    maxOpenPositions: '0',
    maxTradesPerDay: '0',
  }
}

interface BrokerAccountsSectionProps {
  accounts: BrokerAccount[]
  isLoading: boolean
  isError: boolean
  error: unknown
  onRetry: () => void
}

export function BrokerAccountsSection({
  accounts,
  isLoading,
  isError,
  error,
  onRetry,
}: BrokerAccountsSectionProps) {
  const queryClient = useQueryClient()

  const [formMode, setFormMode] = useState<'closed' | 'create' | 'edit'>('closed')
  const [editingAccount, setEditingAccount] = useState<BrokerAccount | null>(null)
  const [accForm, setAccForm] = useState<AccountFormState>(() => emptyAccountForm())
  const [resettingAccountToken, setResettingAccountToken] = useState(false)
  const [accError, setAccError] = useState<string | null>(null)
  const [confirmDeleteTarget, setConfirmDeleteTarget] = useState<BrokerAccount | null>(null)

  const invalidateAccountQueries = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
    queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    queryClient.invalidateQueries({ queryKey: queryKeys.health })
    queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
  }

  const saveAccountMutation = useMutation({
    mutationFn: (payload: BrokerAccountPayload) =>
      formMode === 'edit' && editingAccount
        ? api.updateBrokerAccount(editingAccount.id, payload)
        : api.createBrokerAccount(payload),
    onSuccess: () => {
      invalidateAccountQueries()
      setFormMode('closed')
      setEditingAccount(null)
      setAccError(null)
    },
    onError: (err) => {
      setAccError(err instanceof Error ? err.message : 'Failed to save broker account')
    },
  })

  const deleteAccountMutation = useMutation({
    mutationFn: (id: number) => api.deleteBrokerAccount(id),
    onSuccess: () => {
      setConfirmDeleteTarget(null)
      invalidateAccountQueries()
    },
  })

  const openAddAccount = () => {
    setEditingAccount(null)
    setAccForm(emptyAccountForm())
    setResettingAccountToken(false)
    setAccError(null)
    setFormMode('create')
  }

  const openEditAccount = (acc: BrokerAccount) => {
    setEditingAccount(acc)
    setAccForm({
      name: acc.name,
      provider: acc.provider || 'alpaca',
      env: acc.env || 'sandbox',
      accountId: acc.account_id,
      token: '',
      maxOpenPositions: String(acc.risk_policy?.max_open_positions ?? 0),
      maxTradesPerDay: String(acc.risk_policy?.max_trades_per_day ?? 0),
    })
    setResettingAccountToken(false)
    setAccError(null)
    setFormMode('edit')
  }

  const handleSaveAccount = (e: FormEvent) => {
    e.preventDefault()
    setAccError(null)
    if (!accForm.name.trim()) {
      setAccError('Account name is required.')
      return
    }
    if (!accForm.accountId.trim()) {
      setAccError('API Key ID is required.')
      return
    }
    if ((formMode === 'create' || resettingAccountToken) && !accForm.token.trim()) {
      setAccError('API Secret Key is required.')
      return
    }
    const maxOpen = Math.max(0, Math.floor(Number(accForm.maxOpenPositions) || 0))
    const maxDaily = Math.max(0, Math.floor(Number(accForm.maxTradesPerDay) || 0))
    saveAccountMutation.mutate({
      name: accForm.name.trim(),
      provider: 'alpaca',
      env: accForm.env,
      account_id: accForm.accountId.trim(),
      token: accForm.token.trim() || undefined,
      risk_policy: {
        max_open_positions: maxOpen,
        max_trades_per_day: maxDaily,
      },
    })
  }

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h3 className="font-serif-editorial text-lg text-(--e-ink)">Broker Accounts</h3>
        {formMode === 'closed' && (
          <button
            type="button"
            onClick={openAddAccount}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors shrink-0"
          >
            <Plus className="w-4 h-4" />
            Add Account
          </button>
        )}
      </div>

      {isError && (
        <StatePanel
          kind="error"
          title="Failed to load broker accounts"
          error={error}
          onRetry={onRetry}
        />
      )}

      {isLoading ? (
        <StatePanel kind="loading" compact message="Loading broker accounts…" />
      ) : accounts.length === 0 && formMode === 'closed' && !isError ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-4 py-4 text-sm text-(--e-muted) flex items-center justify-between gap-3">
          <span>No broker accounts configured yet. Add an Alpaca account to scan &amp; trade.</span>
          <button
            type="button"
            onClick={openAddAccount}
            className="px-3.5 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 shrink-0"
          >
            Configure
          </button>
        </div>
      ) : (
        accounts.length > 0 && (
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline)">
            {accounts.map((acc) => (
              <div
                key={acc.id}
                className="px-3.5 py-3 flex items-center justify-between gap-3 text-sm"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-medium text-(--e-ink) truncate">{acc.name}</span>
                    <span
                      className={`inline-flex px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                        acc.env === 'production'
                          ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
                          : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                      }`}
                    >
                      {acc.provider} · {acc.env === 'production' ? 'Live' : 'Sandbox'}
                    </span>
                  </div>
                  <div className="font-mono-num text-xs text-(--e-muted) mt-1">
                    ID: {acc.account_id}
                  </div>
                </div>

                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    onClick={() => openEditAccount(acc)}
                    className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                    title="Edit account"
                    aria-label={`Edit account ${acc.name}`}
                  >
                    <Pencil className="w-4 h-4" />
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      deleteAccountMutation.reset()
                      setConfirmDeleteTarget(acc)
                    }}
                    disabled={deleteAccountMutation.isPending}
                    className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                    title="Delete account"
                    aria-label={`Delete account ${acc.name}`}
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )
      )}

      {/* Independent Add / Edit Broker Account Form */}
      {formMode !== 'closed' && (
        <form
          onSubmit={handleSaveAccount}
          className="rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-canvas) p-4 space-y-3"
        >
          <div className="flex items-center justify-between">
            <span className="text-sm font-medium text-(--e-ink)">
              {formMode === 'edit' ? `Edit "${editingAccount?.name}"` : 'New Broker Account'}
            </span>
            <button
              type="button"
              onClick={() => {
                setFormMode('closed')
                setEditingAccount(null)
                setAccError(null)
              }}
              className="text-sm text-(--e-muted) hover:text-(--e-ink)"
            >
              Cancel
            </button>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Display Name</span>
              <input
                type="text"
                value={accForm.name}
                onChange={(e) => setAccForm((f) => ({ ...f, name: e.target.value }))}
                placeholder="e.g. Alpaca Paper #1"
                className={INPUT_CLASS}
              />
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Provider</span>
              <select
                value={accForm.provider}
                onChange={(e) => setAccForm((f) => ({ ...f, provider: e.target.value }))}
                className={INPUT_CLASS}
              >
                <option value="alpaca">Alpaca</option>
              </select>
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Environment</span>
              <select
                value={accForm.env}
                onChange={(e) => {
                  const nextEnv = e.target.value as 'sandbox' | 'production'
                  setAccForm((f) => ({ ...f, env: nextEnv }))
                }}
                className={INPUT_CLASS}
              >
                <option value="sandbox">Sandbox (Paper Trading)</option>
                <option value="production">Production (Live)</option>
              </select>
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">API Key ID</span>
              <input
                type="text"
                value={accForm.accountId}
                onChange={(e) => setAccForm((f) => ({ ...f, accountId: e.target.value }))}
                placeholder="e.g. PK... (Paper) or AK... (Live)"
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>

            <label className="block text-sm">
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Portfolio Max Open Positions (0 = ∞) <InfoTip term="portfolio_risk" />
              </span>
              <input
                type="number"
                min={0}
                value={accForm.maxOpenPositions}
                onChange={(e) => setAccForm((f) => ({ ...f, maxOpenPositions: e.target.value }))}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>

            <label className="block text-sm">
              <span className="inline-flex items-center gap-1 text-(--e-secondary) font-medium">
                Portfolio Max Trades / Day (0 = ∞)
              </span>
              <input
                type="number"
                min={0}
                value={accForm.maxTradesPerDay}
                onChange={(e) => setAccForm((f) => ({ ...f, maxTradesPerDay: e.target.value }))}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between text-sm">
              <span className="text-(--e-secondary) font-medium">
                {accForm.provider === 'alpaca' ? 'API Secret Key' : 'Access Token'}
              </span>
              {formMode === 'edit' && editingAccount?.token_set && resettingAccountToken && (
                <button
                  type="button"
                  onClick={() => {
                    setResettingAccountToken(false)
                    setAccForm((f) => ({ ...f, token: '' }))
                  }}
                  className="text-xs text-(--e-muted) hover:text-(--e-ink) transition-colors"
                >
                  Keep existing
                </button>
              )}
            </div>

            {formMode === 'edit' && editingAccount?.token_set && !resettingAccountToken ? (
              <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm">
                <span className="inline-flex items-center gap-2 text-(--e-ink) min-w-0">
                  <CheckCircle2 className="w-4 h-4 text-(--e-profit) shrink-0" />
                  <span className="truncate">API secret key configured</span>
                </span>
                <button
                  type="button"
                  onClick={() => {
                    setResettingAccountToken(true)
                    setAccForm((f) => ({ ...f, token: '' }))
                  }}
                  className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 transition-colors shrink-0"
                >
                  Reset Key
                </button>
              </div>
            ) : (
              <input
                type="password"
                value={accForm.token}
                onChange={(e) => setAccForm((f) => ({ ...f, token: e.target.value }))}
                placeholder="Paste Alpaca Secret Key"
                className={`${INPUT_BASE_CLASS} font-mono-num`}
              />
            )}
          </div>

          {accError && (
            <p role="alert" className="text-sm text-(--e-loss)">
              {accError}
            </p>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="submit"
              disabled={saveAccountMutation.isPending}
              className={BTN_PRIMARY_CLASS}
            >
              {saveAccountMutation.isPending
                ? 'Saving...'
                : formMode === 'edit'
                  ? 'Update Account'
                  : 'Add Account'}
            </button>
          </div>
        </form>
      )}

      {confirmDeleteTarget && (
        <ConfirmModal
          title="Delete Broker Account"
          description={
            <>
              Delete broker account{' '}
              <span className="text-(--e-ink) font-medium">"{confirmDeleteTarget.name}"</span>? Any
              strategies attached to this account will be detached.
            </>
          }
          confirmLabel="Delete Account"
          tone="danger"
          isPending={deleteAccountMutation.isPending}
          error={
            deleteAccountMutation.error instanceof Error
              ? deleteAccountMutation.error.message
              : deleteAccountMutation.error
                ? String(deleteAccountMutation.error)
                : null
          }
          onConfirm={() => deleteAccountMutation.mutate(confirmDeleteTarget.id)}
          onClose={() => {
            deleteAccountMutation.reset()
            setConfirmDeleteTarget(null)
          }}
        />
      )}
    </div>
  )
}
