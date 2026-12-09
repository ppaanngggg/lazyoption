import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Pencil, Plus, RefreshCw, Star, Trash2 } from 'lucide-react'
import {
  api,
  type BrokerAccount,
  type BrokerAccountPayload,
  type UpdateSettingsPayload,
} from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { INPUT_CLASS, Modal } from '../ui/Modal'

interface SettingsModalProps {
  onClose: () => void
}

interface AccountFormState {
  name: string
  provider: string
  env: 'sandbox' | 'production'
  accountId: string
  token: string
  isDefault: boolean
}

function emptyAccountForm(makeDefault: boolean): AccountFormState {
  return {
    name: '',
    provider: 'tradier',
    env: 'sandbox',
    accountId: '',
    token: '',
    isDefault: makeDefault,
  }
}

export function SettingsModal({ onClose }: SettingsModalProps) {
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
  const [accError, setAccError] = useState<string | null>(null)

  // Global settings state (Databento, Risk-Free Rate, Schedule)
  const [databentoApiKey, setDatabentoApiKey] = useState('')
  const [scanScheduleEnabled, setScanScheduleEnabled] = useState(false)
  const [scanScheduleCron, setScanScheduleCron] = useState('0 10 * * 1-5')
  const [riskFreeRateMode, setRiskFreeRateMode] = useState<'auto' | 'manual'>('auto')
  const [riskFreeRatePct, setRiskFreeRatePct] = useState('4.50')
  const [savedNotice, setSavedNotice] = useState(false)

  useEffect(() => {
    if (!settingsQuery.data) return
    setScanScheduleEnabled(Boolean(settingsQuery.data.scan_schedule_enabled))
    setScanScheduleCron(settingsQuery.data.scan_schedule_cron || '0 10 * * 1-5')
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
      setSavedNotice(true)
      setTimeout(() => setSavedNotice(false), 3000)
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
      isDefault: acc.is_default,
    })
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
    if (formMode === 'create' && !accForm.token.trim()) {
      setAccError('Access Token is required when adding a new account.')
      return
    }
    saveAccountMutation.mutate({
      name: accForm.name.trim(),
      provider: accForm.provider,
      env: accForm.env,
      account_id: accForm.accountId.trim(),
      token: accForm.token.trim() || undefined,
      is_default: accForm.isDefault,
    })
  }

  const handleSubmitSettings = (e: React.FormEvent) => {
    e.preventDefault()
    const parsedPct = parseFloat(riskFreeRatePct)
    const manualDecimal = Number.isFinite(parsedPct)
      ? Math.max(0, Math.min(50, parsedPct)) / 100
      : 0.045
    settingsMutation.mutate({
      scan_schedule_enabled: scanScheduleEnabled,
      scan_schedule_cron: scanScheduleCron.trim() || '0 10 * * 1-5',
      risk_free_rate_mode: riskFreeRateMode,
      risk_free_rate_manual: manualDecimal,
      databento_api_key: databentoApiKey.trim() || undefined,
    })
  }

  const inputClass = INPUT_CLASS

  return (
    <Modal
      title="Settings (BYOK)"
      subtitle="Manage brokerage accounts, market data keys, risk-free rates, and scan schedules. All secrets are stored locally in SQLite."
      onClose={onClose}
    >
      <form onSubmit={handleSubmitSettings} className="flex-1 overflow-y-auto p-6 space-y-6">
          {/* Broker Accounts Section */}
          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div>
                <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                  Broker Accounts
                </h3>
                <p className="text-xs text-[var(--e-muted)] mt-0.5">
                  Configure one or more brokerage profiles and select which account each strategy
                  uses.
                </p>
              </div>
              {formMode === 'closed' && (
                <button
                  type="button"
                  onClick={openAddAccount}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] transition-colors shrink-0"
                >
                  <Plus className="w-3.5 h-3.5" />
                  Add Account
                </button>
              )}
            </div>

            {/* Accounts List */}
            {accountsQuery.isLoading ? (
              <p className="text-xs text-[var(--e-muted)]">Loading broker accounts...</p>
            ) : accounts.length === 0 && formMode === 'closed' ? (
              <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] px-4 py-4 text-xs text-[var(--e-muted)] flex items-center justify-between gap-3">
                <span>No broker accounts configured yet. Add a Tradier account to scan &amp; trade.</span>
                <button
                  type="button"
                  onClick={openAddAccount}
                  className="px-3 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 shrink-0"
                >
                  Configure
                </button>
              </div>
            ) : (
              accounts.length > 0 && (
                <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] divide-y divide-[var(--e-hairline)]">
                  {accounts.map((acc) => (
                    <div
                      key={acc.id}
                      className="px-3.5 py-2.5 flex items-center justify-between gap-3 text-xs"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="font-medium text-[var(--e-ink)] truncate">
                            {acc.name}
                          </span>
                          <span
                            className={`inline-flex px-1.5 py-0.5 rounded-[var(--r-sm)] border font-mono-num text-[10px] uppercase ${
                              acc.env === 'production'
                                ? 'border-[var(--e-loss)]/35 bg-[var(--e-loss-fill)] text-[var(--e-loss)]'
                                : 'border-[var(--e-profit)]/35 bg-[var(--e-profit-fill)] text-[var(--e-profit)]'
                            }`}
                          >
                            {acc.provider} · {acc.env === 'production' ? 'Live' : 'Sandbox'}
                          </span>
                          {acc.is_default && (
                            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-[var(--r-sm)] border border-[var(--e-hairline-strong)] bg-[var(--e-surface)] text-[10px] font-medium text-[var(--e-ink)]">
                              Default
                            </span>
                          )}
                        </div>
                        <div className="font-mono-num text-[11px] text-[var(--e-muted)] mt-0.5">
                          ID: {acc.account_id}
                        </div>
                      </div>

                      <div className="flex items-center gap-1 shrink-0">
                        {!acc.is_default && (
                          <button
                            type="button"
                            onClick={() => setDefaultMutation.mutate(acc.id)}
                            disabled={setDefaultMutation.isPending}
                            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
                            title="Set as default account"
                          >
                            <Star className="w-3.5 h-3.5" />
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => openEditAccount(acc)}
                          className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
                          title="Edit account"
                        >
                          <Pencil className="w-3.5 h-3.5" />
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
                          className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-loss)] hover:bg-[var(--e-loss-fill)] transition-colors"
                          title="Delete account"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </div>
                  ))}
                </div>
              )
            )}

            {/* Inline Add / Edit Broker Account Form */}
            {formMode !== 'closed' && (
              <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline-strong)] bg-[var(--e-canvas)] p-4 space-y-3">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-[var(--e-ink)]">
                    {formMode === 'edit' ? `Edit "${editingAccount?.name}"` : 'New Broker Account'}
                  </span>
                  <button
                    type="button"
                    onClick={() => {
                      setFormMode('closed')
                      setEditingAccount(null)
                      setAccError(null)
                    }}
                    className="text-xs text-[var(--e-muted)] hover:text-[var(--e-ink)]"
                  >
                    Cancel
                  </button>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">Display Name</span>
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

                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">Provider</span>
                    <select
                      value={accForm.provider}
                      onChange={(e) => setAccForm((f) => ({ ...f, provider: e.target.value }))}
                      className={inputClass}
                    >
                      <option value="tradier">Tradier</option>
                      <option value="alpaca">Alpaca</option>
                    </select>
                  </label>

                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">Environment</span>
                    <select
                      value={accForm.env}
                      onChange={(e) =>
                        setAccForm((f) => ({
                          ...f,
                          env: e.target.value as 'sandbox' | 'production',
                        }))
                      }
                      className={inputClass}
                    >
                      <option value="sandbox">Sandbox (Paper Trading)</option>
                      <option value="production">Production (Live)</option>
                    </select>
                  </label>

                  <label className="block text-xs">
                    <span className="text-[var(--e-secondary)] font-medium">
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
                </div>

                <label className="block text-xs">
                  <span className="text-[var(--e-secondary)] font-medium">
                    {accForm.provider === 'alpaca' ? 'API Secret Key' : 'Access Token'}{' '}
                    {formMode === 'edit' && editingAccount?.token_set && (
                      <span className="text-[var(--e-profit)] ml-1">(Saved)</span>
                    )}
                  </span>
                  <input
                    type="password"
                    value={accForm.token}
                    onChange={(e) => setAccForm((f) => ({ ...f, token: e.target.value }))}
                    placeholder={
                      formMode === 'edit' && editingAccount?.token_set
                        ? '•••••••• (leave blank to keep existing key)'
                        : accForm.provider === 'alpaca'
                          ? 'Paste Alpaca Secret Key'
                          : 'Paste Tradier Bearer Token'
                    }
                    className={`${inputClass} font-mono-num`}
                  />
                </label>

                <label className="flex items-center gap-2 text-xs text-[var(--e-secondary)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={accForm.isDefault}
                    onChange={(e) => setAccForm((f) => ({ ...f, isDefault: e.target.checked }))}
                    className="accent-[var(--e-ink)]"
                  />
                  <span>Set as default account</span>
                </label>

                {accError && <p className="text-xs text-[var(--e-loss)]">{accError}</p>}

                <div className="flex justify-end gap-2 pt-1">
                  <button
                    type="button"
                    onClick={handleSaveAccount}
                    disabled={saveAccountMutation.isPending}
                    className="px-3.5 py-1.5 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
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

          <hr className="border-[var(--e-hairline)]" />

          {/* Market Data (Databento) Section */}
          <div className="space-y-3">
            <div>
              <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                Market Data (Databento)
              </h3>
              <p className="text-xs text-[var(--e-muted)] mt-0.5">
                Used for downloading 1-minute OPRA option quotes &amp; running offline replay
                experiments.
              </p>
            </div>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                Databento API Key{' '}
                {settingsQuery.data?.databento_api_key_set && (
                  <span className="text-[var(--e-profit)] ml-1">(Saved)</span>
                )}
              </span>
              <input
                type="password"
                value={databentoApiKey}
                onChange={(e) => setDatabentoApiKey(e.target.value)}
                placeholder={
                  settingsQuery.data?.databento_api_key_set
                    ? '•••••••• (enter new key to replace)'
                    : 'db-... (or set DATABENTO_API_KEY env var)'
                }
                className={`${inputClass} font-mono-num`}
              />
            </label>
          </div>

          <hr className="border-[var(--e-hairline)]" />

          {/* Risk-Free Rate Section */}
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-2">
              <div>
                <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                  Risk-Free Rate (Black-Scholes)
                </h3>
                <p className="text-xs text-[var(--e-muted)] mt-0.5">
                  Used by the local Black-Scholes IV &amp; Greeks calculator.
                </p>
              </div>
              {riskFreeRateMode === 'auto' && (
                <button
                  type="button"
                  onClick={() => syncRatesMutation.mutate()}
                  disabled={syncRatesMutation.isPending}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] disabled:opacity-50 transition-colors"
                >
                  <RefreshCw
                    className={`w-3 h-3 ${syncRatesMutation.isPending ? 'animate-spin' : ''}`}
                  />
                  {syncRatesMutation.isPending ? 'Syncing...' : 'Sync Now'}
                </button>
              )}
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">Rate Source</span>
                <select
                  value={riskFreeRateMode}
                  onChange={(e) => setRiskFreeRateMode(e.target.value as 'auto' | 'manual')}
                  className={inputClass}
                >
                  <option value="auto">Auto — US Treasury Curve (DTE Interpolated)</option>
                  <option value="manual">Manual Override</option>
                </select>
              </label>

              <label className="block text-xs">
                <span className="text-[var(--e-secondary)] font-medium">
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
              <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] px-3 py-2.5 text-xs space-y-1.5">
                {settingsQuery.data?.treasury_curve ? (
                  <>
                    <div className="flex items-center justify-between text-[var(--e-secondary)]">
                      <span>Cached US Treasury Par Yield Curve</span>
                      <span className="font-mono-num text-[var(--e-muted)]">
                        As of {settingsQuery.data.treasury_curve.as_of}
                      </span>
                    </div>
                    <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono-num text-[var(--e-ink)]">
                      {settingsQuery.data.treasury_curve.points
                        .filter((p) => [30, 90, 180, 365].includes(p.days))
                        .map((p) => (
                          <span key={p.days}>
                            <span className="text-[var(--e-muted)]">
                              {p.days === 365 ? '1Y' : `${Math.round(p.days / 30)}M`}:
                            </span>{' '}
                            {(p.rate * 100).toFixed(2)}%
                          </span>
                        ))}
                    </div>
                  </>
                ) : (
                  <p className="text-[var(--e-muted)]">
                    No cached Treasury curve yet. It will auto-sync on the next scan or click Sync
                    Now.
                  </p>
                )}
                {syncRatesMutation.isError && (
                  <p className="text-[var(--e-loss)]">
                    {(syncRatesMutation.error as Error).message}
                  </p>
                )}
              </div>
            )}
          </div>

          <hr className="border-[var(--e-hairline)]" />

          {/* Scheduled Scan Section */}
          <div className="space-y-4">
            <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
              Scheduled Scan (US Eastern)
            </h3>

            <label className="flex items-start gap-3 cursor-pointer">
              <input
                type="checkbox"
                checked={scanScheduleEnabled}
                onChange={(e) => setScanScheduleEnabled(e.target.checked)}
                className="mt-0.5 accent-[var(--e-ink)]"
              />
              <div>
                <span className="text-xs font-medium text-[var(--e-ink)]">
                  Enable Automated Signal Scans
                </span>
                <p className="text-xs text-[var(--e-muted)] mt-0.5">
                  Automatically run all enabled strategies on schedule in America/New_York timezone.
                </p>
              </div>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                Cron Expression (US Eastern)
              </span>
              <input
                type="text"
                value={scanScheduleCron}
                onChange={(e) => setScanScheduleCron(e.target.value)}
                placeholder="0 10 * * 1-5"
                className={`${inputClass} font-mono-num`}
              />
              <span className="text-xs text-[var(--e-muted)] mt-1 block">
                Default:{' '}
                <code className="font-mono-num text-[var(--e-secondary)]">0 10 * * 1-5</code>{' '}
                (10:00 AM ET, Monday–Friday)
              </span>
            </label>
          </div>

          <div className="flex items-center justify-between pt-2 border-t border-[var(--e-hairline)]">
            <div className="text-xs">
              {savedNotice && (
                <span className="inline-flex items-center gap-1.5 text-[var(--e-profit)]">
                  <CheckCircle2 className="w-4 h-4" />
                  Settings saved
                </span>
              )}
              {settingsMutation.isError && (
                <span className="text-[var(--e-loss)]">
                  {(settingsMutation.error as Error).message}
                </span>
              )}
            </div>

            <button
              type="submit"
              disabled={settingsMutation.isPending}
              className="px-4 py-2 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
            >
              {settingsMutation.isPending ? 'Saving...' : 'Save Settings'}
            </button>
          </div>
        </form>
    </Modal>
  )
}
