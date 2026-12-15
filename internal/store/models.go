package store

import "lazyoption/internal/engine"

// BrokerAccountRecord represents a configured brokerage profile (provider + credentials).
type BrokerAccountRecord struct {
	ID         int64                    `json:"id"`
	Name       string                   `json:"name"`
	Provider   string                   `json:"provider"`
	Env        string                   `json:"env"`
	AccountID  string                   `json:"account_id"`
	Token      string                   `json:"-"`
	TokenSet   bool                     `json:"token_set"`
	RiskPolicy engine.PortfolioRiskSpec `json:"risk_policy"`
	CreatedAt  string                   `json:"created_at"`
	UpdatedAt  string                   `json:"updated_at"`
}

// StrategyRecord represents a pure, static option-strategy template (shared identically by Live Deployments and Replay).
type StrategyRecord struct {
	ID        int64               `json:"id"`
	Name      string              `json:"name"`
	Structure string              `json:"structure"`
	Spec      engine.StrategySpec `json:"spec"`
	CreatedAt string              `json:"created_at"`
	UpdatedAt string              `json:"updated_at"`
}

const (
	DeploymentModeSignalOnly = "signal_only"
	DeploymentModeAuto       = "auto"
)

// DeploymentStrategyRef is a lightweight summary of a Strategy attached to a Deployment.
type DeploymentStrategyRef struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Structure string `json:"structure"`
}

// DeploymentRecord binds one or more Strategy templates to a runtime mode ("signal_only" or account-bound "auto").
type DeploymentRecord struct {
	ID                 int64                    `json:"id"`
	Name               string                   `json:"name"`
	StrategyIDs        []int64                  `json:"strategy_ids"`
	Strategies         []DeploymentStrategyRef  `json:"strategies"`
	Mode               string                   `json:"mode"` // "signal_only" | "auto"
	BrokerAccountID    *int64                   `json:"broker_account_id"`
	BrokerAccountName  string                   `json:"broker_account_name,omitempty"`
	BrokerAccountEnv   string                   `json:"broker_account_env,omitempty"`
	RiskPolicy         engine.PortfolioRiskSpec `json:"risk_policy"`
	SourceExperimentID *int64                   `json:"source_experiment_id,omitempty"`
	Enabled            bool                     `json:"enabled"`
	CreatedAt          string                   `json:"created_at"`
	UpdatedAt          string                   `json:"updated_at"`
}

// DeploymentFilter filters strategy deployments when querying.
type DeploymentFilter struct {
	StrategyID         *int64
	BrokerAccountID    *int64
	SourceExperimentID *int64
	Mode               string
	Enabled            *bool
}

// ScanRunRecord represents a single scan execution batch.
type ScanRunRecord struct {
	ID              int64   `json:"id"`
	TriggerType     string  `json:"trigger_type"`
	StrategyID      *int64  `json:"strategy_id"`
	StrategyName    string  `json:"strategy_name,omitempty"`
	Mode            string  `json:"mode"`
	Status          string  `json:"status"`
	SignalCount     int     `json:"signal_count"`
	OrderCount      int     `json:"order_count"`
	ErrorMsg        string  `json:"error_msg"`
	DiagnosticsJSON string  `json:"diagnostics_json,omitempty"`
	StartedAt       string  `json:"started_at"`
	FinishedAt      *string `json:"finished_at"`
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
	StrategyName    string            `json:"strategy_name,omitempty"`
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
	DeploymentID   *int64
	StrategyID     *int64
	Structure      string
	Symbol         string
	OnlyAffordable bool
	SortBy         string // "annual_return", "net_credit", "time" (default preserves rank order)
	SortDir        string // "asc" or "desc"
	Limit          int
	Offset         int
}

// TradeOrderRecord represents a persisted broker order placed manually or automatically by a strategy.
type TradeOrderRecord struct {
	ID                int64             `json:"id"`
	DeploymentID      *int64            `json:"deployment_id"`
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
	AvgFillPrice      float64           `json:"avg_fill_price"`
	Collateral    float64           `json:"collateral"`
	MaxProfit     float64           `json:"max_profit"`
	MaxLoss       float64           `json:"max_loss"`
	Status        string            `json:"status"`
	TriggerSource string            `json:"trigger_source"`
	OrderIntent   string            `json:"order_intent"`
	TradeGroupID  *int64            `json:"trade_group_id"`
	ErrorMsg      string  `json:"error_msg"`
	ChaseCount    int     `json:"chase_count"`
	FilledAt      *string `json:"filled_at"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// TradeGroupRecord represents a strategy-level virtual position (lot) created from an opening fill or claimed broker position.
type TradeGroupRecord struct {
	ID                int64             `json:"id"`
	DeploymentID      *int64            `json:"deployment_id"`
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
	PeakProfitFrac    float64           `json:"peak_profit_frac"`
	Status            string            `json:"status"`
	Source            string            `json:"source"`
	CloseReason       string            `json:"close_reason"`
	Notes             string            `json:"notes"`
	StrategySpecJSON  string            `json:"strategy_spec_json,omitempty"`
	ExitSnapshotJSON  string            `json:"exit_snapshot_json,omitempty"`
	OpenedAt          string            `json:"opened_at"`
	ClosedAt          *string           `json:"closed_at"`
	UpdatedAt         string            `json:"updated_at"`
}

// TradeGroupFilter filters persisted trade groups when querying.
type TradeGroupFilter struct {
	DeploymentID    *int64
	BrokerAccountID *int64
	StrategyID      *int64
	Status          string
	Limit           int
	Offset          int
}

// TradeOrderFilter filters persisted trade orders when querying.
type TradeOrderFilter struct {
	DeploymentID    *int64
	BrokerAccountID *int64
	StrategyID      *int64
	TradeGroupID    *int64
	Status          string
	Symbol          string
	SortDir         string // "desc" (default) or "asc"
	Limit           int
	Offset          int
}

// LedgerEventFilter filters and paginates persisted experiment ledger events.
type LedgerEventFilter struct {
	EventType string
	Symbol    string
	SortDir   string // "asc" (default) or "desc"
	Limit     int
	Offset    int
}

// StrategyPerformance aggregates execution metrics for a single strategy.
type StrategyPerformance struct {
	StrategyID         int64   `json:"strategy_id"`
	StrategyName       string  `json:"strategy_name"`
	Structure          string  `json:"structure"`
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
	InitialCash         float64          `json:"initial_cash"`
	Commission          float64          `json:"commission"`
	Slippage            float64          `json:"slippage"`
	RiskFreeRate        float64          `json:"risk_free_rate"`
	StrategyIDs         []int64                  `json:"strategy_ids"`
	StrategiesSnapshot  []StrategyRecord         `json:"strategies_snapshot"`
	RiskPolicy          engine.PortfolioRiskSpec `json:"risk_policy"`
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

// AccountEquitySnapshotRecord stores a daily equity snapshot for a live/sandbox broker account.
type AccountEquitySnapshotRecord struct {
	ID              int64   `json:"id"`
	BrokerAccountID int64   `json:"broker_account_id"`
	TradingDate     string  `json:"trading_date"` // YYYY-MM-DD US Eastern
	Timestamp       string  `json:"ts"`           // RFC3339 UTC
	TotalEquity     float64 `json:"total_equity"`
	TotalCash       float64 `json:"total_cash"`
	OptionBP        float64 `json:"option_bp"`
	UnrealizedPL    float64 `json:"unrealized_pl"`
	RealizedPL      float64 `json:"realized_pl"`
}
