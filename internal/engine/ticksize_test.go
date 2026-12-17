package engine

import (
	"math"
	"testing"
)

func TestOptionTickSizeAndAlign(t *testing.T) {
	cases := []struct {
		name       string
		symbol     string
		price      float64
		isPenny    bool
		isMultiLeg bool
		minInc     float64
		wantTick   float64
		wantAlign  float64
	}{
		{"SPY high single", "SPY", 12.34, true, false, 0, 0.01, 12.34},
		{"QQQ high single", "QQQ", 5.67, true, false, 0, 0.01, 5.67},
		{"IWM low single", "IWM", 0.43, true, false, 0, 0.01, 0.43},
		{"XSP single below $3", "XSP", 1.23, false, false, 0, 0.01, 1.23},
		{"XSP single at $3+", "XSP", 4.13, false, false, 0, 0.05, 4.15},
		{"XSP multi-leg at $3+", "XSP", 4.13, false, true, 0, 0.01, 4.13},
		{"SPX below $3", "SPX", 1.23, false, false, 0, 0.05, 1.25},
		{"SPXW at $3+", "SPXW", 4.54, false, true, 0, 0.10, 4.50},
		{"Penny equity < $3", "AAPL", 1.47, true, false, 0, 0.01, 1.47},
		{"Penny equity >= $3", "AAPL", 4.13, true, false, 0, 0.05, 4.15},
		{"Non-penny equity < $3", "XYZ", 1.47, false, false, 0, 0.05, 1.45},
		{"Non-penny equity >= $3", "XYZ", 4.13, false, false, 0, 0.10, 4.10},
		{"Equity multi-leg COB", "AAPL", 4.13, true, true, 0, 0.01, 4.13},
		{"Min floor 1 tick", "SPX", 0.01, false, false, 0, 0.05, 0.05},
		{"Explicit minIncrement respected", "AAPL", 1.23, true, false, 0.05, 0.05, 1.25},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OptionTickSize(tc.symbol, tc.price, tc.isPenny, tc.isMultiLeg, tc.minInc); math.Abs(got-tc.wantTick) > 1e-9 {
				t.Fatalf("OptionTickSize = %.2f, want %.2f", got, tc.wantTick)
			}
			if got := AlignOptionPrice(tc.symbol, tc.price, tc.isPenny, tc.isMultiLeg, tc.minInc); math.Abs(got-tc.wantAlign) > 1e-9 {
				t.Fatalf("AlignOptionPrice = %.2f, want %.2f", got, tc.wantAlign)
			}
		})
	}

	// EffectiveChaseStep never stalls below 1 tick.
	if step := EffectiveChaseStep("SPX", 4.50, 0.01, false, false, 0); math.Abs(step-0.10) > 1e-9 {
		t.Fatalf("EffectiveChaseStep(SPX, 4.50, 0.01) = %.2f, want 0.10", step)
	}
	if step := EffectiveChaseStep("AAPL", 4.50, 0.02, true, false, 0); math.Abs(step-0.05) > 1e-9 {
		t.Fatalf("EffectiveChaseStep(AAPL, 4.50, 0.02) = %.2f, want 0.05", step)
	}
}
