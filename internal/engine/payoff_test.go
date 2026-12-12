package engine

import (
	"math"
	"testing"
)

func TestBuildPayoffSeries_AllStrategiesAndEdgeCases(t *testing.T) {
	t.Run("empty legs returns nil", func(t *testing.T) {
		if pts := BuildPayoffSeries(StrategyCSP, nil, 100, 0, 1.0); pts != nil {
			t.Fatalf("expected nil for empty legs, got %v", pts)
		}
	})

	t.Run("CSP payoff and breakeven", func(t *testing.T) {
		legs := []Leg{{Action: "sell", OptionType: "put", Strike: 140}}
		pts := BuildPayoffSeries(StrategyCSP, legs, 150, 0, 3.50)
		if len(pts) < 40 {
			t.Fatalf("expected >=40 points, got %d", len(pts))
		}
		// At strike 140, P&L = +350; at 150 (above strike), P&L = +350; at 136.50, P&L = 0
		foundStrike := false
		for _, p := range pts {
			if p.Price == 140 {
				foundStrike = true
				if math.Abs(p.PL-350) > 1e-6 {
					t.Errorf("CSP P&L at strike 140 = %v, want 350", p.PL)
				}
			}
			if p.Price > 140 && math.Abs(p.PL-350) > 1e-6 {
				t.Errorf("CSP P&L above strike (%v) = %v, want 350", p.Price, p.PL)
			}
			if p.Price < 140 {
				want := (3.50 - (140 - p.Price)) * 100.0
				if math.Abs(p.PL-want) > 1.5 {
					t.Errorf("CSP P&L at %v = %v, want %v", p.Price, p.PL, want)
				}
			}
		}
		if !foundStrike {
			t.Fatal("missing exact strike 140")
		}
	})

	t.Run("CC payoff with explicit costBasis vs underlyingPrice fallback", func(t *testing.T) {
		legs := []Leg{{Action: "sell", OptionType: "call", Strike: 195}}
		// Explicit costBasis = 182, credit = 2.50 -> max profit above 195 = (195-182+2.50)*100 = 1550
		ptsExplicit := BuildPayoffSeries(StrategyCC, legs, 190, 182, 2.50)
		for _, p := range ptsExplicit {
			if p.Price >= 195 && math.Abs(p.PL-1550) > 1e-6 {
				t.Errorf("CC explicit CB P&L at %v = %v, want 1550", p.Price, p.PL)
			}
		}

		// costBasis = 0 -> falls back to underlyingPrice = 190 -> max profit above 195 = (195-190+2.50)*100 = 750
		ptsFallback := BuildPayoffSeries(StrategyCC, legs, 190, 0, 2.50)
		for _, p := range ptsFallback {
			if p.Price >= 195 && math.Abs(p.PL-750) > 1e-6 {
				t.Errorf("CC fallback CB P&L at %v = %v, want 750", p.Price, p.PL)
			}
		}
	})

	t.Run("Bull Put Spread plateaus", func(t *testing.T) {
		legs := []Leg{
			{Action: "buy", OptionType: "put", Strike: 175},
			{Action: "sell", OptionType: "put", Strike: 180},
		}
		// Credit = 1.50 -> max profit = 150 above 180, max loss = -350 below 175
		pts := BuildPayoffSeries(StrategyBullPutSpread, legs, 190, 0, 1.50)
		seen := map[float64]float64{}
		for _, p := range pts {
			seen[p.Price] = p.PL
			if p.Price >= 180 && math.Abs(p.PL-150) > 1e-6 {
				t.Errorf("BPS above 180 (%v) = %v, want 150", p.Price, p.PL)
			}
			if p.Price <= 175 && math.Abs(p.PL-(-350)) > 1e-6 {
				t.Errorf("BPS below 175 (%v) = %v, want -350", p.Price, p.PL)
			}
		}
		if seen[180] != 150 || seen[175] != -350 {
			t.Errorf("unexpected BPS corner values: 180->%v, 175->%v", seen[180], seen[175])
		}
	})

	t.Run("Bear Call Spread plateaus", func(t *testing.T) {
		legs := []Leg{
			{Action: "sell", OptionType: "call", Strike: 200},
			{Action: "buy", OptionType: "call", Strike: 205},
		}
		// Credit = 1.25 -> max profit = 125 below 200, max loss = -375 above 205
		pts := BuildPayoffSeries(StrategyBearCallSpread, legs, 190, 0, 1.25)
		seen := map[float64]float64{}
		for _, p := range pts {
			seen[p.Price] = p.PL
			if p.Price <= 200 && math.Abs(p.PL-125) > 1e-6 {
				t.Errorf("BCS below 200 (%v) = %v, want 125", p.Price, p.PL)
			}
			if p.Price >= 205 && math.Abs(p.PL-(-375)) > 1e-6 {
				t.Errorf("BCS above 205 (%v) = %v, want -375", p.Price, p.PL)
			}
		}
		if seen[200] != 125 || seen[205] != -375 {
			t.Errorf("unexpected BCS corner values: 200->%v, 205->%v", seen[200], seen[205])
		}
	})

	t.Run("low strike clamps prices >= 0", func(t *testing.T) {
		legs := []Leg{{Action: "sell", OptionType: "put", Strike: 3}}
		pts := BuildPayoffSeries(StrategyCSP, legs, 4, 0, 0.40)
		if len(pts) == 0 {
			t.Fatal("expected payoff points")
		}
		if pts[0].Price < 0 {
			t.Fatalf("expected non-negative minimum price, got %v", pts[0].Price)
		}
	})

	t.Run("narrow spread stays tightly framed around strikes and spot", func(t *testing.T) {
		legs := []Leg{
			{Action: "buy", OptionType: "put", Strike: 752},
			{Action: "sell", OptionType: "put", Strike: 757},
		}
		pts := BuildPayoffSeries(StrategyBullPutSpread, legs, 760.65, 0, 0.505)
		if len(pts) == 0 {
			t.Fatal("expected payoff points")
		}
		minP, maxP := pts[0].Price, pts[len(pts)-1].Price
		if minP > 752 || maxP < 760.65 {
			t.Fatalf("expected range to cover strikes and spot, got [%v, %v]", minP, maxP)
		}
		if maxP-minP > 30 {
			t.Fatalf("expected tight x-axis span (<=30) for $5 spread, got %.2f ([%v, %v])", maxP-minP, minP, maxP)
		}
	})
}
