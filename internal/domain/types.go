package domain

import "time"

// Greeks holds Black-Scholes option sensitivities computed locally.
type Greeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	MidIV float64 `json:"mid_iv"`
}

// OptionContract represents a single option contract quote in a chain.
type OptionContract struct {
	Symbol            string  `json:"symbol"`
	Underlying        string  `json:"underlying"`
	OptionType        string  `json:"option_type"` // "put" or "call"
	Strike            float64 `json:"strike"`
	ExpirationDate    string  `json:"expiration_date"`
	Bid               float64 `json:"bid"`
	Ask               float64 `json:"ask"`
	BidSize           uint32  `json:"bid_size,omitempty"`
	AskSize           uint32  `json:"ask_size,omitempty"`
	Last              float64 `json:"last"`
	Volume            int64   `json:"volume"`
	OpenInterest      int64   `json:"open_interest"`
	PennyProgram      bool    `json:"penny_program,omitempty"`
	MinPriceIncrement float64 `json:"min_price_increment,omitempty"`
	Greeks            Greeks  `json:"greeks"`
}

// EquityPoint records account valuation at a point in time.
type EquityPoint struct {
	Timestamp    time.Time `json:"timestamp"`
	TotalEquity  float64   `json:"total_equity"`
	TotalCash    float64   `json:"total_cash"`
	OptionBP     float64   `json:"option_bp"`
	UnrealizedPL float64   `json:"unrealized_pl"`
	RealizedPL   float64   `json:"realized_pl"`
}

// Position represents an open equity or option position.
type Position struct {
	Symbol          string  `json:"symbol"`
	Side            string  `json:"side,omitempty"` // "long" or "short"
	Quantity        float64 `json:"quantity"`
	CostBasis       float64 `json:"cost_basis"`
	AvgEntryPrice   float64 `json:"avg_entry_price"`
	CurrentPrice    float64 `json:"current_price"`
	MarketValue     float64 `json:"market_value"`
	UnrealizedPL    float64 `json:"unrealized_pl"`
	UnrealizedPLPct float64 `json:"unrealized_pl_pct"`
	DateAcquired    string  `json:"date_acquired"`
}
