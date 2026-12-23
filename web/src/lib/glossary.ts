export interface GlossaryEntry {
  title: string
  description: string
}

export const GLOSSARY = {
  // Experiment & Portfolio Metrics
  initial_cash: {
    title: 'Initial Cash',
    description: 'Starting cash balance allocated to the simulated replay account.',
  },
  commission: {
    title: 'Commission (per contract)',
    description: 'Brokerage fee charged in USD for each option contract leg traded.',
  },
  slippage: {
    title: 'Limit Slippage (Half-Spread Factor)',
    description:
      'Fraction of the half bid-ask spread (0 to 1) that the market must cross before a limit order fills at its limit price: 0 = exact mid, 0.5 = halfway to bid/ask, 1 = natural bid/ask. Market orders always cross full bid/ask.',
  },
  risk_free_rate: {
    title: 'Risk-Free Rate (RFR)',
    description:
      'Annualized benchmark interest rate (typically US Treasury yield) used by Black-Scholes to compute implied volatility and Greeks.',
  },
  total_return: {
    title: 'Total Return',
    description:
      'Cumulative percentage change from Initial Cash to Final Equity over the replay window.',
  },
  realized_pl: {
    title: 'Realized P&L',
    description: 'Net profit or loss from all closed trades and settlements, after commissions.',
  },
  max_drawdown: {
    title: 'Max Drawdown (Max DD)',
    description: 'Largest peak-to-trough percentage decline in account equity during the replay.',
  },
  max_drawdown_usd: {
    title: 'Max Drawdown (USD)',
    description:
      'Largest peak-to-trough dollar decline in account equity during the replay. Independent of arbitrary Initial Cash for fixed-size backtests.',
  },
  win_rate: {
    title: 'Win Rate',
    description: 'Percentage of closed trades that finished with a positive realized P&L.',
  },
  profit_factor: {
    title: 'Profit Factor (PF)',
    description:
      'Gross profits divided by gross losses across closed trades. Values above 1.0 indicate net profitability.',
  },
  execution_hold: {
    title: 'Execution & Hold',
    description:
      'Filled entry orders out of total entry attempts (excluding missed/canceled orders), plus average position holding time.',
  },
  sharpe_ratio: {
    title: 'Sharpe Ratio',
    description:
      'Annualized risk-adjusted return computed from daily equity returns (rf = 0, standard for zero-interest margin/overlay backtests). Higher values indicate smoother returns per unit of volatility.',
  },
  sharpe_sortino: {
    title: 'Sharpe & Sortino Ratio',
    description:
      'Annualized risk-adjusted return from daily equity returns (rf = 0, standard for zero-interest margin/overlay backtests). Sharpe penalizes all volatility; Sortino penalizes only downside volatility.',
  },
  calmar_ratio: {
    title: 'Calmar Ratio',
    description:
      'Annualized return divided by Maximum Drawdown (%). Higher values indicate stronger return per unit of peak-to-trough drawdown.',
  },
  expectancy: {
    title: 'Expectancy ($ / trade)',
    description:
      'Average realized P&L in USD per closed trade across all settled winners and losers.',
  },
  loss_streak_dd: {
    title: 'Max Loss Streak & Longest DD',
    description:
      'Longest consecutive sequence of losing closed trades, paired with the longest underwater drawdown duration in trading days.',
  },
  tail_risk: {
    title: 'Tail Risk (CVaR 95% & Worst Day)',
    description:
      'Conditional Value at Risk (Expected Shortfall): average daily USD P&L across the worst 5% of trading days, alongside the single worst day P&L.',
  },
  correlation_matrix: {
    title: 'Daily Return Correlation Matrix',
    description:
      'Pairwise Pearson correlation (-1 to +1) of daily simple returns across overlapping trading days. Lower values indicate stronger diversification when combining strategies.',
  },
  blended_portfolio: {
    title: 'Weighted Blended Portfolio',
    description:
      'Post-hoc linear combination of daily strategy returns using the selected capital weights (assumes independent capital slices without shared margin netting).',
  },

  // Option Greeks & Signal Columns
  dte: {
    title: 'DTE · Days to Expiration',
    description:
      'Calendar days remaining until the option contract expires. 0DTE expires the same trading day.',
  },
  delta: {
    title: 'Delta (Δ)',
    description:
      'Estimated option price change per $1 move in the underlying; absolute delta also approximates probability of expiring in-the-money.',
  },
  short_delta: {
    title: 'Short Leg Delta Range',
    description:
      'Allowed absolute delta range (0–1) for the short option leg. Lower delta means farther out-of-the-money and higher win rate, but lower credit.',
  },
  wing_selection: {
    title: 'Wing Selection',
    description:
      'How the protective long leg is chosen for spreads/condors: fixed strike distance (Width) or target absolute delta (Delta).',
  },
  valuation_mode: {
    title: 'Valuation Mode',
    description:
      'How scanned signals are valued for metrics, filters, and sizing: Mid uses the bid/ask midpoint; Natural uses bid (sell) / ask (buy). Does not change market-order fills or limit-order pricing.',
  },
  max_spread: {
    title: 'Max Bid-Ask Spread (%)',
    description:
      'Maximum allowed (Ask − Bid) / Mid ratio per leg. Filters out illiquid contracts with wide percentage spreads.',
  },
  max_spread_abs: {
    title: 'Max Bid-Ask Spread ($)',
    description:
      'Maximum allowed absolute Ask − Bid spread in USD per share for this leg (0 disables). Useful for low-priced 0DTE wings where relative percentages look wide.',
  },
  min_volume: {
    title: 'Min Leg Volume',
    description:
      'Minimum contract trading volume required for this leg to qualify (0 disables). Note: live Alpaca checks cumulative daily volume (dailyBar.v), whereas Databento cbbo-1m backtests check 1-minute last-trade print size—prefer Max Bid-Ask Spread (max_spread_pct / max_spread_abs) for strict live/backtest parity.',
  },
  max_tolerance: {
    title: 'Strike Offset Tolerance ($)',
    description:
      'Maximum allowed deviation in USD from the target strike offset when anchoring a leg to another leg (0 requires an exact strike match).',
  },
  min_net_credit: {
    title: 'Min Net Credit ($/sh)',
    description:
      'Minimum net upfront credit per share required for a credit structure candidate to qualify.',
  },
  max_net_debit: {
    title: 'Max Net Debit ($/sh)',
    description:
      'Maximum net upfront debit per share allowed for a debit structure candidate to qualify.',
  },
  min_credit_to_width: {
    title: 'Min Credit / Width',
    description:
      'Minimum ratio of net credit to spread wing width (e.g., 0.20 requires $1.00 credit on a $5-wide spread).',
  },
  min_pop: {
    title: 'Min Probability of Profit',
    description: 'Minimum Black-Scholes expiration POP required for a candidate to qualify.',
  },
  sizing_mode: {
    title: 'Position Sizing Mode',
    description:
      'Fixed uses a constant contract quantity per entry. Risk % sizes contracts as floor(Account Equity × Risk % / Max Loss per contract), clamped to Min/Max Qty.',
  },
  portfolio_risk: {
    title: 'Portfolio Risk Caps',
    description:
      'Account-level (or experiment-level) guardrails applied across all strategies: Max Open Positions caps total concurrent positions, and Max Trades / Day caps total daily entries.',
  },
  entry_window: {
    title: 'Entry Time Window (ET)',
    description:
      'Optional intraday start/end window in US Eastern HH:MM restricting when interval scans can enter new trades.',
  },
  weekdays: {
    title: 'Allowed Weekdays',
    description:
      'Optional subset of trading days (Mon–Fri) when this strategy is allowed to scan and enter. Leave empty to allow all trading days.',
  },
  market_filters: {
    title: 'Market Regime Filters',
    description:
      'Composable pre-scan gates evaluated on the underlying before option evaluation: Opening Range Breakout (ORB), VWAP Trend (with optional distance bounds from VWAP), Overnight Gap %, Volatility Regime (ATM IV / Expected Move %), and Intraday Momentum (open-to-now move, recent N-minute return, or realized range divided by expected move). Index symbols (e.g., XSP) have no trading volume and do not support volume-based VWAP filters.',
  },
  blackout_events: {
    title: 'Blackout Events',
    description:
      'Skips new entries whenever any selected event date falls inside the inclusive holding date range from entry date through the latest leg expiration date (America/New_York). Fails closed until the calendar is synced in Settings or when dates fall outside synced coverage. Existing open positions are not force-closed.',
  },
  exit_rules: {
    title: 'Exit Rules',
    description:
      'Ordered whole-group exit rules evaluated during position monitoring. Each rule specifies its own trigger (Profit %, Loss %, Trailing Stop, Breakeven, Underlying Breach, Short Delta, DTE, or Time Before Close) and explicit Order Type (Market or Limit).',
  },
  min_annual_return: {
    title: 'Min Annualized Return',
    description:
      'Minimum annualized return on collateral required for a candidate signal to qualify (0DTE trades annualize on a 1-day basis).',
  },
  rank_by: {
    title: 'Ranking Criterion',
    description:
      'How qualifying candidate signals are ordered when selecting the top trade: Target Fit (closest to midpoint of DTE/Delta ranges), Risk-Adjusted (yield vs risk), POP, or Annualized Return.',
  },
  filter_by_bp: {
    title: 'Filter by Buying Power',
    description:
      'Excludes signals whose required collateral exceeds the account’s available option buying power.',
  },
  pop: {
    title: 'POP · Probability of Profit',
    description:
      'Black-Scholes lognormal estimate of the probability that the trade finishes profitable at expiration.',
  },
  iv: {
    title: 'IV · Implied Volatility',
    description:
      'Annualized volatility implied by the option’s market price, computed locally via Black-Scholes.',
  },
  credit: {
    title: 'Net Credit',
    description:
      'Upfront premium received per share when opening the position ($0.50/share = $50 per standard contract).',
  },
  max_risk: {
    title: 'Max Risk',
    description:
      'Maximum theoretical loss per contract at expiration (spread width minus net credit, × 100).',
  },
  breakeven: {
    title: 'BE · Breakeven Price',
    description: 'Underlying price at expiration where the strategy’s net P&L equals $0.',
  },

  // Schedule & ORB
  schedule_mode: {
    title: 'Schedule Mode',
    description:
      'Controls when the strategy scans: Fixed Times (specific US Eastern HH:MM timestamps) or Interval (every N minutes).',
  },
  orb_filter: {
    title: 'ORB · Opening Range Breakout Filter',
    description:
      'Gates entries using the first N minutes of 1-minute underlying bars: Breakout Up (above opening high), Breakout Down (below opening low), or Inside Range.',
  },
  orb_window: {
    title: 'ORB Window',
    description:
      'Number of minutes after the 09:30 ET market open used to define the opening range high and low.',
  },

  // Execution & Guardrails
  account_strategy: {
    title: 'Attached Strategy',
    description:
      'A direct binding between a reusable Strategy template and a Broker Account. Runs on the strategy schedule in either Signal Only mode (record signals without trading) or Auto mode (automatically submit orders to this account).',
  },
  execution_mode: {
    title: 'Execution Mode',
    description:
      'Signal Only evaluates the strategy on schedule and records signals for the account without placing orders. Auto evaluates and automatically submits qualifying orders to the broker account.',
  },
  market_data_account: {
    title: 'Live Quote Source Account',
    description:
      'Read-only broker account credentials used to fetch live option quotes for scanning and exit monitoring. Never used to place orders.',
  },
  index_settlement_closes: {
    title: 'Official Index Settlement Closes',
    description:
      'Free official S&P 500 daily closing prices (FRED SP500 primary, Yahoo Finance ^GSPC fallback) stored in data/market/indices/daily-close/SP500.parquet. Calibrates the 16:00 ET (13:00 ET early close) settlement price for PM-settled index backtests (XSP ÷ 10, SPXW × 1) with zero intraday lookahead.',
  },
  auto_execute: {
    title: 'Auto Execution',
    description:
      'Automatically submits qualifying top signals to the attached Broker Account on schedule (restricted to paper/sandbox or replay by default).',
  },
  broker_orders: {
    title: 'Live Broker Orders',
    description:
      'Raw orders retrieved directly from the brokerage API, including both LazyOption-managed strategy orders and any external/manual orders placed outside LazyOption.',
  },
  order_quantity: {
    title: 'Order Quantity',
    description: 'Number of option contracts (or spread units) submitted per entry order.',
  },
  order_type: {
    title: 'Entry Order Type',
    description:
      'Limit submits at the target credit/debit price; Market fills immediately at prevailing market prices.',
  },
  cancel_after_min: {
    title: 'Unfilled Cancel TTL',
    description:
      'Time-to-live in minutes before an unfilled entry order is automatically canceled (0 disables auto-cancel).',
  },
  price_concession: {
    title: 'Limit Price Concession',
    description:
      'Fraction (0%–100%) shifting a Limit entry price from mid toward the natural bid/ask (0% = exact mid, 100% = natural) to improve fill rate without losing price protection.',
  },
  fallback_to_market: {
    title: 'TTL Fallback to Market',
    description:
      'When a Limit entry order expires at Cancel TTL with unfilled quantity, automatically cancel it and submit a Market order for the remainder.',
  },
  max_open_positions: {
    title: 'Max Open Positions',
    description: 'Maximum number of concurrent open trade groups allowed for this strategy.',
  },
  max_orders_per_run: {
    title: 'Max Orders per Run',
    description:
      'Maximum number of new entry orders this strategy can submit in a single scan run.',
  },
  max_positions_per_symbol: {
    title: 'Max Positions per Symbol',
    description:
      'Maximum concurrent open positions allowed on the same underlying ticker (0 = unlimited).',
  },

  // Exit Rules
  exit_enabled: {
    title: 'Automated Exit Monitoring',
    description:
      'Enables automatic closing orders when take profit, stop loss, DTE, or pre-close time rules are triggered.',
  },
  only_within_min_of_close: {
    title: 'Only Within Last N Minutes',
    description:
      'Optional time gate restricting this exit rule to the final N minutes before market close (e.g. 10 = active only from 15:50 ET onward, or 12:50 ET on early-close days). Ideal for conditional EOD Pin-Risk guards that close endangered positions while letting safely OTM winners expire worthless.',
  },
  take_profit: {
    title: 'Take Profit (TP)',
    description:
      'Closes the position when unrealized gain reaches this percentage of the initial credit collected (e.g., 50% locks in half of max credit).',
  },
  stop_loss: {
    title: 'Stop Loss (SL)',
    description:
      'Closes the position when unrealized loss reaches this percentage multiple of the initial credit (e.g., 200% stops out at 2× credit loss).',
  },
  exit_dte: {
    title: 'Close at DTE (≤)',
    description:
      'Forces the position closed once remaining days to expiration drops to or below this threshold (0 disables). When combined with Close Before Market Close, waits until N minutes before NYSE close on the exit DTE day.',
  },
  exit_minutes_before_close: {
    title: 'Close Before Market Close',
    description:
      'Forces open positions closed N minutes before NYSE session close (16:00 ET regular / 13:00 ET early close) on expiration day (DTE 0), or on the Close at DTE day when Close at DTE > 0.',
  },
  pin_risk: {
    title: 'Assignment & Pin Risk',
    description:
      'Expiration assignment exposure on physically settled ETF options (e.g., SPY). Pin Risk: spot settles between short (ITM) and long (OTM) strikes. Near Pin: OTM within $1 of short strike (after-hours exercise risk). Full ITM: both legs ITM (auto-offsetting). Assigned: single short leg assigned. Cash-settled European index options (e.g., XSP) settle strictly in cash with no physical share assignment or pin risk.',
  },
  exit_order_type: {
    title: 'Exit Order Type',
    description:
      'Order type used for automated exits: Market prioritizes guaranteed fills; Limit prices at the current mark.',
  },

  // Structures, Portfolio & Account Terms
  structure: {
    title: 'Option Structure',
    description:
      'Strategy payoff profile: CSP (sell put), CC (sell call), Long Call / Long Put, Bull Put / Bear Call Spread (credit vertical), Bull Call / Bear Put Spread (debit vertical), Straddle / Strangle, Calendar Spread, or Iron Condor / Iron Butterfly.',
  },
  long_delta: {
    title: 'Long Leg Delta Range',
    description:
      'Allowed absolute delta range (0–1) for the protective long wing when Wing Mode is set to Delta.',
  },
  collateral: {
    title: 'Collateral / Capital at Risk',
    description:
      'Margin or cash reserved to secure the position (e.g., strike × 100 for CSP, or spread width minus credit × 100 for vertical spreads).',
  },
  est_roc: {
    title: 'Est. ROC · Return on Collateral',
    description:
      'Estimated net credit collected divided by collateral deployed across filled orders for this strategy.',
  },
  option_bp: {
    title: 'Option Buying Power (BP)',
    description:
      'Available account capital eligible to open new option positions without triggering a margin call.',
  },
  unrealized_pl: {
    title: 'Unrealized P&L',
    description: 'Current open-position mark-to-market profit or loss before closing.',
  },
  reconciliation_diff: {
    title: 'Position Discrepancy (Diff)',
    description:
      'Difference between LazyOption’s local strategy sub-ledger quantity and the live broker position quantity (Local − Broker).',
  },
  net_theta: {
    title: 'Net Theta (θ)',
    description:
      'Estimated daily time-decay P&L per share in USD, assuming spot price and implied volatility remain unchanged.',
  },

  // Market Data & Settings
  dte_scope: {
    title: 'Expiration DTE Scope',
    description:
      'Limits which option expirations are downloaded per trading day. Narrower DTE scopes (e.g., 0DTE Only) download much faster and cost significantly less.',
  },
  dte_coverage: {
    title: 'DTE Coverage',
    description:
      'Cached option expiration tiers (0DTE, 1–7D Weekly, 8–45D Monthly, 46D+ Long) derived from stored Parquet expiration dates. Highlighted badges with a day ratio (e.g. 10/21d) indicate partial-month coverage.',
  },
  zero_dte_days: {
    title: '0DTE Days',
    description:
      'Number of cached trading days that include same-day expiration (exp = trade date) 1-minute OPRA option quotes.',
  },
  concurrency: {
    title: 'Download Concurrency',
    description:
      'Number of parallel (symbol, date) worker slots fetching historical data simultaneously.',
  },
  order_trigger: {
    title: 'Order Trigger',
    description:
      'What initiated the order: Auto Entry (strategy scan), TTL Fallback (market fallback after unfilled limit cancel), Take Profit, Stop Loss, Delta Exit, Strike Breach, Breakeven, Trailing Stop, DTE Exit, Time Exit, External Close, or Manual.',
  },
  scan_diagnostics: {
    title: 'Scan Diagnostics',
    description:
      'Structured per-symbol telemetry recorded during each scheduled scan run: underlying spot, VWAP, ORB range, ATM IV, Range/EM ratio, chain/quoted contract counts, warnings, and exact skip reasons explaining why a run produced zero signals.',
  },
  exit_snapshot: {
    title: 'Exit & Settlement Snapshot',
    description:
      'Captured market telemetry at the moment an automated exit rule fired or a lot settled at expiration (spot, spot source, close cost, max short |Δ|, remaining DTE, and any attributed external broker fills).',
  },
  live_quote_source: {
    title: 'Live Quote Source',
    description:
      'Broker account credentials used to fetch live option chains and quotes for scanning and exit monitoring. Always read-only and separate from order execution.',
  },

  // Portfolios & Benchmark Analytics
  beta: {
    title: 'Beta (β)',
    description:
      'Sensitivity of daily returns to the benchmark (Cov(r_p, r_b) / Var(r_b)). Near 0 means market-neutral; 1.0 moves 1:1 with the benchmark.',
  },
  downside_beta: {
    title: 'Downside Beta (β⁻)',
    description:
      'Beta computed strictly on trading days when the benchmark finished negative. Highlights crash-day market exposure.',
  },
  alpha: {
    title: 'Annualized Alpha (α)',
    description:
      'Annualized Jensen’s Alpha ((mean(r_p) − β · mean(r_b)) × 252), measuring excess return not explained by benchmark exposure.',
  },
  benchmark_corr: {
    title: 'Benchmark Correlation',
    description:
      'Pearson correlation of daily simple returns against the selected benchmark over overlapping trading days (−1 to +1).',
  },
  stress_day: {
    title: 'Benchmark Stress Days (≤ −1%)',
    description:
      'Average daily return on days when the benchmark dropped by 1% or more, compared against the benchmark’s average move on those same days.',
  },
  date_alignment: {
    title: 'Date Alignment (Overlap vs Union)',
    description:
      'Overlap evaluates only trading days shared by every constituent (rebased to 0%), ensuring weights sum to 100% active capital. Union spans all dates and treats missing dates as 0% idle cash.',
  },
  inverse_vol: {
    title: 'Inverse Volatility Weighting',
    description:
      'Assigns weights proportional to 1 / daily volatility so steadier strategies receive higher allocation and noisier strategies are sized down.',
  },
  risk_contribution: {
    title: 'Risk Contribution (%)',
    description:
      'Share of total portfolio variance attributable to each constituent (w_i · Cov(r_i, r_p) / Var(r_p)). Sums to 100%.',
  },
  return_contribution: {
    title: 'Return Contribution (pp)',
    description:
      'Additive weighted daily return contributed by each constituent over the aligned evaluation window (in percentage points).',
  },
  peak_margin: {
    title: 'Peak Margin (Peak Collateral)',
    description:
      'Highest intraday capital simultaneously tied up by open positions during the backtest (spread max loss, debit paid, or CSP collateral, in total USD). Measured intraday, so 0DTE trades closed before the bell are still counted.',
  },
  romc: {
    title: 'RoMC · Return on Peak Margin',
    description:
      'Net P&L divided by Peak Margin. Independent of the arbitrary Initial Cash, so fixed-size (1-lot) backtests on different symbols or widths are directly comparable. Annualized RoMC is linear (not compounded).',
  },
  rorc: {
    title: 'RoRC · Return on Required Capital',
    description:
      'Net P&L divided by Peak Margin plus Max Drawdown (USD): the minimum capital needed to survive the worst historical drawdown while holding the peak position.',
  },
  romad: {
    title: 'RoMaD · Return over Max Drawdown',
    description:
      'Net P&L (USD) divided by Max Drawdown (USD). Higher means more profit per dollar of worst-case pain. Does not depend on Initial Cash.',
  },
  avg_ror: {
    title: 'Avg RoR · Return on Risk per Trade',
    description:
      'Average of each closed trade’s realized P&L divided by the capital it put at risk (collateral or max loss at entry), in percent.',
  },
  allocation_mode: {
    title: 'Allocation Mode',
    description:
      'Margin-Normalized: daily return = daily USD P&L ÷ Peak Margin, weights split your capital, returns add up without compounding. Lot Multipliers: you choose contract counts per experiment and their daily USD P&L is added to your capital. Account Equity: legacy compounded account-level returns (used for older runs or risk-% sizing).',
  },
  implied_lots: {
    title: 'Implied Lots',
    description:
      'Contract multiple of the original backtest size implied by the weight: (Capital × Weight) ÷ the experiment’s Peak Margin.',
  },
  margin_utilization: {
    title: 'Margin Utilization',
    description:
      'Estimated combined Peak Margin of all constituents (lots × each Peak Margin) as a percentage of portfolio capital. Over 100% means the portfolio could not be funded.',
  },
  annualized_vol: {
    title: 'Annualized Volatility',
    description:
      'Standard deviation of daily simple returns scaled by √252, expressed as an annualized percentage.',
  },
  experiment_tags: {
    title: 'Experiment Tags',
    description:
      'Mutable organization labels (lowercase, max 20 per experiment) that can be edited even after a backtest completes without altering frozen config or results. Selecting multiple tags filters with AND logic (must match all selected tags).',
  },
} as const satisfies Record<string, GlossaryEntry>

export type GlossaryKey = keyof typeof GLOSSARY

export function formatRankByLabel(raw: string): string {
  switch (raw) {
    case 'risk_adjusted':
      return 'Risk-Adjusted'
    case 'target_fit':
      return 'Target Fit'
    case 'pop':
      return 'Probability of Profit (POP)'
    case 'annual_return':
      return 'Annualized Return'
    default:
      return raw || '—'
  }
}

export function formatTriggerSourceLabel(raw: string): string {
  const key = (raw || '').trim().toLowerCase()
  switch (key) {
    case 'auto':
    case '':
      return 'Auto Entry'
    case 'ttl_fallback':
      return 'TTL Fallback'
    case 'auto_tp':
      return 'Take Profit'
    case 'auto_sl':
      return 'Stop Loss'
    case 'auto_dte':
      return 'DTE Exit'
    case 'auto_time':
      return 'Time Exit'
    case 'auto_delta':
      return 'Delta Exit'
    case 'auto_breach':
      return 'Strike Breach'
    case 'auto_breakeven':
      return 'Breakeven'
    case 'auto_trailing':
      return 'Trailing Stop'
    case 'external_close':
      return 'External Close'
    case 'manual':
      return 'Manual'
    default:
      return key.replace(/[_-]+/g, ' ').replace(/\b\w/g, (ch) => ch.toUpperCase())
  }
}

export function formatORBFilterLabel(raw: string): string {
  switch (raw) {
    case 'breakout_up':
      return 'Breakout Up'
    case 'breakout_down':
      return 'Breakout Down'
    case 'inside_range':
      return 'Inside Range'
    default:
      return 'None'
  }
}

export function formatScheduleModeLabel(raw: string): string {
  switch (raw) {
    case 'interval':
      return 'Interval'
    default:
      return 'Fixed Times'
  }
}

export function formatValuationModeLabel(raw: string): string {
  switch (raw) {
    case 'natural':
      return 'Natural (Bid/Ask)'
    default:
      return 'Midpoint'
  }
}

export function formatOrderTypeLabel(raw: string): string {
  switch ((raw || '').toLowerCase()) {
    case 'credit':
      return 'Limit (Credit)'
    case 'debit':
      return 'Limit (Debit)'
    case 'limit':
      return 'Limit'
    case 'market':
      return 'Market'
    default:
      return raw || '—'
  }
}
