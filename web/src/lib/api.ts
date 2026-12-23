export const AUTH_UNAUTHORIZED_EVENT = 'lazyoption:unauthorized'

export interface AuthStatusResponse {
  auth_required: boolean
  authenticated: boolean
}

export interface BrokerAccountSummary {
  id: number
  name: string
  provider: string
  env: 'sandbox' | 'production'
}

export interface SchedulerRuntimeStatus {
  running: boolean
  active_strategy_workers: number
  active_position_workers: number
}

export interface HealthResponse {
  status: string
  version: string
  broker_configured: boolean
  mode: 'unconfigured' | 'live' | 'sandbox'
  broker_accounts_count?: number
  databento_configured?: boolean
  server_time_utc?: string
  market_time_et?: string
  market_session?: 'open' | 'pre_market' | 'after_hours' | 'closed' | string
  is_trading_day?: boolean
  is_early_close?: boolean
  session_open_et?: string
  session_close_et?: string
  market_data_account_id?: number
  market_data_account_name?: string
  scheduler?: SchedulerRuntimeStatus
}

export interface PortfolioRiskSpec {
  max_open_positions?: number
  max_trades_per_day?: number
}

export interface BrokerAccount {
  id: number
  name: string
  provider: string
  env: 'sandbox' | 'production'
  account_id: string
  token_set: boolean
  risk_policy?: PortfolioRiskSpec
  created_at: string
  updated_at: string
}

export interface BrokerAccountPayload {
  name: string
  provider?: string
  env: 'sandbox' | 'production'
  account_id: string
  token?: string
  risk_policy?: PortfolioRiskSpec
}

export interface BrokerBalance {
  total_equity: number
  total_cash: number
  option_buying_power: number
  market_value: number
  unrealized_pl: number
}

export interface BrokerPosition {
  symbol: string
  side?: 'long' | 'short' | string
  quantity: number
  cost_basis: number
  avg_entry_price?: number
  current_price?: number
  market_value?: number
  unrealized_pl?: number
  unrealized_pl_pct?: number
  date_acquired: string
}

export interface BrokerOrderLeg {
  id?: string
  symbol: string
  side: string
  position_intent?: string
  quantity: number
  exec_quantity: number
  avg_fill_price?: number
  status?: string
}

export interface BrokerAccountOrder {
  id: string
  class: string
  symbol: string
  option_symbol: string
  side: string
  quantity: number
  type: string
  duration: string
  price: number
  avg_fill_price: number
  net_fill_credit?: number | null
  exec_quantity: number
  status: string
  tag: string
  replaced_by: string
  reason: string
  create_date: string
  transaction_date: string
  filled_at?: string
  legs?: BrokerOrderLeg[]
  local_order_id?: number
  local_strategy_name?: string
  local_trade_group_id?: number
}

export interface CancelBrokerOrderResponse {
  status: string
  broker_order_id: string
}

export interface AccountEquitySnapshot {
  id: number
  broker_account_id: number
  trading_date: string
  ts: string
  total_equity: number
  total_cash: number
  option_bp: number
  unrealized_pl: number
  realized_pl: number
}

export interface AccountEquitySnapshotsResponse {
  snapshots: AccountEquitySnapshot[]
  count: number
}

export interface AccountPortfolio {
  broker_account_id: number
  name: string
  provider: string
  env: 'sandbox' | 'production'
  account_id: string
  balance: BrokerBalance
  positions: BrokerPosition[]
  fetched_at: string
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

export interface MarketDataSource {
  provider: string
  label: string
  description: string
  configured: boolean
  key_set: boolean
  env_set: boolean
  env_var: string
}

export interface MarketDataSettings {
  sources: MarketDataSource[]
}

export interface MarketDataSourceUpdate {
  provider: string
  api_key?: string
  clear_key?: boolean
}

export interface MarketDataSettingsUpdate {
  sources?: MarketDataSourceUpdate[]
}

export interface EventCalendarStatus {
  event_type: string
  name: string
  source: string
  coverage_start: string
  coverage_end: string
  fetched_at: string
  event_count: number
}

export interface SettingsResponse {
  risk_free_rate_mode: 'auto' | 'manual'
  risk_free_rate_manual: number
  treasury_curve: YieldCurve | null
  event_calendar?: EventCalendarStatus | null
  market_data: MarketDataSettings
  market_data_account_id: number | null
}

export interface UpdateSettingsPayload {
  risk_free_rate_mode: 'auto' | 'manual'
  risk_free_rate_manual: number
  market_data?: MarketDataSettingsUpdate
  market_data_account_id?: number | null
  clear_market_data_account_id?: boolean
}

export type StrategyType =
  | 'csp'
  | 'cc'
  | 'long_call'
  | 'long_put'
  | 'bull_put_spread'
  | 'bear_call_spread'
  | 'iron_condor'
  | 'iron_butterfly'
  | 'bull_call_spread'
  | 'bear_put_spread'
  | 'strangle'
  | 'straddle'
  | 'long_strangle'
  | 'long_straddle'
  | 'ratio_spread'
  | 'ratio_backspread'
  | 'calendar_spread'
  | 'custom'
  | string

export type ValuationMode = 'mid' | 'natural'
export type RankBy = 'risk_adjusted' | 'target_fit' | 'pop' | 'annual_return'
export type OrderType = 'limit' | 'market'
export type OrderDuration = 'day' | 'gtc'
export type ScheduleMode = 'interval' | 'fixed_times'

export interface TimeWindow {
  start: string
  end: string
}

export interface ScheduleSpec {
  mode: ScheduleMode
  fixed_times?: string[]
  interval_min?: number
  entry_window?: TimeWindow | null
  weekdays?: number[]
  blackout_events?: string[]
}

export type FilterType = 'orb' | 'trend' | 'gap' | 'vol_regime' | 'intraday_momentum'

export interface FilterSpec {
  type: FilterType
  window_min?: number
  mode?: 'breakout_up' | 'breakout_down' | 'inside_range' | string
  indicator?: 'vwap' | string
  relation?: 'above' | 'below' | string
  metric?:
    | 'atm_iv'
    | 'expected_move_pct'
    | 'session_move_pct'
    | 'rolling_return_pct'
    | 'range_to_em'
    | string
  min?: number
  max?: number
  has_min?: boolean
  has_max?: boolean
  min_distance?: number
  max_distance?: number
  has_min_distance?: boolean
  has_max_distance?: boolean
}

export interface DTERange {
  min: number
  max: number
}

export type LegSelectorMode = 'delta' | 'atm' | 'offset_from' | 'delta_from'

export interface LegSelector {
  mode: LegSelectorMode
  min_delta?: number
  max_delta?: number
  anchor_leg_id?: string
  strike_offset?: number
  max_tolerance?: number
}

export interface LegLiquidity {
  max_spread_pct?: number
  max_spread_abs?: number
  min_volume?: number
}

export interface LegSpec {
  id: string
  side: 'sell' | 'buy'
  right: 'put' | 'call'
  qty_ratio?: number
  dte: DTERange
  selector: LegSelector
  liquidity?: LegLiquidity
}

export interface CandidatePolicy {
  min_net_credit?: number
  max_net_debit?: number
  min_credit_to_width?: number
  min_annual_return?: number
  min_pop?: number
  above_cost_basis?: boolean
  rank_by?: RankBy
}

export interface SizingSpec {
  mode: 'fixed' | 'risk_pct'
  quantity?: number
  risk_pct?: number
  min_qty?: number
  max_qty?: number
}

export interface EntrySpec {
  order_type: OrderType
  valuation_mode: ValuationMode
  price_concession?: number
  cancel_after_min?: number
  fallback_to_market?: boolean
}

export type ExitTriggerType =
  | 'profit_pct'
  | 'loss_pct'
  | 'trailing_stop'
  | 'breakeven'
  | 'underlying_breach'
  | 'short_delta_gte'
  | 'time_before_close'
  | 'dte_lte'

export interface ExitTrigger {
  type: ExitTriggerType
  value: number
  arm_at?: number
  buffer?: number
  only_within_min_of_close?: number
}

export interface ExitRuleSpec {
  name?: string
  trigger: ExitTrigger
  order_type: OrderType
}

export interface StrategySpec {
  symbols: string[]
  schedule: ScheduleSpec
  filters?: FilterSpec[]
  legs: LegSpec[]
  constraints: CandidatePolicy
  sizing: SizingSpec
  entry: EntrySpec
  exits?: ExitRuleSpec[]
  max_open_positions?: number
}

export interface StrategyPreset {
  name: string
  label: string
  description: string
  default_spec: StrategySpec
}

export interface Strategy {
  id: number
  name: string
  structure: StrategyType
  spec: StrategySpec
  created_at: string
  updated_at: string
}

export type StrategyPayload = {
  name: string
  structure?: StrategyType
  spec: StrategySpec
}

export type AccountStrategyMode = 'signal_only' | 'auto'

export interface AccountStrategy {
  broker_account_id: number
  broker_account_name?: string
  broker_account_env?: 'sandbox' | 'production' | string
  strategy_id: number
  strategy_name?: string
  strategy_structure?: StrategyType
  mode: AccountStrategyMode
  enabled: boolean
  position: number
  created_at: string
  updated_at: string
}

export interface UpsertAccountStrategyPayload {
  mode?: AccountStrategyMode
  enabled?: boolean
  position?: number
}

export interface DeployExperimentPayload {
  broker_account_id: number
  mode?: AccountStrategyMode
  enabled?: boolean
  apply_risk_policy?: boolean
}

export interface DeployExperimentResult {
  broker_account_id: number
  account_strategies: AccountStrategy[]
  created_strategies: Strategy[]
  risk_policy_applied: boolean
}

export interface ScanRun {
  id: number
  trigger_type: string
  strategy_id: number | null
  strategy_name?: string
  mode: string
  status: string
  signal_count: number
  order_count: number
  error_msg: string
  diagnostics_json?: string
  started_at: string
  finished_at: string | null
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
  strategy_id: number | null
  strategy_name?: string
  symbol: string
  underlying_price: number
  structure: StrategyType
  expiration: string
  dte: number
  valuation_mode: ValuationMode
  net_credit: number
  max_profit: number
  max_loss: number
  collateral: number
  annual_return: number
  pop: number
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
  structure: string
  underlying_price: number
  max_profit: number
  max_loss: number
  breakevens: number[]
  series: PayoffPoint[]
}

export interface GetSignalsParams {
  run_id?: string | number
  broker_account_id?: number | null
  strategy_id?: number | null
  structure?: StrategyType | ''
  symbol?: string
  only_affordable?: boolean
  limit?: number
}

export interface PayoffPoint {
  price: number
  pnl: number
}

export interface TradeOrder {
  id: number
  strategy_id: number | null
  strategy_name: string
  broker_account_id: number | null
  broker_account_name: string
  signal_id: number | null
  run_id: number | null
  broker_order_id: string
  client_tag?: string
  mode: string
  symbol: string
  structure: StrategyType
  expiration: string
  legs: SignalLeg[]
  contract_key: string
  quantity: number
  filled_quantity?: number
  order_type: string
  duration: string
  limit_price: number
  initial_limit_price?: number
  avg_fill_price: number
  collateral: number
  max_profit: number
  max_loss: number
  status: string
  trigger_source: string
  order_intent?: string
  trade_group_id?: number | null
  error_msg: string
  chase_count?: number
  filled_at?: string | null
  created_at: string
  updated_at: string
}

export interface TradeGroup {
  id: number
  broker_account_id: number | null
  broker_account_name: string
  strategy_id: number | null
  strategy_name: string
  open_order_id: number | null
  symbol: string
  structure: StrategyType
  expiration: string
  legs: SignalLeg[]
  contract_key: string
  open_quantity: number
  remaining_quantity: number
  entry_credit: number
  collateral: number
  realized_pl: number
  peak_profit_frac?: number
  status: 'open' | 'closed' | 'expired' | 'assigned' | string
  source: 'order' | 'claimed' | string
  close_reason: string
  notes: string
  strategy_spec_json?: string
  exit_snapshot_json?: string
  opened_at: string
  closed_at: string | null
  updated_at: string
}

export interface ReconciliationGroupRef {
  trade_group_id: number
  strategy_name: string
  structure: StrategyType
  remaining_quantity: number
  signed_leg_qty: number
}

export interface ReconciliationItem {
  contract_symbol: string
  local_qty: number
  broker_qty: number
  delta: number
  status: 'matched' | 'local_excess' | 'broker_excess' | 'mismatch'
  trade_groups: ReconciliationGroupRef[]
}

export interface AccountReconciliation {
  broker_account_id: number
  synced: boolean
  drift_count: number
  matched_count: number
  items: ReconciliationItem[]
  fetched_at: string
}

export interface AccountReconciliationSummaryItem {
  broker_account_id: number
  broker_account_name: string
  drift_count: number
  checked_at: string
}

export interface ReconciliationSummary {
  total_drift_count: number
  accounts: AccountReconciliationSummaryItem[]
}

export interface CloseTradeGroupPayload {
  quantity: number
  order_type: OrderType
  limit_price: number
  duration: OrderDuration
}

export interface MarkTradeGroupPayload {
  status: 'closed' | 'expired' | 'assigned'
  quantity?: number
  close_price?: number
  notes?: string
}

export interface ClaimPositionPayload {
  strategy_id?: number | null
  symbol: string
  structure: StrategyType
  expiration: string
  legs: SignalLeg[]
  quantity: number
  entry_credit: number
  collateral?: number
  notes?: string
}

export interface StrategyPerformance {
  strategy_id: number
  strategy_name: string
  structure: StrategyType
  total_orders: number
  filled_orders: number
  open_orders: number
  rejected_orders: number
  canceled_orders: number
  credit_collected: number
  collateral_deployed: number
  estimated_roc: number
}

export interface MarketDataStatus {
  exists: boolean
  root_dir: string
  symbols: string[]
  min_date: string
  max_date: string
  underlying_files: number
  option_quote_files: number
  total_bytes?: number
}

export interface DateRange {
  from_date: string
  to_date: string
  days: number
}

export interface DTEBucket {
  key: string
  label: string
  min_dte: number
  max_dte: number
  days: number
  exp_files: number
}

export interface MonthInventory {
  month: string
  min_date: string
  max_date: string
  total_days: number
  complete_days: number
  zero_dte_days: number
  underlying_files: number
  option_exp_files: number
  min_dte?: number
  max_dte?: number
  dte_buckets: DTEBucket[]
  bytes: number
}

export interface SymbolInventory {
  symbol: string
  total_bytes: number
  total_days: number
  complete_days: number
  zero_dte_days: number
  underlying_files: number
  option_exp_files: number
  min_dte?: number
  max_dte?: number
  dte_buckets: DTEBucket[]
  coverage_ranges: DateRange[]
  months: MonthInventory[]
}

export interface IndexCloseInventory {
  series: string
  label: string
  applies_to: string[]
  synced: boolean
  min_date?: string
  max_date?: string
  trading_days: number
  bytes: number
  sources?: string[]
  updated_at?: string
  covered_days: number
  missing_days: number
  missing_dates?: string[]
}

export interface SyncIndexClosesPayload {
  series?: string
  from_date?: string
  to_date?: string
}

export interface SyncIndexClosesResponse {
  series: string
  fetched_rows: number
  total_days: number
  min_date?: string
  max_date?: string
  bytes_written: number
  sources: string[]
  inventory: IndexCloseInventory
}

export interface MarketDataInventory {
  root_dir: string
  total_bytes: number
  total_symbols: number
  total_complete_days: number
  total_option_files: number
  symbols: SymbolInventory[]
  index_closes?: IndexCloseInventory[]
}

export interface MarketDataJob {
  id: number
  source: string
  experiment_id?: number | null
  status: 'queued' | 'running' | 'completed' | 'canceled' | 'failed'
  symbols: string[]
  from_date: string
  to_date: string
  min_dte: number
  max_dte: number
  force: boolean
  concurrency: number
  total_units: number
  completed_units: number
  skipped_units: number
  failed_units: number
  bytes_written: number
  cost_usd: number
  current_item: string
  error_msg: string
  created_at: string
  started_at: string | null
  finished_at: string | null
}

export interface CreateMarketDataJobPayload {
  provider?: string
  api_key?: string
  symbols: string[]
  from_date: string
  to_date: string
  min_dte?: number
  max_dte?: number
  force?: boolean
  concurrency?: number
}

export interface DeleteMarketDataPayload {
  symbol?: string
  from_date?: string
  to_date?: string
}

export interface DeleteMarketDataResult {
  files_deleted: number
  bytes_freed: number
}

export interface DownloadMarketDataPayload {
  provider?: string
  api_key?: string
  symbols: string[]
  from_date: string
  to_date: string
  force?: boolean
}

export interface DownloadMarketDataResponse {
  summary: {
    DownloadedFiles: number
    SkippedFiles: number
    RowsWritten: number
  }
  status: MarketDataStatus
}

export interface EquityPoint {
  timestamp: string
  total_equity: number
  total_cash: number
  option_bp: number
  unrealized_pl: number
  realized_pl: number
}

export interface PositionRecord {
  symbol: string
  quantity: number
  cost_basis: number
  date_acquired: string
}

export interface Experiment {
  id: number
  name: string
  tags: string[]
  status: 'queued' | 'running' | 'completed' | 'failed'
  error_msg: string
  from_date: string
  to_date: string
  initial_cash: number
  commission: number
  slippage: number
  risk_free_rate: number
  risk_policy?: PortfolioRiskSpec
  strategies_snapshot: Strategy[]
  elapsed_ms: number
  scan_runs: number
  total_signals: number
  orders_placed: number
  orders_filled: number
  orders_expired: number
  assignments: number
  expirations: number
  initial_equity: number
  final_equity: number
  total_return_pct: number
  annualized_return_pct: number
  max_drawdown_pct: number
  realized_pl: number
  unrealized_pl: number
  total_commissions: number
  sizing_mode?: string
  peak_collateral?: number
  max_drawdown_usd?: number
  required_capital?: number
  romc_pct?: number
  ann_romc_pct?: number
  rorc_pct?: number
  max_dd_margin_pct?: number
  romad?: number
  closed_trades?: number
  wins?: number
  losses?: number
  win_rate?: number
  profit_factor?: number | null
  profit_factor_infinite?: boolean
  expectancy?: number
  avg_ror_pct?: number
  sharpe_ratio?: number
  sortino_ratio?: number
  calmar_ratio?: number
  longest_drawdown_days?: number
  worst_day_pl?: number
  cvar_95?: number
  equity_curve: EquityPoint[]
  final_positions: PositionRecord[]
  performance: StrategyPerformance[]
  progress_pct?: number
  completed_days?: number
  total_days?: number
  current_date?: string
  data_path: string
  created_at: string
  finished_at: string | null
}

export interface CreateExperimentPayload {
  name?: string
  tags?: string[]
  from_date: string
  to_date: string
  initial_cash?: number
  commission?: number
  slippage?: number
  risk_free_rate?: number
  risk_policy?: PortfolioRiskSpec
  strategy_ids?: number[]
  strategies_snapshot?: StrategyPayload[]
  api_key?: string
  auto_download?: boolean
}

export interface PaginatedResponse<T> {
  items: T[]
  total: number
  limit: number
  offset: number
  has_more: boolean
}

export type ExperimentListSortBy =
  | 'created_at'
  | 'sharpe_ratio'
  | 'calmar_ratio'
  | 'romc_pct'
  | 'romad'
  | 'profit_factor'
  | 'expectancy'
  | 'avg_ror_pct'
  | 'realized_pl'
  | 'max_drawdown_usd'
  | 'win_rate'
  | 'closed_trades'
  | 'total_return_pct'

export interface ExperimentTagCount {
  tag: string
  count: number
}

export interface ExperimentSymbolCount {
  symbol: string
  count: number
}

export interface UpdateExperimentPayload {
  name?: string
  tags?: string[]
}

export interface BatchDeleteExperimentsResult {
  deleted_ids: number[]
  deleted_count: number
}

export interface BatchUpdateExperimentTagsPayload {
  ids: number[]
  add_tags?: string[]
  remove_tags?: string[]
}

export interface BatchUpdateExperimentTagsResult {
  updated_ids: number[]
  updated_count: number
  add_tags: string[]
  remove_tags: string[]
}

export interface ExperimentListQuery {
  q?: string
  symbol?: string
  status?: string
  tags?: string[]
  min_trades?: number
  sort_by?: ExperimentListSortBy
  sort_dir?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export type PortfolioListSortBy =
  | 'created_at'
  | 'sharpe_ratio'
  | 'total_return_pct'
  | 'annualized_return_pct'
  | 'max_drawdown_pct'
  | 'calmar_ratio'
  | 'romad'
  | 'alpha_pct'
  | 'beta'

export interface PortfolioListQuery {
  sort_by?: PortfolioListSortBy
  sort_dir?: 'asc' | 'desc'
  limit?: number
}

export interface ExperimentOrdersQuery {
  status?: string
  symbol?: string
  strategy_id?: number
  sort_dir?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export interface ExperimentSignalsQuery {
  symbol?: string
  structure?: string
  strategy_id?: number
  run_id?: number
  sort_by?: 'time' | 'annual_return' | 'net_credit'
  sort_dir?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export interface ExperimentLedgerQuery {
  event_type?: string
  symbol?: string
  sort_dir?: 'asc' | 'desc'
  limit?: number
  offset?: number
}

export interface ExperimentTimelineQuery {
  filter?: string
  sort_by?: 'time' | 'realized_pl' | 'pl_pct' | 'hold_minutes'
  sort_dir?: 'asc' | 'desc'
  trade_group_id?: number
  limit?: number
  offset?: number
  include_summary?: boolean
  include_chart_trades?: boolean
}

export interface LedgerEvent {
  id: number
  experiment_id: number
  timestamp: string
  event_type: string
  symbol: string
  contract_symbol: string
  underlying_price: number
  quantity: number
  cash_delta: number
  realized_pl_delta: number
  cash_after: number
  note: string
}

export interface ExperimentExitStat {
  reason: string
  count: number
  wins: number
  total_pl: number
}

export interface AssignmentRiskInfo {
  level: 'assigned' | 'pin_risk' | 'full_itm' | 'near_pin' | string
  settlement_spot?: number
  breached_strike?: number
  distance_to_short?: number
  summary?: string
}

export interface ExperimentMonthlyStat {
  month: string
  trades: number
  wins: number
  realized_pl: number
}

export interface ExperimentTradeSummary {
  total_scans: number
  total_signals: number
  total_orders: number
  filled_entries: number
  missed_entries: number
  closed_trades: number
  open_trades: number
  wins: number
  losses: number
  win_rate: number
  profit_factor: number | null
  profit_factor_infinite?: boolean
  avg_win: number
  avg_loss: number
  avg_hold_minutes: number
  realized_pl?: number
  total_return_pct?: number
  max_drawdown_pct?: number
  sizing_mode?: string
  peak_collateral?: number
  max_drawdown_usd?: number
  required_capital?: number
  romc_pct?: number
  ann_romc_pct?: number
  rorc_pct?: number
  max_dd_margin_pct?: number
  romad?: number
  avg_ror_pct?: number
  margin_benchmark?: BenchmarkMetrics | null
  sharpe_ratio?: number
  sortino_ratio?: number
  calmar_ratio?: number
  expectancy?: number
  max_consecutive_losses?: number
  longest_drawdown_days?: number
  worst_day_pl?: number
  cvar_95?: number
  pin_risk_trades?: number
  near_pin_trades?: number
  full_itm_trades?: number
  pin_risk_runs?: number
  benchmark?: BenchmarkMetrics | null
  exit_breakdown: ExperimentExitStat[]
  monthly_breakdown?: ExperimentMonthlyStat[]
}

export interface ExperimentChartTrade {
  trade_group_id: number
  symbol: string
  expiration: string
  legs_summary: string
  realized_pl: number
  pl_pct: number
  close_reason: string
  hold_minutes: number
  status: string
  assignment_risk_level?: string
}

export type DateAlignment = 'overlap' | 'union'
export type WeightingMode = 'manual' | 'equal' | 'inverse_vol' | 'lots'
export type AllocationMode = 'margin_normalized' | 'lot_multipliers' | 'account_equity'

export interface BenchmarkMetrics {
  symbol: string
  available: boolean
  overlap_days: number
  total_return_pct?: number | null
  annualized_return_pct?: number | null
  excess_return_pct?: number | null
  beta?: number | null
  downside_beta?: number | null
  alpha_pct?: number | null
  correlation?: number | null
  stress_day_count: number
  stress_day_avg_return_pct?: number | null
  stress_day_bench_avg_pct?: number | null
}

export interface PortfolioMonthlyReturn {
  month: string
  return_pct: number
  trading_days: number
  win_days: number
}

export interface CompareExperimentsRequest {
  ids: number[]
  weights?: number[]
  weighting_mode?: WeightingMode
  allocation_mode?: AllocationMode
  lot_multipliers?: number[]
  date_alignment?: DateAlignment
  benchmark_symbol?: string
  capital?: number
  include_series?: boolean
}

export interface ExperimentCompareItem {
  id: number
  name: string
  from_date: string
  to_date: string
  truncated_days: number
  weight: number
  allocated_capital: number
  peak_collateral?: number
  lot_multiplier?: number
  implied_lots?: number
  max_drawdown_usd: number
  romad: number
  initial_equity: number
  final_equity: number
  realized_pl: number
  total_return_pct: number
  annualized_return_pct: number
  annualized_vol_pct: number
  max_drawdown_pct: number
  sharpe_ratio: number
  sortino_ratio: number
  calmar_ratio: number
  longest_drawdown_days: number
  worst_day_pl: number
  cvar_95: number
  return_contribution_pct: number
  risk_contribution_pct: number
  equity_points: number
  benchmark?: BenchmarkMetrics | null
}

export interface ExperimentCorrelationMatrix {
  experiment_ids: number[]
  labels: string[]
  matrix: number[][]
  overlap_days: number[][]
}

export interface BlendedPortfolioSummary {
  from_date: string
  to_date: string
  date_alignment: DateAlignment
  weighting_mode: WeightingMode
  allocation_mode: AllocationMode
  dates_truncated: boolean
  trading_days: number
  initial_capital: number
  final_equity: number
  net_pl: number
  total_return_pct: number
  annualized_return_pct: number
  annualized_vol_pct: number
  max_drawdown_pct: number
  max_drawdown_usd: number
  romad: number
  estimated_peak_margin?: number
  margin_utilization_pct?: number
  sharpe_ratio: number
  sortino_ratio: number
  calmar_ratio: number
  longest_drawdown_days: number
  worst_day_pl: number
  cvar_95: number
  benchmark?: BenchmarkMetrics | null
  monthly_returns?: PortfolioMonthlyReturn[]
}

export interface ExperimentComparePoint {
  date: string
  blended_return_pct: number
  blended_drawdown_pct: number
  benchmark_return_pct?: number | null
  returns_pct: Record<string, number>
}

export interface ExperimentComparison {
  capital: number
  date_alignment: DateAlignment
  weighting_mode: WeightingMode
  allocation_mode: AllocationMode
  benchmark_symbol: string
  total_points: number
  items: ExperimentCompareItem[]
  correlation: ExperimentCorrelationMatrix
  blended: BlendedPortfolioSummary
  series?: ExperimentComparePoint[]
}

export interface PortfolioConstituentBrief {
  experiment_id: number
  name: string
  weight: number
  lot_multiplier?: number
  implied_lots?: number
}

export interface PortfolioListItem {
  id: number
  name: string
  notes: string
  benchmark_symbol: string
  date_alignment: DateAlignment
  weighting_mode: WeightingMode
  allocation_mode: AllocationMode
  from_date: string
  to_date: string
  initial_capital: number
  created_at: string
  constituent_count: number
  constituents: PortfolioConstituentBrief[]
  equity_curve_points: number
  summary: BlendedPortfolioSummary
}

export interface PortfolioEquityPoint {
  id: number
  portfolio_id: number
  trading_date: string
  total_equity: number
  daily_return: number
  cum_return_pct: number
  drawdown_pct: number
  benchmark_cum_return_pct?: number | null
}

export interface PortfolioDetail {
  id: number
  name: string
  notes: string
  benchmark_symbol: string
  date_alignment: DateAlignment
  weighting_mode: WeightingMode
  allocation_mode: AllocationMode
  from_date: string
  to_date: string
  initial_capital: number
  created_at: string
  constituent_count: number
  items: ExperimentCompareItem[]
  correlation: ExperimentCorrelationMatrix
  summary: BlendedPortfolioSummary
  equity_curve_points: number
  equity_curve: PortfolioEquityPoint[]
}

export interface CreatePortfolioRequest {
  name: string
  notes?: string
  experiment_ids: number[]
  weights?: number[]
  weighting_mode?: WeightingMode
  allocation_mode?: AllocationMode
  lot_multipliers?: number[]
  date_alignment?: DateAlignment
  benchmark_symbol?: string
  capital?: number
}

export interface ComparePortfoliosRequest {
  ids: number[]
  date_alignment?: DateAlignment
  benchmark_symbol?: string
  include_series?: boolean
}

export interface PortfolioCompareItem {
  id: number
  name: string
  orig_from_date: string
  orig_to_date: string
  truncated_days: number
  constituent_count: number
  weighting_mode: WeightingMode
  allocation_mode: AllocationMode
  initial_capital: number
  total_return_pct: number
  annualized_return_pct: number
  annualized_vol_pct: number
  max_drawdown_pct: number
  max_drawdown_usd: number
  romad: number
  sharpe_ratio: number
  sortino_ratio: number
  calmar_ratio: number
  longest_drawdown_days: number
  worst_day_pl: number
  cvar_95: number
  benchmark?: BenchmarkMetrics | null
}

export interface PortfolioCorrelationMatrix {
  portfolio_ids: number[]
  labels: string[]
  matrix: number[][]
  overlap_days: number[][]
}

export interface PortfolioComparePoint {
  date: string
  benchmark_return_pct?: number | null
  returns_pct: Record<string, number>
  drawdowns_pct: Record<string, number>
}

export interface PortfolioComparison {
  date_alignment: DateAlignment
  benchmark_symbol: string
  from_date: string
  to_date: string
  trading_days: number
  dates_truncated: boolean
  total_points: number
  items: PortfolioCompareItem[]
  correlation: PortfolioCorrelationMatrix
  series?: PortfolioComparePoint[]
}

export interface ExperimentTradeItem {
  trade_group: TradeGroup
  signal?: Signal | null
  entry_order?: TradeOrder | null
  close_orders: TradeOrder[]
  ledger_events: LedgerEvent[]
  hold_minutes: number
  pl_pct: number
  assignment_risk?: AssignmentRiskInfo | null
}

export interface ExperimentLifecycleEntry {
  entry_key: string
  scan_run?: ScanRun | null
  strategy_name: string
  signals: Signal[]
  selected_signal_ids: number[]
  entry_orders: TradeOrder[]
  trade_groups: ExperimentTradeItem[]
}

export interface ExperimentTimeline {
  experiment_id: number
  summary: ExperimentTradeSummary
  chart_trades?: ExperimentChartTrade[]
  items: ExperimentLifecycleEntry[]
  total: number
  total_all: number
  limit: number
  offset: number
  has_more: boolean
}

export interface TradeTrackPoint {
  timestamp: string
  underlying_price: number
  mark_close_cost: number
  unrealized_pl: number
  pl_pct: number
}

export interface OrderFillLegQuote {
  action: string
  contract_symbol: string
  option_type: string
  strike: number
  quantity: number
  bid: number
  ask: number
  mid: number
}

export interface OrderFillQuoteSnapshot {
  order_id: number
  order_intent: string
  filled_at: string
  underlying_price: number
  net_mid: number
  net_natural: number
  legs: OrderFillLegQuote[]
}

export interface TradeGroupTrack {
  experiment_id: number
  trade_group_id: number
  symbol: string
  structure: string
  expiration: string
  opened_at: string
  closed_at: string
  close_reason: string
  entry_credit: number
  realized_pl: number
  entry_spot: number
  short_strikes: number[]
  breakevens: number[]
  tp_target_pl?: number | null
  sl_target_pl?: number | null
  points: TradeTrackPoint[]
  fill_quotes?: OrderFillQuoteSnapshot[]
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
    if (
      res.status === 401 &&
      path !== '/api/auth/login' &&
      path !== '/api/auth/status' &&
      typeof window !== 'undefined'
    ) {
      window.dispatchEvent(new CustomEvent(AUTH_UNAUTHORIZED_EVENT))
    }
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
  getAuthStatus: () => request<AuthStatusResponse>('/api/auth/status'),
  login: (token: string) =>
    request<{ authenticated: boolean }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  logout: () =>
    request<{ authenticated: boolean }>('/api/auth/logout', {
      method: 'POST',
    }),
  getHealth: () => request<HealthResponse>('/api/health'),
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
  syncEventCalendar: () =>
    request<EventCalendarStatus>('/api/settings/events/sync', {
      method: 'POST',
    }),

  // Broker Accounts
  getBrokerAccounts: () => request<BrokerAccount[]>('/api/broker-accounts'),
  createBrokerAccount: (payload: BrokerAccountPayload) =>
    request<BrokerAccount>('/api/broker-accounts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateBrokerAccount: (id: number, payload: BrokerAccountPayload) =>
    request<BrokerAccount>(`/api/broker-accounts/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteBrokerAccount: (id: number) =>
    request<void>(`/api/broker-accounts/${id}`, {
      method: 'DELETE',
    }),
  getAccountPortfolio: (id: number) =>
    request<AccountPortfolio>(`/api/broker-accounts/${id}/portfolio`),
  getAccountEquitySnapshots: (
    id: number,
    params: { from_date?: string; to_date?: string; limit?: number } = {},
  ) => {
    const query = new URLSearchParams()
    if (params.from_date) query.set('from_date', params.from_date)
    if (params.to_date) query.set('to_date', params.to_date)
    if (params.limit != null && params.limit > 0) query.set('limit', String(params.limit))
    const qs = query.toString()
    return request<AccountEquitySnapshotsResponse>(
      `/api/broker-accounts/${id}/equity-snapshots${qs ? `?${qs}` : ''}`,
    )
  },
  getBrokerAccountOrders: (id: number) =>
    request<BrokerAccountOrder[]>(`/api/broker-accounts/${id}/broker-orders`),
  cancelBrokerAccountOrder: (accountId: number, brokerOrderId: string) =>
    request<CancelBrokerOrderResponse>(
      `/api/broker-accounts/${accountId}/broker-orders/${encodeURIComponent(brokerOrderId)}/cancel`,
      {
        method: 'POST',
      },
    ),

  // Strategies
  getStrategyPresets: () => request<StrategyPreset[]>('/api/strategy-presets'),
  getStrategies: () => request<Strategy[]>('/api/strategies'),
  createStrategy: (payload: StrategyPayload) =>
    request<Strategy>('/api/strategies', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateStrategy: (id: number, payload: StrategyPayload) =>
    request<Strategy>(`/api/strategies/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteStrategy: (id: number) =>
    request<void>(`/api/strategies/${id}`, {
      method: 'DELETE',
    }),
  getStrategyPerformance: (brokerAccountId?: number | null) =>
    brokerAccountId != null
      ? request<StrategyPerformance[]>(
          `/api/broker-accounts/${brokerAccountId}/strategies/performance`,
        )
      : request<StrategyPerformance[]>('/api/strategies/performance'),
  getAccountStrategyPerformance: (accountId: number) =>
    request<StrategyPerformance[]>(`/api/broker-accounts/${accountId}/strategies/performance`),

  // Account-Strategy Bindings
  getAccountStrategies: (
    params: {
      broker_account_id?: number | null
      strategy_id?: number | null
      mode?: AccountStrategyMode | ''
      enabled?: boolean
    } = {},
  ) => {
    const query = new URLSearchParams()
    if (params.broker_account_id != null) {
      query.set('broker_account_id', String(params.broker_account_id))
    }
    if (params.strategy_id != null) query.set('strategy_id', String(params.strategy_id))
    if (params.mode) query.set('mode', params.mode)
    if (params.enabled != null) query.set('enabled', String(params.enabled))
    const qs = query.toString()
    return request<AccountStrategy[]>(`/api/account-strategies${qs ? `?${qs}` : ''}`)
  },
  getBrokerAccountStrategies: (accountId: number) =>
    request<AccountStrategy[]>(`/api/broker-accounts/${accountId}/strategies`),
  upsertAccountStrategy: (
    accountId: number,
    strategyId: number,
    payload: UpsertAccountStrategyPayload,
  ) =>
    request<AccountStrategy>(`/api/broker-accounts/${accountId}/strategies/${strategyId}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteAccountStrategy: (accountId: number, strategyId: number) =>
    request<void>(`/api/broker-accounts/${accountId}/strategies/${strategyId}`, {
      method: 'DELETE',
    }),
  deployExperiment: (experimentId: number, payload: DeployExperimentPayload) =>
    request<DeployExperimentResult>(`/api/experiments/${experimentId}/deploy`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Scans & Signals
  getScanRuns: (
    params: { broker_account_id?: number | null; strategy_id?: number | null; limit?: number } = {},
  ) => {
    const query = new URLSearchParams()
    if (params.broker_account_id != null) {
      query.set('broker_account_id', String(params.broker_account_id))
    }
    if (params.strategy_id != null) {
      query.set('strategy_id', String(params.strategy_id))
    }
    if (params.limit != null && params.limit > 0) {
      query.set('limit', String(params.limit))
    }
    const qs = query.toString()
    return request<ScanRun[]>(`/api/scans/runs${qs ? `?${qs}` : ''}`)
  },
  getSignals: (params: GetSignalsParams = {}) => {
    const query = new URLSearchParams()
    query.set('run_id', String(params.run_id ?? 'latest'))
    if (params.broker_account_id != null) {
      query.set('broker_account_id', String(params.broker_account_id))
    }
    if (params.strategy_id != null) {
      query.set('strategy_id', String(params.strategy_id))
    }
    if (params.structure) {
      query.set('structure', params.structure)
    }
    if (params.symbol) {
      query.set('symbol', params.symbol)
    }
    if (params.only_affordable) {
      query.set('only_affordable', 'true')
    }
    if (params.limit != null && params.limit > 0) {
      query.set('limit', String(params.limit))
    }
    return request<SignalsResponse>(`/api/signals?${query.toString()}`)
  },
  getSignalPayoff: (id: number) => request<SignalPayoffResponse>(`/api/signals/${id}/payoff`),
  getExperimentSignalPayoff: (experimentId: number, signalId: number) =>
    request<SignalPayoffResponse>(`/api/experiments/${experimentId}/signals/${signalId}/payoff`),

  // Orders
  getOrders: (
    params: {
      broker_account_id?: number | null
      strategy_id?: number | null
      status?: string
    } = {},
  ) => {
    const query = new URLSearchParams()
    if (params.broker_account_id != null) {
      query.set('broker_account_id', String(params.broker_account_id))
    }
    if (params.strategy_id != null) query.set('strategy_id', String(params.strategy_id))
    if (params.status) query.set('status', params.status)
    const qs = query.toString()
    return request<TradeOrder[]>(`/api/orders${qs ? `?${qs}` : ''}`)
  },
  syncOrders: (brokerAccountId?: number | null) => {
    const qs =
      brokerAccountId != null ? `?broker_account_id=${encodeURIComponent(brokerAccountId)}` : ''
    return request<TradeOrder[]>(`/api/orders/sync${qs}`, {
      method: 'POST',
    })
  },
  cancelOrder: (id: number) =>
    request<TradeOrder>(`/api/orders/${id}/cancel`, {
      method: 'POST',
    }),

  // Trade Groups & Reconciliation
  getTradeGroups: (
    params: {
      broker_account_id?: number | null
      strategy_id?: number | null
      status?: string
    } = {},
  ) => {
    const query = new URLSearchParams()
    if (params.broker_account_id != null) {
      query.set('broker_account_id', String(params.broker_account_id))
    }
    if (params.strategy_id != null) query.set('strategy_id', String(params.strategy_id))
    if (params.status) query.set('status', params.status)
    const qs = query.toString()
    return request<TradeGroup[]>(`/api/trade-groups${qs ? `?${qs}` : ''}`)
  },
  closeTradeGroup: (id: number, payload: CloseTradeGroupPayload) =>
    request<TradeOrder>(`/api/trade-groups/${id}/close`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  markTradeGroup: (id: number, payload: MarkTradeGroupPayload) =>
    request<TradeGroup>(`/api/trade-groups/${id}/mark`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteTradeGroup: (id: number) =>
    request<void>(`/api/trade-groups/${id}`, {
      method: 'DELETE',
    }),
  getAccountReconciliation: (accountId: number) =>
    request<AccountReconciliation>(`/api/broker-accounts/${accountId}/reconciliation`),
  getReconciliationSummary: () => request<ReconciliationSummary>('/api/reconciliation/summary'),
  claimBrokerPosition: (accountId: number, payload: ClaimPositionPayload) =>
    request<TradeGroup>(`/api/broker-accounts/${accountId}/trade-groups/claim`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Offline Market Data & Experiments
  getMarketDataStatus: () => request<MarketDataStatus>('/api/market-data/status'),
  getMarketDataInventory: () => request<MarketDataInventory>('/api/market-data/inventory'),
  syncIndexCloses: (payload: SyncIndexClosesPayload = {}) =>
    request<SyncIndexClosesResponse>('/api/market-data/index-closes/sync', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getMarketDataJobs: () => request<MarketDataJob[]>('/api/market-data/jobs'),
  createMarketDataJob: (payload: CreateMarketDataJobPayload) =>
    request<MarketDataJob>('/api/market-data/jobs', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  cancelMarketDataJob: (id: number) =>
    request<MarketDataJob>(`/api/market-data/jobs/${id}/cancel`, {
      method: 'POST',
    }),
  deleteMarketDataPartitions: (payload: DeleteMarketDataPayload) =>
    request<DeleteMarketDataResult>('/api/market-data/partitions', {
      method: 'DELETE',
      body: JSON.stringify(payload),
    }),
  downloadMarketData: (payload: DownloadMarketDataPayload) =>
    request<DownloadMarketDataResponse>('/api/market-data/download', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  clearMarketData: () =>
    request<void>('/api/market-data', {
      method: 'DELETE',
    }),
  getExperiments: (q: ExperimentListQuery = {}) => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(q)) {
      if (k === 'tags') {
        if (Array.isArray(v) && v.length > 0) {
          params.set('tags', v.join(','))
        }
        continue
      }
      if (v !== undefined && v !== '' && v !== 'all') params.set(k, String(v))
    }
    const qs = params.toString()
    return request<Experiment[]>(`/api/experiments${qs ? `?${qs}` : ''}`)
  },
  getExperimentsPage: async (
    q: ExperimentListQuery = {},
  ): Promise<{ items: Experiment[]; total: number }> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(q)) {
      if (k === 'tags') {
        if (Array.isArray(v) && v.length > 0) {
          params.set('tags', v.join(','))
        }
        continue
      }
      if (v !== undefined && v !== '' && v !== 'all') params.set(k, String(v))
    }
    const qs = params.toString()
    const res = await fetch(`/api/experiments${qs ? `?${qs}` : ''}`, {
      headers: { 'Content-Type': 'application/json' },
    })
    if (!res.ok) {
      if (res.status === 401 && typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent(AUTH_UNAUTHORIZED_EVENT))
      }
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
    const items = (await res.json()) as Experiment[]
    const rawTotal = res.headers.get('X-Total-Count')
    const parsedTotal = rawTotal != null ? Number.parseInt(rawTotal, 10) : Number.NaN
    const total = Number.isFinite(parsedTotal) && parsedTotal >= 0 ? parsedTotal : items.length
    return { items, total }
  },
  getExperimentTags: () => request<ExperimentTagCount[]>('/api/experiment-tags'),
  getExperimentSymbols: () => request<ExperimentSymbolCount[]>('/api/experiment-symbols'),
  createExperiment: (payload: CreateExperimentPayload) =>
    request<Experiment>('/api/experiments', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getExperiment: (id: number) => request<Experiment>(`/api/experiments/${id}`),
  updateExperiment: (id: number, payload: UpdateExperimentPayload) =>
    request<Experiment>(`/api/experiments/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  batchDeleteExperiments: (ids: number[]) =>
    request<BatchDeleteExperimentsResult>('/api/experiments/batch-delete', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    }),
  batchUpdateExperimentTags: (payload: BatchUpdateExperimentTagsPayload) =>
    request<BatchUpdateExperimentTagsResult>('/api/experiments/batch-tags', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getExperimentOrders: (id: number, params?: ExperimentOrdersQuery) => {
    const query = new URLSearchParams()
    if (params?.status && params.status !== 'all') query.set('status', params.status)
    if (params?.symbol) query.set('symbol', params.symbol)
    if (params?.strategy_id != null) query.set('strategy_id', String(params.strategy_id))
    if (params?.sort_dir) query.set('sort_dir', params.sort_dir)
    if (params?.limit != null) query.set('limit', String(params.limit))
    if (params?.offset != null) query.set('offset', String(params.offset))
    const qs = query.toString()
    return request<PaginatedResponse<TradeOrder>>(
      `/api/experiments/${id}/orders${qs ? `?${qs}` : ''}`,
    )
  },
  getExperimentSignals: (id: number, params?: ExperimentSignalsQuery) => {
    const query = new URLSearchParams()
    if (params?.symbol) query.set('symbol', params.symbol)
    if (params?.structure && params.structure !== 'all') query.set('structure', params.structure)
    if (params?.strategy_id != null) query.set('strategy_id', String(params.strategy_id))
    if (params?.run_id != null) query.set('run_id', String(params.run_id))
    if (params?.sort_by) query.set('sort_by', params.sort_by)
    if (params?.sort_dir) query.set('sort_dir', params.sort_dir)
    if (params?.limit != null) query.set('limit', String(params.limit))
    if (params?.offset != null) query.set('offset', String(params.offset))
    const qs = query.toString()
    return request<PaginatedResponse<Signal>>(`/api/experiments/${id}/signals${qs ? `?${qs}` : ''}`)
  },
  getExperimentLedger: (id: number, params?: ExperimentLedgerQuery) => {
    const query = new URLSearchParams()
    if (params?.event_type && params.event_type !== 'all') {
      query.set('event_type', params.event_type)
    }
    if (params?.symbol) query.set('symbol', params.symbol)
    if (params?.sort_dir) query.set('sort_dir', params.sort_dir)
    if (params?.limit != null) query.set('limit', String(params.limit))
    if (params?.offset != null) query.set('offset', String(params.offset))
    const qs = query.toString()
    return request<PaginatedResponse<LedgerEvent>>(
      `/api/experiments/${id}/ledger${qs ? `?${qs}` : ''}`,
    )
  },
  getExperimentTimeline: (id: number, params?: ExperimentTimelineQuery) => {
    const query = new URLSearchParams()
    if (params?.filter && params.filter !== 'all') query.set('filter', params.filter)
    if (params?.sort_by) query.set('sort_by', params.sort_by)
    if (params?.sort_dir) query.set('sort_dir', params.sort_dir)
    if (params?.trade_group_id != null && params.trade_group_id > 0) {
      query.set('trade_group_id', String(params.trade_group_id))
    }
    if (params?.limit != null) query.set('limit', String(params.limit))
    if (params?.offset != null) query.set('offset', String(params.offset))
    if (params?.include_summary === false) query.set('include_summary', 'false')
    if (params?.include_chart_trades) query.set('include_chart_trades', 'true')
    const qs = query.toString()
    return request<ExperimentTimeline>(`/api/experiments/${id}/timeline${qs ? `?${qs}` : ''}`)
  },
  getExperimentTradeGroupTrack: (expId: number, groupId: number) =>
    request<TradeGroupTrack>(`/api/experiments/${expId}/trade-groups/${groupId}/track`),
  compareExperiments: (req: CompareExperimentsRequest) =>
    request<ExperimentComparison>('/api/experiments/compare', {
      method: 'POST',
      body: JSON.stringify(req),
    }),
  deleteExperiment: (id: number) =>
    request<void>(`/api/experiments/${id}`, {
      method: 'DELETE',
    }),

  // Portfolios
  listPortfolios: (q: PortfolioListQuery = {}) => {
    const params = new URLSearchParams()
    params.set('limit', String(q.limit ?? 100))
    if (q.sort_by) params.set('sort_by', q.sort_by)
    if (q.sort_dir) params.set('sort_dir', q.sort_dir)
    return request<PortfolioListItem[]>(`/api/portfolios?${params.toString()}`)
  },
  createPortfolio: (req: CreatePortfolioRequest) =>
    request<PortfolioDetail>('/api/portfolios', {
      method: 'POST',
      body: JSON.stringify(req),
    }),
  getPortfolio: (id: number, benchmark?: string) => {
    const qs = benchmark?.trim() ? `?benchmark=${encodeURIComponent(benchmark.trim())}` : ''
    return request<PortfolioDetail>(`/api/portfolios/${id}${qs}`)
  },
  deletePortfolio: (id: number) =>
    request<void>(`/api/portfolios/${id}`, {
      method: 'DELETE',
    }),
  comparePortfolios: (req: ComparePortfoliosRequest) =>
    request<PortfolioComparison>('/api/portfolios/compare', {
      method: 'POST',
      body: JSON.stringify(req),
    }),
}
