package engine

import (
	"math"
	"strings"
	"testing"

	"lazyoption/internal/domain"
)

func TestValuationModeNormalizeAndValidate(t *testing.T) {
	spec := NormalizeSpec(StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []LegSpec{
			{ID: "sp", Side: "sell", Right: "put", QtyRatio: 1, DTE: DTERange{Min: 0, Max: 0}, Selector: LegSelector{Mode: "atm"}},
		},
		Sizing: SizingSpec{Mode: "fixed", Quantity: 1},
		Entry:  EntrySpec{OrderType: "limit"},
	})
	if spec.Entry.ValuationMode != ValuationMid {
		t.Fatalf("default valuation_mode = %q, want %q", spec.Entry.ValuationMode, ValuationMid)
	}

	bad := spec
	bad.Entry.ValuationMode = "bid"
	if err := ValidateSpec(bad); err == nil || !strings.Contains(err.Error(), "valuation_mode") {
		t.Fatalf("expected valuation_mode validation error, got %v", err)
	}

	naturalWithConcession := spec
	naturalWithConcession.Entry.ValuationMode = ValuationNatural
	naturalWithConcession.Entry.PriceConcession = 0.5
	if err := ValidateSpec(naturalWithConcession); err != nil {
		t.Fatalf("expected limit concession to be allowed with natural valuation, got %v", err)
	}

	marketWithConcession := spec
	marketWithConcession.Entry.OrderType = "market"
	marketWithConcession.Entry.PriceConcession = 0.5
	if err := ValidateSpec(marketWithConcession); err == nil {
		t.Fatal("expected price_concession with market order to fail validation")
	}
}

func TestBuildCandidateFromLegs_ValuationIndependentOfConcession(t *testing.T) {
	ordered := []resolvedLeg{
		{
			spec: LegSpec{ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1},
			contract: domain.OptionContract{
				Symbol: "SPY261219P00500000", OptionType: "put", Strike: 500,
				ExpirationDate: "2026-12-19", Bid: 2.00, Ask: 2.20,
			},
			exp: "2026-12-19", dte: 1, tYears: 1.0 / 365.0,
		},
		{
			spec: LegSpec{ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1},
			contract: domain.OptionContract{
				Symbol: "SPY261219P00490000", OptionType: "put", Strike: 490,
				ExpirationDate: "2026-12-19", Bid: 1.00, Ask: 1.20,
			},
			exp: "2026-12-19", dte: 1, tYears: 1.0 / 365.0,
		},
	}
	ctx := MarketContext{UnderlyingPrice: 500, RiskFreeRate: 0.045}

	midSpec := StrategySpec{
		Symbols: []string{"SPY"},
		Entry:   EntrySpec{OrderType: "limit", ValuationMode: ValuationMid, PriceConcession: 0.5},
	}
	midCand, ok := buildCandidateFromLegs(midSpec, "SPY", StrategyBullPutSpread, ctx, ordered, ValuationMid)
	if !ok {
		t.Fatal("expected mid valuation candidate")
	}
	if math.Abs(midCand.NetCredit-1.00) > 1e-9 {
		t.Fatalf("mid valuation NetCredit = %.4f, want 1.0000 (concession must not affect valuation)", midCand.NetCredit)
	}

	naturalSpec := StrategySpec{
		Symbols: []string{"SPY"},
		Entry:   EntrySpec{OrderType: "limit", ValuationMode: ValuationNatural, PriceConcession: 0.5},
	}
	naturalCand, ok := buildCandidateFromLegs(naturalSpec, "SPY", StrategyBullPutSpread, ctx, ordered, ValuationNatural)
	if !ok {
		t.Fatal("expected natural valuation candidate")
	}
	if math.Abs(naturalCand.NetCredit-0.80) > 1e-9 {
		t.Fatalf("natural valuation NetCredit = %.4f, want 0.8000 (sell bid 2.00 - buy ask 1.20)", naturalCand.NetCredit)
	}
}

func TestBuildCandidateFromLegs_PreservesSubCentMidCredit(t *testing.T) {
	ordered := []resolvedLeg{
		{
			spec: LegSpec{ID: "short_put", Side: "sell", Right: "put", QtyRatio: 1},
			contract: domain.OptionContract{
				Symbol: "SPXW  260504P05980000", OptionType: "put", Strike: 5980,
				ExpirationDate: "2026-05-04", Bid: 2.10, Ask: 2.20,
			},
			exp: "2026-05-04", dte: 0, tYears: 0,
		},
		{
			spec: LegSpec{ID: "long_put", Side: "buy", Right: "put", QtyRatio: 1},
			contract: domain.OptionContract{
				Symbol: "SPXW  260504P05975000", OptionType: "put", Strike: 5975,
				ExpirationDate: "2026-05-04", Bid: 1.70, Ask: 1.75,
			},
			exp: "2026-05-04", dte: 0, tYears: 0,
		},
	}
	spec := StrategySpec{
		Symbols: []string{"SPXW"},
		Entry:   EntrySpec{OrderType: "limit", ValuationMode: ValuationMid},
	}
	cand, ok := buildCandidateFromLegs(spec, "SPXW", StrategyBullPutSpread, MarketContext{UnderlyingPrice: 6000}, ordered, ValuationMid)
	if !ok {
		t.Fatal("expected candidate")
	}
	if math.Abs(cand.NetCredit-0.425) > 1e-9 {
		t.Fatalf("NetCredit = %.6f, want 0.425000 (sub-cent mid credit preserved)", cand.NetCredit)
	}
	if math.Abs(cand.MaxProfit-42.5) > 1e-9 || math.Abs(cand.Collateral-457.5) > 1e-9 {
		t.Fatalf("MaxProfit/Collateral = %.2f/%.2f, want 42.50/457.50", cand.MaxProfit, cand.Collateral)
	}
}
