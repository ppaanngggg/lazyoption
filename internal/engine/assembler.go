package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/domain"
)

type resolvedLeg struct {
	spec     LegSpec
	contract domain.OptionContract
	chain    *lazyChain
	idx      int
	exp      string
	dte      int
	tYears   float64
}

// StrategyEvalDiagnostics summarizes candidate-level filter rejections during evaluation.
type StrategyEvalDiagnostics struct {
	FilterBlockedCount int
	FilterBlockReason  string
	SkipReason         string
}

type comboRejectCounts struct {
	shortStrikeOrder int
	invalidCredit    int
	invalidLimit     int
	minNetCredit     int
	maxNetDebit      int
	invalidCollat    int
	minCreditToWidth int
	minAnnualReturn  int
	minPOP           int
}

func (c *comboRejectCounts) add(reason string) {
	switch reason {
	case "short_strike_order":
		c.shortStrikeOrder++
	case "invalid_credit":
		c.invalidCredit++
	case "invalid_limit_credit":
		c.invalidLimit++
	case "min_net_credit":
		c.minNetCredit++
	case "max_net_debit":
		c.maxNetDebit++
	case "invalid_collateral":
		c.invalidCollat++
	case "min_credit_to_width":
		c.minCreditToWidth++
	case "min_annual_return":
		c.minAnnualReturn++
	case "min_pop":
		c.minPOP++
	}
}

func (c comboRejectCounts) formatParts() []string {
	var parts []string
	appendIf := func(label string, n int) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", label, n))
		}
	}
	appendIf("short_strike_order", c.shortStrikeOrder)
	appendIf("invalid_credit", c.invalidCredit)
	appendIf("invalid_limit_credit", c.invalidLimit)
	appendIf("min_net_credit", c.minNetCredit)
	appendIf("max_net_debit", c.maxNetDebit)
	appendIf("invalid_collateral", c.invalidCollat)
	appendIf("min_credit_to_width", c.minCreditToWidth)
	appendIf("min_annual_return", c.minAnnualReturn)
	appendIf("min_pop", c.minPOP)
	return parts
}

func formatLegSelectorDesc(leg LegSpec) string {
	sel := leg.Selector
	var base string
	switch sel.Mode {
	case "delta":
		base = fmt.Sprintf("%s delta %.2f-%.2f", leg.Right, sel.MinDelta, sel.MaxDelta)
	case "atm":
		base = fmt.Sprintf("%s atm", leg.Right)
	case "offset_from":
		if sel.MaxTolerance > 0 {
			base = fmt.Sprintf("%s offset %+g±%g from %s", leg.Right, sel.StrikeOffset, sel.MaxTolerance, sel.AnchorLegID)
		} else {
			base = fmt.Sprintf("%s offset %+g from %s", leg.Right, sel.StrikeOffset, sel.AnchorLegID)
		}
	case "delta_from":
		base = fmt.Sprintf("%s delta %.2f-%.2f from %s", leg.Right, sel.MinDelta, sel.MaxDelta, sel.AnchorLegID)
	default:
		base = fmt.Sprintf("%s %s", leg.Right, sel.Mode)
	}
	var liq []string
	if leg.Liquidity.MinVolume > 0 {
		liq = append(liq, fmt.Sprintf("min_vol>=%d", leg.Liquidity.MinVolume))
	}
	if leg.Liquidity.MaxSpreadAbs > 0 {
		liq = append(liq, fmt.Sprintf("spread<=%g", leg.Liquidity.MaxSpreadAbs))
	}
	if leg.Liquidity.MaxSpreadPct > 0 {
		liq = append(liq, fmt.Sprintf("spread_pct<=%g%%", leg.Liquidity.MaxSpreadPct*100))
	}
	if len(liq) > 0 {
		return base + ", " + strings.Join(liq, ", ")
	}
	return base
}

func summarizeEvalSkipReason(
	topoLegs []LegSpec,
	legVisited []bool,
	legHadExp []bool,
	legMatched []int,
	legDupSkipped []int,
	combosChecked int,
	rej comboRejectCounts,
) string {
	if combosChecked > 0 {
		noun := "combos"
		if combosChecked == 1 {
			noun = "combo"
		}
		if parts := rej.formatParts(); len(parts) > 0 {
			return fmt.Sprintf("rejected %d %s: %s", combosChecked, noun, strings.Join(parts, ", "))
		}
		return fmt.Sprintf("rejected %d %s", combosChecked, noun)
	}
	for s := len(topoLegs) - 1; s >= 0; s-- {
		if !legVisited[s] || legMatched[s] > 0 {
			continue
		}
		leg := topoLegs[s]
		if !legHadExp[s] {
			return fmt.Sprintf("leg %s: no expiration in DTE %d-%d", leg.ID, leg.DTE.Min, leg.DTE.Max)
		}
		if legDupSkipped[s] > 0 {
			return fmt.Sprintf("leg %s: duplicate contract (%s)", leg.ID, formatLegSelectorDesc(leg))
		}
		return fmt.Sprintf("leg %s: 0 matched (%s)", leg.ID, formatLegSelectorDesc(leg))
	}
	return ""
}

// EvaluateStrategySpec screens option chains using the declarative StrategySpec.
// Note: buying power filtering is NOT performed here (executor enforces BP using final qty).
func EvaluateStrategySpec(
	spec StrategySpec,
	symbol string,
	ctx MarketContext,
	chains map[string][]domain.OptionContract,
) ([]SignalCandidate, error) {
	cands, _, err := EvaluateStrategySpecWithDiagnostics(spec, symbol, ctx, chains)
	return cands, err
}

// EvaluateStrategySpecWithDiagnostics screens option chains using the declarative StrategySpec
// and returns candidate-level filter rejection diagnostics alongside matched candidates.
func EvaluateStrategySpecWithDiagnostics(
	spec StrategySpec,
	symbol string,
	ctx MarketContext,
	chains map[string][]domain.OptionContract,
) ([]SignalCandidate, StrategyEvalDiagnostics, error) {
	var diag StrategyEvalDiagnostics
	spec = NormalizeSpec(spec)
	if err := ValidateSpec(spec); err != nil {
		return nil, diag, err
	}
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}

	type expData struct {
		exp    string
		dte    int
		tYears float64
		chain  *lazyChain
	}
	minDTE, maxDTE := spec.DTEBounds()
	expList := make([]string, 0, len(chains))
	for exp := range chains {
		expList = append(expList, exp)
	}
	sort.Strings(expList)

	enrichedByExp := make(map[string]expData, len(expList))
	orderedExps := make([]expData, 0, len(expList))
	for _, exp := range expList {
		tYears, err := TimeToExpirationYears(exp, ctx.Now)
		if err != nil || tYears <= 0 {
			continue
		}
		dte, err := DaysToExpiration(exp, ctx.Now)
		if err != nil || dte < minDTE || dte > maxDTE {
			continue
		}
		lc := newLazyChain(chains[exp], ctx.UnderlyingPrice, tYears, ctx.rateForDTE(dte), ctx.OverwriteGreeks)
		ed := expData{exp: exp, dte: dte, tYears: tYears, chain: lc}
		enrichedByExp[exp] = ed
		orderedExps = append(orderedExps, ed)
	}
	if len(orderedExps) == 0 {
		diag.SkipReason = "no matching option chains in DTE window"
		return nil, diag, nil
	}

	topoLegs, err := topoSortLegs(spec.Legs)
	if err != nil {
		return nil, diag, err
	}
	origIdxByID := make(map[string]int, len(spec.Legs))
	for i, l := range spec.Legs {
		origIdxByID[l.ID] = i
	}

	pricing := spec.Entry.ValuationMode
	inferredStruct := StrategyType(spec.InferStructure())

	anchorCount := 0
	for _, l := range topoLegs {
		if l.Selector.AnchorLegID == "" {
			anchorCount++
		}
	}
	anchorCap := 30
	if anchorCount >= 2 {
		anchorCap = 12
	}

	var results []SignalCandidate
	legVisited := make([]bool, len(topoLegs))
	legHadExp := make([]bool, len(topoLegs))
	legMatched := make([]int, len(topoLegs))
	legDupSkipped := make([]int, len(topoLegs))
	combosChecked := 0
	var rej comboRejectCounts

	var dfs func(step int, chosen map[string]resolvedLeg)
	dfs = func(step int, chosen map[string]resolvedLeg) {
		if step == len(topoLegs) {
			combosChecked++
			ordered := make([]resolvedLeg, len(spec.Legs))
			for id, rl := range chosen {
				ordered[origIdxByID[id]] = rl
			}
			if !checkShortStrikeOrdering(ordered) {
				rej.add("short_strike_order")
				return
			}
			cand, rejectReason := buildCandidateFromLegsWithReason(spec, symbol, inferredStruct, ctx, ordered, pricing)
			if rejectReason != "" {
				rej.add(rejectReason)
				return
			}
			if eventOK, reason := EvaluateBlackoutEvents(spec.Schedule.BlackoutEvents, ctx.Now, cand.Legs); !eventOK {
				diag.FilterBlockedCount++
				if diag.FilterBlockReason == "" {
					diag.FilterBlockReason = reason
				}
				return
			}
			results = append(results, cand)
			return
		}

		legVisited[step] = true
		leg := topoLegs[step]
		matchingExps := make([]expData, 0, len(orderedExps))
		for _, ed := range orderedExps {
			if ed.dte >= leg.DTE.Min && ed.dte <= leg.DTE.Max {
				matchingExps = append(matchingExps, ed)
			}
		}
		if len(matchingExps) == 0 {
			return
		}

		// If this leg depends on an anchor leg with identical DTE range, stay on the same expiration.
		if leg.Selector.AnchorLegID != "" {
			if anchor, ok := chosen[leg.Selector.AnchorLegID]; ok {
				if leg.DTE.Min == anchor.spec.DTE.Min && leg.DTE.Max == anchor.spec.DTE.Max {
					if ed, exists := enrichedByExp[anchor.exp]; exists {
						matchingExps = []expData{ed}
					} else {
						return
					}
				}
			}
		} else if inferredStruct != "calendar_spread" && len(chosen) > 0 {
			// For same-expiration multi-leg structures (e.g. iron_condor, iron_butterfly,
			// strangle, straddle), independent legs sharing the same DTE range must stay
			// on the same expiration rather than mixing different expirations across wings.
			for _, prev := range chosen {
				if leg.DTE.Min == prev.spec.DTE.Min && leg.DTE.Max == prev.spec.DTE.Max {
					if ed, exists := enrichedByExp[prev.exp]; exists {
						matchingExps = []expData{ed}
					} else {
						return
					}
					break
				}
			}
		}

		legHadExp[step] = true
		for _, ed := range matchingExps {
			picks := selectContractsForLeg(leg, ed.chain, ctx.UnderlyingPrice, chosen, pricing, anchorCap)
			for _, idx := range picks {
				c := ed.chain.raw[idx]
				dup := false
				for _, prev := range chosen {
					if prev.contract.Symbol == c.Symbol {
						dup = true
						break
					}
				}
				if dup {
					legDupSkipped[step]++
					continue
				}
				legMatched[step]++
				chosen[leg.ID] = resolvedLeg{
					spec:     leg,
					contract: c,
					chain:    ed.chain,
					idx:      idx,
					exp:      ed.exp,
					dte:      ed.dte,
					tYears:   ed.tYears,
				}
				dfs(step+1, chosen)
				delete(chosen, leg.ID)
			}
		}
	}

	dfs(0, make(map[string]resolvedLeg, len(spec.Legs)))

	if len(results) == 0 && diag.FilterBlockedCount == 0 {
		diag.SkipReason = summarizeEvalSkipReason(topoLegs, legVisited, legHadExp, legMatched, legDupSkipped, combosChecked, rej)
	}

	sortSpecCandidates(results, spec)
	return results, diag, nil
}

func topoSortLegs(legs []LegSpec) ([]LegSpec, error) {
	byID := make(map[string]LegSpec, len(legs))
	inDeg := make(map[string]int, len(legs))
	children := make(map[string][]string, len(legs))
	for _, l := range legs {
		byID[l.ID] = l
		inDeg[l.ID] = 0
	}
	for _, l := range legs {
		if l.Selector.AnchorLegID != "" {
			inDeg[l.ID]++
			children[l.Selector.AnchorLegID] = append(children[l.Selector.AnchorLegID], l.ID)
		}
	}
	queue := make([]string, 0, len(legs))
	for _, l := range legs {
		if inDeg[l.ID] == 0 {
			queue = append(queue, l.ID)
		}
	}
	out := make([]LegSpec, 0, len(legs))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		out = append(out, byID[id])
		for _, ch := range children[id] {
			inDeg[ch]--
			if inDeg[ch] == 0 {
				queue = append(queue, ch)
			}
		}
	}
	if len(out) != len(legs) {
		return nil, fmt.Errorf("circular leg anchor dependency")
	}
	return out, nil
}

func passLegLiquidity(c domain.OptionContract, liq LegLiquidity, side string, pricing ValuationMode) bool {
	if c.Ask <= 0 && c.Bid <= 0 {
		return false
	}
	if side == "sell" && c.Bid <= 0 {
		return false
	}
	if liq.MinVolume > 0 && c.Volume < liq.MinVolume {
		return false
	}
	px := legPriceForSide(c, side, pricing)
	if px <= 0 && side == "sell" {
		return false
	}
	spread := c.Ask - c.Bid
	if spread < 0 {
		return false
	}
	if liq.MaxSpreadAbs > 0 && spread > liq.MaxSpreadAbs+1e-9 {
		return false
	}
	if liq.MaxSpreadPct > 0 {
		mid := (c.Bid + c.Ask) / 2.0
		if mid <= 0 || spread/mid > liq.MaxSpreadPct+1e-9 {
			return false
		}
	}
	return true
}

func legPriceForSide(c domain.OptionContract, side string, valuation ValuationMode) float64 {
	if valuation == ValuationNatural {
		if side == "sell" {
			return c.Bid
		}
		return c.Ask
	}
	return legMidPriceWithConcession(c.Bid, c.Ask, side, 0)
}

// LegPriceWithConcession prices a leg from its bid/ask midpoint, shifted toward the
// natural side by concession in [0, 1] (0 = exact mid, 1 = natural bid/ask).
// Used for limit entry order pricing independent of signal valuation mode.
func LegPriceWithConcession(bid, ask float64, side string, concession float64) float64 {
	return legMidPriceWithConcession(bid, ask, side, concession)
}

func legMidPriceWithConcession(bid, ask float64, side string, concession float64) float64 {
	var mid float64
	if bid > 0 && ask > 0 {
		mid = (bid + ask) / 2.0
	} else if side == "sell" {
		mid = bid
	} else if ask > 0 {
		mid = ask / 2.0
	} else {
		mid = bid
	}
	if concession <= 0 {
		return mid
	}
	if concession > 1 {
		concession = 1
	}
	if side == "sell" {
		natural := bid
		if natural < 0 {
			natural = 0
		}
		return mid - concession*(mid-natural)
	}
	if ask > 0 {
		return mid + concession*(ask-mid)
	}
	return mid
}

func legPriceForSideWithConcession(c domain.OptionContract, side string, concession float64) float64 {
	return legMidPriceWithConcession(c.Bid, c.Ask, side, concession)
}

func validEntryCredit(strategy StrategyType, netCredit float64) bool {
	switch string(strategy) {
	case "csp", "cc", "strangle", "straddle", "bull_put_spread", "bear_call_spread", "iron_condor", "iron_butterfly":
		return netCredit > 1e-6 && round2(netCredit) > 0
	case "bull_call_spread", "bear_put_spread", "long_call", "long_put", "long_strangle", "long_straddle":
		return netCredit < -1e-6 && round2(-netCredit) > 0
	default:
		return math.Abs(netCredit) > 1e-6
	}
}

func selectContractsForLeg(
	leg LegSpec,
	lc *lazyChain,
	spot float64,
	chosen map[string]resolvedLeg,
	pricing ValuationMode,
	anchorCap int,
) []int {
	sel := leg.Selector
	switch sel.Mode {
	case "delta":
		matches := lc.selectDeltaIndices(leg.Right, sel.MinDelta, sel.MaxDelta, func(c domain.OptionContract) bool {
			return passLegLiquidity(c, leg.Liquidity, leg.Side, pricing)
		})
		target := (sel.MinDelta + sel.MaxDelta) / 2.0
		sort.Slice(matches, func(i, j int) bool {
			di := math.Abs(math.Abs(lc.greeksAt(matches[i]).Delta) - target)
			dj := math.Abs(math.Abs(lc.greeksAt(matches[j]).Delta) - target)
			if math.Abs(di-dj) > 1e-9 {
				return di < dj
			}
			return lc.raw[matches[i]].Strike < lc.raw[matches[j]].Strike
		})
		if len(matches) > anchorCap {
			matches = matches[:anchorCap]
		}
		return matches

	case "atm":
		bestIdx := -1
		bestDist := math.MaxFloat64
		for i := range lc.raw {
			c := lc.raw[i]
			if !strings.EqualFold(c.OptionType, leg.Right) {
				continue
			}
			if !passLegLiquidity(c, leg.Liquidity, leg.Side, pricing) {
				continue
			}
			d := math.Abs(c.Strike - spot)
			if d < bestDist-1e-9 || (math.Abs(d-bestDist) <= 1e-9 && (bestIdx < 0 || c.Strike < lc.raw[bestIdx].Strike)) {
				bestDist = d
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			return nil
		}
		return []int{bestIdx}

	case "offset_from":
		anchor, ok := chosen[sel.AnchorLegID]
		if !ok {
			return nil
		}
		targetStrike := anchor.contract.Strike + sel.StrikeOffset
		bestIdx := -1
		bestErr := math.MaxFloat64
		for i := range lc.raw {
			c := lc.raw[i]
			if !strings.EqualFold(c.OptionType, leg.Right) {
				continue
			}
			// If offset is non-zero, enforce strict sign direction relative to anchor strike.
			if sel.StrikeOffset < 0 && c.Strike >= anchor.contract.Strike {
				continue
			}
			if sel.StrikeOffset > 0 && c.Strike <= anchor.contract.Strike {
				continue
			}
			if !passLegLiquidity(c, leg.Liquidity, leg.Side, pricing) {
				continue
			}
			errDist := math.Abs(c.Strike - targetStrike)
			if errDist > sel.MaxTolerance+1e-9 {
				continue
			}
			if errDist < bestErr-1e-9 || (math.Abs(errDist-bestErr) <= 1e-9 && (bestIdx < 0 || c.Strike < lc.raw[bestIdx].Strike)) {
				bestErr = errDist
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			return nil
		}
		return []int{bestIdx}

	case "delta_from":
		anchor, ok := chosen[sel.AnchorLegID]
		if !ok {
			return nil
		}
		matches := lc.selectDeltaIndices(leg.Right, sel.MinDelta, sel.MaxDelta, func(c domain.OptionContract) bool {
			// For protective wings on same right, ensure wing is further OTM than anchor.
			if strings.EqualFold(leg.Right, anchor.spec.Right) && leg.Side != anchor.spec.Side {
				if leg.Right == "put" && leg.Side == "buy" && c.Strike >= anchor.contract.Strike {
					return false
				}
				if leg.Right == "call" && leg.Side == "buy" && c.Strike <= anchor.contract.Strike {
					return false
				}
			}
			return passLegLiquidity(c, leg.Liquidity, leg.Side, pricing)
		})
		if len(matches) == 0 {
			return nil
		}
		bestIdx := -1
		bestDist := math.MaxFloat64
		target := (sel.MinDelta + sel.MaxDelta) / 2.0
		for _, idx := range matches {
			d := math.Abs(math.Abs(lc.greeksAt(idx).Delta) - target)
			if d < bestDist-1e-9 || (math.Abs(d-bestDist) <= 1e-9 && (bestIdx < 0 || idx < bestIdx)) {
				bestDist = d
				bestIdx = idx
			}
		}
		if bestIdx < 0 {
			return nil
		}
		return []int{bestIdx}
	}
	return nil
}

// checkShortStrikeOrdering ensures that non-ATM short put + short call combinations
// (like Iron Condor / Strangle) keep shortPut.Strike < shortCall.Strike, while
// allowing ATM Iron Butterfly / Straddle to share shortPut.Strike == shortCall.Strike.
func checkShortStrikeOrdering(ordered []resolvedLeg) bool {
	var shortPut, shortCall *resolvedLeg
	for i := range ordered {
		rl := &ordered[i]
		if rl.spec.Side == "sell" && rl.spec.Right == "put" {
			shortPut = rl
		}
		if rl.spec.Side == "sell" && rl.spec.Right == "call" {
			shortCall = rl
		}
	}
	if shortPut != nil && shortCall != nil {
		bothATM := shortPut.spec.Selector.Mode == "atm" && shortCall.spec.Selector.Mode == "atm"
		if bothATM {
			return shortPut.contract.Strike <= shortCall.contract.Strike
		}
		return shortPut.contract.Strike < shortCall.contract.Strike
	}
	return true
}

func buildCandidateFromLegs(
	spec StrategySpec,
	symbol string,
	strategy StrategyType,
	ctx MarketContext,
	ordered []resolvedLeg,
	valuation ValuationMode,
) (SignalCandidate, bool) {
	cand, reason := buildCandidateFromLegsWithReason(spec, symbol, strategy, ctx, ordered, valuation)
	return cand, reason == ""
}

func buildCandidateFromLegsWithReason(
	spec StrategySpec,
	symbol string,
	strategy StrategyType,
	ctx MarketContext,
	ordered []resolvedLeg,
	valuation ValuationMode,
) (SignalCandidate, string) {
	legs := make([]Leg, len(ordered))
	netCredit := 0.0
	limitCredit := 0.0
	nearestDTE := ordered[0].dte
	nearestExp := ordered[0].exp
	nearestT := ordered[0].tYears
	crossExp := false

	isLimitEntry := strings.EqualFold(spec.Entry.OrderType, "limit")
	concession := 0.0
	if isLimitEntry {
		concession = spec.Entry.PriceConcession
		if concession < 0 {
			concession = 0
		} else if concession > 1 {
			concession = 1
		}
	}

	for i, rl := range ordered {
		c := rl.contract
		mid := (c.Bid + c.Ask) / 2.0
		px := legPriceForSide(c, rl.spec.Side, valuation)
		qtyRatio := rl.spec.QtyRatio
		if qtyRatio <= 0 {
			qtyRatio = 1
		}
		ratio := float64(qtyRatio)
		limitPx := px
		if isLimitEntry {
			limitPx = legPriceForSideWithConcession(c, rl.spec.Side, concession)
		}
		if rl.spec.Side == "sell" {
			netCredit += px * ratio
			limitCredit += limitPx * ratio
		} else {
			netCredit -= px * ratio
			limitCredit -= limitPx * ratio
		}
		if rl.dte < nearestDTE || (rl.dte == nearestDTE && rl.exp < nearestExp) {
			nearestDTE = rl.dte
			nearestExp = rl.exp
			nearestT = rl.tYears
		}
		if rl.exp != ordered[0].exp {
			crossExp = true
		}
		legs[i] = Leg{
			Action:            rl.spec.Side,
			OptionType:        rl.spec.Right,
			Strike:            c.Strike,
			Expiration:        rl.exp,
			ContractSymbol:    c.Symbol,
			Quantity:          qtyRatio,
			Bid:               c.Bid,
			Ask:               c.Ask,
			Mid:               mid,
			OpenInterest:      c.OpenInterest,
			Volume:            c.Volume,
			MinPriceIncrement: c.MinPriceIncrement,
		}
	}

	// Reject impossible sign inversions caused by wide/one-sided quotes on valuation or
	// by an aggressive limit price_concession (e.g. a credit spread flipping into a net debit at its limit price).
	if !validEntryCredit(strategy, netCredit) {
		return SignalCandidate{}, "invalid_credit"
	}
	if isLimitEntry && !validEntryCredit(strategy, limitCredit) {
		return SignalCandidate{}, "invalid_limit_credit"
	}

	// Determine if this is a credit or debit structure based on netCredit sign.
	isCredit := netCredit > 0

	// Constraints on net credit / debit.
	if spec.Constraints.MinNetCredit > 0 && netCredit < spec.Constraints.MinNetCredit-1e-9 {
		return SignalCandidate{}, "min_net_credit"
	}
	if spec.Constraints.MaxNetDebit > 0 {
		if isCredit || (-netCredit) > spec.Constraints.MaxNetDebit+1e-9 {
			return SignalCandidate{}, "max_net_debit"
		}
	}

	// Compute Collateral, MaxProfit, MaxLoss, Breakevens, and wing width.
	collateral, maxProfit, maxLoss, breakevens, maxWingWidth := computeGenericRiskMetrics(
		strategy, legs, netCredit, ctx.UnderlyingPrice, ctx.CostBasis, crossExp,
	)
	if collateral <= 0 {
		return SignalCandidate{}, "invalid_collateral"
	}

	if spec.Constraints.MinCreditToWidth > 0 {
		if maxWingWidth <= 0 || !isCredit || (netCredit/maxWingWidth) < spec.Constraints.MinCreditToWidth-1e-9 {
			return SignalCandidate{}, "min_credit_to_width"
		}
	}

	// Annualized return on collateral.
	effDTE := EffectiveAnnualizedDTE(nearestDTE)
	basisProfit := maxProfit
	if isCredit {
		basisProfit = netCredit * 100.0
	}
	annReturn := (basisProfit / collateral) * (365.0 / float64(effDTE))
	if spec.Constraints.MinAnnualReturn > 0 && annReturn < spec.Constraints.MinAnnualReturn-1e-9 {
		return SignalCandidate{}, "min_annual_return"
	}

	// Defer leg Greeks resolution until all price/credit/collateral/return constraints pass.
	for i, rl := range ordered {
		if rl.chain != nil {
			g := rl.chain.greeksAt(rl.idx)
			legs[i].Delta = g.Delta
			legs[i].Theta = g.Theta
			legs[i].IV = g.MidIV
		} else {
			legs[i].Delta = rl.contract.Greeks.Delta
			legs[i].Theta = rl.contract.Greeks.Theta
			legs[i].IV = rl.contract.Greeks.MidIV
		}
	}

	pop := computeGenericPOP(legs, ctx.UnderlyingPrice, netCredit, breakevens, nearestT, ctx.rateForDTE(nearestDTE), isCredit)
	if spec.Constraints.MinPOP > 0 && pop < spec.Constraints.MinPOP-1e-9 {
		return SignalCandidate{}, "min_pop"
	}

	payoff := buildGenericPayoffSeries(legs, ctx.UnderlyingPrice, netCredit, crossExp)

	cand := SignalCandidate{
		Symbol:           strings.ToUpper(strings.TrimSpace(symbol)),
		Strategy:         strategy,
		Expiration:       nearestExp,
		DTE:              nearestDTE,
		Legs:             legs,
		NetCredit:        round4(netCredit),
		Collateral:       round2(collateral),
		MaxProfit:        round2(maxProfit),
		MaxLoss:          round2(maxLoss),
		Breakevens:       breakevens,
		AnnualizedReturn: annReturn,
		POP:              pop,
		SufficientBP:     !ctx.HasAccountBP || collateral <= ctx.OptionBP,
		Payoff:           payoff,
	}
	return cand, ""
}

// ComputeRiskMetricsForEntryCredit recomputes per-package collateral, max profit, and max loss
// using the signed per-share entry net credit (>0 credit, <0 debit). Returned values are total USD
// for one strategy package.
func ComputeRiskMetricsForEntryCredit(
	strategy StrategyType,
	legs []Leg,
	spot float64,
	costBasis float64,
	crossExp bool,
	netCredit float64,
) (collateral, maxProfit, maxLoss float64) {
	collateral, maxProfit, maxLoss, _, _ = computeGenericRiskMetrics(strategy, legs, netCredit, spot, costBasis, crossExp)
	return round2(collateral), round2(maxProfit), round2(maxLoss)
}

func computeGenericRiskMetrics(
	strategy StrategyType,
	legs []Leg,
	netCredit float64,
	spot float64,
	costBasis float64,
	crossExp bool,
) (collateral, maxProfit, maxLoss float64, breakevens []float64, maxWingWidth float64) {
	// Cross-expiration (e.g. Calendar Spread): debit defines max loss & collateral.
	if crossExp {
		if netCredit < 0 {
			debit := (-netCredit) * 100.0
			collateral = debit
			maxLoss = debit
			maxProfit = debit // conservative estimate for calendar spread
		} else {
			collateral = spot * 20.0
			maxProfit = netCredit * 100.0
			maxLoss = collateral
		}
		return collateral, maxProfit, maxLoss, nil, 0
	}

	// Single-leg CC with held stock.
	if strategy == StrategyCC && len(legs) == 1 {
		basis := costBasis
		if basis <= 0 {
			basis = spot
		}
		collateral = basis * 100.0
		maxProfit = ((legs[0].Strike - basis) + netCredit) * 100.0
		if maxProfit < netCredit*100.0 {
			maxProfit = netCredit * 100.0
		}
		maxLoss = math.Max(0, (basis-netCredit)*100.0)
		return collateral, maxProfit, maxLoss, []float64{round2(basis - netCredit)}, 0
	}

	// Single-leg CSP.
	if strategy == StrategyCSP && len(legs) == 1 {
		k := legs[0].Strike
		collateral = k * 100.0
		maxProfit = netCredit * 100.0
		maxLoss = math.Max(0, (k-netCredit)*100.0)
		return collateral, maxProfit, maxLoss, []float64{round2(k - netCredit)}, 0
	}

	// Compute wing widths for credit-to-width checks.
	var shortPutK, longPutK, shortCallK, longCallK float64
	for _, l := range legs {
		switch {
		case l.Action == "sell" && l.OptionType == "put":
			shortPutK = l.Strike
		case l.Action == "buy" && l.OptionType == "put":
			longPutK = l.Strike
		case l.Action == "sell" && l.OptionType == "call":
			shortCallK = l.Strike
		case l.Action == "buy" && l.OptionType == "call":
			longCallK = l.Strike
		}
	}
	if shortPutK > 0 && longPutK > 0 {
		w := math.Abs(shortPutK - longPutK)
		if w > maxWingWidth {
			maxWingWidth = w
		}
	}
	if shortCallK > 0 && longCallK > 0 {
		w := math.Abs(longCallK - shortCallK)
		if w > maxWingWidth {
			maxWingWidth = w
		}
	}

	// General piecewise-linear expiration payoff evaluation across all critical strikes.
	strikeSet := map[float64]struct{}{0: {}}
	maxK := spot
	for _, l := range legs {
		strikeSet[l.Strike] = struct{}{}
		if l.Strike > maxK {
			maxK = l.Strike
		}
	}
	highProbe := math.Max(maxK*2.0, spot*2.0)
	if highProbe <= maxK {
		highProbe = maxK + 100
	}
	strikeSet[highProbe] = struct{}{}

	pts := make([]float64, 0, len(strikeSet))
	for k := range strikeSet {
		pts = append(pts, k)
	}
	sort.Float64s(pts)

	evalPL := func(s float64) float64 {
		pl := netCredit
		for _, l := range legs {
			ratio := float64(l.Quantity)
			if ratio <= 0 {
				ratio = 1
			}
			var intr float64
			if l.OptionType == "call" {
				intr = math.Max(0, s-l.Strike)
			} else {
				intr = math.Max(0, l.Strike-s)
			}
			if l.Action == "buy" {
				pl += intr * ratio
			} else {
				pl -= intr * ratio
			}
		}
		return pl * 100.0
	}

	minPL := math.MaxFloat64
	maxPL := -math.MaxFloat64
	prevS := pts[0]
	prevPL := evalPL(prevS)
	if prevPL < minPL {
		minPL = prevPL
	}
	if prevPL > maxPL {
		maxPL = prevPL
	}
	for _, s := range pts[1:] {
		curPL := evalPL(s)
		if curPL < minPL {
			minPL = curPL
		}
		if curPL > maxPL {
			maxPL = curPL
		}
		if (prevPL < 0 && curPL > 0) || (prevPL > 0 && curPL < 0) {
			frac := -prevPL / (curPL - prevPL)
			be := prevS + frac*(s-prevS)
			breakevens = append(breakevens, round2(be))
		}
		prevS = s
		prevPL = curPL
	}

	// Check upside net call slope (undefined upside risk for naked short calls / strangles / straddles).
	netCallSlope := 0
	for _, l := range legs {
		if l.OptionType == "call" {
			ratio := l.Quantity
			if ratio <= 0 {
				ratio = 1
			}
			if l.Action == "buy" {
				netCallSlope += ratio
			} else {
				netCallSlope -= ratio
			}
		}
	}

	maxProfit = math.Max(0, maxPL)
	if netCallSlope < 0 {
		// Undefined upside risk (strangle/straddle/naked call): use 20% Reg-T style collateral.
		ref := math.Max(spot, shortPutK)
		if ref <= 0 {
			ref = maxK
		}
		collateral = ref * 0.20 * 100.0
		maxLoss = collateral
	} else {
		maxLoss = math.Max(0, -minPL)
		collateral = maxLoss
	}

	return collateral, maxProfit, maxLoss, breakevens, maxWingWidth
}

func computeGenericPOP(legs []Leg, spot, netCredit float64, breakevens []float64, tYears, r float64, isCredit bool) float64 {
	if spot <= 0 || tYears <= 0 || len(breakevens) == 0 {
		return 0.5
	}
	ivSum, ivCnt := 0.0, 0
	for _, l := range legs {
		if l.IV > 0 {
			ivSum += l.IV
			ivCnt++
		}
	}
	avgSigma := 0.30
	if ivCnt > 0 {
		avgSigma = ivSum / float64(ivCnt)
	}
	shortSideIV := func(optType string) float64 {
		sum, cnt := 0.0, 0
		for _, l := range legs {
			if strings.EqualFold(l.Action, "sell") && strings.EqualFold(l.OptionType, optType) && l.IV > 0 {
				sum += l.IV
				cnt++
			}
		}
		if cnt > 0 {
			return sum / float64(cnt)
		}
		return avgSigma
	}
	if len(breakevens) == 1 {
		be := breakevens[0]
		hasPut, hasCall := false, false
		for _, l := range legs {
			if strings.EqualFold(l.OptionType, "put") {
				hasPut = true
			} else if strings.EqualFold(l.OptionType, "call") {
				hasCall = true
			}
		}
		sigma := avgSigma
		switch {
		case hasPut && !hasCall:
			sigma = shortSideIV("put")
		case hasCall && !hasPut:
			sigma = shortSideIV("call")
		case be <= spot:
			sigma = shortSideIV("put")
		default:
			sigma = shortSideIV("call")
		}
		pAbove := probAbove(spot, be, tYears, r, sigma)
		// Check whether payoff is positive above or below breakeven.
		abovePL := netCredit
		sTest := be * 1.10
		for _, l := range legs {
			var intr float64
			if l.OptionType == "call" {
				intr = math.Max(0, sTest-l.Strike)
			} else {
				intr = math.Max(0, l.Strike-sTest)
			}
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			if l.Action == "buy" {
				abovePL += intr * float64(q)
			} else {
				abovePL -= intr * float64(q)
			}
		}
		if abovePL >= 0 {
			return pAbove
		}
		return 1.0 - pAbove
	}
	if len(breakevens) == 2 {
		pLow := probAbove(spot, breakevens[0], tYears, r, shortSideIV("put"))
		pHigh := probAbove(spot, breakevens[1], tYears, r, shortSideIV("call"))
		pBetween := math.Max(0, pLow-pHigh)
		if isCredit {
			return pBetween
		}
		return 1.0 - pBetween
	}
	return 0.5
}

func probAbove(spot, target, tYears, r, sigma float64) float64 {
	if spot <= 0 || target <= 0 || tYears <= 0 || sigma <= 0 {
		return 0.5
	}
	d2 := (math.Log(spot/target) + (r-0.5*sigma*sigma)*tYears) / (sigma * math.Sqrt(tYears))
	return normCDF(d2)
}

func buildGenericPayoffSeries(legs []Leg, spot, netCredit float64, crossExp bool) []PayoffPoint {
	if crossExp || spot <= 0 || len(legs) == 0 {
		return nil
	}
	lo := spot * 0.90
	hi := spot * 1.10
	for _, l := range legs {
		if l.Strike*0.97 < lo {
			lo = l.Strike * 0.97
		}
		if l.Strike*1.03 > hi {
			hi = l.Strike * 1.03
		}
	}
	const steps = 24
	step := (hi - lo) / float64(steps)
	out := make([]PayoffPoint, 0, steps+1)
	for i := 0; i <= steps; i++ {
		s := lo + float64(i)*step
		pl := netCredit
		for _, l := range legs {
			var intr float64
			if l.OptionType == "call" {
				intr = math.Max(0, s-l.Strike)
			} else {
				intr = math.Max(0, l.Strike-s)
			}
			if l.Action == "buy" {
				pl += intr
			} else {
				pl -= intr
			}
		}
		out = append(out, PayoffPoint{Price: round2(s), PL: round2(pl * 100.0)})
	}
	return out
}

func sortSpecCandidates(results []SignalCandidate, spec StrategySpec) {
	if len(results) < 2 {
		return
	}
	const eps = 1e-9
	mode := spec.Constraints.RankBy
	if mode == "" {
		mode = RankRiskAdjusted
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]
		switch mode {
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
		case RankTargetFit:
			da := specTargetFitDistance(a, spec)
			db := specTargetFitDistance(b, spec)
			if math.Abs(da-db) > eps {
				return da < db
			}
			if math.Abs(a.AnnualizedReturn-b.AnnualizedReturn) > eps {
				return a.AnnualizedReturn > b.AnnualizedReturn
			}
		default: // RankRiskAdjusted
			sa := a.POP * a.AnnualizedReturn
			sb := b.POP * b.AnnualizedReturn
			if math.Abs(sa-sb) > eps {
				return sa > sb
			}
		}
		spA := avgLegSpreadPct(a.Legs)
		spB := avgLegSpreadPct(b.Legs)
		if math.Abs(spA-spB) > eps {
			return spA < spB
		}
		if a.Expiration != b.Expiration {
			return a.Expiration < b.Expiration
		}
		if len(a.Legs) > 0 && len(b.Legs) > 0 && math.Abs(a.Legs[0].Strike-b.Legs[0].Strike) > eps {
			return a.Legs[0].Strike < b.Legs[0].Strike
		}
		return a.NetCredit > b.NetCredit
	})
}

func avgLegSpreadPct(legs []Leg) float64 {
	if len(legs) == 0 {
		return 0
	}
	sum := 0.0
	for _, l := range legs {
		mid := l.Mid
		if mid <= 0 {
			mid = (l.Bid + l.Ask) / 2.0
		}
		if mid > 0 {
			sum += (l.Ask - l.Bid) / mid
		}
	}
	return sum / float64(len(legs))
}

func specTargetFitDistance(c SignalCandidate, spec StrategySpec) float64 {
	total := 0.0
	for i, legSpec := range spec.Legs {
		if i >= len(c.Legs) {
			break
		}
		if legSpec.Selector.Mode == "delta" {
			target := (legSpec.Selector.MinDelta + legSpec.Selector.MaxDelta) / 2.0
			total += math.Abs(math.Abs(c.Legs[i].Delta) - target)
		}
	}
	return total
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func inDeltaRange(g domain.Greeks, minD, maxD float64) bool {
	if math.IsNaN(g.Delta) || math.IsNaN(g.MidIV) {
		return false
	}
	if g.Delta == 0 && g.MidIV == 0 {
		return false
	}
	d := math.Abs(g.Delta)
	if minD > 0 && d < minD {
		return false
	}
	if maxD > 0 && d > maxD {
		return false
	}
	return true
}
