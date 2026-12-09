package engine

import (
	"strings"
	"time"

	"lazyoption/internal/broker"
)

// StrategyType identifies an option income strategy.
type StrategyType string

const (
	StrategyCSP            StrategyType = "csp"
	StrategyCC             StrategyType = "cc"
	StrategyBullPutSpread  StrategyType = "bull_put_spread"
	StrategyBearCallSpread StrategyType = "bear_call_spread"
	StrategyIronCondor     StrategyType = "iron_condor"
)

// PricingMode determines how leg option prices are quoted.
type PricingMode string

const (
	PricingMid     PricingMode = "mid"
	PricingNatural PricingMode = "natural"
)

// WingMode determines how protective long legs are selected for spreads.
type WingMode string

const (
	WingWidth WingMode = "width"
	WingDelta WingMode = "delta"
)

// RankBy determines how qualified signal candidates are ranked within a strategy.
type RankBy string

const (
	RankRiskAdjusted RankBy = "risk_adjusted"
	RankTargetFit    RankBy = "target_fit"
	RankPOP          RankBy = "pop"
	RankAnnualReturn RankBy = "annual_return"
)

// DefaultRankBy returns the recommended default ranking mode for a given strategy structure.
func DefaultRankBy(strategy StrategyType) RankBy {
	switch strategy {
	case StrategyCC, StrategyIronCondor:
		return RankTargetFit
	case StrategyCSP, StrategyBullPutSpread, StrategyBearCallSpread:
		return RankRiskAdjusted
	default:
		return RankRiskAdjusted
	}
}

// NormalizeRankBy validates raw against supported RankBy modes and falls back to DefaultRankBy(strategy).
func NormalizeRankBy(raw string, strategy StrategyType) RankBy {
	switch RankBy(strings.ToLower(strings.TrimSpace(raw))) {
	case RankRiskAdjusted, RankTargetFit, RankPOP, RankAnnualReturn:
		return RankBy(strings.ToLower(strings.TrimSpace(raw)))
	default:
		return DefaultRankBy(strategy)
	}
}

// StrategyConfig configures screening and strategy parameters for evaluation.
type StrategyConfig struct {
	ID              string       `json:"id,omitempty"`
	Name            string       `json:"name,omitempty"`
	Symbol          string       `json:"symbol"`
	Strategy        StrategyType `json:"strategy"`
	MinDTE          int          `json:"min_dte"`
	MaxDTE          int          `json:"max_dte"`
	MinDelta        float64      `json:"min_delta"`
	MaxDelta        float64      `json:"max_delta"`
	LongMinDelta    float64      `json:"long_min_delta,omitempty"`
	LongMaxDelta    float64      `json:"long_max_delta,omitempty"`
	WingMode        WingMode     `json:"wing_mode,omitempty"`
	WingWidth       float64      `json:"wing_width,omitempty"`
	PricingMode     PricingMode  `json:"pricing_mode,omitempty"`
	MinAnnualReturn float64      `json:"min_annual_return"`
	MinOpenInterest int64        `json:"min_open_interest"`
	MaxSpreadPct    float64      `json:"max_spread_pct"`
	FilterByBP      bool         `json:"filter_by_bp"`
	RankBy          RankBy       `json:"rank_by,omitempty"`
}

// MarketContext provides underlying, position, and account context for evaluation.
type MarketContext struct {
	UnderlyingPrice float64
	CostBasis       float64
	OptionBP        float64
	HasAccountBP    bool
	RiskFreeRate    float64
	Now             time.Time
}

// Leg represents a single option leg in a strategy candidate.
type Leg struct {
	Action         string  `json:"action"` // "sell" or "buy"
	OptionType     string  `json:"option_type"` // "put" or "call"
	Strike         float64 `json:"strike"`
	Expiration     string  `json:"expiration"`
	ContractSymbol string  `json:"contract_symbol"`
	Delta          float64 `json:"delta"`
	Theta          float64 `json:"theta"`
	IV             float64 `json:"iv"`
	Bid            float64 `json:"bid"`
	Ask            float64 `json:"ask"`
	Mid            float64 `json:"mid"`
	OpenInterest   int64   `json:"open_interest"`
	Volume         int64   `json:"volume"`
}

// PayoffPoint represents expiration P/L at a given underlying price.
type PayoffPoint struct {
	Price float64 `json:"price"`
	PL    float64 `json:"pl"`
}

// SignalCandidate represents a qualified strategy candidate produced by an evaluator.
type SignalCandidate struct {
	Symbol           string        `json:"symbol"`
	Strategy         StrategyType  `json:"strategy"`
	Expiration       string        `json:"expiration"`
	DTE              int           `json:"dte"`
	Legs             []Leg         `json:"legs"`
	NetCredit        float64       `json:"net_credit"`
	Collateral       float64       `json:"collateral"`
	MaxProfit        float64       `json:"max_profit"`
	MaxLoss          float64       `json:"max_loss"`
	Breakevens       []float64     `json:"breakevens"`
	AnnualizedReturn float64       `json:"annualized_return"`
	POP              float64       `json:"pop"`
	SufficientBP     bool          `json:"sufficient_bp"`
	Payoff           []PayoffPoint `json:"payoff,omitempty"`
}

// StrategyEvaluator evaluates a single expiration's option chain for a strategy.
type StrategyEvaluator interface {
	Strategy() StrategyType
	Evaluate(cfg StrategyConfig, ctx MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate
}
