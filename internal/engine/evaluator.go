package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
)

var evaluators = map[StrategyType]StrategyEvaluator{
	StrategyCSP:            cspEvaluator{},
	StrategyCC:             ccEvaluator{},
	StrategyBullPutSpread:  bullPutSpreadEvaluator{},
	StrategyBearCallSpread: bearCallSpreadEvaluator{},
	StrategyIronCondor:     ironCondorEvaluator{},
}

// GetEvaluator returns the StrategyEvaluator for the given strategy type.
func GetEvaluator(strategy StrategyType) (StrategyEvaluator, error) {
	ev, ok := evaluators[strategy]
	if !ok {
		return nil, fmt.Errorf("unsupported strategy: %q", strategy)
	}
	return ev, nil
}

// EvaluateRule screens all expirations in chains according to rule and ctx,
// returning all passing candidates sorted by AnnualizedReturn descending.
func EvaluateRule(rule RuleConfig, ctx MarketContext, chains map[string][]broker.OptionContract) ([]SignalCandidate, error) {
	ev, err := GetEvaluator(rule.Strategy)
	if err != nil {
		return nil, err
	}

	if rule.PricingMode == "" {
		rule.PricingMode = PricingMid
	}
	if rule.WingMode == "" {
		rule.WingMode = WingWidth
	}
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}

	expirations := make([]string, 0, len(chains))
	for exp := range chains {
		expirations = append(expirations, exp)
	}
	sort.Strings(expirations)

	var results []SignalCandidate
	for _, exp := range expirations {
		tYears, err := TimeToExpirationYears(exp, ctx.Now)
		if err != nil || tYears <= 0 {
			continue
		}
		dte, err := DaysToExpiration(exp, ctx.Now)
		if err != nil || dte < 0 {
			continue
		}
		if dte < rule.MinDTE {
			continue
		}
		if (rule.MaxDTE > 0 || (rule.MinDTE == 0 && rule.MaxDTE == 0)) && dte > rule.MaxDTE {
			continue
		}

		chain := EnrichChainGreeksWithTime(chains[exp], ctx.UnderlyingPrice, tYears, ctx.RiskFreeRate, false)
		candidates := ev.Evaluate(rule, ctx, dte, exp, chain)
		for _, cand := range candidates {
			if cand.AnnualizedReturn < rule.MinAnnualReturn {
				continue
			}
			cand.SufficientBP = !ctx.HasAccountBP || cand.Collateral <= ctx.OptionBP
			if rule.FilterByBP && !cand.SufficientBP {
				continue
			}
			cand.Payoff = BuildPayoffSeries(cand.Strategy, cand.Legs, ctx.UnderlyingPrice, ctx.CostBasis, cand.NetCredit)
			results = append(results, cand)
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].AnnualizedReturn != results[j].AnnualizedReturn {
			return results[i].AnnualizedReturn > results[j].AnnualizedReturn
		}
		if results[i].Expiration != results[j].Expiration {
			return results[i].Expiration < results[j].Expiration
		}
		if len(results[i].Legs) > 0 && len(results[j].Legs) > 0 {
			return results[i].Legs[0].Strike < results[j].Legs[0].Strike
		}
		return false
	})

	return results, nil
}

func passesLiquidity(c broker.OptionContract, rule RuleConfig) bool {
	if c.Bid <= 0 || c.Ask <= 0 || c.Ask < c.Bid {
		return false
	}
	if c.OpenInterest < rule.MinOpenInterest {
		return false
	}
	mid := (c.Bid + c.Ask) / 2.0
	if mid <= 0 {
		return false
	}
	if rule.MaxSpreadPct > 0 && (c.Ask-c.Bid)/mid > rule.MaxSpreadPct {
		return false
	}
	return true
}

func legPrice(c broker.OptionContract, action string, mode PricingMode) float64 {
	if mode == PricingNatural {
		if action == "sell" {
			return c.Bid
		}
		return c.Ask
	}
	return (c.Bid + c.Ask) / 2.0
}

func inDeltaRange(delta, minD, maxD float64) bool {
	absD := math.Abs(delta)
	return absD >= minD && absD <= maxD
}

func toLeg(c broker.OptionContract, action, expiration string) Leg {
	return Leg{
		Action:         action,
		OptionType:     strings.ToLower(c.OptionType),
		Strike:         c.Strike,
		Expiration:     expiration,
		ContractSymbol: c.Symbol,
		Delta:          c.Greeks.Delta,
		Theta:          c.Greeks.Theta,
		IV:             c.Greeks.MidIV,
		Bid:            c.Bid,
		Ask:            c.Ask,
		Mid:            (c.Bid + c.Ask) / 2.0,
		OpenInterest:   c.OpenInterest,
		Volume:         c.Volume,
	}
}

func candidateSymbol(rule RuleConfig, chain []broker.OptionContract) string {
	if rule.Symbol != "" {
		return strings.ToUpper(rule.Symbol)
	}
	if len(chain) > 0 && chain[0].Underlying != "" {
		return strings.ToUpper(chain[0].Underlying)
	}
	return ""
}

// --- CSP Evaluator ---

type cspEvaluator struct{}

func (cspEvaluator) Strategy() StrategyType { return StrategyCSP }

func (cspEvaluator) Evaluate(rule RuleConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	sym := candidateSymbol(rule, chain)
	var out []SignalCandidate
	for _, c := range chain {
		if !strings.EqualFold(c.OptionType, "put") {
			continue
		}
		if !passesLiquidity(c, rule) || !inDeltaRange(c.Greeks.Delta, rule.MinDelta, rule.MaxDelta) {
			continue
		}
		netCredit := legPrice(c, "sell", rule.PricingMode)
		if netCredit <= 0 {
			continue
		}
		collateral := c.Strike * 100.0
		maxProfit := netCredit * 100.0
		maxLoss := math.Max(0, c.Strike-netCredit) * 100.0
		ann := AnnualizedReturn(netCredit, collateral/100.0, EffectiveAnnualizedDTE(dte))

		out = append(out, SignalCandidate{
			Symbol:           sym,
			Strategy:         StrategyCSP,
			Expiration:       expiration,
			DTE:              dte,
			Legs:             []Leg{toLeg(c, "sell", expiration)},
			NetCredit:        netCredit,
			Collateral:       collateral,
			MaxProfit:        maxProfit,
			MaxLoss:          maxLoss,
			Breakevens:       []float64{BreakevenCSP(c.Strike, netCredit)},
			AnnualizedReturn: ann,
		})
	}
	return out
}

// --- Covered Call Evaluator ---

type ccEvaluator struct{}

func (ccEvaluator) Strategy() StrategyType { return StrategyCC }

func (ccEvaluator) Evaluate(rule RuleConfig, ctx MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	cb := ctx.CostBasis
	if cb <= 0 {
		cb = ctx.UnderlyingPrice
	}
	if cb <= 0 {
		return nil
	}

	sym := candidateSymbol(rule, chain)
	var out []SignalCandidate
	for _, c := range chain {
		if !strings.EqualFold(c.OptionType, "call") {
			continue
		}
		if !passesLiquidity(c, rule) || !inDeltaRange(c.Greeks.Delta, rule.MinDelta, rule.MaxDelta) {
			continue
		}
		netCredit := legPrice(c, "sell", rule.PricingMode)
		if netCredit <= 0 {
			continue
		}
		collateral := cb * 100.0
		maxProfit := ((c.Strike - cb) + netCredit) * 100.0
		maxLoss := math.Max(0, cb-netCredit) * 100.0
		ann := AnnualizedReturn(netCredit, collateral/100.0, EffectiveAnnualizedDTE(dte))

		out = append(out, SignalCandidate{
			Symbol:           sym,
			Strategy:         StrategyCC,
			Expiration:       expiration,
			DTE:              dte,
			Legs:             []Leg{toLeg(c, "sell", expiration)},
			NetCredit:        netCredit,
			Collateral:       collateral,
			MaxProfit:        maxProfit,
			MaxLoss:          maxLoss,
			Breakevens:       []float64{BreakevenCC(cb, netCredit)},
			AnnualizedReturn: ann,
		})
	}
	return out
}

// --- Bull Put Spread Evaluator ---

type bullPutSpreadEvaluator struct{}

func (bullPutSpreadEvaluator) Strategy() StrategyType { return StrategyBullPutSpread }

func (bullPutSpreadEvaluator) Evaluate(rule RuleConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	var liquidPuts []broker.OptionContract
	for _, c := range chain {
		if strings.EqualFold(c.OptionType, "put") && passesLiquidity(c, rule) {
			liquidPuts = append(liquidPuts, c)
		}
	}

	sym := candidateSymbol(rule, chain)
	var out []SignalCandidate
	for _, shortPut := range liquidPuts {
		if !inDeltaRange(shortPut.Greeks.Delta, rule.MinDelta, rule.MaxDelta) {
			continue
		}
		longPuts := selectPutWings(shortPut, liquidPuts, rule)
		for _, longPut := range longPuts {
			netCredit := legPrice(shortPut, "sell", rule.PricingMode) - legPrice(longPut, "buy", rule.PricingMode)
			if netCredit <= 0 {
				continue
			}
			width := shortPut.Strike - longPut.Strike
			collateral := (width - netCredit) * 100.0
			if collateral <= 0 {
				continue
			}
			ann := AnnualizedReturn(netCredit, collateral/100.0, EffectiveAnnualizedDTE(dte))
			out = append(out, SignalCandidate{
				Symbol:     sym,
				Strategy:   StrategyBullPutSpread,
				Expiration: expiration,
				DTE:        dte,
				Legs: []Leg{
					toLeg(longPut, "buy", expiration),
					toLeg(shortPut, "sell", expiration),
				},
				NetCredit:        netCredit,
				Collateral:       collateral,
				MaxProfit:        netCredit * 100.0,
				MaxLoss:          collateral,
				Breakevens:       []float64{shortPut.Strike - netCredit},
				AnnualizedReturn: ann,
			})
		}
	}
	return out
}

func selectPutWings(shortPut broker.OptionContract, puts []broker.OptionContract, rule RuleConfig) []broker.OptionContract {
	if rule.WingMode == WingDelta {
		var matches []broker.OptionContract
		for _, p := range puts {
			if p.Strike < shortPut.Strike && inDeltaRange(p.Greeks.Delta, rule.LongMinDelta, rule.LongMaxDelta) {
				matches = append(matches, p)
			}
		}
		return matches
	}

	if rule.WingWidth <= 0 {
		return nil
	}
	target := shortPut.Strike - rule.WingWidth
	tol := math.Max(1.0, rule.WingWidth*0.35)
	var best *broker.OptionContract
	bestDiff := math.Inf(1)
	for i := range puts {
		p := &puts[i]
		if p.Strike >= shortPut.Strike {
			continue
		}
		diff := math.Abs(p.Strike - target)
		if diff <= tol && diff < bestDiff {
			bestDiff = diff
			best = p
		}
	}
	if best == nil {
		return nil
	}
	return []broker.OptionContract{*best}
}

// --- Bear Call Spread Evaluator ---

type bearCallSpreadEvaluator struct{}

func (bearCallSpreadEvaluator) Strategy() StrategyType { return StrategyBearCallSpread }

func (bearCallSpreadEvaluator) Evaluate(rule RuleConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	var liquidCalls []broker.OptionContract
	for _, c := range chain {
		if strings.EqualFold(c.OptionType, "call") && passesLiquidity(c, rule) {
			liquidCalls = append(liquidCalls, c)
		}
	}

	sym := candidateSymbol(rule, chain)
	var out []SignalCandidate
	for _, shortCall := range liquidCalls {
		if !inDeltaRange(shortCall.Greeks.Delta, rule.MinDelta, rule.MaxDelta) {
			continue
		}
		longCalls := selectCallWings(shortCall, liquidCalls, rule)
		for _, longCall := range longCalls {
			netCredit := legPrice(shortCall, "sell", rule.PricingMode) - legPrice(longCall, "buy", rule.PricingMode)
			if netCredit <= 0 {
				continue
			}
			width := longCall.Strike - shortCall.Strike
			collateral := (width - netCredit) * 100.0
			if collateral <= 0 {
				continue
			}
			ann := AnnualizedReturn(netCredit, collateral/100.0, EffectiveAnnualizedDTE(dte))
			out = append(out, SignalCandidate{
				Symbol:     sym,
				Strategy:   StrategyBearCallSpread,
				Expiration: expiration,
				DTE:        dte,
				Legs: []Leg{
					toLeg(shortCall, "sell", expiration),
					toLeg(longCall, "buy", expiration),
				},
				NetCredit:        netCredit,
				Collateral:       collateral,
				MaxProfit:        netCredit * 100.0,
				MaxLoss:          collateral,
				Breakevens:       []float64{shortCall.Strike + netCredit},
				AnnualizedReturn: ann,
			})
		}
	}
	return out
}

func selectCallWings(shortCall broker.OptionContract, calls []broker.OptionContract, rule RuleConfig) []broker.OptionContract {
	if rule.WingMode == WingDelta {
		var matches []broker.OptionContract
		for _, c := range calls {
			if c.Strike > shortCall.Strike && inDeltaRange(c.Greeks.Delta, rule.LongMinDelta, rule.LongMaxDelta) {
				matches = append(matches, c)
			}
		}
		return matches
	}

	if rule.WingWidth <= 0 {
		return nil
	}
	target := shortCall.Strike + rule.WingWidth
	tol := math.Max(1.0, rule.WingWidth*0.35)
	var best *broker.OptionContract
	bestDiff := math.Inf(1)
	for i := range calls {
		c := &calls[i]
		if c.Strike <= shortCall.Strike {
			continue
		}
		diff := math.Abs(c.Strike - target)
		if diff <= tol && diff < bestDiff {
			bestDiff = diff
			best = c
		}
	}
	if best == nil {
		return nil
	}
	return []broker.OptionContract{*best}
}

// --- Iron Condor Evaluator ---

type ironCondorEvaluator struct{}

func (ironCondorEvaluator) Strategy() StrategyType { return StrategyIronCondor }

func (ironCondorEvaluator) Evaluate(rule RuleConfig, ctx MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	putSpreads := (bullPutSpreadEvaluator{}).Evaluate(rule, ctx, dte, expiration, chain)
	callSpreads := (bearCallSpreadEvaluator{}).Evaluate(rule, ctx, dte, expiration, chain)
	if len(putSpreads) == 0 || len(callSpreads) == 0 {
		return nil
	}

	sym := candidateSymbol(rule, chain)
	var out []SignalCandidate
	for _, ps := range putSpreads {
		longPut := ps.Legs[0]
		shortPut := ps.Legs[1]
		putWidth := shortPut.Strike - longPut.Strike

		for _, cs := range callSpreads {
			shortCall := cs.Legs[0]
			longCall := cs.Legs[1]
			if shortPut.Strike >= shortCall.Strike {
				continue
			}
			callWidth := longCall.Strike - shortCall.Strike

			netCredit := ps.NetCredit + cs.NetCredit
			if netCredit <= 0 {
				continue
			}
			collateral := (math.Max(putWidth, callWidth) - netCredit) * 100.0
			if collateral <= 0 {
				continue
			}
			ann := AnnualizedReturn(netCredit, collateral/100.0, EffectiveAnnualizedDTE(dte))

			out = append(out, SignalCandidate{
				Symbol:     sym,
				Strategy:   StrategyIronCondor,
				Expiration: expiration,
				DTE:        dte,
				Legs:       []Leg{longPut, shortPut, shortCall, longCall},
				NetCredit:  netCredit,
				Collateral: collateral,
				MaxProfit:  netCredit * 100.0,
				MaxLoss:    collateral,
				Breakevens: []float64{
					shortPut.Strike - netCredit,
					shortCall.Strike + netCredit,
				},
				AnnualizedReturn: ann,
			})
		}
	}
	return out
}
