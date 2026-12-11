import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Pencil, Plus, RefreshCw, Star, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import {
  api,
  type BrokerAccount,
  type BrokerAccountPayload,
  type UpdateSettingsPayload,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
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
  quoteDelayMin: string
  isDefault: boolean
}

function emptyAccountForm(makeDefault: boolean): AccountFormState {
  return {
    name: '',
    provider: 'tradier',
    env: 'sandbox',
    accountId: '',
    token: '',
    quoteDelayMin: '15',
    isDefault: makeDefault,
  }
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

  // Broker account inline form state
  const [formMode, setFormMode] = useState<'closed' | 'create' | 'edit'>('closed')
  const [editingAccount, setEditingAccount] = useState<BrokerAccount | null>(null)
  const [accForm, setAccForm] = useState<AccountFormState>(() => emptyAccountForm(true))
  const [resettingAccountToken, setResettingAccountToken] = useState(false)
  const [accError, setAccError] = useState<string | null>(null)

  // Global settings state (Databento, Risk-Free Rate)
  const [databentoApiKey, setDatabentoApiKey] = useState('')
  const [overrideEnvKey, setOverrideEnvKey] = useState(false)
  const [riskFreeRateMode, setRiskFreeRateMode] = useState<'auto' | 'manual'>('auto')
  const [riskFreeRatePct, setRiskFreeRatePct] = useState('4.50')
  const [savedNotice, setSavedNotice] = useState(false)

  useEffect(() => {
    if (!settingsQuery.data) return
    setRiskFreeRateMode(settingsQuery.data.risk_free_rate_mode || 'auto')
    const pct = ((settingsQuery.data.risk_free_rate_manual ?? 0.045) * 100).toFixed(2)
    setRiskFreeRatePct(pct)
  }, [settingsQuery.data])

  const accounts = accountsQuery.data ?? []

  const invalidateAccountQueries = () => {
    queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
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

  const setDefaultMutation = useMutation({
    mutationFn: (id: number) => api.setDefaultBrokerAccount(id),
    onSuccess: invalidateAccountQueries,
  })

  const settingsMutation = useMutation({
    mutationFn: (payload: UpdateSettingsPayload) => api.updateSettings(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      queryClient.invalidateQueries({ queryKey: queryKeys.health })
      setDatabentoApiKey('')
      setOverrideEnvKey(false)
      setSavedNotice(true)
      setTimeout(() => setSavedNotice(false), 3000)
    },
  })

  const databentoKeyMutation = useMutation({
    mutationFn: (payload: UpdateSettingsPayload) => api.updateSettings(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      queryClient.invalidateQueries({ queryKey: queryKeys.health })
      setDatabentoApiKey('')
      setOverrideEnvKey(false)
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
    setAccForm(emptyAccountForm(accounts.length === 0))
    setResettingAccountToken(false)
    setAccError(null)
    setFormMode('create')
  }

  const openEditAccount = (acc: BrokerAccount) => {
    setEditingAccount(acc)
    setAccForm({
      name: acc.name,
      provider: acc.provider || 'tradier',
      env: acc.env || 'sandbox',
      accountId: acc.account_id,
      token: '',
      quoteDelayMin: String(acc.quote_delay_min ?? (acc.env === 'production' ? 0 : 15)),
      isDefault: acc.is_default,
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
      setAccError(
        `${accForm.provider === 'alpaca' ? 'API Secret Key' : 'Access Token'} is required.`,
      )
      return
    }
    const parsedDelay = Math.max(0, Math.floor(Number(accForm.quoteDelayMin) || 0))
    saveAccountMutation.mutate({
      name: accForm.name.trim(),
      provider: accForm.provider,
      env: accForm.env,
      account_id: accForm.accountId.trim(),
      token: accForm.token.trim() || undefined,
      is_default: accForm.isDefault,
      quote_delay_min: parsedDelay,
    })
  }

  const buildSettingsPayload = (
    overrides?: Partial<UpdateSettingsPayload>,
  ): UpdateSettingsPayload => {
    const parsedPct = parseFloat(riskFreeRatePct)
    const manualDecimal = Number.isFinite(parsedPct)
      ? Math.max(0, Math.min(50, parsedPct)) / 100
      : 0.045
    return {
      risk_free_rate_mode: riskFreeRateMode,
      risk_free_rate_manual: manualDecimal,
      ...overrides,
    }
  }

  const handleSetDatabentoKey = () => {
    const trimmed = databentoApiKey.trim()
    if (!trimmed) return
    databentoKeyMutation.mutate(buildSettingsPayload({ databento_api_key: trimmed }))
  }

  const handleResetDatabentoKey = () => {
    databentoKeyMutation.mutate(buildSettingsPayload({ clear_databento_api_key: true }))
  }

  const handleSubmitSettings = (e: React.FormEvent) => {
    e.preventDefault()
    settingsMutation.mutate(
      buildSettingsPayload({
        databento_api_key: databentoApiKey.trim() || undefined,
      }),
    )
  }

  const inputClass = INPUT_CLASS

  return (
    <Modal
      title="Settings (BYOK)"
      subtitle="Manage brokerage accounts, market data keys, and risk-free rates. All secrets are stored locally in SQLite."
      onClose={onClose}
    >
      <form onSubmit={handleSubmitSettings} className="flex-1 overflow-y-auto p-6 space-y-6">
        {/* Broker Accounts Section */}
        <div className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="font-serif-editorial text-lg text-(--e-ink)">Broker Accounts</h3>
              <p className="text-sm text-(--e-muted) mt-0.5">
                Configure one or more brokerage profiles and select which account each strategy
                uses.
              </p>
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
                No broker accounts configured yet. Add a Tradier account to scan &amp; trade.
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
                        {acc.is_default && (
                          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) text-xs font-medium text-(--e-ink)">
                            Default
                          </span>
                        )}
                        {acc.quote_delay_min > 0 && (
                          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) font-mono-num text-xs text-(--e-muted)">
                            {acc.quote_delay_min}m delayed
                          </span>
                        )}
                      </div>
                      <div className="font-mono-num text-xs text-(--e-muted) mt-1">
                        ID: {acc.account_id}
                      </div>
                    </div>

                    <div className="flex items-center gap-1 shrink-0">
                      {!acc.is_default && (
                        <button
                          type="button"
                          onClick={() => setDefaultMutation.mutate(acc.id)}
                          disabled={setDefaultMutation.isPending}
                          className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                          title="Set as default account"
                        >
                          <Star className="w-4 h-4" />
                        </button>
                      )}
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
                              `Delete broker account "${acc.name}"? Strategies bound to it will fall back to the default account.`,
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
                    placeholder={
                      accForm.provider === 'alpaca'
                        ? 'e.g. Alpaca Paper #1'
                        : 'e.g. Tradier Paper #1'
                    }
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
                    <option value="tradier">Tradier</option>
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
                        quoteDelayMin: nextEnv === 'production' ? '0' : '15',
                      }))
                    }}
                    className={inputClass}
                  >
                    <option value="sandbox">Sandbox (Paper Trading)</option>
                    <option value="production">Production (Live)</option>
                  </select>
                </label>

                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">
                    {accForm.provider === 'alpaca' ? 'API Key ID' : 'Account ID'}
                  </span>
                  <input
                    type="text"
                    value={accForm.accountId}
                    onChange={(e) => setAccForm((f) => ({ ...f, accountId: e.target.value }))}
                    placeholder={
                      accForm.provider === 'alpaca'
                        ? 'e.g. PK... (Paper) or AK... (Live)'
                        : 'e.g. VA00000000'
                    }
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="block text-sm sm:col-span-2">
                  <span className="text-(--e-secondary) font-medium">Quote Delay (min)</span>
                  <input
                    type="number"
                    min={0}
                    max={60}
                    value={accForm.quoteDelayMin}
                    onChange={(e) => setAccForm((f) => ({ ...f, quoteDelayMin: e.target.value }))}
                    className={`${inputClass} font-mono-num`}
                  />
                  <span className="text-xs text-(--e-muted) mt-1 block">
                    Sandbox feeds are typically delayed 15 min (0 = real-time). Strategy market
                    windows and 0DTE Greeks automatically shift to effective quote time.
                  </span>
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
                      <span className="truncate">
                        {accForm.provider === 'alpaca'
                          ? 'API secret key configured'
                          : 'Access token configured'}
                      </span>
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
                    placeholder={
                      accForm.provider === 'alpaca'
                        ? 'Paste Alpaca Secret Key'
                        : 'Paste Tradier Bearer Token'
                    }
                    className={`${inputClass} mt-0 font-mono-num`}
                  />
                )}
              </div>

              <label className="flex items-center gap-2 text-sm text-(--e-secondary) cursor-pointer">
                <input
                  type="checkbox"
                  checked={accForm.isDefault}
                  onChange={(e) => setAccForm((f) => ({ ...f, isDefault: e.target.checked }))}
                  className="accent-(--e-ink)"
                />
                <span>Set as default account</span>
              </label>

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

        {/* Market Data (Databento) Section */}
        <div className="space-y-3">
          <div>
            <h3 className="font-serif-editorial text-lg text-(--e-ink)">Market Data (Databento)</h3>
            <p className="text-sm text-(--e-muted) mt-0.5">
              Used for downloading 1-minute OPRA option quotes &amp; running offline replay
              experiments.
            </p>
          </div>

          {settingsQuery.data?.databento_api_key_set ? (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm">
              <div className="flex items-center gap-2 min-w-0">
                <CheckCircle2 className="w-4 h-4 text-(--e-profit) shrink-0" />
                <span className="text-(--e-ink) font-medium truncate">API key configured</span>
                <span className="text-xs font-mono-num text-(--e-muted) shrink-0">SQLite</span>
              </div>
              <button
                type="button"
                onClick={handleResetDatabentoKey}
                disabled={databentoKeyMutation.isPending}
                className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/40 disabled:opacity-50 transition-colors shrink-0"
              >
                {databentoKeyMutation.isPending ? 'Resetting...' : 'Reset Key'}
              </button>
            </div>
          ) : settingsQuery.data?.databento_env_set && !overrideEnvKey ? (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm">
              <div className="flex items-center gap-2 min-w-0">
                <CheckCircle2 className="w-4 h-4 text-(--e-profit) shrink-0" />
                <span className="text-(--e-ink) font-medium truncate">
                  Configured via <code className="font-mono-num">DATABENTO_API_KEY</code>
                </span>
              </div>
              <button
                type="button"
                onClick={() => setOverrideEnvKey(true)}
                className="px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-medium text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors shrink-0"
              >
                Override
              </button>
            </div>
          ) : (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-sm">
                <span className="text-(--e-secondary) font-medium">Databento API Key</span>
                {overrideEnvKey && (
                  <button
                    type="button"
                    onClick={() => {
                      setOverrideEnvKey(false)
                      setDatabentoApiKey('')
                    }}
                    className="text-xs text-(--e-muted) hover:text-(--e-ink) transition-colors"
                  >
                    Use env var
                  </button>
                )}
              </div>
              <div className="flex items-center gap-2">
                <input
                  type="password"
                  value={databentoApiKey}
                  onChange={(e) => setDatabentoApiKey(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && databentoApiKey.trim()) {
                      e.preventDefault()
                      handleSetDatabentoKey()
                    }
                  }}
                  placeholder="Enter Databento API key (db-...)"
                  className="flex-1 min-w-0 rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-3 py-2 text-sm text-(--e-ink) font-mono-num placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)"
                />
                <button
                  type="button"
                  onClick={handleSetDatabentoKey}
                  disabled={!databentoApiKey.trim() || databentoKeyMutation.isPending}
                  className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) disabled:opacity-45 transition-colors shrink-0"
                >
                  {databentoKeyMutation.isPending ? 'Saving...' : 'Set Key'}
                </button>
              </div>
              <p className="text-xs text-(--e-muted)">
                Or set the{' '}
                <code className="font-mono-num text-(--e-secondary)">DATABENTO_API_KEY</code>{' '}
                environment variable before starting LazyOption.
              </p>
            </div>
          )}

          {databentoKeyMutation.isError && (
            <p className="text-sm text-(--e-loss)">
              {(databentoKeyMutation.error as Error).message}
            </p>
          )}
        </div>

        <hr className="border-(--e-hairline)" />

        {/* Risk-Free Rate Section */}
        <div className="space-y-4">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="font-serif-editorial text-lg text-(--e-ink)">
                Risk-Free Rate (Black-Scholes)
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
