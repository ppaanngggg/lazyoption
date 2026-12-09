package engine

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestAnnualizedReturn(t *testing.T) {
	// $2.00 premium on $100 strike over 30 days => 2% * (365/30) = 24.333%
	got := AnnualizedReturn(2.0, 100.0, 30)
	want := 0.2433333333
	if !almostEqual(got, want, 1e-6) {
		t.Fatalf("AnnualizedReturn = %v, want %v", got, want)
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
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dte != 30 {
		t.Fatalf("DaysToExpiration = %d, want 30", dte)
	}

	pastDTE, err := DaysToExpiration("2026-12-01", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pastDTE != 0 {
		t.Fatalf("past DaysToExpiration = %d, want 0", pastDTE)
	}
}

func sampleChain(exp string) []broker.OptionContract {
	return []broker.OptionContract{
		// Puts
		{
			Symbol: "AAPL_P170", Underlying: "AAPL", OptionType: "put", Strike: 170,
			ExpirationDate: exp, Bid: 0.90, Ask: 1.00, OpenInterest: 500, Volume: 100,
			Greeks: broker.Greeks{Delta: -0.10, Theta: -0.03, MidIV: 0.28},
		},
		{
			Symbol: "AAPL_P175", Underlying: "AAPL", OptionType: "put", Strike: 175,
			ExpirationDate: exp, Bid: 1.40, Ask: 1.60, OpenInterest: 800, Volume: 200,
			Greeks: broker.Greeks{Delta: -0.16, Theta: -0.05, MidIV: 0.27},
		},
		{
			Symbol: "AAPL_P180", Underlying: "AAPL", OptionType: "put", Strike: 180,
			ExpirationDate: exp, Bid: 2.30, Ask: 2.50, OpenInterest: 1000, Volume: 300,
			Greeks: broker.Greeks{Delta: -0.25, Theta: -0.07, MidIV: 0.26},
		},
		{
			Symbol: "AAPL_P185_ILLIQUID", Underlying: "AAPL", OptionType: "put", Strike: 185,
			ExpirationDate: exp, Bid: 3.00, Ask: 4.50, OpenInterest: 50, Volume: 5,
			Greeks: broker.Greeks{Delta: -0.35, Theta: -0.08, MidIV: 0.25},
		},
		// Calls
		{
			Symbol: "AAPL_C195", Underlying: "AAPL", OptionType: "call", Strike: 195,
			ExpirationDate: exp, Bid: 2.60, Ask: 2.80, OpenInterest: 900, Volume: 250,
			Greeks: broker.Greeks{Delta: 0.30, Theta: -0.07, MidIV: 0.25},
		},
		{
			Symbol: "AAPL_C200", Underlying: "AAPL", OptionType: "call", Strike: 200,
			ExpirationDate: exp, Bid: 1.50, Ask: 1.70, OpenInterest: 750, Volume: 180,
			Greeks: broker.Greeks{Delta: 0.20, Theta: -0.05, MidIV: 0.25},
		},
		{
			Symbol: "AAPL_C205", Underlying: "AAPL", OptionType: "call", Strike: 205,
			ExpirationDate: exp, Bid: 0.75, Ask: 0.85, OpenInterest: 600, Volume: 120,
			Greeks: broker.Greeks{Delta: 0.11, Theta: -0.03, MidIV: 0.26},
		},
	}
}

func TestEvaluateStrategy_Strategies(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := "2027-01-07" // 30 DTE
	chains := map[string][]broker.OptionContract{
		exp: sampleChain(exp),
	}

	tests := []struct {
		name         string
		cfg          StrategyConfig
		ctx          MarketContext
		wantCount    int
		wantCredit   float64
		wantCollat   float64
		wantMaxProf  float64
		wantMaxLoss  float64
		wantBE       []float64
		wantSuffBP   bool
	}{
		{
			name: "CSP mid pricing",
			cfg: StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        StrategyCSP,
				MinDTE:          20,
				MaxDTE:          45,
				MinDelta:        0.20,
				MaxDelta:        0.35,
				PricingMode:     PricingMid,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			},
			ctx:         MarketContext{UnderlyingPrice: 190, OptionBP: 20000, HasAccountBP: true, Now: now},
			wantCount:   1, // 185 is filtered out by OI & spread
			wantCredit:  2.40,
			wantCollat:  18000,
			wantMaxProf: 240,
			wantMaxLoss: 17760,
			wantBE:      []float64{177.60},
			wantSuffBP:  true,
		},
		{
			name: "CC natural pricing with cost basis fallback",
			cfg: StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        StrategyCC,
				MinDTE:          20,
				MaxDTE:          45,
				MinDelta:        0.25,
				MaxDelta:        0.35,
				PricingMode:     PricingNatural,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			},
			ctx:         MarketContext{UnderlyingPrice: 190, CostBasis: 0, Now: now},
			wantCount:   1,
			wantCredit:  2.60, // Bid of 195C
			wantCollat:  19000,
			wantMaxProf: (195 - 190 + 2.60) * 100,
			wantMaxLoss: (190 - 2.60) * 100,
			wantBE:      []float64{187.40},
			wantSuffBP:  true,
		},
		{
			name: "Bull Put Spread width mode",
			cfg: StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        StrategyBullPutSpread,
				MinDTE:          20,
				MaxDTE:          45,
				MinDelta:        0.20,
				MaxDelta:        0.30,
				WingMode:        WingWidth,
				WingWidth:       5,
				PricingMode:     PricingMid,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			},
			ctx:         MarketContext{UnderlyingPrice: 190, OptionBP: 500, HasAccountBP: true, Now: now},
			wantCount:   1,
			wantCredit:  0.90, // 2.40 - 1.50
			wantCollat:  410,  // (5 - 0.90) * 100
			wantMaxProf: 90,
			wantMaxLoss: 410,
			wantBE:      []float64{179.10},
			wantSuffBP:  true,
		},
		{
			name: "Bear Call Spread natural pricing and delta wing",
			cfg: StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        StrategyBearCallSpread,
				MinDTE:          20,
				MaxDTE:          45,
				MinDelta:        0.25,
				MaxDelta:        0.35,
				WingMode:        WingDelta,
				LongMinDelta:    0.08,
				LongMaxDelta:    0.15,
				PricingMode:     PricingNatural,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			},
			ctx:         MarketContext{UnderlyingPrice: 190, OptionBP: 500, HasAccountBP: true, Now: now},
			wantCount:   1,
			wantCredit:  1.75, // 2.60 (bid 195C) - 0.85 (ask 205C)
			wantCollat:  825,  // (10 - 1.75) * 100
			wantMaxProf: 175,
			wantMaxLoss: 825,
			wantBE:      []float64{196.75},
			wantSuffBP:  false, // 825 > 500
		},
		{
			name: "Iron Condor width mode",
			cfg: StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        StrategyIronCondor,
				MinDTE:          20,
				MaxDTE:          45,
				MinDelta:        0.22,
				MaxDelta:        0.32,
				WingMode:        WingWidth,
				WingWidth:       5,
				PricingMode:     PricingMid,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			},
			ctx:         MarketContext{UnderlyingPrice: 190, OptionBP: 1000, HasAccountBP: true, Now: now},
			wantCount:   1,
			wantCredit:  2.00, // putSpread (0.90) + callSpread (2.70 - 1.60 = 1.10)
			wantCollat:  300,  // (max(5, 5) - 2.00) * 100
			wantMaxProf: 200,
			wantMaxLoss: 300,
			wantBE:      []float64{178.00, 197.00},
			wantSuffBP:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EvaluateStrategy(tc.cfg, tc.ctx, chains)
			if err != nil {
				t.Fatalf("EvaluateStrategy error: %v", err)
			}
			if len(got) != tc.wantCount {
				t.Fatalf("len(got) = %d, want %d", len(got), tc.wantCount)
			}
			c := got[0]
			if !almostEqual(c.NetCredit, tc.wantCredit, 1e-6) {
				t.Errorf("NetCredit = %v, want %v", c.NetCredit, tc.wantCredit)
			}
			if !almostEqual(c.Collateral, tc.wantCollat, 1e-6) {
				t.Errorf("Collateral = %v, want %v", c.Collateral, tc.wantCollat)
			}
			if !almostEqual(c.MaxProfit, tc.wantMaxProf, 1e-6) {
				t.Errorf("MaxProfit = %v, want %v", c.MaxProfit, tc.wantMaxProf)
			}
			if !almostEqual(c.MaxLoss, tc.wantMaxLoss, 1e-6) {
				t.Errorf("MaxLoss = %v, want %v", c.MaxLoss, tc.wantMaxLoss)
			}
			if c.SufficientBP != tc.wantSuffBP {
				t.Errorf("SufficientBP = %v, want %v", c.SufficientBP, tc.wantSuffBP)
			}
			if len(c.Breakevens) != len(tc.wantBE) {
				t.Fatalf("len(Breakevens) = %d, want %d", len(c.Breakevens), len(tc.wantBE))
			}
			for i := range tc.wantBE {
				if !almostEqual(c.Breakevens[i], tc.wantBE[i], 1e-6) {
					t.Errorf("Breakevens[%d] = %v, want %v", i, c.Breakevens[i], tc.wantBE[i])
				}
			}
			if len(c.Payoff) < 41 {
				t.Errorf("expected at least 41 payoff points, got %d", len(c.Payoff))
			}
		})
	}
}

func TestEvaluateStrategy_FilteringAndSorting(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp21 := "2026-12-29"
	exp30 := "2027-01-07"
	chains := map[string][]broker.OptionContract{
		exp21: sampleChain(exp21),
		exp30: sampleChain(exp30),
	}

	// FilterByBP skips candidates exceeding OptionBP.
	cfg := StrategyConfig{
		Symbol:          "AAPL",
		Strategy:        StrategyCSP,
		MinDTE:          15,
		MaxDTE:          45,
		MinDelta:        0.15,
		MaxDelta:        0.30,
		PricingMode:     PricingMid,
		MinOpenInterest: 100,
		MaxSpreadPct:    0.20,
		FilterByBP:      true,
	}
	got, err := EvaluateStrategy(cfg, MarketContext{UnderlyingPrice: 190, OptionBP: 17600, HasAccountBP: true, Now: now}, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategy error: %v", err)
	}
	// Only 175P (collateral 17500) fits under 17600 BP; 180P (18000) is skipped.
	if len(got) != 2 {
		t.Fatalf("expected 2 candidates (175P across 2 expirations), got %d", len(got))
	}
	// 21 DTE has higher annualized return than 30 DTE for same credit, so it must sort first.
	if got[0].AnnualizedReturn <= got[1].AnnualizedReturn {
		t.Errorf("expected descending sort by AnnualizedReturn: %v <= %v", got[0].AnnualizedReturn, got[1].AnnualizedReturn)
	}
	if got[0].Expiration != exp21 {
		t.Errorf("expected %s first, got %s", exp21, got[0].Expiration)
	}
}

func TestBuildPayoffSeries_InflectionCorners(t *testing.T) {
	legs := []Leg{
		{Action: "buy", OptionType: "put", Strike: 175},
		{Action: "sell", OptionType: "put", Strike: 180},
		{Action: "sell", OptionType: "call", Strike: 195},
		{Action: "buy", OptionType: "call", Strike: 200},
	}
	pts := BuildPayoffSeries(StrategyIronCondor, legs, 190, 0, 2.00)
	if len(pts) < 41 || len(pts) > 65 {
		t.Fatalf("unexpected payoff point count: %d", len(pts))
	}
	// Verify all exact strikes are present and sorted, and max profit = $200 between 180 and 195.
	seen := map[float64]float64{}
	for i, p := range pts {
		if i > 0 && p.Price <= pts[i-1].Price {
			t.Fatalf("payoff points not strictly ascending at index %d: %v <= %v", i, p.Price, pts[i-1].Price)
		}
		seen[p.Price] = p.PL
	}
	for _, k := range []float64{175, 180, 195, 200} {
		if _, ok := seen[k]; !ok {
			t.Errorf("missing exact strike %v in payoff series", k)
		}
	}
	if !almostEqual(seen[180], 200, 1e-6) || !almostEqual(seen[195], 200, 1e-6) {
		t.Errorf("expected max profit 200 at short strikes, got 180->%v, 195->%v", seen[180], seen[195])
	}
	if !almostEqual(seen[175], -300, 1e-6) || !almostEqual(seen[200], -300, 1e-6) {
		t.Errorf("expected max loss -300 at long strikes, got 175->%v, 200->%v", seen[175], seen[200])
	}
}

func TestEvaluateStrategy_LiquidityAndInvalidQuotes(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := "2027-01-07"
	chains := map[string][]broker.OptionContract{
		exp: {
			// Bid <= 0
			{Symbol: "P_ZERO_BID", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 0, Ask: 2.50, OpenInterest: 500, Greeks: broker.Greeks{Delta: -0.25}},
			// Ask <= 0
			{Symbol: "P_ZERO_ASK", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.00, Ask: 0, OpenInterest: 500, Greeks: broker.Greeks{Delta: -0.25}},
			// Crossed market (Ask < Bid)
			{Symbol: "P_CROSSED", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.60, Ask: 2.40, OpenInterest: 500, Greeks: broker.Greeks{Delta: -0.25}},
			// Low OI (99 < 100)
			{Symbol: "P_LOW_OI", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.40, Ask: 2.60, OpenInterest: 99, Greeks: broker.Greeks{Delta: -0.25}},
			// Wide spread: mid=2.50, spread=0.60 => 24% > 20%
			{Symbol: "P_WIDE", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.20, Ask: 2.80, OpenInterest: 500, Greeks: broker.Greeks{Delta: -0.25}},
			// Exact boundary: OI=100, spread=0.50/2.50=20%
			{Symbol: "P_VALID", Underlying: "AAPL", OptionType: "put", Strike: 175, ExpirationDate: exp, Bid: 2.25, Ask: 2.75, OpenInterest: 100, Greeks: broker.Greeks{Delta: -0.22}},
		},
	}

	cfg := StrategyConfig{
		Symbol:          "AAPL",
		Strategy:        StrategyCSP,
		MinDTE:          15,
		MaxDTE:          45,
		MinDelta:        0.15,
		MaxDelta:        0.35,
		PricingMode:     PricingMid,
		MinOpenInterest: 100,
		MaxSpreadPct:    0.20,
	}
	got, err := EvaluateStrategy(cfg, MarketContext{UnderlyingPrice: 190, Now: now}, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategy error: %v", err)
	}
	if len(got) != 1 || got[0].Legs[0].ContractSymbol != "P_VALID" {
		t.Fatalf("expected only P_VALID to pass liquidity filters, got %+v", got)
	}
}

func TestEvaluateStrategy_WingMatchingAndEdgeCases(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := "2027-01-07"
	ctx := MarketContext{UnderlyingPrice: 190, Now: now}

	t.Run("WingWidth no match within tolerance", func(t *testing.T) {
		chains := map[string][]broker.OptionContract{
			exp: {
				{Symbol: "P170", Underlying: "AAPL", OptionType: "put", Strike: 170, ExpirationDate: exp, Bid: 0.80, Ask: 0.90, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.10}},
				{Symbol: "P180", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.40, Ask: 2.60, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.25}},
			},
		}
		cfg := StrategyConfig{
			Symbol:          "AAPL",
			Strategy:        StrategyBullPutSpread,
			MinDTE:          15,
			MaxDTE:          45,
			MinDelta:        0.20,
			MaxDelta:        0.30,
			WingMode:        WingWidth,
			WingWidth:       5.0, // target 175, tol 1.75; 170 is 5 away -> no match
			PricingMode:     PricingMid,
			MinOpenInterest: 100,
			MaxSpreadPct:    0.20,
		}
		got, err := EvaluateStrategy(cfg, ctx, chains)
		if err != nil || len(got) != 0 {
			t.Fatalf("expected 0 candidates when no wing within tolerance, got %d (err=%v)", len(got), err)
		}
	})

	t.Run("WingWidth picks closest strike", func(t *testing.T) {
		chains := map[string][]broker.OptionContract{
			exp: {
				{Symbol: "P174", Underlying: "AAPL", OptionType: "put", Strike: 174, ExpirationDate: exp, Bid: 1.00, Ask: 1.10, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.11}},
				{Symbol: "P175", Underlying: "AAPL", OptionType: "put", Strike: 175, ExpirationDate: exp, Bid: 1.15, Ask: 1.25, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.13}},
				{Symbol: "P180", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.40, Ask: 2.60, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.25}},
			},
		}
		cfg := StrategyConfig{
			Symbol:          "AAPL",
			Strategy:        StrategyBullPutSpread,
			MinDTE:          15,
			MaxDTE:          45,
			MinDelta:        0.20,
			MaxDelta:        0.30,
			WingMode:        WingWidth,
			WingWidth:       5.0,
			PricingMode:     PricingMid,
			MinOpenInterest: 100,
			MaxSpreadPct:    0.20,
		}
		got, err := EvaluateStrategy(cfg, ctx, chains)
		if err != nil || len(got) != 1 {
			t.Fatalf("expected 1 candidate, got %d (err=%v)", len(got), err)
		}
		if got[0].Legs[0].Strike != 175 {
			t.Fatalf("expected closest wing strike 175, got %v", got[0].Legs[0].Strike)
		}
	})

	t.Run("WingDelta mode for Bull Put Spread and Iron Condor", func(t *testing.T) {
		chains := map[string][]broker.OptionContract{
			exp: sampleChain(exp),
		}
		for _, strat := range []StrategyType{StrategyBullPutSpread, StrategyIronCondor} {
			cfg := StrategyConfig{
				Symbol:          "AAPL",
				Strategy:        strat,
				MinDTE:          15,
				MaxDTE:          45,
				MinDelta:        0.20,
				MaxDelta:        0.30,
				WingMode:        WingDelta,
				LongMinDelta:    0.08,
				LongMaxDelta:    0.15,
				PricingMode:     PricingMid,
				MinOpenInterest: 100,
				MaxSpreadPct:    0.20,
			}
			got, err := EvaluateStrategy(cfg, ctx, chains)
			if err != nil || len(got) == 0 {
				t.Fatalf("expected WingDelta candidates for %s, got %d (err=%v)", strat, len(got), err)
			}
		}
	})

	t.Run("Asymmetric Iron Condor uses max wing width for collateral", func(t *testing.T) {
		chains := map[string][]broker.OptionContract{
			exp: {
				// Put side: 180 short / 175 long -> width = 5, credit = 2.50 - 1.20 = 1.30
				{Symbol: "P175", Underlying: "AAPL", OptionType: "put", Strike: 175, ExpirationDate: exp, Bid: 1.15, Ask: 1.25, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.10}},
				{Symbol: "P180", Underlying: "AAPL", OptionType: "put", Strike: 180, ExpirationDate: exp, Bid: 2.45, Ask: 2.55, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.25}},
				// Call side: 200 short / 210 long -> width = 10, credit = 2.20 - 0.50 = 1.70
				{Symbol: "C200", Underlying: "AAPL", OptionType: "call", Strike: 200, ExpirationDate: exp, Bid: 2.15, Ask: 2.25, OpenInterest: 300, Greeks: broker.Greeks{Delta: 0.25}},
				{Symbol: "C210", Underlying: "AAPL", OptionType: "call", Strike: 210, ExpirationDate: exp, Bid: 0.45, Ask: 0.55, OpenInterest: 300, Greeks: broker.Greeks{Delta: 0.08}},
			},
		}
		cfg := StrategyConfig{
			Symbol:          "AAPL",
			Strategy:        StrategyIronCondor,
			MinDTE:          15,
			MaxDTE:          45,
			MinDelta:        0.20,
			MaxDelta:        0.30,
			WingMode:        WingDelta,
			LongMinDelta:    0.05,
			LongMaxDelta:    0.12,
			PricingMode:     PricingMid,
			MinOpenInterest: 100,
			MaxSpreadPct:    0.25,
		}
		got, err := EvaluateStrategy(cfg, ctx, chains)
		if err != nil || len(got) != 1 {
			t.Fatalf("expected 1 asymmetric IC candidate, got %d (err=%v)", len(got), err)
		}
		// NetCredit = 1.30 + 1.70 = 3.00; MaxWidth = max(5, 10) = 10; Collateral = (10 - 3.00)*100 = 700
		if !almostEqual(got[0].NetCredit, 3.00, 1e-6) {
			t.Fatalf("NetCredit = %v, want 3.00", got[0].NetCredit)
		}
		if !almostEqual(got[0].Collateral, 700.0, 1e-6) || !almostEqual(got[0].MaxLoss, 700.0, 1e-6) {
			t.Fatalf("Collateral=%v MaxLoss=%v, want 700.0", got[0].Collateral, got[0].MaxLoss)
		}
	})

	t.Run("Crossed short legs and non-positive net credit rejected", func(t *testing.T) {
		chains := map[string][]broker.OptionContract{
			exp: {
				// shortPut=195 >= shortCall=190 -> crossed IC
				// also call credit < 0 if natural pricing (sell 190C bid=1.00, buy 195C ask=1.20)
				{Symbol: "P190", Underlying: "AAPL", OptionType: "put", Strike: 190, ExpirationDate: exp, Bid: 1.00, Ask: 1.10, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.10}},
				{Symbol: "P195", Underlying: "AAPL", OptionType: "put", Strike: 195, ExpirationDate: exp, Bid: 2.00, Ask: 2.10, OpenInterest: 300, Greeks: broker.Greeks{Delta: -0.25}},
				{Symbol: "C190", Underlying: "AAPL", OptionType: "call", Strike: 190, ExpirationDate: exp, Bid: 1.00, Ask: 1.10, OpenInterest: 300, Greeks: broker.Greeks{Delta: 0.25}},
				{Symbol: "C195", Underlying: "AAPL", OptionType: "call", Strike: 195, ExpirationDate: exp, Bid: 1.15, Ask: 1.25, OpenInterest: 300, Greeks: broker.Greeks{Delta: 0.10}},
			},
		}
		cfg := StrategyConfig{
			Symbol:          "AAPL",
			Strategy:        StrategyIronCondor,
			MinDTE:          15,
			MaxDTE:          45,
			MinDelta:        0.20,
			MaxDelta:        0.30,
			WingMode:        WingWidth,
			WingWidth:       5.0,
			PricingMode:     PricingNatural,
			MinOpenInterest: 100,
			MaxSpreadPct:    0.20,
		}
		got, err := EvaluateStrategy(cfg, ctx, chains)
		if err != nil || len(got) != 0 {
			t.Fatalf("expected 0 candidates for crossed/negative credit IC, got %d (err=%v)", len(got), err)
		}
	})
}

func TestTimeAndDTE_TimezoneAndMixedRange(t *testing.T) {
	// 2026-12-09 02:00 +08:00 == 2026-12-08 13:00 EST (still Dec 8 in NY!)
	shanghaiLoc := time.FixedZone("CST", 8*3600)
	nowShanghai := time.Date(2026, 12, 9, 2, 0, 0, 0, shanghaiLoc)

	dte, err := DaysToExpiration("2026-12-08", nowShanghai)
	if err != nil || dte != 0 {
		t.Fatalf("expected 0 DTE when Shanghai is +1d early morning vs NY, got dte=%d err=%v", dte, err)
	}
	tYears, err := TimeToExpirationYears("2026-12-08", nowShanghai)
	if err != nil || tYears <= 0 {
		t.Fatalf("expected positive TimeToExpirationYears at 13:00 EST, got %v (err=%v)", tYears, err)
	}

	// DST check: July 15 15:30 EDT (-04:00) has 30m until 16:00 EDT close
	edt := time.FixedZone("EDT", -4*3600)
	nowJuly := time.Date(2026, 7, 15, 15, 30, 0, 0, edt)
	tJuly, err := TimeToExpirationYears("2026-07-15", nowJuly)
	if err != nil {
		t.Fatalf("TimeToExpirationYears DST error: %v", err)
	}
	wantJuly := 0.5 / (365.0 * 24.0)
	if !almostEqual(tJuly, wantJuly, 1e-6) {
		t.Fatalf("DST tYears = %v, want %v", tJuly, wantJuly)
	}

	// Mixed range MinDTE=0, MaxDTE=7 includes 0DTE and 5DTE, skips past and 30DTE
	expPast := "2026-12-07"
	exp0 := "2026-12-08"
	exp5 := "2026-12-13"
	exp30 := "2027-01-07"
	chains := map[string][]broker.OptionContract{
		expPast: sampleChain(expPast),
		exp0:    sampleChain(exp0),
		exp5:    sampleChain(exp5),
		exp30:   sampleChain(exp30),
	}
	cfg := StrategyConfig{
		Symbol:          "AAPL",
		Strategy:        StrategyCSP,
		MinDTE:          0,
		MaxDTE:          7,
		MinDelta:        0.20,
		MaxDelta:        0.30,
		PricingMode:     PricingMid,
		MinOpenInterest: 100,
		MaxSpreadPct:    0.20,
	}
	got, err := EvaluateStrategy(cfg, MarketContext{UnderlyingPrice: 190, Now: nowShanghai}, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategy mixed range error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 candidates (0DTE and 5DTE), got %d", len(got))
	}
	seenExp := map[string]bool{}
	for _, c := range got {
		seenExp[c.Expiration] = true
	}
	if !seenExp[exp0] || !seenExp[exp5] || seenExp[expPast] || seenExp[exp30] {
		t.Fatalf("unexpected expirations in mixed range: %+v", seenExp)
	}
}

func TestDefaultRankBy(t *testing.T) {
	if got := DefaultRankBy(StrategyCSP); got != RankRiskAdjusted {
		t.Errorf("CSP default = %q, want %q", got, RankRiskAdjusted)
	}
	if got := DefaultRankBy(StrategyBullPutSpread); got != RankRiskAdjusted {
		t.Errorf("BullPut default = %q, want %q", got, RankRiskAdjusted)
	}
	if got := DefaultRankBy(StrategyBearCallSpread); got != RankRiskAdjusted {
		t.Errorf("BearCall default = %q, want %q", got, RankRiskAdjusted)
	}
	if got := DefaultRankBy(StrategyCC); got != RankTargetFit {
		t.Errorf("CC default = %q, want %q", got, RankTargetFit)
	}
	if got := DefaultRankBy(StrategyIronCondor); got != RankTargetFit {
		t.Errorf("IronCondor default = %q, want %q", got, RankTargetFit)
	}
}

func TestEvaluateStrategy_RankingModes(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp20 := "2026-12-28" // 20 DTE
	exp30 := "2027-01-07" // 30 DTE
	exp40 := "2027-01-17" // 40 DTE

	mkPut := func(sym, exp string, strike, bid, ask, delta, iv float64) broker.OptionContract {
		return broker.OptionContract{
			Symbol: sym, Underlying: "AAPL", OptionType: "put", Strike: strike, ExpirationDate: exp,
			Bid: bid, Ask: ask, OpenInterest: 500, Volume: 100,
			Greeks: broker.Greeks{Delta: delta, Theta: -0.05, MidIV: iv},
		}
	}

	chains := map[string][]broker.OptionContract{
		exp20: {
			// High AR, low POP (delta -0.35, 20 DTE)
			mkPut("P_AGGR", exp20, 185, 3.80, 4.00, -0.35, 0.32),
		},
		exp30: {
			// Midpoint Delta (-0.25) & Midpoint DTE (30) -> target_fit winner
			mkPut("P_MID", exp30, 180, 2.80, 3.00, -0.25, 0.28),
		},
		exp40: {
			// Highest POP (delta -0.15, 40 DTE) -> pop winner
			mkPut("P_SAFE", exp40, 170, 1.50, 1.70, -0.15, 0.25),
		},
	}

	baseCfg := StrategyConfig{
		Symbol:          "AAPL",
		Strategy:        StrategyCSP,
		MinDTE:          20,
		MaxDTE:          40,
		MinDelta:        0.15,
		MaxDelta:        0.35,
		PricingMode:     PricingMid,
		MinOpenInterest: 100,
		MaxSpreadPct:    0.20,
	}
	ctx := MarketContext{UnderlyingPrice: 190, Now: now}

	// annual_return: P_AGGR (20 DTE, 3.90/185) > P_MID > P_SAFE
	cfgAR := baseCfg
	cfgAR.RankBy = RankAnnualReturn
	gotAR, err := EvaluateStrategy(cfgAR, ctx, chains)
	if err != nil || len(gotAR) != 3 || gotAR[0].Legs[0].ContractSymbol != "P_AGGR" {
		t.Fatalf("RankAnnualReturn top = %+v (err=%v), want P_AGGR", gotAR, err)
	}

	// pop: P_SAFE (170P) > P_MID (180P) > P_AGGR (185P)
	cfgPOP := baseCfg
	cfgPOP.RankBy = RankPOP
	gotPOP, err := EvaluateStrategy(cfgPOP, ctx, chains)
	if err != nil || len(gotPOP) != 3 || gotPOP[0].Legs[0].ContractSymbol != "P_SAFE" {
		t.Fatalf("RankPOP top = %+v (err=%v), want P_SAFE", gotPOP, err)
	}

	// target_fit: P_MID (0.25 delta, 30 DTE) is exact midpoint of [0.15,0.35] and [20,40]
	cfgTF := baseCfg
	cfgTF.RankBy = RankTargetFit
	gotTF, err := EvaluateStrategy(cfgTF, ctx, chains)
	if err != nil || len(gotTF) != 3 || gotTF[0].Legs[0].ContractSymbol != "P_MID" {
		t.Fatalf("RankTargetFit top = %+v (err=%v), want P_MID", gotTF, err)
	}

	// risk_adjusted: AR * POP
	cfgRA := baseCfg
	cfgRA.RankBy = RankRiskAdjusted
	gotRA, err := EvaluateStrategy(cfgRA, ctx, chains)
	if err != nil || len(gotRA) != 3 {
		t.Fatalf("RankRiskAdjusted len = %d (err=%v)", len(gotRA), err)
	}
	if gotRA[0].AnnualizedReturn*gotRA[0].POP < gotRA[1].AnnualizedReturn*gotRA[1].POP {
		t.Fatalf("RankRiskAdjusted not sorted by AR*POP DESC")
	}
}
