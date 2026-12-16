package engine

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestAnnualizedReturn(t *testing.T) {
	got := AnnualizedReturn(2.0, 100.0, 30)
	if !almostEqual(got, 0.2433333333, 1e-6) {
		t.Fatalf("AnnualizedReturn = %v, want 0.2433333333", got)
	}
	if gotZero := AnnualizedReturn(2.0, 0, 30); gotZero != 0 {
		t.Fatalf("expected 0 for zero collateral, got %v", gotZero)
	}
	if gotZero := AnnualizedReturn(2.0, 100, 0); gotZero != 0 {
		t.Fatalf("expected 0 for zero DTE, got %v", gotZero)
	}
}

func TestBreakeven(t *testing.T) {
	if got := BreakevenCSP(150, 3.25); !almostEqual(got, 146.75, 1e-6) {
		t.Fatalf("BreakevenCSP = %v, want 146.75", got)
	}
	if got := BreakevenCC(180, 4.50); !almostEqual(got, 175.50, 1e-6) {
		t.Fatalf("BreakevenCC = %v, want 175.50", got)
	}
}

func TestDaysToExpiration(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	dte, err := DaysToExpiration("2027-01-07", now)
	if err != nil || dte != 30 {
		t.Fatalf("DaysToExpiration = (%d, %v), want (30, nil)", dte, err)
	}
	pastDTE, err := DaysToExpiration("2026-12-01", now)
	if err != nil || pastDTE != 0 {
		t.Fatalf("past DaysToExpiration = (%d, %v), want (0, nil)", pastDTE, err)
	}
}

func sampleChain(exp string) []domain.OptionContract {
	return []domain.OptionContract{
		{Symbol: "AAPL_P170", Underlying: "AAPL", OptionType: "put", Strike: 170, ExpirationDate: exp, Bid: 0.90, Ask: 1.00, OpenInterest: 500, Volume: 100, Greeks: domain.Greeks{Delta: -0.10, Theta: -0.03, MidIV: 0.28}},
		{Symbol: "AAPL_P175", Underlying: "AAPL", OptionType: "put", Strike: 175, ExpirationDate: exp, Bid: 1.40, Ask: 1.60, OpenInterest: 800, Volume: 200, Greeks: domain.Greeks{Delta: -0.16, Theta: -0.05, MidIV: 0.27}},
		{Symbol: "AAPL_P180", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.30, Ask: 2.50, OpenInterest: 1000, Volume: 300, Greeks: domain.Greeks{Delta: -0.25, Theta: -0.07, MidIV: 0.26}},
		{Symbol: "AAPL_P185_ILLIQUID", Underlying: "AAPL", OptionType: "put", Strike: 185, ExpirationDate: exp, Bid: 3.00, Ask: 4.50, OpenInterest: 50, Volume: 5, Greeks: domain.Greeks{Delta: -0.35, Theta: -0.08, MidIV: 0.25}},
		{Symbol: "AAPL_C195", Underlying: "AAPL", OptionType: "call", Strike: 195, ExpirationDate: exp, Bid: 2.60, Ask: 2.80, OpenInterest: 900, Volume: 250, Greeks: domain.Greeks{Delta: 0.30, Theta: -0.07, MidIV: 0.25}},
		{Symbol: "AAPL_C200", Underlying: "AAPL", OptionType: "call", Strike: 200, ExpirationDate: exp, Bid: 1.50, Ask: 1.70, OpenInterest: 750, Volume: 180, Greeks: domain.Greeks{Delta: 0.20, Theta: -0.05, MidIV: 0.25}},
		{Symbol: "AAPL_C205", Underlying: "AAPL", OptionType: "call", Strike: 205, ExpirationDate: exp, Bid: 0.75, Ask: 0.85, OpenInterest: 600, Volume: 120, Greeks: domain.Greeks{Delta: 0.11, Theta: -0.03, MidIV: 0.26}},
	}
}

func TestEvaluateStrategySpec_CoreStructuresAndRanking(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := "2027-01-07"
	chains := map[string][]domain.OptionContract{exp: sampleChain(exp)}
	ctx := MarketContext{UnderlyingPrice: 190, CostBasis: 185, RiskFreeRate: 0.045, Now: now}

	// 1. CSP
	csp, _ := BuildPreset("csp", PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 20, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.30})
	csp.Legs[0].Liquidity.MaxSpreadPct = 0.20
	gotCSP, err := EvaluateStrategySpec(csp, "AAPL", ctx, chains)
	if err != nil || len(gotCSP) == 0 {
		t.Fatalf("CSP: len=%d err=%v", len(gotCSP), err)
	}
	if !almostEqual(gotCSP[0].Collateral, gotCSP[0].Legs[0].Strike*100, 1e-6) {
		t.Fatalf("CSP collateral = %.2f, want %.2f", gotCSP[0].Collateral, gotCSP[0].Legs[0].Strike*100)
	}

	// 2. CC
	cc, _ := BuildPreset("cc", PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 20, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.35})
	gotCC, err := EvaluateStrategySpec(cc, "AAPL", ctx, chains)
	if err != nil || len(gotCC) == 0 {
		t.Fatalf("CC: len=%d err=%v", len(gotCC), err)
	}

	// 3. Bull Put Spread ($5 width)
	bps, _ := BuildPreset("bull_put_spread", PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 20, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.30, WingWidth: 5})
	gotBPS, err := EvaluateStrategySpec(bps, "AAPL", ctx, chains)
	if err != nil || len(gotBPS) == 0 {
		t.Fatalf("BPS: len=%d err=%v", len(gotBPS), err)
	}
	if len(gotBPS[0].Legs) != 2 || gotBPS[0].NetCredit <= 0 || gotBPS[0].MaxLoss <= 0 {
		t.Fatalf("unexpected BPS candidate: %+v", gotBPS[0])
	}

	// 4. Bear Call Spread (delta wing)
	bcs, _ := BuildPreset("bear_call_spread", PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 20, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.35, WingWidth: 5})
	bcs.Legs[1].Selector = LegSelector{Mode: "delta_from", AnchorLegID: "short_call", MinDelta: 0.05, MaxDelta: 0.15}
	gotBCS, err := EvaluateStrategySpec(bcs, "AAPL", ctx, chains)
	if err != nil || len(gotBCS) == 0 {
		t.Fatalf("BCS delta wing: len=%d err=%v", len(gotBCS), err)
	}

	// 5. Iron Condor
	ic, _ := BuildPreset("iron_condor", PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 20, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.30, WingWidth: 5})
	gotIC, err := EvaluateStrategySpec(ic, "AAPL", ctx, chains)
	if err != nil || len(gotIC) == 0 {
		t.Fatalf("IC: len=%d err=%v", len(gotIC), err)
	}
	if len(gotIC[0].Legs) != 4 || len(gotIC[0].Breakevens) != 2 {
		t.Fatalf("unexpected IC candidate: %+v", gotIC[0])
	}

	// 6. Ranking modes produce valid ordered results
	for _, rank := range []RankBy{RankAnnualReturn, RankPOP, RankTargetFit, RankRiskAdjusted} {
		s := csp
		s.Constraints.RankBy = rank
		ranked, err := EvaluateStrategySpec(s, "AAPL", ctx, chains)
		if err != nil || len(ranked) < 2 {
			t.Fatalf("RankBy(%s): len=%d err=%v", rank, len(ranked), err)
		}
	}
}
