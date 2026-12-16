package broker

import (
	"context"
	"errors"
	"time"
)

// ErrNotConfigured is returned when no real brokerage credentials are configured.
var ErrNotConfigured = errors.New("broker is not configured; please configure Alpaca credentials in Settings")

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
	BidSize        uint32  `json:"bid_size,omitempty"`
	AskSize        uint32  `json:"ask_size,omitempty"`
	Last           float64 `json:"last"`
	Volume         int64   `json:"volume"`
	OpenInterest      int64   `json:"open_interest"`
	PennyProgram      bool    `json:"penny_program,omitempty"`
	MinPriceIncrement float64 `json:"min_price_increment,omitempty"`
	Greeks            Greeks  `json:"greeks"`
}

// OrderLeg represents a single leg in a broker order request.
type OrderLeg struct {
	Action       string `json:"action"`        // "sell" or "buy"
	OptionSymbol string `json:"option_symbol"` // OCC option symbol
	Quantity     int    `json:"quantity"`
}

// OrderRequest represents an order submission to the brokerage.
type OrderRequest struct {
	Symbol    string     `json:"symbol"`
	Class     string     `json:"class"`      // "option" or "multileg"
	OrderType string     `json:"order_type"` // "limit", "credit", "market"
	Duration  string     `json:"duration"`   // "day" or "gtc"
	Price     float64    `json:"price"`
	Tag       string     `json:"tag"`
	Legs      []OrderLeg `json:"legs"`
}

// OrderResponse represents the brokerage acknowledgment for a placed or modified order.
type OrderResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// ModifyOrderRequest represents an in-place order modification (price/duration/qty) request.
type ModifyOrderRequest struct {
	OrderType string  `json:"order_type"` // "limit", "credit", "debit", "market"
	Duration  string  `json:"duration"`   // "day" or "gtc"
	Price     float64 `json:"price"`      // positive limit price magnitude
	Quantity  int     `json:"quantity"`   // optional (>0 if modifying qty)
	MultiLeg  bool    `json:"multi_leg"`  // true for multi-leg package orders
}

// BrokerOrderLeg represents an individual leg of a multi-leg broker order.
type BrokerOrderLeg struct {
	ID             string  `json:"id,omitempty"`
	Symbol         string  `json:"symbol"`
	Side           string  `json:"side"`
	PositionIntent string  `json:"position_intent,omitempty"`
	Quantity       float64 `json:"quantity"`
	ExecQuantity   float64 `json:"exec_quantity"`
	AvgFillPrice   float64 `json:"avg_fill_price,omitempty"`
	Status         string  `json:"status,omitempty"`
}

// BrokerOrder represents an order retrieved from the brokerage.
type BrokerOrder struct {
	ID              string           `json:"id"`
	Class           string           `json:"class"`
	Symbol          string           `json:"symbol"`
	OptionSymbol    string           `json:"option_symbol"`
	Side            string           `json:"side"`
	Quantity        float64          `json:"quantity"`
	Type            string           `json:"type"`
	Duration        string           `json:"duration"`
	Price           float64          `json:"price"`
	AvgFillPrice    float64          `json:"avg_fill_price"`
	NetFillCredit   *float64         `json:"net_fill_credit,omitempty"` // optional signed per-share net credit (>0 credit, <0 debit, 0 exact zero fill)
	ExecQuantity    float64          `json:"exec_quantity"`
	Status          string           `json:"status"`
	Tag             string           `json:"tag"`
	ReplacedBy      string           `json:"replaced_by"`
	Reason          string           `json:"reason"`
	CreateDate      string           `json:"create_date"`
	TransactionDate string           `json:"transaction_date"`
	FilledAt        string           `json:"filled_at,omitempty"`
	Legs            []BrokerOrderLeg `json:"legs,omitempty"`
}

// UnderlyingBar represents a 1-minute OHLCV bar for an underlying symbol.
type UnderlyingBar struct {
	Timestamp time.Time `json:"timestamp"`
	Open      float64   `json:"open"`
	High      float64   `json:"high"`
	Low       float64   `json:"low"`
	Close     float64   `json:"close"`
	Volume    int64     `json:"volume"`
}

// IntradayBarProvider is an optional MarketDataProvider extension that supplies
// 1-minute intraday underlying bars in the half-open interval [from, to).
type IntradayBarProvider interface {
	GetIntradayBars(ctx context.Context, symbol string, from, to time.Time) ([]UnderlyingBar, error)
}

// UnderlyingSnapshot holds point-in-time underlying quote and session summary metrics
// (e.g., from Alpaca /v2/stocks/snapshots) used by gap and VWAP filters without extra bar requests.
type UnderlyingSnapshot struct {
	Price        float64 `json:"price"`
	SessionOpen  float64 `json:"session_open"`
	SessionClose float64 `json:"session_close,omitempty"`
	PriorClose   float64 `json:"prior_close"`
	VWAP         float64 `json:"vwap"`
}

// UnderlyingSnapshotProvider is an optional MarketDataProvider extension that supplies
// underlying price, session open, prior close, and cumulative VWAP in one snapshot call.
type UnderlyingSnapshotProvider interface {
	GetUnderlyingSnapshots(ctx context.Context, symbols []string) (map[string]UnderlyingSnapshot, error)
}

// ORBRange holds the Opening Range High/Low over [sessionOpen, sessionOpen + windowMin).
type ORBRange struct {
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Ready bool    `json:"ready"`
}

// ORBProvider is an optional MarketDataProvider extension that fetches (and caches)
// the opening range high/low for a symbol once the opening window has completed.
type ORBProvider interface {
	GetORBRange(ctx context.Context, symbol string, sessionOpen time.Time, windowMin int) (ORBRange, error)
}

// PennyProgramProvider is an optional MarketDataProvider extension that reports
// whether an underlying's options participate in the OCC Penny Interval Program
// (typically cached from /v2/options/contracts ppind metadata with zero extra requests).
type PennyProgramProvider interface {
	IsPennyProgram(symbol string) (isPenny bool, known bool)
}

// OptionContractLookup is an optional MarketDataProvider extension that fetches
// latest quotes for specific OCC option contract symbols without materializing
// and sorting the entire option chain.
type OptionContractLookup interface {
	GetOptionContracts(ctx context.Context, symbol, expiration string, contractSymbols []string) ([]OptionContract, error)
}

// MarketDataProvider defines the market data interface (quotes, expirations, raw option chains).
type MarketDataProvider interface {
	Name() string
	GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error)
	GetExpirations(ctx context.Context, symbol string) ([]string, error)
	GetOptionChain(ctx context.Context, symbol, expiration string) ([]OptionContract, error)
}

// TradingBroker defines the brokerage account & order execution interface.
type TradingBroker interface {
	Name() string
	GetBalances(ctx context.Context, accountID string) (Balance, error)
	GetPositions(ctx context.Context, accountID string) ([]Position, error)
	PlaceOrder(ctx context.Context, accountID string, req OrderRequest) (OrderResponse, error)
	ModifyOrder(ctx context.Context, accountID string, orderID string, req ModifyOrderRequest) (OrderResponse, error)
	GetOrders(ctx context.Context, accountID string) ([]BrokerOrder, error)
	GetOrder(ctx context.Context, accountID, orderID string) (*BrokerOrder, error)
	CancelOrder(ctx context.Context, accountID string, orderID string) error
}

// Broker defines a composite brokerage providing both market data and trading execution.
type Broker interface {
	MarketDataProvider
	TradingBroker
}

// Credentials holds brokerage connection credentials.
type Credentials struct {
	Provider  string
	Env       string
	AccountID string
	Token     string
}

// MarketDataFactory resolves a MarketDataProvider from brokerage credentials.
type MarketDataFactory func(creds Credentials) (MarketDataProvider, error)

// TradingBrokerFactory resolves a TradingBroker and mode label from brokerage credentials.
type TradingBrokerFactory func(creds Credentials) (TradingBroker, string, error)

// BrokerFactory resolves a composite Broker and mode label from brokerage credentials.
type BrokerFactory func(creds Credentials) (Broker, string, error)
