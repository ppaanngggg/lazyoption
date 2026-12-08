package store

// StrategyRecord represents a persisted option-scanning and auto-execution strategy.
type StrategyRecord struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Strategy         string   `json:"strategy"`
	Symbols          []string `json:"symbols"`
	MinDTE           int      `json:"min_dte"`
	MaxDTE           int      `json:"max_dte"`
	MinDelta         float64  `json:"min_delta"`
	MaxDelta         float64  `json:"max_delta"`
	MinAnnualReturn  float64  `json:"min_annual_return"`
	PricingMode      string   `json:"pricing_mode"`
	MinOpenInterest  int      `json:"min_open_interest"`
	MaxSpreadPct     float64  `json:"max_spread_pct"`
	WingMode         string   `json:"wing_mode"`
	WingWidth        float64  `json:"wing_width"`
	LongMinDelta     float64  `json:"long_min_delta"`
	LongMaxDelta     float64  `json:"long_max_delta"`
	AutoCCPositions  bool     `json:"auto_cc_positions"`
	FilterByBP       bool     `json:"filter_by_bp"`
	Enabled          bool     `json:"enabled"`
	AutoExecute      bool     `json:"auto_execute"`
	OrderQuantity    int      `json:"order_quantity"`
	MaxOpenPositions int      `json:"max_open_positions"`
	MaxOrdersPerRun  int      `json:"max_orders_per_run"`
	OrderType        string   `json:"order_type"`
	OrderDuration    string   `json:"order_duration"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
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
	ID             int64   `json:"id,omitempty"`
	SignalID       int64   `json:"signal_id,omitempty"`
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
	Strategy        string            `json:"strategy"`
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
	Strategy       string
	Symbol         string
	OnlyAffordable bool
}

// TradeOrderRecord represents a persisted broker order placed manually or automatically by a strategy.
type TradeOrderRecord struct {
	ID            int64             `json:"id"`
	StrategyID    *int64            `json:"strategy_id"`
	StrategyName  string            `json:"strategy_name"`
	SignalID      *int64            `json:"signal_id"`
	RunID         *int64            `json:"run_id"`
	BrokerOrderID string            `json:"broker_order_id"`
	Mode          string            `json:"mode"`
	Symbol        string            `json:"symbol"`
	Structure     string            `json:"structure"`
	Expiration    string            `json:"expiration"`
	Legs          []SignalLegRecord `json:"legs"`
	ContractKey   string            `json:"contract_key"`
	Quantity      int               `json:"quantity"`
	OrderType     string            `json:"order_type"`
	Duration      string            `json:"duration"`
	LimitPrice    float64           `json:"limit_price"`
	AvgFillPrice  float64           `json:"avg_fill_price"`
	Collateral    float64           `json:"collateral"`
	MaxProfit     float64           `json:"max_profit"`
	MaxLoss       float64           `json:"max_loss"`
	Status        string            `json:"status"`
	TriggerSource string            `json:"trigger_source"`
	ErrorMsg      string            `json:"error_msg"`
	CreatedAt     string            `json:"created_at"`
	UpdatedAt     string            `json:"updated_at"`
}

// TradeOrderFilter filters persisted trade orders when querying.
type TradeOrderFilter struct {
	StrategyID *int64
	Status     string
	Limit      int
}

// StrategyPerformance aggregates execution metrics for a single strategy.
type StrategyPerformance struct {
	StrategyID         int64   `json:"strategy_id"`
	StrategyName       string  `json:"strategy_name"`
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
