import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Moon, Pencil, Plus, RefreshCw, Sun, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import {
  api,
  type BrokerAccount,
  type BrokerAccountPayload,
  type UpdateSettingsPayload,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useTheme } from '../../lib/theme'
import { InfoTip } from '../ui/InfoTip'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface SettingsModalProps {
  version?: string
  onClose: () => void
}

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

export function SettingsModal({ version, onClose }: SettingsModalProps) {
  const queryClient = useQueryClient()
  const { theme, setTheme } = useTheme()

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  // Broker account inline form state
  const [formMode, setFormMode] = useState<'closed' | 'create' | 'edit'>('closed')
  const [editingAccount, setEditingAccount] = useState<BrokerAccount | null>(null)
  const [accForm, setAccForm] = useState<AccountFormState>(() => emptyAccountForm())
  const [resettingAccountToken, setResettingAccountToken] = useState(false)
  const [accError, setAccError] = useState<string | null>(null)

  // Global settings state (Market Data sources, Live Quote Account, Risk-Free Rate)
  const [editingSource, setEditingSource] = useState<string | null>(null)
  const [sourceApiKey, setSourceApiKey] = useState('')
  const [marketDataAccountId, setMarketDataAccountId] = useState<string>('')
  const [riskFreeRateMode, setRiskFreeRateMode] = useState<'auto' | 'manual'>('auto')
  const [riskFreeRatePct, setRiskFreeRatePct] = useState('4.50')
  const [savedNotice, setSavedNotice] = useState(false)

  useEffect(() => {
    if (!settingsQuery.data) return
    setRiskFreeRateMode(settingsQuery.data.risk_free_rate_mode || 'auto')
    const pct = ((settingsQuery.data.risk_free_rate_manual ?? 0.045) * 100).toFixed(2)
    setRiskFreeRatePct(pct)
    setMarketDataAccountId(
      settingsQuery.data.market_data_account_id != null
        ? String(settingsQuery.data.market_data_account_id)
        : '',
    )
  }, [settingsQuery.data])

  const accounts = accountsQuery.data ?? []

  const invalidateAccountQueries = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    queryClient.invalidateQueries({ queryKey: queryKeys.deploymentsAll })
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
      setAccError((err as Error).message || 'Failed to save broker account')
    },
  })

  const deleteAccountMutation = useMutation({
    mutationFn: (id: number) => api.deleteBrokerAccount(id),
    onSuccess: invalidateAccountQueries,
  })

  const settingsMutation = useMutation({
    mutationFn: (payload: UpdateSettingsPayload) => api.updateSettings(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      queryClient.invalidateQueries({ queryKey: queryKeys.health })
      setSourceApiKey('')
      setEditingSource(null)
      setSavedNotice(true)
      setTimeout(() => setSavedNotice(false), 3000)
    },
  })

  const marketDataSourceMutation = useMutation({
    mutationFn: (payload: UpdateSettingsPayload) => api.updateSettings(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      queryClient.invalidateQueries({ queryKey: queryKeys.health })
      setSourceApiKey('')
      setEditingSource(null)
    },
  })

  const syncRatesMutation = useMutation({
    mutationFn: api.syncTreasuryRates,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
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

  const handleSaveAccount = () => {
    setAccError(null)
    if (!accForm.name.trim()) {
      setAccError('Account name is required.')
      return
    }
    if (!accForm.accountId.trim()) {
      setAccError('Account ID is required.')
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

  const buildSettingsPayload = (
    overrides?: Partial<UpdateSettingsPayload>,
  ): UpdateSettingsPayload => {
    const parsedPct = parseFloat(riskFreeRatePct)
    const manualDecimal = Number.isFinite(parsedPct)
      ? Math.max(0, Math.min(50, parsedPct)) / 100
      : 0.045
    const parsedMdAcc = marketDataAccountId.trim() ? Number(marketDataAccountId) : null
    return {
      risk_free_rate_mode: riskFreeRateMode,
      risk_free_rate_manual: manualDecimal,
      ...(parsedMdAcc != null && Number.isInteger(parsedMdAcc) && parsedMdAcc > 0
        ? { market_data_account_id: parsedMdAcc }
        : { clear_market_data_account_id: true }),
      ...overrides,
    }
  }

  const handleSetSourceKey = (provider: string) => {
    const trimmed = sourceApiKey.trim()
    if (!trimmed) return
    marketDataSourceMutation.mutate(
      buildSettingsPayload({
        market_data: {
          sources: [{ provider, api_key: trimmed }],
        },
      }),
    )
  }

  const handleResetSourceKey = (provider: string) => {
    marketDataSourceMutation.mutate(
      buildSettingsPayload({
        market_data: {
          sources: [{ provider, clear_key: true }],
        },
      }),
    )
  }

  const handleSubmitSettings = (e: React.FormEvent) => {
    e.preventDefault()
    const pendingKey = editingSource && sourceApiKey.trim()
    settingsMutation.mutate(
      buildSettingsPayload(
        pendingKey
          ? {
              market_data: {
                sources: [{ provider: editingSource, api_key: pendingKey }],
              },
            }
          : undefined,
      ),
    )
  }

  const inputClass = INPUT_CLASS

  return (
    <Modal
      title="Settings"
      subtitle="Accounts, market data, and risk-free rate. Stored locally."
      onClose={onClose}
    >
      <form onSubmit={handleSubmitSettings} className="flex-1 overflow-y-auto p-6 space-y-6">
        {/* Broker Accounts Section */}
        <div className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="font-serif-editorial text-lg text-(--e-ink)">Broker Accounts</h3>
            </div>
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

          {/* Accounts List */}
          {accountsQuery.isLoading ? (
            <p className="text-sm text-(--e-muted)">Loading broker accounts...</p>
          ) : accounts.length === 0 && formMode === 'closed' ? (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-4 py-4 text-sm text-(--e-muted) flex items-center justify-between gap-3">
              <span>
                No broker accounts configured yet. Add an Alpaca account to scan &amp; trade.
              </span>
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
                      >
                        <Pencil className="w-4 h-4" />
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          if (
                            window.confirm(
                              `Delete broker account "${acc.name}"? Any deployments bound to this account will also be deleted.`,
                            )
                          ) {
                            deleteAccountMutation.mutate(acc.id)
                          }
                        }}
                        disabled={deleteAccountMutation.isPending}
                        className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                        title="Delete account"
                      >
                        <Trash2 className="w-4 h-4" />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )
          )}

          {/* Inline Add / Edit Broker Account Form */}
          {formMode !== 'closed' && (
            <div className="rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-canvas) p-4 space-y-3">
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
                    className={inputClass}
                  />
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Provider</span>
                  <select
                    value={accForm.provider}
                    onChange={(e) => setAccForm((f) => ({ ...f, provider: e.target.value }))}
                    className={inputClass}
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
                      setAccForm((f) => ({
                        ...f,
                        env: nextEnv,
                      }))
                    }}
                    className={inputClass}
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
                    className={`${inputClass} font-mono-num`}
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
                    onChange={(e) =>
                      setAccForm((f) => ({ ...f, maxOpenPositions: e.target.value }))
                    }
                    className={`${inputClass} font-mono-num`}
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
                    className={`${inputClass} font-mono-num`}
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
                    className={`${inputClass} mt-0 font-mono-num`}
                  />
                )}
              </div>

              {accError && <p className="text-sm text-(--e-loss)">{accError}</p>}

              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={handleSaveAccount}
                  disabled={saveAccountMutation.isPending}
                  className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                >
                  {saveAccountMutation.isPending
                    ? 'Saving...'
                    : formMode === 'edit'
                      ? 'Update Account'
                      : 'Add Account'}
                </button>
              </div>
            </div>
          )}
        </div>

        <hr className="border-(--e-hairline)" />

        {/* Market Data Section */}
        <div className="space-y-3">
          <div>
            <h3 className="font-serif-editorial text-lg text-(--e-ink)">Market Data</h3>
            <p className="text-sm text-(--e-muted) mt-0.5">
              Live quote source for signal-only deployments and historical sources for offline
              replay.
            </p>
          </div>

          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-2">
            <label className="block text-sm">
              <span className="inline-flex items-center gap-1.5 text-(--e-ink) font-medium">
                Live Quote Source Account (Signal-Only Deployments){' '}
                <InfoTip term="market_data_account" />
              </span>
              <select
                value={marketDataAccountId}
                onChange={(e) => setMarketDataAccountId(e.target.value)}
                className={inputClass}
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
              Used strictly as a read-only quote feed when running Signal Only deployments. Never
              used to place orders.
            </p>
          </div>

          <div className="space-y-2">
            {(settingsQuery.data?.market_data?.sources ?? []).map((src) => {
              const isEditing = editingSource === src.provider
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
                          onClick={() => handleResetSourceKey(src.provider)}
                          disabled={marketDataSourceMutation.isPending}
                          className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors"
                        >
                          {marketDataSourceMutation.isPending ? 'Resetting...' : 'Reset Key'}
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
                    <div className="pt-2 border-t border-(--e-hairline) space-y-2">
                      <div className="flex items-center gap-2">
                        <input
                          type="password"
                          value={sourceApiKey}
                          onChange={(e) => setSourceApiKey(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' && sourceApiKey.trim()) {
                              e.preventDefault()
                              handleSetSourceKey(src.provider)
                            }
                          }}
                          placeholder={`Enter ${src.label} API key`}
                          className="flex-1 min-w-0 rounded-(--r-sm) bg-(--e-surface) border border-(--e-hairline) px-3 py-2 text-sm text-(--e-ink) font-mono-num placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)"
                        />
                        <button
                          type="button"
                          onClick={() => handleSetSourceKey(src.provider)}
                          disabled={!sourceApiKey.trim() || marketDataSourceMutation.isPending}
                          className="px-3.5 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-45 transition-opacity shrink-0"
                        >
                          {marketDataSourceMutation.isPending ? 'Saving...' : 'Set Key'}
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setEditingSource(null)
                            setSourceApiKey('')
                          }}
                          className="px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-secondary) hover:text-(--e-ink) transition-colors shrink-0"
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
                    </div>
                  )}
                </div>
              )
            })}
          </div>

          {marketDataSourceMutation.isError && (
            <p className="text-sm text-(--e-loss)">
              {(marketDataSourceMutation.error as Error).message}
            </p>
          )}
        </div>

        <hr className="border-(--e-hairline)" />

        {/* Risk-Free Rate Section */}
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
            {riskFreeRateMode === 'auto' && (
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
                value={riskFreeRateMode}
                onChange={(e) => setRiskFreeRateMode(e.target.value as 'auto' | 'manual')}
                className={inputClass}
              >
                <option value="auto">Auto — US Treasury Curve (DTE Interpolated)</option>
                <option value="manual">Manual Override</option>
              </select>
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">
                {riskFreeRateMode === 'auto' ? 'Fallback Rate (%)' : 'Manual Rate (%)'}
              </span>
              <input
                type="number"
                step="0.01"
                min="0"
                max="50"
                value={riskFreeRatePct}
                onChange={(e) => setRiskFreeRatePct(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
          </div>

          {riskFreeRateMode === 'auto' && (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-3 text-sm space-y-1.5">
              {settingsQuery.data?.treasury_curve ? (
                <>
                  <div className="flex items-center justify-between text-(--e-secondary)">
                    <span>Cached US Treasury Par Yield Curve</span>
                    <span className="font-mono-num text-xs text-(--e-muted)">
                      As of {settingsQuery.data.treasury_curve.as_of}
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono-num text-(--e-ink)">
                    {settingsQuery.data.treasury_curve.points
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
                  No cached Treasury curve yet. It will auto-sync on the next scan or click Sync
                  Now.
                </p>
              )}
              {syncRatesMutation.isError && (
                <p className="text-(--e-loss)">{(syncRatesMutation.error as Error).message}</p>
              )}
            </div>
          )}
        </div>

        {/* Appearance (Browser-local preference, not stored in database) */}
        <div className="pt-4 border-t border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
          <div>
            <h4 className="text-sm font-medium text-(--e-ink)">Appearance</h4>
            <p className="text-xs text-(--e-muted) mt-0.5">
              Saved locally in your browser (localStorage).
            </p>
          </div>
          <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
            <button
              type="button"
              onClick={() => setTheme('dark')}
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
                theme === 'dark'
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              <Moon className="w-3.5 h-3.5" />
              <span>Dark</span>
            </button>
            <button
              type="button"
              onClick={() => setTheme('light')}
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
                theme === 'light'
                  ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                  : 'text-(--e-secondary) hover:text-(--e-ink)'
              }`}
            >
              <Sun className="w-3.5 h-3.5" />
              <span>Light</span>
            </button>
          </div>
        </div>

        <div className="flex items-center justify-between gap-4 pt-3 border-t border-(--e-hairline)">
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
            {settingsMutation.isError && (
              <span className="text-(--e-loss)">{(settingsMutation.error as Error).message}</span>
            )}
          </div>

          <button
            type="submit"
            disabled={settingsMutation.isPending}
            className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {settingsMutation.isPending ? 'Saving...' : 'Save Settings'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
