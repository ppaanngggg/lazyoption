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

// EvaluateStrategy screens all expirations in chains according to cfg and ctx,
// returning all passing candidates sorted according to cfg.RankBy.
func EvaluateStrategy(cfg StrategyConfig, ctx MarketContext, chains map[string][]broker.OptionContract) ([]SignalCandidate, error) {
	ev, err := GetEvaluator(cfg.Strategy)
	if err != nil {
		return nil, err
	}

	if cfg.PricingMode == "" {
		cfg.PricingMode = PricingMid
	}
	if cfg.WingMode == "" {
		cfg.WingMode = WingWidth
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
		if dte < cfg.MinDTE {
			continue
		}
		if (cfg.MaxDTE > 0 || (cfg.MinDTE == 0 && cfg.MaxDTE == 0)) && dte > cfg.MaxDTE {
			continue
		}

		chain := EnrichChainGreeksWithTime(chains[exp], ctx.UnderlyingPrice, tYears, ctx.RiskFreeRate, false)
		candidates := ev.Evaluate(cfg, ctx, dte, exp, chain)
		for _, cand := range candidates {
			if cand.AnnualizedReturn < cfg.MinAnnualReturn {
				continue
			}
			cand.SufficientBP = !ctx.HasAccountBP || cand.Collateral <= ctx.OptionBP
			if cfg.FilterByBP && !cand.SufficientBP {
				continue
			}
			cand.POP = ComputeCandidatePOP(cand.Strategy, cand.Legs, ctx.UnderlyingPrice, ctx.CostBasis, cand.NetCredit, tYears, ctx.RiskFreeRate)
			cand.Payoff = BuildPayoffSeries(cand.Strategy, cand.Legs, ctx.UnderlyingPrice, ctx.CostBasis, cand.NetCredit)
			results = append(results, cand)
		}
	}

	sortCandidates(results, cfg)

	return results, nil
}

func sortCandidates(results []SignalCandidate, cfg StrategyConfig) {
	if len(results) < 2 {
		return
	}
	mode := NormalizeRankBy(string(cfg.RankBy), cfg.Strategy)
	const eps = 1e-9

	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]

		switch mode {
		case RankTargetFit:
			da := targetFitDistance(a, cfg)
			db := targetFitDistance(b, cfg)
			if math.Abs(da-db) > eps {
				return da < db
			}
		case RankPOP:
			if math.Abs(a.POP-b.POP) > eps {
				return a.POP > b.POP
			}
			if math.Abs(a.AnnualizedReturn-b.AnnualizedReturn) > eps {
				return a.AnnualizedReturn > b.AnnualizedReturn
			}
		case RankAnnualReturn:
			if math.Abs(a.AnnualizedReturn-b.AnnualizedReturn) > eps {
				return a.AnnualizedReturn > b.AnnualizedReturn
			}
		default: // RankRiskAdjusted
			sa := a.AnnualizedReturn * a.POP
			sb := b.AnnualizedReturn * b.POP
			if math.Abs(sa-sb) > eps {
				return sa > sb
			}
		}

		// Tie-breakers: tighter average bid-ask spread -> higher min open interest -> higher AR -> earlier exp -> lower strike
		spreadA := avgLegSpreadPct(a.Legs)
		spreadB := avgLegSpreadPct(b.Legs)
		if math.Abs(spreadA-spreadB) > eps {
			return spreadA < spreadB
		}
		oiA := minLegOpenInterest(a.Legs)
		oiB := minLegOpenInterest(b.Legs)
		if oiA != oiB {
			return oiA > oiB
		}
		if math.Abs(a.AnnualizedReturn-b.AnnualizedReturn) > eps {
			return a.AnnualizedReturn > b.AnnualizedReturn
		}
		if a.Expiration != b.Expiration {
			return a.Expiration < b.Expiration
		}
		if len(a.Legs) > 0 && len(b.Legs) > 0 {
			return a.Legs[0].Strike < b.Legs[0].Strike
		}
		return false
	})
}

func targetFitDistance(c SignalCandidate, cfg StrategyConfig) float64 {
	targetDelta := 0.5 * (cfg.MinDelta + cfg.MaxDelta)
	deltaSpan := math.Max(0.01, cfg.MaxDelta-cfg.MinDelta)

	var deltaSum float64
	var shortCount int
	for _, l := range c.Legs {
		if strings.EqualFold(l.Action, "sell") {
			deltaSum += math.Abs(math.Abs(l.Delta)-targetDelta) / deltaSpan
			shortCount++
		}
	}
	deltaDist := 0.0
	if shortCount > 0 {
		deltaDist = deltaSum / float64(shortCount)
	}

	dteDist := 0.0
	if cfg.MaxDTE > cfg.MinDTE {
		targetDTE := 0.5 * float64(cfg.MinDTE+cfg.MaxDTE)
		dteSpan := math.Max(1.0, float64(cfg.MaxDTE-cfg.MinDTE))
		dteDist = math.Abs(float64(c.DTE)-targetDTE) / dteSpan
	}

	return deltaDist + 0.5*dteDist
}

func avgLegSpreadPct(legs []Leg) float64 {
	if len(legs) == 0 {
		return 0
	}
	var sum float64
	for _, l := range legs {
		if l.Mid > 0 {
			sum += (l.Ask - l.Bid) / l.Mid
		} else {
			sum += 1.0
		}
	}
	return sum / float64(len(legs))
}

func minLegOpenInterest(legs []Leg) int64 {
	if len(legs) == 0 {
		return 0
	}
	minOI := legs[0].OpenInterest
	for _, l := range legs[1:] {
		if l.OpenInterest < minOI {
			minOI = l.OpenInterest
		}
	}
	return minOI
}

func passesLiquidity(c broker.OptionContract, cfg StrategyConfig) bool {
	if c.Bid <= 0 || c.Ask <= 0 || c.Ask < c.Bid {
		return false
	}
	if c.OpenInterest < cfg.MinOpenInterest {
		return false
	}
	mid := (c.Bid + c.Ask) / 2.0
	if mid <= 0 {
		return false
	}
	if cfg.MaxSpreadPct > 0 && (c.Ask-c.Bid)/mid > cfg.MaxSpreadPct {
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

func candidateSymbol(cfg StrategyConfig, chain []broker.OptionContract) string {
	if cfg.Symbol != "" {
		return strings.ToUpper(cfg.Symbol)
	}
	if len(chain) > 0 && chain[0].Underlying != "" {
		return strings.ToUpper(chain[0].Underlying)
	}
	return ""
}

// --- CSP Evaluator ---

type cspEvaluator struct{}

func (cspEvaluator) Strategy() StrategyType { return StrategyCSP }

func (cspEvaluator) Evaluate(cfg StrategyConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	sym := candidateSymbol(cfg, chain)
	var out []SignalCandidate
	for _, c := range chain {
		if !strings.EqualFold(c.OptionType, "put") {
			continue
		}
		if !passesLiquidity(c, cfg) || !inDeltaRange(c.Greeks.Delta, cfg.MinDelta, cfg.MaxDelta) {
			continue
		}
		netCredit := legPrice(c, "sell", cfg.PricingMode)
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

func (ccEvaluator) Evaluate(cfg StrategyConfig, ctx MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	cb := ctx.CostBasis
	if cb <= 0 {
		cb = ctx.UnderlyingPrice
	}
	if cb <= 0 {
		return nil
	}

	sym := candidateSymbol(cfg, chain)
	var out []SignalCandidate
	for _, c := range chain {
		if !strings.EqualFold(c.OptionType, "call") {
			continue
		}
		if !passesLiquidity(c, cfg) || !inDeltaRange(c.Greeks.Delta, cfg.MinDelta, cfg.MaxDelta) {
			continue
		}
		netCredit := legPrice(c, "sell", cfg.PricingMode)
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

func (bullPutSpreadEvaluator) Evaluate(cfg StrategyConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	var liquidPuts []broker.OptionContract
	for _, c := range chain {
		if strings.EqualFold(c.OptionType, "put") && passesLiquidity(c, cfg) {
			liquidPuts = append(liquidPuts, c)
		}
	}

	sym := candidateSymbol(cfg, chain)
	var out []SignalCandidate
	for _, shortPut := range liquidPuts {
		if !inDeltaRange(shortPut.Greeks.Delta, cfg.MinDelta, cfg.MaxDelta) {
			continue
		}
		longPuts := selectPutWings(shortPut, liquidPuts, cfg)
		for _, longPut := range longPuts {
			netCredit := legPrice(shortPut, "sell", cfg.PricingMode) - legPrice(longPut, "buy", cfg.PricingMode)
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

func selectPutWings(shortPut broker.OptionContract, puts []broker.OptionContract, cfg StrategyConfig) []broker.OptionContract {
	if cfg.WingMode == WingDelta {
		var matches []broker.OptionContract
		for _, p := range puts {
			if p.Strike < shortPut.Strike && inDeltaRange(p.Greeks.Delta, cfg.LongMinDelta, cfg.LongMaxDelta) {
				matches = append(matches, p)
			}
		}
		return matches
	}

	if cfg.WingWidth <= 0 {
		return nil
	}
	target := shortPut.Strike - cfg.WingWidth
	tol := math.Max(1.0, cfg.WingWidth*0.35)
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

func (bearCallSpreadEvaluator) Evaluate(cfg StrategyConfig, _ MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	var liquidCalls []broker.OptionContract
	for _, c := range chain {
		if strings.EqualFold(c.OptionType, "call") && passesLiquidity(c, cfg) {
			liquidCalls = append(liquidCalls, c)
		}
	}

	sym := candidateSymbol(cfg, chain)
	var out []SignalCandidate
	for _, shortCall := range liquidCalls {
		if !inDeltaRange(shortCall.Greeks.Delta, cfg.MinDelta, cfg.MaxDelta) {
			continue
		}
		longCalls := selectCallWings(shortCall, liquidCalls, cfg)
		for _, longCall := range longCalls {
			netCredit := legPrice(shortCall, "sell", cfg.PricingMode) - legPrice(longCall, "buy", cfg.PricingMode)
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

func selectCallWings(shortCall broker.OptionContract, calls []broker.OptionContract, cfg StrategyConfig) []broker.OptionContract {
	if cfg.WingMode == WingDelta {
		var matches []broker.OptionContract
		for _, c := range calls {
			if c.Strike > shortCall.Strike && inDeltaRange(c.Greeks.Delta, cfg.LongMinDelta, cfg.LongMaxDelta) {
				matches = append(matches, c)
			}
		}
		return matches
	}

	if cfg.WingWidth <= 0 {
		return nil
	}
	target := shortCall.Strike + cfg.WingWidth
	tol := math.Max(1.0, cfg.WingWidth*0.35)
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

func (ironCondorEvaluator) Evaluate(cfg StrategyConfig, ctx MarketContext, dte int, expiration string, chain []broker.OptionContract) []SignalCandidate {
	putSpreads := (bullPutSpreadEvaluator{}).Evaluate(cfg, ctx, dte, expiration, chain)
	callSpreads := (bearCallSpreadEvaluator{}).Evaluate(cfg, ctx, dte, expiration, chain)
	if len(putSpreads) == 0 || len(callSpreads) == 0 {
		return nil
	}

	sym := candidateSymbol(cfg, chain)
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
