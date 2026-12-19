package engine

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

func TestSortCandidates_TieBreakers(t *testing.T) {
	spec := StrategySpec{
		Constraints: CandidatePolicy{RankBy: RankAnnualReturn},
	}

	// All candidates tie on AnnualizedReturn (0.20) so tie-breakers govern exact order:
	// 1) tighter avg spread -> 2) earlier expiration -> 3) lower strike
	cands := []SignalCandidate{
		{
			Symbol: "C_LATER_EXP", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-26",
			Legs: []Leg{{Strike: 100, Bid: 1.95, Ask: 2.05, Mid: 2.00}},
		},
		{
			Symbol: "C_WIDE_SPREAD", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 100, Bid: 1.80, Ask: 2.20, Mid: 2.00}}, // 20% spread
		},
		{
			Symbol: "C_HIGH_STRIKE", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 105, Bid: 1.95, Ask: 2.05, Mid: 2.00}},
		},
		{
			Symbol: "C_BEST", AnnualizedReturn: 0.20, POP: 0.70, Expiration: "2026-06-19",
			Legs: []Leg{{Strike: 100, Bid: 1.95, Ask: 2.05, Mid: 2.00}},
		},
	}

	sortSpecCandidates(cands, spec)

	want := []string{"C_BEST", "C_HIGH_STRIKE", "C_LATER_EXP", "C_WIDE_SPREAD"}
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

func TestTrailingStop_ArmAtZeroRequiresPositivePeak(t *testing.T) {
	rules := []ExitRuleSpec{
		{Name: "Trail", Trigger: ExitTrigger{Type: "trailing_stop", ArmAt: 0, Value: 0.15}, OrderType: "market"},
	}
	// At entry with immediate spread-induced loss (EntryCredit=1.00, MarkCost=1.20 -> plFrac=-0.20, peak=0):
	// must NOT trigger because peakPL is not > 0.
	dec := EvaluateExitRules(rules, ExitState{
		EntryNetCredit: 1.00,
		CloseCost:      1.20,
		HasCloseQuote:  true,
		PeakProfitFrac: 0,
	})
	if dec.Triggered {
		t.Fatalf("trailing_stop with ArmAt=0 triggered on negative PnL with peak=0: %+v", dec)
	}

	// Once peak > 0 (e.g. +0.25) and it pulls back by >= 0.15 (to +0.08): MUST trigger.
	dec2 := EvaluateExitRules(rules, ExitState{
		EntryNetCredit: 1.00,
		CloseCost:      0.92,
		HasCloseQuote:  true,
		PeakProfitFrac: 0.25,
	})
	if !dec2.Triggered || dec2.CloseReason != "auto_trailing" {
		t.Fatalf("trailing_stop with ArmAt=0 should trigger after positive peak pullback, got %+v", dec2)
	}
}

func TestComputeGenericPOP_UsesSideSpecificShortIV(t *testing.T) {
	spot := 500.0
	tYears := 3.0 / (365.0 * 24.0)
	r := DefaultRiskFreeRate
	credit := 1.00

	// Strongly skewed IC: short put IV=0.28, far-OTM long put IV=0.60, short call IV=0.15, far-OTM long call IV=0.45.
	icLegs := []Leg{
		{Action: "sell", OptionType: "put", Strike: 495, IV: 0.28, Quantity: 1},
		{Action: "buy", OptionType: "put", Strike: 490, IV: 0.60, Quantity: 1},
		{Action: "sell", OptionType: "call", Strike: 505, IV: 0.15, Quantity: 1},
		{Action: "buy", OptionType: "call", Strike: 510, IV: 0.45, Quantity: 1},
	}
	wantIC := ComputeCandidatePOP(StrategyIronCondor, icLegs, spot, 0, credit, tYears, r)
	gotIC := computeGenericPOP(icLegs, spot, credit, []float64{494.0, 506.0}, tYears, r, true)
	if math.Abs(gotIC-wantIC) > 1e-9 {
		t.Fatalf("computeGenericPOP(IC) = %.6f, want %.6f (matching side-specific short IVs)", gotIC, wantIC)
	}

	// Single-sided BPS with skewed wing IV: must match short put IV (0.28), not avg(0.28, 0.60)=0.44.
	bpsLegs := icLegs[:2]
	wantBPS := ComputeCandidatePOP(StrategyBullPutSpread, bpsLegs, spot, 0, 0.50, tYears, r)
	gotBPS := computeGenericPOP(bpsLegs, spot, 0.50, []float64{494.5}, tYears, r, true)
	if math.Abs(gotBPS-wantBPS) > 1e-9 {
		t.Fatalf("computeGenericPOP(BPS) = %.6f, want %.6f (matching short put IV)", gotBPS, wantBPS)
	}
}

func TestEvaluateExitRules_UrgencyPriorityAndChainedTimeBeforeClose(t *testing.T) {
	// 1. Chained time_before_close: [5m limit, 1m market].
	chained := []ExitRuleSpec{
		{Name: "EOD Limit", Trigger: ExitTrigger{Type: "time_before_close", Value: 5}, OrderType: "limit"},
		{Name: "EOD Market Backstop", Trigger: ExitTrigger{Type: "time_before_close", Value: 1}, OrderType: "market"},
	}

	// At 15:55 ET (4m to close): only 5m limit triggers.
	dec1555 := EvaluateExitRules(chained, ExitState{HasTimeToClose: true, MinutesToClose: 4.0})
	if !dec1555.Triggered || dec1555.OrderType != "limit" || dec1555.RuleName != "EOD Limit" {
		t.Fatalf("at 4m to close: got %+v, want EOD Limit (limit)", dec1555)
	}

	// At 15:59 ET (1m to close): BOTH trigger -> 1m market backstop MUST win (not shadowed by 5m limit).
	dec1559 := EvaluateExitRules(chained, ExitState{HasTimeToClose: true, MinutesToClose: 1.0})
	if !dec1559.Triggered || dec1559.OrderType != "market" || dec1559.RuleName != "EOD Market Backstop" {
		t.Fatalf("at 1m to close: got %+v, want EOD Market Backstop (market)", dec1559)
	}

	// 2. Urgency priority: profit_pct listed first must NOT shadow time_before_close or loss_pct.
	mixed := []ExitRuleSpec{
		{Name: "TP", Trigger: ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
		{Name: "Trail", Trigger: ExitTrigger{Type: "trailing_stop", ArmAt: 0.20, Value: 0.10}, OrderType: "limit"},
		{Name: "SL", Trigger: ExitTrigger{Type: "loss_pct", Value: 1.00}, OrderType: "market"},
		{Name: "EOD", Trigger: ExitTrigger{Type: "time_before_close", Value: 2}, OrderType: "market"},
	}

	// Both TP (+60%) and EOD (1.5m) trigger -> EOD (auto_time) must win.
	decEOD := EvaluateExitRules(mixed, ExitState{
		EntryNetCredit: 1.00, CloseCost: 0.40, HasCloseQuote: true,
		HasTimeToClose: true, MinutesToClose: 1.5,
	})
	if !decEOD.Triggered || decEOD.CloseReason != "auto_time" || decEOD.OrderType != "market" {
		t.Fatalf("TP+EOD simultaneous: got %+v, want auto_time/market", decEOD)
	}

	// Both Trail (peak 0.30, now -1.20) and SL (-1.20) trigger -> SL (auto_sl) must win over Trail.
	decSL := EvaluateExitRules(mixed, ExitState{
		EntryNetCredit: 1.00, CloseCost: 2.20, HasCloseQuote: true,
		PeakProfitFrac: 0.30,
	})
	if !decSL.Triggered || decSL.CloseReason != "auto_sl" || decSL.OrderType != "market" {
		t.Fatalf("Trail+SL simultaneous: got %+v, want auto_sl/market", decSL)
	}
}

func TestAssembler_RejectsNegativeConcededCreditOnCreditStructures(t *testing.T) {
	now := time.Date(2025, 4, 9, 13, 30, 0, 0, time.FixedZone("EDT", -4*3600))
	exp := "2025-04-09"
	// Wide/one-sided quotes where mid is positive credit, but 0.75 concession toward natural flips netCredit negative.
	chain := []domain.OptionContract{
		{Symbol: "XSP250409P00500000", OptionType: "put", Strike: 500, ExpirationDate: exp, Bid: 0.10, Ask: 2.00},
		{Symbol: "XSP250409P00495000", OptionType: "put", Strike: 495, ExpirationDate: exp, Bid: 0.05, Ask: 1.50},
		{Symbol: "XSP250409C00500000", OptionType: "call", Strike: 500, ExpirationDate: exp, Bid: 0.10, Ask: 2.00},
		{Symbol: "XSP250409C00505000", OptionType: "call", Strike: 505, ExpirationDate: exp, Bid: 0.05, Ask: 1.50},
	}
	spec := StrategySpec{
		Symbols:  []string{"XSP"},
		Schedule: ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"13:30"}},
		Legs: []LegSpec{
			{ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "atm"}},
			{ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_put", StrikeOffset: -5}},
			{ID: "short_call", Side: "sell", Right: "call", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "atm"}},
			{ID: "long_call", Side: "buy", Right: "call", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 5}},
		},
		Constraints: CandidatePolicy{RankBy: RankRiskAdjusted},
		Sizing:      SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:       EntrySpec{OrderType: "limit", ValuationMode: ValuationMid, PriceConcession: 0.75, CancelAfterMin: 5, FallbackToMarket: true},
	}
	cands, err := EvaluateStrategySpec(spec, "XSP", MarketContext{
		UnderlyingPrice: 500,
		RiskFreeRate:    0.045,
		Now:             now,
	}, map[string][]domain.OptionContract{exp: chain})
	if err != nil {
		t.Fatalf("EvaluateStrategySpec: %v", err)
	}
	if len(cands) != 0 {
		t.Fatalf("expected 0 candidates when conceded credit is negative for iron_butterfly, got %+v", cands)
	}
}
