package server

import (
	"math"
	"testing"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestIsEquitySymbol(t *testing.T) {
	tests := []struct {
		sym  string
		want bool
	}{
		{"AAPL", true},
		{"SPY", true},
		{"F", true},
		{"BRK.B", true},
		{"", false},
		{"   ", false},
		{"AAPL260515P00185000", false},
		{"TOOLONGSYM", false},
		{"ABC1", false},
	}

	for _, tc := range tests {
		if got := isEquitySymbol(tc.sym); got != tc.want {
			t.Errorf("isEquitySymbol(%q) = %v, want %v", tc.sym, got, tc.want)
		}
	}
}

func TestResolveStrategyTargets(t *testing.T) {
	positions := []broker.Position{
		{Symbol: "AAPL", Quantity: 200, CostBasis: 36400},              // 182.0/share, >=100
		{Symbol: "MSFT", Quantity: 50, CostBasis: 20500},               // odd lot <100 -> ignored for auto-CC
		{Symbol: "NVDA", Quantity: 100, CostBasis: 13000},              // 130.0/share, >=100
		{Symbol: "SPY261218P00570000", Quantity: -1, CostBasis: -250},  // option -> ignored
		{Symbol: "TSLA261218C00260000", Quantity: 100, CostBasis: 500}, // option -> ignored even with qty>=100
	}

	t.Run("CC with AutoCCPositions merges >=100 equity positions and deduplicates", func(t *testing.T) {
		strat := store.StrategyRecord{
			Strategy:        "cc",
			Symbols:         []string{"aapl", "QQQ"},
			AutoCCPositions: true,
		}
		syms, cb := resolveStrategyTargets(strat, positions)
		// Expected: AAPL, QQQ, NVDA (MSFT skipped <100, options skipped, AAPL deduplicated)
		if len(syms) != 3 {
			t.Fatalf("expected 3 symbols, got %v", syms)
		}
		if syms[0] != "AAPL" || syms[1] != "QQQ" || syms[2] != "NVDA" {
			t.Fatalf("unexpected symbol list: %v", syms)
		}
		if math.Abs(cb["AAPL"]-182.0) > 1e-6 || math.Abs(cb["NVDA"]-130.0) > 1e-6 {
			t.Fatalf("unexpected cost basis map: %+v", cb)
		}
		if _, ok := cb["MSFT"]; ok {
			t.Fatalf("expected odd-lot MSFT not to be in cost basis map: %+v", cb)
		}
	})

	t.Run("CC with AutoCCPositions false keeps only rule symbols but populates costBasis", func(t *testing.T) {
		strat := store.StrategyRecord{
			Strategy:        "cc",
			Symbols:         []string{"AAPL"},
			AutoCCPositions: false,
		}
		syms, cb := resolveStrategyTargets(strat, positions)
		if len(syms) != 1 || syms[0] != "AAPL" {
			t.Fatalf("expected [AAPL], got %v", syms)
		}
		if math.Abs(cb["AAPL"]-182.0) > 1e-6 {
			t.Fatalf("expected AAPL cost basis 182.0, got %+v", cb)
		}
	})

	t.Run("Non-CC strategy uses only rule symbols", func(t *testing.T) {
		strat := store.StrategyRecord{
			Strategy:        "iron_condor",
			Symbols:         []string{"SPY", "QQQ"},
			AutoCCPositions: true,
		}
		syms, _ := resolveStrategyTargets(strat, positions)
		if len(syms) != 2 || syms[0] != "SPY" || syms[1] != "QQQ" {
			t.Fatalf("expected [SPY QQQ], got %v", syms)
		}
	})
}

func TestCandidateToSignalRecord_NetGreeksSign(t *testing.T) {
	ctx := engine.MarketContext{UnderlyingPrice: 190, CostBasis: 182}

	t.Run("1-leg CSP short put flips sign", func(t *testing.T) {
		cand := engine.SignalCandidate{
			Symbol:   "AAPL",
			Strategy: engine.StrategyCSP,
			Legs: []engine.Leg{
				{Action: "sell", OptionType: "put", Strike: 180, Bid: 2.40, Ask: 2.60, Mid: 2.50, Delta: -0.25, Theta: -0.04},
			},
			NetCredit: 2.50,
		}
		rec := candidateToSignalRecord(1, 10, cand, ctx, engine.PricingMid)
		// Short put: -1 * (-0.25) = +0.25 delta; -1 * (-0.04) = +0.04 theta
		if math.Abs(rec.NetDelta-0.25) > 1e-6 || math.Abs(rec.NetTheta-0.04) > 1e-6 {
			t.Fatalf("CSP net greeks = (delta=%v, theta=%v), want (0.25, 0.04)", rec.NetDelta, rec.NetTheta)
		}
	})

	t.Run("2-leg Bull Put Spread nets long and short legs", func(t *testing.T) {
		cand := engine.SignalCandidate{
			Symbol:   "AAPL",
			Strategy: engine.StrategyBullPutSpread,
			Legs: []engine.Leg{
				{Action: "buy", OptionType: "put", Strike: 175, Bid: 1.00, Ask: 1.10, Mid: 1.05, Delta: -0.12, Theta: -0.02},
				{Action: "sell", OptionType: "put", Strike: 180, Bid: 2.40, Ask: 2.60, Mid: 2.50, Delta: -0.25, Theta: -0.05},
			},
			NetCredit: 1.45,
		}
		rec := candidateToSignalRecord(1, 10, cand, ctx, engine.PricingMid)
		// NetDelta = (+1 * -0.12) + (-1 * -0.25) = +0.13
		// NetTheta = (+1 * -0.02) + (-1 * -0.05) = +0.03
		if math.Abs(rec.NetDelta-0.13) > 1e-6 || math.Abs(rec.NetTheta-0.03) > 1e-6 {
			t.Fatalf("BPS net greeks = (delta=%v, theta=%v), want (0.13, 0.03)", rec.NetDelta, rec.NetTheta)
		}
	})

	t.Run("4-leg Iron Condor nets all four legs", func(t *testing.T) {
		cand := engine.SignalCandidate{
			Symbol:   "SPY",
			Strategy: engine.StrategyIronCondor,
			Legs: []engine.Leg{
				{Action: "buy", OptionType: "put", Strike: 565, Bid: 0.90, Ask: 1.00, Mid: 0.95, Delta: -0.10, Theta: -0.02},
				{Action: "sell", OptionType: "put", Strike: 570, Bid: 2.10, Ask: 2.20, Mid: 2.15, Delta: -0.22, Theta: -0.05},
				{Action: "sell", OptionType: "call", Strike: 590, Bid: 2.00, Ask: 2.10, Mid: 2.05, Delta: 0.24, Theta: -0.05},
				{Action: "buy", OptionType: "call", Strike: 595, Bid: 0.85, Ask: 0.95, Mid: 0.90, Delta: 0.11, Theta: -0.02},
			},
			NetCredit: 2.35,
		}
		rec := candidateToSignalRecord(1, 10, cand, ctx, engine.PricingMid)
		// NetDelta = (-0.10) + (+0.22) + (-0.24) + (+0.11) = -0.01
		// NetTheta = (-0.02) + (+0.05) + (+0.05) + (-0.02) = +0.06
		if math.Abs(rec.NetDelta-(-0.01)) > 1e-6 || math.Abs(rec.NetTheta-0.06) > 1e-6 {
			t.Fatalf("IC net greeks = (delta=%v, theta=%v), want (-0.01, 0.06)", rec.NetDelta, rec.NetTheta)
		}
		if len(rec.Legs) != 4 {
			t.Fatalf("expected 4 legs, got %d", len(rec.Legs))
		}
	})
}
