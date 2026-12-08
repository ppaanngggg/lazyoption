package broker

import "context"

// Balance represents account equity and buying power.
type Balance struct {
	TotalEquity   float64 `json:"total_equity"`
	TotalCash     float64 `json:"total_cash"`
	OptionBP      float64 `json:"option_buying_power"`
	MarketValue   float64 `json:"market_value"`
	UnrealizedPL  float64 `json:"unrealized_pl"`
}

// Position represents an open equity or option position.
type Position struct {
	Symbol       string  `json:"symbol"`
	Quantity     float64 `json:"quantity"`
	CostBasis    float64 `json:"cost_basis"`
	DateAcquired string  `json:"date_acquired"`
}

// Greeks holds option sensitivities.
type Greeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	MidIV float64 `json:"mid_iv"`
}

// OptionContract represents a single option contract in a chain.
type OptionContract struct {
	Symbol         string  `json:"symbol"`
	Underlying     string  `json:"underlying"`
	OptionType     string  `json:"option_type"` // "put" or "call"
	Strike         float64 `json:"strike"`
	ExpirationDate string  `json:"expiration_date"`
	Bid            float64 `json:"bid"`
	Ask            float64 `json:"ask"`
	Last           float64 `json:"last"`
	Volume         int64   `json:"volume"`
	OpenInterest   int64   `json:"open_interest"`
	Greeks         Greeks  `json:"greeks"`
}

// Broker defines the pluggable brokerage interface (Tradier, IBKR, tastytrade, etc.).
type Broker interface {
	Name() string
	GetBalances(ctx context.Context, accountID string) (Balance, error)
	GetPositions(ctx context.Context, accountID string) ([]Position, error)
	GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error)
	GetExpirations(ctx context.Context, symbol string) ([]string, error)
	GetOptionChain(ctx context.Context, symbol, expiration string) ([]OptionContract, error)
}
