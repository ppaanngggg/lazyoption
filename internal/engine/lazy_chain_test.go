package engine

import (
	"fmt"
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

// buildSynthetic300Chain creates a deterministic 300-contract option chain (150 calls + 150 puts)
// around spot with realistic skew, zero-bid far-OTM contracts, deep ITM contracts, illiquid quotes,
// and optional deterministic quote noise to exercise the binary-search expansion guard.
func buildSynthetic300Chain(symbol, exp string, spot, tYears, r float64, addNoise bool) []domain.OptionContract {
	const numStrikes = 150
	contracts := make([]domain.OptionContract, 0, numStrikes*2)
	startStrike := spot - 75.0
	for i := 0; i < numStrikes; i++ {
		strike := startStrike + float64(i)*1.0
		moneyness := (strike - spot) / spot
		// Realistic volatility smile/skew.
		iv := 0.22 - 0.35*moneyness + 0.80*moneyness*moneyness
		if iv < 0.08 {
			iv = 0.08
		}
		if iv > 1.20 {
			iv = 1.20
		}
		if addNoise && i%7 == 0 {
			iv += 0.03
		} else if addNoise && i%11 == 0 {
			iv -= 0.025
		}

		for _, right := range []string{"put", "call"} {
			mid := BSPrice(right, spot, strike, tYears, r, iv)
			bid := math.Max(0, mid-0.05)
			ask := mid + 0.05
			vol := int64(250)

			// Inject realistic edge cases:
			// 1. Zero-bid far-OTM contracts
			if mid < 0.04 {
				bid = 0
				ask = 0.02
			}
			// 2. Deep ITM trading slightly below intrinsic (triggers IV-failure intrinsic-delta fallback)
			if right == "put" && strike >= spot+55 {
				bid = math.Max(0.01, (strike-spot)-0.50)
				ask = bid + 0.10
			}
			if right == "call" && strike <= spot-55 {
				bid = math.Max(0.01, (spot-strike)-0.50)
				ask = bid + 0.10
			}
			// 3. Illiquid wide-spread / zero-volume contracts
			if i%13 == 0 {
				vol = 0
				ask = bid + 5.0
			}

			sym := fmt.Sprintf("%s_%s_%s_%.0f", symbol, exp, right[:1], strike)
			contracts = append(contracts, domain.OptionContract{
				Symbol:         sym,
				Underlying:     symbol,
				OptionType:     right,
				Strike:         strike,
				ExpirationDate: exp,
				Bid:            math.Round(bid*100) / 100,
				Ask:            math.Round(ask*100) / 100,
				Last:           math.Round(mid*100) / 100,
				Volume:         vol,
				OpenInterest:   500,
			})
		}
	}
	return contracts
}

func assertCandidatesEquivalent(t *testing.T, name string, eager, lazy []SignalCandidate) {
	t.Helper()
	if len(eager) != len(lazy) {
		t.Fatalf("%s: candidate count mismatch: eager=%d lazy=%d", name, len(eager), len(lazy))
	}
	for i := range eager {
		e, l := eager[i], lazy[i]
		if e.Expiration != l.Expiration || e.DTE != l.DTE || len(e.Legs) != len(l.Legs) {
			t.Fatalf("%s[%d]: metadata mismatch eager=(%s,%d,%d legs) lazy=(%s,%d,%d legs)",
				name, i, e.Expiration, e.DTE, len(e.Legs), l.Expiration, l.DTE, len(l.Legs))
		}
		if math.Abs(e.NetCredit-l.NetCredit) > 1e-6 || math.Abs(e.POP-l.POP) > 1e-5 || math.Abs(e.AnnualizedReturn-l.AnnualizedReturn) > 1e-5 {
			t.Fatalf("%s[%d]: metrics mismatch eager=(credit=%.4f pop=%.5f ann=%.5f) lazy=(credit=%.4f pop=%.5f ann=%.5f)",
				name, i, e.NetCredit, e.POP, e.AnnualizedReturn, l.NetCredit, l.POP, l.AnnualizedReturn)
		}
		for j := range e.Legs {
			el, ll := e.Legs[j], l.Legs[j]
			if el.ContractSymbol != ll.ContractSymbol || el.Strike != ll.Strike {
				t.Fatalf("%s[%d].Leg[%d]: contract mismatch eager=%s lazy=%s", name, i, j, el.ContractSymbol, ll.ContractSymbol)
			}
			if math.Abs(el.Delta-ll.Delta) > 1e-5 || math.Abs(el.IV-ll.IV) > 1e-5 || math.Abs(el.Theta-ll.Theta) > 1e-5 {
				t.Fatalf("%s[%d].Leg[%d]: greeks mismatch eager=(d=%.6f iv=%.6f th=%.6f) lazy=(d=%.6f iv=%.6f th=%.6f)",
					name, i, j, el.Delta, el.IV, el.Theta, ll.Delta, ll.IV, ll.Theta)
			}
		}
	}
}

func TestLazyChainEquivalenceVsEager(t *testing.T) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp1 := "2025-06-20" // 18 DTE
	exp2 := "2025-07-03" // 31 DTE
	spot := 500.0
	rate := 0.045

	t1, err := TimeToExpirationYears(exp1, now)
	if err != nil {
		t.Fatalf("t1: %v", err)
	}
	t2, err := TimeToExpirationYears(exp2, now)
	if err != nil {
		t.Fatalf("t2: %v", err)
	}

	rawChains := map[string][]domain.OptionContract{
		exp1: buildSynthetic300Chain("SPY", exp1, spot, t1, rate, true),
		exp2: buildSynthetic300Chain("SPY", exp2, spot, t2, rate, true),
	}
	eagerChains := map[string][]domain.OptionContract{
		exp1: EnrichChainGreeksWithTime(rawChains[exp1], spot, t1, rate, true),
		exp2: EnrichChainGreeksWithTime(rawChains[exp2], spot, t2, rate, true),
	}

	eagerCtx := MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    rate,
		OverwriteGreeks: false,
		Now:             now,
	}
	lazyCtx := MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    rate,
		OverwriteGreeks: true,
		Now:             now,
	}

	specs := []struct {
		name string
		spec StrategySpec
	}{
		{
			name: "csp",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{{
					ID:       "short_put",
					Side:     "sell",
					Right:    "put",
					QtyRatio: 1,
					DTE:      DTERange{Min: 10, Max: 40},
					Selector: LegSelector{Mode: "delta", MinDelta: 0.18, MaxDelta: 0.30},
					Liquidity: LegLiquidity{
						MinVolume:    10,
						MaxSpreadAbs: 1.0,
					},
				}},
			},
		},
		{
			name: "bull_put_spread",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "short_put",
						Side:      "sell",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta", MinDelta: 0.20, MaxDelta: 0.30},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_put",
						Side:      "buy",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -5, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
				},
			},
		},
		{
			name: "bear_call_spread",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "short_call",
						Side:      "sell",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta", MinDelta: 0.20, MaxDelta: 0.30},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_call",
						Side:      "buy",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 5, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
				},
			},
		},
		{
			name: "iron_condor",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "short_put",
						Side:      "sell",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.22},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_put",
						Side:      "buy",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -5, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "short_call",
						Side:      "sell",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.22},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_call",
						Side:      "buy",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 5, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
				},
			},
		},
		{
			name: "iron_butterfly",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "short_put",
						Side:      "sell",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "atm"},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_put",
						Side:      "buy",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -10, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "short_call",
						Side:      "sell",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "atm"},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_call",
						Side:      "buy",
						Right:     "call",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 10, MaxTolerance: 1},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
				},
			},
		},
		{
			name: "delta_from",
			spec: StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "short_put",
						Side:      "sell",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta", MinDelta: 0.25, MaxDelta: 0.32},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
					{
						ID:        "long_put",
						Side:      "buy",
						Right:     "put",
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 40},
						Selector:  LegSelector{Mode: "delta_from", AnchorLegID: "short_put", MinDelta: 0.08, MaxDelta: 0.14},
						Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
					},
				},
			},
		},
	}

	for _, tc := range specs {
		t.Run(tc.name, func(t *testing.T) {
			eagerRes, err := EvaluateStrategySpec(tc.spec, "SPY", eagerCtx, eagerChains)
			if err != nil {
				t.Fatalf("eager err: %v", err)
			}
			lazyRes, err := EvaluateStrategySpec(tc.spec, "SPY", lazyCtx, rawChains)
			if err != nil {
				t.Fatalf("lazy err: %v", err)
			}
			if len(eagerRes) == 0 {
				t.Fatalf("%s: expected non-empty candidates", tc.name)
			}
			assertCandidatesEquivalent(t, tc.name, eagerRes, lazyRes)
		})
	}

	// Verify VolRegime equivalence.
	eagerSnap := NewMarketSnapshot("SPY", now, spot, spot, now, nil, eagerChains, rate)
	lazySnap := NewMarketSnapshot("SPY", now, spot, spot, now, nil, rawChains, rate)
	lazySnap.OverwriteGreeks = true

	eIV, eEM, eOK := eagerSnap.VolRegime()
	lIV, lEM, lOK := lazySnap.VolRegime()
	if !eOK || !lOK {
		t.Fatalf("vol_regime: expected ok=true, got eager=%v lazy=%v", eOK, lOK)
	}
	if math.Abs(eIV-lIV) > 1e-6 || math.Abs(eEM-lEM) > 1e-6 {
		t.Fatalf("vol_regime mismatch: eager=(iv=%.6f em=%.6f) lazy=(iv=%.6f em=%.6f)", eIV, eEM, lIV, lEM)
	}

	// Verify caller's raw slice was never mutated.
	for exp, chain := range rawChains {
		for i, c := range chain {
			if c.Greeks.Delta != 0 || c.Greeks.MidIV != 0 {
				t.Fatalf("raw chain %s[%d] was mutated: %+v", exp, i, c.Greeks)
			}
		}
	}
}

func TestLazyChainCallCounts(t *testing.T) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp := "2025-06-20"
	spot := 500.0
	rate := 0.045
	tYears, err := TimeToExpirationYears(exp, now)
	if err != nil {
		t.Fatalf("tYears: %v", err)
	}

	raw := buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false)
	chains := map[string][]domain.OptionContract{exp: raw}

	// 1. VolRegime evaluates at most 2 contracts (1 ATM call + 1 ATM put).
	snap := NewMarketSnapshot("SPY", now, spot, spot, now, nil, chains, rate)
	snap.OverwriteGreeks = true
	iv, em, ok := snap.VolRegime()
	if !ok || iv <= 0 || em <= 0 {
		t.Fatalf("VolRegime failed: iv=%v em=%v ok=%v", iv, em, ok)
	}
	if snap.volRegimeEvals > 2 {
		t.Fatalf("VolRegime evals = %d, want <= 2", snap.volRegimeEvals)
	}

	// 2. Delta selector on 300-contract chain evaluates far fewer contracts than full chain.
	lc := newLazyChain(raw, spot, tYears, rate, true)
	matches := lc.selectDeltaIndices("put", 0.20, 0.25, func(c domain.OptionContract) bool {
		return passLegLiquidity(c, LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0}, "sell", ValuationMid)
	})
	if len(matches) == 0 {
		t.Fatalf("expected non-empty delta matches")
	}
	if lc.evalCount >= 40 {
		t.Fatalf("delta binary search evaluated %d contracts on 300-contract chain, want << 300 (< 40)", lc.evalCount)
	}

	// 3. Iron butterfly (ATM + offset_from): 0 BS calls during leg selection, exactly 4 on final candidate.
	lcBfly := newLazyChain(raw, spot, tYears, rate, true)
	chosen := make(map[string]resolvedLeg)
	spLeg := LegSpec{ID: "sp", Side: "sell", Right: "put", QtyRatio: 1, Selector: LegSelector{Mode: "atm"}}
	lpLeg := LegSpec{ID: "lp", Side: "buy", Right: "put", QtyRatio: 1, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "sp", StrikeOffset: -10, MaxTolerance: 1}}
	scLeg := LegSpec{ID: "sc", Side: "sell", Right: "call", QtyRatio: 1, Selector: LegSelector{Mode: "atm"}}
	lcLeg := LegSpec{ID: "lc", Side: "buy", Right: "call", QtyRatio: 1, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "sc", StrikeOffset: 10, MaxTolerance: 1}}

	spPicks := selectContractsForLeg(spLeg, lcBfly, spot, chosen, ValuationMid, 12)
	chosen["sp"] = resolvedLeg{spec: spLeg, contract: raw[spPicks[0]], chain: lcBfly, idx: spPicks[0], exp: exp, dte: 18, tYears: tYears}
	lpPicks := selectContractsForLeg(lpLeg, lcBfly, spot, chosen, ValuationMid, 12)
	chosen["lp"] = resolvedLeg{spec: lpLeg, contract: raw[lpPicks[0]], chain: lcBfly, idx: lpPicks[0], exp: exp, dte: 18, tYears: tYears}
	scPicks := selectContractsForLeg(scLeg, lcBfly, spot, chosen, ValuationMid, 12)
	chosen["sc"] = resolvedLeg{spec: scLeg, contract: raw[scPicks[0]], chain: lcBfly, idx: scPicks[0], exp: exp, dte: 18, tYears: tYears}
	lcPicks := selectContractsForLeg(lcLeg, lcBfly, spot, chosen, ValuationMid, 12)
	chosen["lc"] = resolvedLeg{spec: lcLeg, contract: raw[lcPicks[0]], chain: lcBfly, idx: lcPicks[0], exp: exp, dte: 18, tYears: tYears}

	if lcBfly.evalCount != 0 {
		t.Fatalf("ATM/offset_from leg selection should do 0 BS evals, got %d", lcBfly.evalCount)
	}
	ordered := []resolvedLeg{chosen["sp"], chosen["lp"], chosen["sc"], chosen["lc"]}
	_, ok = buildCandidateFromLegs(
		NormalizeSpec(StrategySpec{Symbols: []string{"SPY"}, Legs: []LegSpec{spLeg, lpLeg, scLeg, lcLeg}}),
		"SPY",
		"iron_butterfly",
		MarketContext{UnderlyingPrice: spot, RiskFreeRate: rate, OverwriteGreeks: true, Now: now},
		ordered,
		ValuationMid,
	)
	if !ok {
		t.Fatalf("expected iron_butterfly candidate to build")
	}
	if lcBfly.evalCount != 4 {
		t.Fatalf("iron_butterfly evalCount = %d, want 4", lcBfly.evalCount)
	}

	// 4. Failed IV solve is memoized (0 recomputations on repeated calls).
	badChain := []domain.OptionContract{{
		Symbol:     "BAD_PUT",
		OptionType: "put",
		Strike:     500,
		Bid:        0,
		Ask:        0,
		Last:       0,
	}}
	lcBad := newLazyChain(badChain, spot, tYears, rate, true)
	g1 := lcBad.greeksAt(0)
	g2 := lcBad.greeksAt(0)
	if g1.Delta != 0 || g2.Delta != 0 {
		t.Fatalf("expected zero Greeks for failed IV, got %+v / %+v", g1, g2)
	}
	if lcBad.evalCount != 1 {
		t.Fatalf("failed IV should be evaluated once and cached, got evalCount=%d", lcBad.evalCount)
	}
}

func TestLazyChainOverwriteGreeksAndRateForDTE(t *testing.T) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	expShort := "2025-06-20" // 18 DTE
	expLong := "2025-07-18"  // 46 DTE
	spot := 500.0
	tShort, _ := TimeToExpirationYears(expShort, now)
	tLong, _ := TimeToExpirationYears(expLong, now)

	// Pre-populate bogus Greeks on a contract to verify OverwriteGreeks false vs true.
	c := domain.OptionContract{
		Symbol:         "SPY_TEST_P490",
		OptionType:     "put",
		Strike:         490,
		ExpirationDate: expShort,
		Bid:            5.0,
		Ask:            5.2,
		Volume:         100,
		Greeks:         domain.Greeks{Delta: -0.77, MidIV: 0.99},
	}
	lcKeep := newLazyChain([]domain.OptionContract{c}, spot, tShort, 0.045, false)
	gKeep := lcKeep.greeksAt(0)
	if gKeep.Delta != -0.77 || gKeep.MidIV != 0.99 || lcKeep.evalCount != 0 {
		t.Fatalf("OverwriteGreeks=false should preserve pre-populated Greeks, got %+v evals=%d", gKeep, lcKeep.evalCount)
	}

	lcOver := newLazyChain([]domain.OptionContract{c}, spot, tShort, 0.045, true)
	gOver := lcOver.greeksAt(0)
	if math.Abs(gOver.Delta-(-0.77)) < 0.05 || lcOver.evalCount != 1 {
		t.Fatalf("OverwriteGreeks=true should recompute Greeks from raw quotes, got %+v evals=%d", gOver, lcOver.evalCount)
	}

	// Verify RateForDTE applies distinct rates per expiration.
	chains := map[string][]domain.OptionContract{
		expShort: buildSynthetic300Chain("SPY", expShort, spot, tShort, 0.02, false),
		expLong:  buildSynthetic300Chain("SPY", expLong, spot, tLong, 0.08, false),
	}
	spec := StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []LegSpec{{
			ID:        "sp",
			Side:      "sell",
			Right:     "put",
			QtyRatio:  1,
			DTE:       DTERange{Min: 10, Max: 60},
			Selector:  LegSelector{Mode: "atm"},
			Liquidity: LegLiquidity{MinVolume: 10},
		}},
	}
	resConst, err := EvaluateStrategySpec(spec, "SPY", MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    0.02,
		OverwriteGreeks: true,
		Now:             now,
	}, chains)
	if err != nil || len(resConst) != 2 {
		t.Fatalf("resConst: len=%d err=%v", len(resConst), err)
	}
	resCurve, err := EvaluateStrategySpec(spec, "SPY", MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    0.02,
		RateForDTE: func(dte int) float64 {
			if dte > 30 {
				return 0.08
			}
			return 0.02
		},
		OverwriteGreeks: true,
		Now:             now,
	}, chains)
	if err != nil || len(resCurve) != 2 {
		t.Fatalf("resCurve: len=%d err=%v", len(resCurve), err)
	}
	// Find the expLong candidate in both and verify POP / IV differ due to the 8% vs 2% rate.
	var longConst, longCurve SignalCandidate
	for _, cand := range resConst {
		if cand.Expiration == expLong {
			longConst = cand
		}
	}
	for _, cand := range resCurve {
		if cand.Expiration == expLong {
			longCurve = cand
		}
	}
	if math.Abs(longConst.POP-longCurve.POP) < 1e-4 {
		t.Fatalf("expected RateForDTE to change expLong POP: const=%.6f curve=%.6f", longConst.POP, longCurve.POP)
	}
}

func BenchmarkImpliedVolatility(b *testing.B) {
	spot, strike, t, r := 500.0, 485.0, 30.0/365.0, 0.045
	price := BSPrice("put", spot, strike, t, r, 0.24)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = ImpliedVolatility("put", price, spot, strike, t, r)
	}
}

func BenchmarkEvaluateStrategySpec_Delta_300Contracts(b *testing.B) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp := "2025-06-20"
	spot, rate := 500.0, 0.045
	tYears, _ := TimeToExpirationYears(exp, now)
	chains := map[string][]domain.OptionContract{
		exp: buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false),
	}
	spec := StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []LegSpec{
			{
				ID:        "short_put",
				Side:      "sell",
				Right:     "put",
				QtyRatio:  1,
				DTE:       DTERange{Min: 10, Max: 30},
				Selector:  LegSelector{Mode: "delta", MinDelta: 0.20, MaxDelta: 0.28},
				Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
			},
			{
				ID:        "long_put",
				Side:      "buy",
				Right:     "put",
				QtyRatio:  1,
				DTE:       DTERange{Min: 10, Max: 30},
				Selector:  LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -5, MaxTolerance: 1},
				Liquidity: LegLiquidity{MinVolume: 10, MaxSpreadAbs: 1.0},
			},
		},
	}
	ctx := MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    rate,
		OverwriteGreeks: true,
		Now:             now,
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = EvaluateStrategySpec(spec, "SPY", ctx, chains)
	}
}

func BenchmarkEvaluateStrategySpec_ATM_IronButterfly(b *testing.B) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp := "2025-06-20"
	spot, rate := 500.0, 0.045
	tYears, _ := TimeToExpirationYears(exp, now)
	chains := map[string][]domain.OptionContract{
		exp: buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false),
	}
	spec := StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []LegSpec{
			{ID: "sp", Side: "sell", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 10, Max: 30}, Selector: LegSelector{Mode: "atm"}, Liquidity: LegLiquidity{MinVolume: 10}},
			{ID: "lp", Side: "buy", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 10, Max: 30}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "sp", StrikeOffset: -10, MaxTolerance: 1}, Liquidity: LegLiquidity{MinVolume: 10}},
			{ID: "sc", Side: "sell", Right: "call", QtyRatio: 1, DTE: DTERange{Min: 10, Max: 30}, Selector: LegSelector{Mode: "atm"}, Liquidity: LegLiquidity{MinVolume: 10}},
			{ID: "lc", Side: "buy", Right: "call", QtyRatio: 1, DTE: DTERange{Min: 10, Max: 30}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "sc", StrikeOffset: 10, MaxTolerance: 1}, Liquidity: LegLiquidity{MinVolume: 10}},
		},
	}
	ctx := MarketContext{
		UnderlyingPrice: spot,
		RiskFreeRate:    rate,
		OverwriteGreeks: true,
		Now:             now,
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = EvaluateStrategySpec(spec, "SPY", ctx, chains)
	}
}

func BenchmarkVolRegime_300Contracts(b *testing.B) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp := "2025-06-20"
	spot, rate := 500.0, 0.045
	tYears, _ := TimeToExpirationYears(exp, now)
	chains := map[string][]domain.OptionContract{
		exp: buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false),
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := NewMarketSnapshot("SPY", now, spot, spot, now, nil, chains, rate)
		snap.OverwriteGreeks = true
		_, _, _ = snap.VolRegime()
	}
}

func TestLazyChainATMOutward_CorruptQuotesAndITMStraddling(t *testing.T) {
	now := time.Date(2025, 6, 2, 14, 0, 0, 0, time.UTC)
	exp := "2025-06-20"
	spot, rate := 500.0, 0.045
	tYears, _ := TimeToExpirationYears(exp, now)

	chain := buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false)
	// Inject a corrupt far-OTM put quote priced like deep ITM (would mislead naive binary search)
	// and a corrupt mid-walk quote between ATM and 0.25 delta (zero bid/ask -> failed IV).
	for i := range chain {
		if chain[i].OptionType == "put" && chain[i].Strike == 430 {
			chain[i].Bid = 45.0
			chain[i].Ask = 46.0
		}
		if chain[i].OptionType == "put" && chain[i].Strike == 495 {
			chain[i].Bid = 0.01
			chain[i].Ask = 0.01 // abnormally cheap -> IV fails or near-0 delta mid-walk
		}
	}

	rawChains := map[string][]domain.OptionContract{exp: chain}
	eagerChains := map[string][]domain.OptionContract{
		exp: EnrichChainGreeksWithTime(chain, spot, tYears, rate, true),
	}

	cases := []struct {
		name     string
		right    string
		side     string
		minDelta float64
		maxDelta float64
	}{
		{"OTM_Put_WithCorruptMidAndFar", "put", "sell", 0.15, 0.25},
		{"ITM_Put_HighDelta", "put", "buy", 0.65, 0.80},
		{"ATM_Straddling_Put", "put", "sell", 0.40, 0.60},
		{"ITM_Call_HighDelta", "call", "buy", 0.65, 0.80},
		{"ATM_Straddling_Call", "call", "sell", 0.40, 0.60},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := StrategySpec{
				Symbols: []string{"SPY"},
				Legs: []LegSpec{
					{
						ID:        "leg1",
						Side:      tc.side,
						Right:     tc.right,
						QtyRatio:  1,
						DTE:       DTERange{Min: 10, Max: 30},
						Selector:  LegSelector{Mode: "delta", MinDelta: tc.minDelta, MaxDelta: tc.maxDelta},
						Liquidity: LegLiquidity{MinVolume: 10},
					},
				},
			}
			lazyCands, err := EvaluateStrategySpec(spec, "SPY", MarketContext{
				UnderlyingPrice: spot,
				RiskFreeRate:    rate,
				OverwriteGreeks: true,
				Now:             now,
			}, rawChains)
			if err != nil {
				t.Fatalf("lazy EvaluateStrategySpec: %v", err)
			}
			eagerCands, err := EvaluateStrategySpec(spec, "SPY", MarketContext{
				UnderlyingPrice: spot,
				RiskFreeRate:    rate,
				OverwriteGreeks: false,
				Now:             now,
			}, eagerChains)
			if err != nil {
				t.Fatalf("eager EvaluateStrategySpec: %v", err)
			}
			if len(lazyCands) == 0 {
				t.Fatalf("expected non-empty candidates for %s", tc.name)
			}
			if len(lazyCands) != len(eagerCands) {
				t.Fatalf("candidate count mismatch: lazy=%d eager=%d", len(lazyCands), len(eagerCands))
			}
			for i := range lazyCands {
				if lazyCands[i].Legs[0].ContractSymbol != eagerCands[i].Legs[0].ContractSymbol {
					t.Fatalf("cand[%d] symbol mismatch: lazy=%s eager=%s", i, lazyCands[i].Legs[0].ContractSymbol, eagerCands[i].Legs[0].ContractSymbol)
				}
			}
		})
	}
}

func TestLazyChainATMOutward_0DTENarrowEvalCount(t *testing.T) {
	loc := nyLocation()
	now := time.Date(2025, 6, 2, 10, 0, 0, 0, loc)
	exp := "2025-06-02"
	spot, rate := 500.0, 0.045
	tYears, _ := TimeToExpirationYears(exp, now)

	chain := buildSynthetic300Chain("SPY", exp, spot, tYears, rate, false)
	lc := newLazyChain(chain, spot, tYears, rate, true)
	matches := lc.selectDeltaIndices("put", 0.12, 0.20, func(c domain.OptionContract) bool {
		return passLegLiquidity(c, LegLiquidity{MinVolume: 10}, "sell", ValuationMid)
	})
	if len(matches) == 0 {
		t.Fatal("expected at least 1 matching 0DTE put")
	}
	// On a 0DTE chain, ATM outward scan should only touch a handful of strikes near spot.
	if lc.evalCount > 20 {
		t.Fatalf("expected 0DTE ATM-outward scan evalCount <= 20 on 300-contract chain, got %d", lc.evalCount)
	}
}
