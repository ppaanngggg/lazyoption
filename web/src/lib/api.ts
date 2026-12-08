export interface HealthResponse {
  status: string
  version: string
  tradier_configured: boolean
  mode: 'unconfigured' | 'live' | 'sandbox'
}

export interface YieldPoint {
  days: number
  rate: number
}

export interface YieldCurve {
  as_of: string
  source: string
  fetched_at: string
  points: YieldPoint[]
}

export interface SettingsResponse {
  tradier_env: 'sandbox' | 'production'
  tradier_account_id: string
  tradier_token_set: boolean
  scan_schedule_enabled: boolean
  scan_schedule_cron: string
  risk_free_rate_mode: 'auto' | 'manual'
  risk_free_rate_manual: number
  treasury_curve: YieldCurve | null
}

export interface UpdateSettingsPayload {
  tradier_env: 'sandbox' | 'production'
  tradier_account_id: string
  tradier_token?: string
  scan_schedule_enabled: boolean
  scan_schedule_cron: string
  risk_free_rate_mode: 'auto' | 'manual'
  risk_free_rate_manual: number
}

export type StrategyType =
  | 'csp'
  | 'cc'
  | 'bull_put_spread'
  | 'bear_call_spread'
  | 'iron_condor'

export type PricingMode = 'mid' | 'natural'
export type WingMode = 'width' | 'delta'

export interface Rule {
  id: number
  name: string
  strategy: StrategyType
  symbols: string[]
  min_dte: number
  max_dte: number
  min_delta: number
  max_delta: number
  min_annual_return: number
  pricing_mode: PricingMode
  min_open_interest: number
  max_spread_pct: number
  wing_mode: WingMode
  wing_width: number
  long_min_delta: number
  long_max_delta: number
  auto_cc_positions: boolean
  filter_by_bp: boolean
  enabled: boolean
  created_at: string
  updated_at: string
}

export type RulePayload = Omit<Rule, 'id' | 'created_at' | 'updated_at'>

export interface ScanRun {
  id: number
  trigger_type: string
  rule_id: number | null
  mode: string
  status: string
  signal_count: number
  error_msg: string
  started_at: string
  finished_at: string
}

export interface SignalLeg {
  leg_index: number
  action: 'sell' | 'buy'
  option_type: 'put' | 'call'
  contract_symbol: string
  strike: number
  expiration: string
  quantity: number
  bid: number
  ask: number
  mid: number
  delta: number
  theta: number
  iv: number
  open_interest: number
  volume: number
  spread_pct: number
}

export interface Signal {
  id: number
  run_id: number
  rule_id: number
  symbol: string
  underlying_price: number
  strategy: StrategyType
  expiration: string
  dte: number
  pricing_mode: PricingMode
  net_credit: number
  max_profit: number
  max_loss: number
  collateral: number
  annual_return: number
  breakevens: number[]
  net_delta: number
  net_theta: number
  sufficient_bp: boolean
  legs: SignalLeg[]
  created_at: string
}

export interface SignalsResponse {
  run: ScanRun | null
  signals: Signal[]
}

export interface SignalPayoffResponse {
  signal_id: number
  symbol: string
  strategy: string
  underlying_price: number
  max_profit: number
  max_loss: number
  breakevens: number[]
  series: PayoffPoint[]
}

export interface GetSignalsParams {
  run_id?: string | number
  strategy?: StrategyType | ''
  symbol?: string
  only_affordable?: boolean
}

export interface PayoffPoint {
  price: number
  pnl: number
}

export interface SectorExposure {
  sector: string
  allocation: number
}

export interface DashboardSummary {
  mode: 'unconfigured' | 'sandbox' | 'production'
  configured: boolean
  equity: number | null
  cash_available: number | null
  open_positions: number | null
  net_delta: number | null
  daily_theta: number | null
  payoff_title: string
  payoff_breakeven: number | null
  payoff_series: PayoffPoint[]
  sector_exposure: SectorExposure[]
  error?: string
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  })
  if (!res.ok) {
    const text = await res.text()
    let message = text
    try {
      const parsed = JSON.parse(text) as { error?: string; message?: string }
      if (parsed.error) message = parsed.error
      else if (parsed.message) message = parsed.message
    } catch {
      // keep raw text
    }
    throw new Error(message || `Request failed with status ${res.status}`)
  }
  if (res.status === 204) {
    return undefined as T
  }
  return res.json() as Promise<T>
}

export const api = {
  getHealth: () => request<HealthResponse>('/api/health'),
  getDashboardSummary: () => request<DashboardSummary>('/api/dashboard/summary'),
  getSettings: () => request<SettingsResponse>('/api/settings'),
  updateSettings: (payload: UpdateSettingsPayload) =>
    request<SettingsResponse>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  syncTreasuryRates: () =>
    request<YieldCurve>('/api/settings/rates/sync', {
      method: 'POST',
    }),

  // Rules
  getRules: () => request<Rule[]>('/api/rules'),
  createRule: (payload: RulePayload) =>
    request<Rule>('/api/rules', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateRule: (id: number, payload: RulePayload) =>
    request<Rule>(`/api/rules/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteRule: (id: number) =>
    request<void>(`/api/rules/${id}`, {
      method: 'DELETE',
    }),

  // Scans & Signals
  runScan: (ruleId?: number | null) =>
    request<ScanRun>('/api/scans/run', {
      method: 'POST',
      body: JSON.stringify(ruleId != null ? { rule_id: ruleId } : {}),
    }),
  getScanRuns: () => request<ScanRun[]>('/api/scans/runs'),
  getSignals: (params: GetSignalsParams = {}) => {
    const query = new URLSearchParams()
    query.set('run_id', String(params.run_id ?? 'latest'))
    query.set('strategy', params.strategy ?? '')
    query.set('symbol', params.symbol ?? '')
    query.set('only_affordable', String(Boolean(params.only_affordable)))
    return request<SignalsResponse>(`/api/signals?${query.toString()}`)
  },
  getSignalPayoff: (id: number) => request<SignalPayoffResponse>(`/api/signals/${id}/payoff`),
}
