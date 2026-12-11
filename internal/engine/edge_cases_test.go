package engine

import (
	"math"
	"testing"
)

func TestSortCandidates_TieBreakers(t *testing.T) {
	cfg := StrategyConfig{
		Strategy: StrategyCSP,
		RankBy:   RankAnnualReturn,
	}

	// All candidates tie on AnnualizedReturn (0.20) so tie-breakers govern exact order:
	// 1) tighter avg spread -> 2) higher min leg OI -> 3) earlier expiration -> 4) lower strike
	cands := []SignalCandidate{
		{
			Symbol: "C_LATER_EXP", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-26",
			Legs: []Leg{{Strike: 100, Bid: 1.95, Ask: 2.05, Mid: 2.00, OpenInterest: 500}},
		},
		{
			Symbol: "C_LOW_OI", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{
				{Strike: 100, Bid: 1.95, Ask: 2.05, Mid: 2.00, OpenInterest: 1000},
				{Strike: 95, Bid: 0.975, Ask: 1.025, Mid: 1.00, OpenInterest: 100}, // min OI = 100
			},
		},
		{
			Symbol: "C_WIDE_SPREAD", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 100, Bid: 1.80, Ask: 2.20, Mid: 2.00, OpenInterest: 2000}}, // 20% spread
		},
		{
			Symbol: "C_HIGH_STRIKE", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 105, Bid: 1.95, Ask: 2.05, Mid: 2.00, OpenInterest: 500}},
		},
		{
			Symbol: "C_BEST", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 100, Bid: 1.95, Ask: 2.05, Mid: 2.00, OpenInterest: 500}},
		},
	}

	sortCandidates(cands, cfg)

	want := []string{"C_BEST", "C_HIGH_STRIKE", "C_LATER_EXP", "C_LOW_OI", "C_WIDE_SPREAD"}
	for i, w := range want {
		if cands[i].Symbol != w {
			got := make([]string, len(cands))
			for j := range cands {
				got[j] = cands[j].Symbol
			}
			t.Fatalf("tie-breaker order mismatch:\ngot:  %v\nwant: %v", got, want)
		}
	}
}

func TestBSPriceAndProbAbove_ExpirationAndZeroVolBoundaries(t *testing.T) {
	// At expiration (T=0) or zero vol, BSPrice must equal exact intrinsic value (no NaN/Inf).
	cases := []struct {
		name    string
		optType string
		s, k    float64
		t, sig  float64
		want    float64
	}{
		{"ITM call at T=0", "call", 110, 100, 0, 0.25, 10},
		{"OTM call at T=0", "call", 90, 100, 0, 0.25, 0},
		{"ITM put at T=0", "put", 90, 100, 0, 0.25, 10},
		{"OTM put at T=0", "put", 110, 100, 0, 0.25, 0},
		{"ITM call at sigma=0", "call", 105, 100, 0.1, 0, 5},
		{"ITM put at sigma=0", "put", 95, 100, 0.1, 0, 5},
	}
	for _, tc := range cases {
		got := BSPrice(tc.optType, tc.s, tc.k, tc.t, 0.04, tc.sig)
		if math.IsNaN(got) || math.Abs(got-tc.want) > 1e-9 {
			t.Fatalf("%s: BSPrice = %v, want %v", tc.name, got, tc.want)
		}
	}

	// ProbAbove degenerate boundaries.
	if got := ProbAbove(100, 0, 0.1, 0.04, 0.2); got != 1.0 {
		t.Fatalf("ProbAbove(target=0) = %v, want 1.0", got)
	}
	if got := ProbAbove(0, 100, 0.1, 0.04, 0.2); got != 0.0 {
		t.Fatalf("ProbAbove(spot=0) = %v, want 0.0", got)
	}
	if got := ProbAbove(105, 100, 0, 0.04, 0.2); got != 1.0 {
		t.Fatalf("ProbAbove(T=0, spot>target) = %v, want 1.0", got)
	}
	if got := ProbAbove(95, 100, 0, 0.04, 0.2); got != 0.0 {
		t.Fatalf("ProbAbove(T=0, spot<target) = %v, want 0.0", got)
	}
	if got := clampUnit(math.NaN()); got != 0 {
		t.Fatalf("clampUnit(NaN) = %v, want 0", got)
	}
	if got := clampUnit(1.5); got != 1.0 {
		t.Fatalf("clampUnit(1.5) = %v, want 1.0", got)
	}
}

func TestComputeCandidatePOP_IronCondorAndEdgeCases(t *testing.T) {
	spot := 500.0
	tYears := 30.0 / 365.0
	r := 0.045
	credit := 2.50

	icLegs := []Leg{
		{Action: "sell", OptionType: "put", Strike: 480, IV: 0.22},
		{Action: "buy", OptionType: "put", Strike: 470, IV: 0.24},
		{Action: "sell", OptionType: "call", Strike: 520, IV: 0.20},
		{Action: "buy", OptionType: "call", Strike: 530, IV: 0.19},
	}

	popIC := ComputeCandidatePOP(StrategyIronCondor, icLegs, spot, 0, credit, tYears, r)
	popPutSide := ComputeCandidatePOP(StrategyBullPutSpread, icLegs[:2], spot, 0, credit, tYears, r)
	popCallSide := ComputeCandidatePOP(StrategyBearCallSpread, icLegs[2:], spot, 0, credit, tYears, r)

	// Two-sided Iron Condor POP must be strictly less than each one-sided spread and equal 1 - pLossBelow - pLossAbove.
	expectedIC := popPutSide + popCallSide - 1.0
	if math.Abs(popIC-expectedIC) > 1e-9 {
		t.Fatalf("IronCondor POP = %.6f, want %.6f (put=%.6f call=%.6f)", popIC, expectedIC, popPutSide, popCallSide)
	}
	if popIC <= 0.4 || popIC >= popPutSide || popIC >= popCallSide {
		t.Fatalf("unexpected IronCondor POP bounds: ic=%.4f put=%.4f call=%.4f", popIC, popPutSide, popCallSide)
	}

	// Missing IV falls back to 0.30 without returning 0 or NaN.
	popNoIV := ComputeCandidatePOP(StrategyCSP, []Leg{{Action: "sell", OptionType: "put", Strike: 480, IV: 0}}, spot, 0, 2.0, tYears, r)
	if popNoIV <= 0.5 || popNoIV >= 1.0 {
		t.Fatalf("expected reasonable fallback POP when leg IV=0, got %.4f", popNoIV)
	}

	// Unsupported strategy returns 0.
	if got := ComputeCandidatePOP(StrategyType("unknown"), icLegs, spot, 0, credit, tYears, r); got != 0 {
		t.Fatalf("expected POP=0 for unsupported strategy, got %v", got)
	}
}
