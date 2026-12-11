package store

// BrokerAccountRecord represents a configured brokerage profile (provider + credentials).
type BrokerAccountRecord struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Provider      string `json:"provider"`
	Env           string `json:"env"`
	AccountID     string `json:"account_id"`
	Token         string `json:"-"`
	TokenSet      bool   `json:"token_set"`
	IsDefault     bool   `json:"is_default"`
	QuoteDelayMin int    `json:"quote_delay_min"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// StrategyRecord represents a persisted option-scanning and auto-execution strategy.
type StrategyRecord struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	BrokerAccountID  *int64   `json:"broker_account_id"`
	Structure        string   `json:"structure"`
	Symbols          []string `json:"symbols"`
	MinDTE           int      `json:"min_dte"`
	MaxDTE           int      `json:"max_dte"`
	MinDelta         float64  `json:"min_delta"`
	MaxDelta         float64  `json:"max_delta"`
	MinAnnualReturn  float64  `json:"min_annual_return"`
	PricingMode           string   `json:"pricing_mode"`
	MaxSpreadPct          float64  `json:"max_spread_pct"`
	WingMode              string   `json:"wing_mode"`
	WingWidth             float64  `json:"wing_width"`
	LongMinDelta          float64  `json:"long_min_delta"`
	LongMaxDelta          float64  `json:"long_max_delta"`
	AutoCCPositions       bool     `json:"auto_cc_positions"`
	FilterByBP            bool     `json:"filter_by_bp"`
	RankBy                string   `json:"rank_by"`
	Enabled               bool     `json:"enabled"`
	AutoExecute           bool     `json:"auto_execute"`
	OrderQuantity         int      `json:"order_quantity"`
	MaxOpenPositions      int      `json:"max_open_positions"`
	MaxOrdersPerRun       int      `json:"max_orders_per_run"`
	MaxPositionsPerSymbol int      `json:"max_positions_per_symbol"`
	OrderType             string   `json:"order_type"`
	OrderDuration        string   `json:"order_duration"`
	RepriceEnabled       bool     `json:"reprice_enabled"`
	RepriceIntervalSec   int      `json:"reprice_interval_sec"`
	RepriceStep          float64  `json:"reprice_step"`
	RepriceMaxAttempts   int      `json:"reprice_max_attempts"`
	RepriceMaxConcession float64  `json:"reprice_max_concession"`
	CancelAfterMin       int      `json:"cancel_after_min"`
	ExitEnabled          bool     `json:"exit_enabled"`
	TakeProfitPct        float64  `json:"take_profit_pct"`
	StopLossPct          float64  `json:"stop_loss_pct"`
	ExitDTE                int      `json:"exit_dte"`
	ExitMinutesBeforeClose int      `json:"exit_minutes_before_close"`
	ExitOrderType          string   `json:"exit_order_type"`
	ORBFilter            string   `json:"orb_filter"`
	ORBWindowMin         int      `json:"orb_window_min"`
	ScheduleMode         string   `json:"schedule_mode"`
	ScheduleIntervalMin  int      `json:"schedule_interval_min"`
	ScheduleFixedTimes   []string `json:"schedule_fixed_times"`
	MarketOpenOffsetMin  int      `json:"market_open_offset_min"`
	MarketCloseOffsetMin int      `json:"market_close_offset_min"`
	CreatedAt            string   `json:"created_at"`
	UpdatedAt            string   `json:"updated_at"`
}

// ScanRunRecord represents a single scan execution batch.
type ScanRunRecord struct {
	ID          int64   `json:"id"`
	TriggerType string  `json:"trigger_type"`
	StrategyID  *int64  `json:"strategy_id"`
	Mode        string  `json:"mode"`
	Status      string  `json:"status"`
	SignalCount int     `json:"signal_count"`
	OrderCount  int     `json:"order_count"`
	ErrorMsg    string  `json:"error_msg"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  *string `json:"finished_at"`
}

// SignalLegRecord represents one option leg of a multi-leg signal.
type SignalLegRecord struct {
	LegIndex       int     `json:"leg_index"`
	Action         string  `json:"action"`
	OptionType     string  `json:"option_type"`
	ContractSymbol string  `json:"contract_symbol"`
	Strike         float64 `json:"strike"`
	Expiration     string  `json:"expiration"`
	Quantity       int     `json:"quantity"`
	Bid            float64 `json:"bid"`
	Ask            float64 `json:"ask"`
	Mid            float64 `json:"mid"`
	Delta          float64 `json:"delta"`
	Theta          float64 `json:"theta"`
	IV             float64 `json:"iv"`
	OpenInterest   int     `json:"open_interest"`
	Volume         int     `json:"volume"`
	SpreadPct      float64 `json:"spread_pct"`
}

// SignalRecord represents a persisted option trade signal with legs.
type SignalRecord struct {
	ID              int64             `json:"id"`
	RunID           int64             `json:"run_id"`
	StrategyID      *int64            `json:"strategy_id"`
	Symbol          string            `json:"symbol"`
	ContractSymbol  string            `json:"contract_symbol"`
	UnderlyingPrice float64           `json:"underlying_price"`
	Structure       string            `json:"structure"`
	Strike          float64           `json:"strike"`
	Expiration      string            `json:"expiration"`
	DTE             int               `json:"dte"`
	Delta           float64           `json:"delta"`
	Premium         float64           `json:"premium"`
	PricingMode     string            `json:"pricing_mode"`
	NetCredit       float64           `json:"net_credit"`
	MaxProfit       float64           `json:"max_profit"`
	MaxLoss         float64           `json:"max_loss"`
	Collateral      float64           `json:"collateral"`
	AnnualReturn    float64           `json:"annual_return"`
	POP             float64           `json:"pop"`
	Breakevens      []float64         `json:"breakevens"`
	NetDelta        float64           `json:"net_delta"`
	NetTheta        float64           `json:"net_theta"`
	SufficientBP    bool              `json:"sufficient_bp"`
	CostBasis       float64           `json:"cost_basis"`
	Legs            []SignalLegRecord `json:"legs"`
	CreatedAt       string            `json:"created_at"`
}

// SignalFilter filters persisted signals when querying.
type SignalFilter struct {
	RunID          *int64
	StrategyID     *int64
	Structure      string
	Symbol         string
	OnlyAffordable bool
	Limit          int
}

// TradeOrderRecord represents a persisted broker order placed manually or automatically by a strategy.
type TradeOrderRecord struct {
	ID                int64             `json:"id"`
	StrategyID        *int64            `json:"strategy_id"`
	StrategyName      string            `json:"strategy_name"`
	BrokerAccountID   *int64            `json:"broker_account_id"`
	BrokerAccountName string            `json:"broker_account_name"`
	SignalID          *int64            `json:"signal_id"`
	RunID             *int64            `json:"run_id"`
	BrokerOrderID     string            `json:"broker_order_id"`
	ClientTag         string            `json:"client_tag"`
	Mode              string            `json:"mode"`
	Symbol        string            `json:"symbol"`
	Structure     string            `json:"structure"`
	Expiration    string            `json:"expiration"`
	Legs          []SignalLegRecord `json:"legs"`
	ContractKey       string            `json:"contract_key"`
	Quantity          int               `json:"quantity"`
	FilledQuantity    int               `json:"filled_quantity"`
	OrderType         string            `json:"order_type"`
	Duration      string            `json:"duration"`
	LimitPrice        float64           `json:"limit_price"`
	InitialLimitPrice float64           `json:"initial_limit_price"`
	RepriceCount      int               `json:"reprice_count"`
	LastRepricedAt    *string           `json:"last_repriced_at"`
	AvgFillPrice      float64           `json:"avg_fill_price"`
	Collateral    float64           `json:"collateral"`
	MaxProfit     float64           `json:"max_profit"`
	MaxLoss       float64           `json:"max_loss"`
	Status        string            `json:"status"`
	TriggerSource string            `json:"trigger_source"`
	OrderIntent   string            `json:"order_intent"`
	TradeGroupID  *int64            `json:"trade_group_id"`
	ErrorMsg      string            `json:"error_msg"`
	CreatedAt     string            `json:"created_at"`
	UpdatedAt     string            `json:"updated_at"`
}

// TradeGroupRecord represents a strategy-level virtual position (lot) created from an opening fill or claimed broker position.
type TradeGroupRecord struct {
	ID                int64             `json:"id"`
	BrokerAccountID   *int64            `json:"broker_account_id"`
	BrokerAccountName string            `json:"broker_account_name"`
	StrategyID        *int64            `json:"strategy_id"`
	StrategyName      string            `json:"strategy_name"`
	OpenOrderID       *int64            `json:"open_order_id"`
	Symbol            string            `json:"symbol"`
	Structure         string            `json:"structure"`
	Expiration        string            `json:"expiration"`
	Legs              []SignalLegRecord `json:"legs"`
	ContractKey       string            `json:"contract_key"`
	OpenQuantity      int               `json:"open_quantity"`
	RemainingQuantity int               `json:"remaining_quantity"`
	EntryCredit       float64           `json:"entry_credit"`
	Collateral        float64           `json:"collateral"`
	RealizedPL        float64           `json:"realized_pl"`
	Status            string            `json:"status"`
	Source            string            `json:"source"`
	CloseReason       string            `json:"close_reason"`
	Notes             string            `json:"notes"`
	OpenedAt          string            `json:"opened_at"`
	ClosedAt          *string           `json:"closed_at"`
	UpdatedAt         string            `json:"updated_at"`
}

// TradeGroupFilter filters persisted trade groups when querying.
type TradeGroupFilter struct {
	BrokerAccountID *int64
	StrategyID      *int64
	Status          string
	Limit           int
}

// TradeOrderFilter filters persisted trade orders when querying.
type TradeOrderFilter struct {
	BrokerAccountID *int64
	StrategyID      *int64
	Status          string
	Limit           int
}

// StrategyPerformance aggregates execution metrics for a single strategy.
type StrategyPerformance struct {
	StrategyID         int64   `json:"strategy_id"`
	StrategyName       string  `json:"strategy_name"`
	BrokerAccountID    *int64  `json:"broker_account_id"`
	Structure          string  `json:"structure"`
	Enabled            bool    `json:"enabled"`
	AutoExecute        bool    `json:"auto_execute"`
	TotalOrders        int     `json:"total_orders"`
	FilledOrders       int     `json:"filled_orders"`
	OpenOrders         int     `json:"open_orders"`
	RejectedOrders     int     `json:"rejected_orders"`
	CanceledOrders     int     `json:"canceled_orders"`
	CreditCollected    float64 `json:"credit_collected"`
	CollateralDeployed float64 `json:"collateral_deployed"`
	EstimatedROC       float64 `json:"estimated_roc"`
}

// ExperimentRecord persists the configuration, strategy snapshot, metrics, and results of an offline replay experiment.
type ExperimentRecord struct {
	ID                  int64            `json:"id"`
	Name                string           `json:"name"`
	Status              string           `json:"status"` // "running", "completed", "failed"
	ErrorMsg            string           `json:"error_msg"`
	FromDate            string           `json:"from_date"`
	ToDate              string           `json:"to_date"`
	CronSpec            string           `json:"cron_spec"`
	InitialCash         float64          `json:"initial_cash"`
	Commission          float64          `json:"commission"`
	Slippage            float64          `json:"slippage"`
	FillModel           string           `json:"fill_model"`
	RiskFreeRate        float64          `json:"risk_free_rate"`
	StepMode            string           `json:"step_mode"`
	StrategyIDs         []int64          `json:"strategy_ids"`
	StrategiesSnapshot  []StrategyRecord `json:"strategies_snapshot"`
	ElapsedMs           int64            `json:"elapsed_ms"`
	ScanRuns            int              `json:"scan_runs"`
	TotalSignals        int              `json:"total_signals"`
	OrdersPlaced        int              `json:"orders_placed"`
	OrdersFilled        int              `json:"orders_filled"`
	OrdersExpired       int              `json:"orders_expired"`
	Assignments         int              `json:"assignments"`
	Expirations         int              `json:"expirations"`
	InitialEquity       float64          `json:"initial_equity"`
	FinalEquity         float64          `json:"final_equity"`
	TotalReturnPct      float64          `json:"total_return_pct"`
	AnnualizedReturnPct float64          `json:"annualized_return_pct"`
	MaxDrawdownPct      float64          `json:"max_drawdown_pct"`
	RealizedPL          float64          `json:"realized_pl"`
	UnrealizedPL        float64          `json:"unrealized_pl"`
	TotalCommissions    float64          `json:"total_commissions"`
	FinalPositionsJSON  string           `json:"-"`
	PerformanceJSON     string           `json:"-"`
	CreatedAt           string           `json:"created_at"`
	FinishedAt          *string          `json:"finished_at"`
}

// LedgerEventRecord persists a chronological fill, expiration, or assignment cashflow event for an experiment.
type LedgerEventRecord struct {
	ID              int64   `json:"id"`
	ExperimentID    int64   `json:"experiment_id"`
	Timestamp       string  `json:"timestamp"`
	EventType       string  `json:"event_type"`
	Symbol          string  `json:"symbol"`
	ContractSymbol  string  `json:"contract_symbol"`
	UnderlyingPrice float64 `json:"underlying_price"`
	Quantity        float64 `json:"quantity"`
	CashDelta       float64 `json:"cash_delta"`
	RealizedPLDelta float64 `json:"realized_pl_delta"`
	CashAfter       float64 `json:"cash_after"`
	Note            string  `json:"note"`
}

// EquityPointRecord persists a daily equity curve snapshot for an experiment.
type EquityPointRecord struct {
	ID           int64   `json:"id"`
	ExperimentID int64   `json:"experiment_id"`
	Timestamp    string  `json:"timestamp"`
	TotalEquity  float64 `json:"total_equity"`
	TotalCash    float64 `json:"total_cash"`
	OptionBP     float64 `json:"option_bp"`
	UnrealizedPL float64 `json:"unrealized_pl"`
	RealizedPL   float64 `json:"realized_pl"`
}

// MarketDataJobRecord persists an asynchronous historical market data download job.
type MarketDataJobRecord struct {
	ID             int64    `json:"id"`
	Source         string   `json:"source"` // "manual", "experiment", "mcp"
	ExperimentID   *int64   `json:"experiment_id,omitempty"`
	Status         string   `json:"status"` // "queued", "running", "completed", "canceled", "failed"
	Symbols        []string `json:"symbols"`
	FromDate       string   `json:"from_date"`
	ToDate         string   `json:"to_date"`
	MinDTE         int      `json:"min_dte"`
	MaxDTE         int      `json:"max_dte"` // <0 means all expirations (full chain)
	Force          bool     `json:"force"`
	Concurrency    int      `json:"concurrency"`
	TotalUnits     int      `json:"total_units"`
	CompletedUnits int      `json:"completed_units"`
	SkippedUnits   int      `json:"skipped_units"`
	FailedUnits    int      `json:"failed_units"`
	BytesWritten   int64    `json:"bytes_written"`
	CostUSD        float64  `json:"cost_usd"`
	CurrentItem    string   `json:"current_item"`
	ErrorMsg       string   `json:"error_msg"`
	CreatedAt      string   `json:"created_at"`
	StartedAt      *string  `json:"started_at"`
	FinishedAt     *string  `json:"finished_at"`
}

// TreasuryCurveRecord persists a single daily US Treasury Par Yield Curve snapshot.
type TreasuryCurveRecord struct {
	AsOf       string `json:"as_of"`
	Source     string `json:"source"`
	PointsJSON string `json:"points_json"`
	FetchedAt  string `json:"fetched_at"`
}
