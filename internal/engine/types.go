package engine

import (
	"strings"
	"time"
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

// ValuationMode determines how leg option prices are valued during scanning and risk assessment.
type ValuationMode string

const (
	ValuationMid     ValuationMode = "mid"
	ValuationNatural ValuationMode = "natural"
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

// MarketContext provides underlying, position, and account context for evaluation.
type MarketContext struct {
	UnderlyingPrice float64
	CostBasis       float64
	OptionBP        float64
	HasAccountBP    bool
	RiskFreeRate    float64
	RateForDTE      func(dte int) float64
	OverwriteGreeks bool
	Now             time.Time
}

func (c MarketContext) rateForDTE(dte int) float64 {
	if c.RateForDTE != nil {
		return c.RateForDTE(dte)
	}
	return c.RiskFreeRate
}

// Leg represents a single option leg in a strategy candidate.
type Leg struct {
	Action            string  `json:"action"`      // "sell" or "buy"
	OptionType        string  `json:"option_type"` // "put" or "call"
	Strike            float64 `json:"strike"`
	Expiration        string  `json:"expiration"`
	ContractSymbol    string  `json:"contract_symbol"`
	Quantity          int     `json:"quantity,omitempty"`
	Delta             float64 `json:"delta"`
	Theta             float64 `json:"theta"`
	IV                float64 `json:"iv"`
	Bid               float64 `json:"bid"`
	Ask               float64 `json:"ask"`
	Mid               float64 `json:"mid"`
	OpenInterest      int64   `json:"open_interest"`
	Volume            int64   `json:"volume"`
	MinPriceIncrement float64 `json:"min_price_increment,omitempty"`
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
