package store

// RuleRecord represents a persisted option-scanning rule.
type RuleRecord struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Strategy        string   `json:"strategy"`
	Symbols         []string `json:"symbols"`
	MinDTE          int      `json:"min_dte"`
	MaxDTE          int      `json:"max_dte"`
	MinDelta        float64  `json:"min_delta"`
	MaxDelta        float64  `json:"max_delta"`
	MinAnnualReturn float64  `json:"min_annual_return"`
	PricingMode     string   `json:"pricing_mode"`
	MinOpenInterest int      `json:"min_open_interest"`
	MaxSpreadPct    float64  `json:"max_spread_pct"`
	WingMode        string   `json:"wing_mode"`
	WingWidth       float64  `json:"wing_width"`
	LongMinDelta    float64  `json:"long_min_delta"`
	LongMaxDelta    float64  `json:"long_max_delta"`
	AutoCCPositions bool     `json:"auto_cc_positions"`
	FilterByBP      bool     `json:"filter_by_bp"`
	Enabled         bool     `json:"enabled"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}

// ScanRunRecord represents a single scan execution batch.
type ScanRunRecord struct {
	ID          int64   `json:"id"`
	TriggerType string  `json:"trigger_type"`
	RuleID      *int64  `json:"rule_id"`
	Mode        string  `json:"mode"`
	Status      string  `json:"status"`
	SignalCount int     `json:"signal_count"`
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
	RuleID          *int64            `json:"rule_id"`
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
