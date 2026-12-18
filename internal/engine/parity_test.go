package engine

import (
	"math"
	"testing"
)

func TestEstimateParitySpot_ExactRecovery(t *testing.T) {
	tYears := 30.0 / 365.0
	r := 0.05
	spot := 601.25
	expRT := math.Exp(r * tYears)

	// Synthesize Call/Put mids satisfying C_mid - P_mid = (S - K) / exp(r*T).
	mkPair := func(k float64) []ParityQuote {
		diff := (spot - k) / expRT
		tv := 2.0
		cMid, pMid := tv, tv
		if diff >= 0 {
			cMid = tv + diff
		} else {
			pMid = tv - diff
		}
		return []ParityQuote{
			{OptionType: "CALL", Strike: k, Bid: cMid - 0.05, Ask: cMid + 0.05},
			{OptionType: " put ", Strike: k, Bid: pMid - 0.05, Ask: pMid + 0.05},
		}
	}

	quotes := append(mkPair(600), mkPair(602)...)
	got, ok := EstimateParitySpot(quotes, tYears, r, 2)
	if !ok {
		t.Fatalf("expected valid parity spot, got ok=false")
	}
	if math.Abs(got-spot) > 1e-9 {
		t.Fatalf("EstimateParitySpot = %.10f, want %.10f", got, spot)
	}

	// At expiration (tYears == 0): exp(r*0) = 1.0 -> S = K + (C_mid - P_mid).
	atExp := []ParityQuote{
		{OptionType: "call", Strike: 600, Bid: 1.90, Ask: 2.10},
		{OptionType: "put", Strike: 600, Bid: 0.90, Ask: 1.10},
	}
	got0, ok0 := EstimateParitySpot(atExp, 0, r, 2)
	if !ok0 || math.Abs(got0-601.0) > 1e-9 {
		t.Fatalf("at expiry: got (%.6f, %v), want (601.0, true)", got0, ok0)
	}
}

func TestEstimateParitySpot_TopMaxPairsAndTieBreaking(t *testing.T) {
	// tYears == 0 so S = K + (C_mid - P_mid).
	// K=600: |C-P| = 0.20, S = 600.20
	// K=601: |C-P| = 0.20, S = 600.80 (same diff as 600 -> tie-broken by ascending strike)
	// K=590: |C-P| = 5.00, S = 595.00 (far OTM noisy quote)
	quotes := []ParityQuote{
		{OptionType: "call", Strike: 590, Bid: 5.90, Ask: 6.10},
		{OptionType: "put", Strike: 590, Bid: 0.90, Ask: 1.10},
		{OptionType: "call", Strike: 601, Bid: 0.90, Ask: 1.10},
		{OptionType: "put", Strike: 601, Bid: 1.10, Ask: 1.30},
		{OptionType: "call", Strike: 600, Bid: 1.10, Ask: 1.30},
		{OptionType: "put", Strike: 600, Bid: 0.90, Ask: 1.10},
	}

	// maxPairs=1 picks K=600 over K=601 via ascending-strike tie-break.
	got1, ok1 := EstimateParitySpot(quotes, 0, 0.045, 1)
	if !ok1 || math.Abs(got1-600.20) > 1e-9 {
		t.Fatalf("maxPairs=1: got (%.6f, %v), want (600.20, true)", got1, ok1)
	}

	// maxPairs=2 averages K=600 (600.20) and K=601 (600.80) = 600.50, excluding K=590.
	got2, ok2 := EstimateParitySpot(quotes, 0, 0.045, 2)
	if !ok2 || math.Abs(got2-600.50) > 1e-9 {
		t.Fatalf("maxPairs=2: got (%.6f, %v), want (600.50, true)", got2, ok2)
	}

	// maxPairs<=0 averages all 3 valid pairs: (600.20 + 600.80 + 595.00) / 3.
	wantAll := (600.20 + 600.80 + 595.00) / 3.0
	gotAll, okAll := EstimateParitySpot(quotes, 0, 0.045, 0)
	if !okAll || math.Abs(gotAll-wantAll) > 1e-9 {
		t.Fatalf("maxPairs=0: got (%.6f, %v), want (%.6f, true)", gotAll, okAll, wantAll)
	}
}

func TestEstimateParitySpot_FiltersInvalidInputs(t *testing.T) {
	if _, ok := EstimateParitySpot(nil, 0.1, 0.045, 2); ok {
		t.Fatalf("expected false for empty quotes")
	}

	invalid := []ParityQuote{
		{OptionType: "call", Strike: 0, Bid: 1.0, Ask: 1.2},     // Strike <= 0
		{OptionType: "put", Strike: 0, Bid: 1.0, Ask: 1.2},      // Strike <= 0
		{OptionType: "call", Strike: 600, Bid: 0, Ask: 1.0},     // Bid <= 0
		{OptionType: "put", Strike: 600, Bid: 1.0, Ask: 0},      // Ask <= 0
		{OptionType: "call", Strike: 601, Bid: 1.5, Ask: 1.2},   // crossed: Ask < Bid
		{OptionType: "put", Strike: 601, Bid: 1.0, Ask: 1.2},    // valid put, no valid call
		{OptionType: "call", Strike: 602, Bid: 1.0, Ask: 1.2},   // one-sided call only
		{OptionType: "future", Strike: 603, Bid: 1.0, Ask: 1.2}, // unknown option type
		{OptionType: "put", Strike: 603, Bid: 1.0, Ask: 1.2},    // unpaired
	}
	if _, ok := EstimateParitySpot(invalid, 0.1, 0.045, 2); ok {
		t.Fatalf("expected false when all quotes are invalid or unpaired")
	}

	// Implied spot <= 0 must be rejected.
	negSpot := []ParityQuote{
		{OptionType: "call", Strike: 5, Bid: 0.10, Ask: 0.20},
		{OptionType: "put", Strike: 5, Bid: 9.90, Ask: 10.10},
	}
	if _, ok := EstimateParitySpot(negSpot, 0, 0.045, 2); ok {
		t.Fatalf("expected false when implied spot <= 0")
	}
}

func TestEstimateParitySpot_FloatStrikeKeyAndDefaults(t *testing.T) {
	tYears := 10.0 / 365.0
	quotes := []ParityQuote{
		{OptionType: "call", Strike: 600.0, Bid: 2.40, Ask: 2.60},
		{OptionType: "put", Strike: 600.0000001, Bid: 1.40, Ask: 1.60},
	}

	// riskFreeRate <= 0 falls back to DefaultRiskFreeRate.
	want := 600.0 + math.Exp(DefaultRiskFreeRate*tYears)*(2.50-1.50)
	got, ok := EstimateParitySpot(quotes, tYears, 0, 2)
	if !ok || math.Abs(got-want) > 1e-9 {
		t.Fatalf("default r: got (%.10f, %v), want (%.10f, true)", got, ok, want)
	}

	// Negative tYears is clamped to 0.
	gotNegT, okNegT := EstimateParitySpot(quotes, -0.5, 0.05, 2)
	if !okNegT || math.Abs(gotNegT-601.0) > 1e-9 {
		t.Fatalf("negative tYears: got (%.10f, %v), want (601.0, true)", gotNegT, okNegT)
	}
}
