package engine

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

func TestBSPrice_PutCallParity(t *testing.T) {
	spot := 190.0
	strike := 185.0
	r := DefaultRiskFreeRate
	sigma := 0.30
	tYears := 30.0 / 365.0

	call := BSPrice("call", spot, strike, tYears, r, sigma)
	put := BSPrice("put", spot, strike, tYears, r, sigma)
	lhs := call - put
	rhs := spot - strike*math.Exp(-r*tYears)

	if math.Abs(lhs-rhs) > 1e-6 {
		t.Fatalf("put-call parity mismatch: C-P=%v, S-Ke^-rT=%v", lhs, rhs)
	}
}

func TestImpliedVolatility_RoundTrip(t *testing.T) {
	cases := []struct {
		name       string
		optionType string
		spot       float64
		strike     float64
		dte        int
		sigma      float64
	}{
		{"OTM Put", "put", 190, 175, 30, 0.32},
		{"ATM Put", "put", 190, 190, 21, 0.25},
		{"ITM Put", "put", 190, 205, 45, 0.40},
		{"OTM Call", "call", 190, 205, 30, 0.28},
		{"ATM Call", "call", 190, 190, 21, 0.35},
		{"ITM Call", "call", 190, 175, 45, 0.22},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tYears := float64(tc.dte) / 365.0
			price := BSPrice(tc.optionType, tc.spot, tc.strike, tYears, DefaultRiskFreeRate, tc.sigma)
			gotIV, ok := ImpliedVolatility(tc.optionType, price, tc.spot, tc.strike, tYears, DefaultRiskFreeRate)
			if !ok {
				t.Fatalf("ImpliedVolatility failed for %s (price=%v)", tc.name, price)
			}
			if math.Abs(gotIV-tc.sigma) > 1e-4 {
				t.Fatalf("recovered IV=%v, want %v", gotIV, tc.sigma)
			}
		})
	}
}

func TestBSGreeks_SignsAndParity(t *testing.T) {
	spot := 190.0
	strike := 185.0
	tYears := 30.0 / 365.0
	sigma := 0.30

	callG := BSGreeks("call", spot, strike, tYears, DefaultRiskFreeRate, sigma)
	putG := BSGreeks("put", spot, strike, tYears, DefaultRiskFreeRate, sigma)

	if callG.Delta <= 0 || callG.Delta >= 1 {
		t.Fatalf("unexpected call delta: %v", callG.Delta)
	}
	if putG.Delta >= 0 || putG.Delta <= -1 {
		t.Fatalf("unexpected put delta: %v", putG.Delta)
	}
	if math.Abs((callG.Delta-putG.Delta)-1.0) > 1e-6 {
		t.Fatalf("expected callDelta - putDelta = 1, got %v", callG.Delta-putG.Delta)
	}
	if callG.Gamma <= 0 || callG.Vega <= 0 || callG.Theta >= 0 {
		t.Fatalf("unexpected call greeks: %+v", callG)
	}
	if putG.Gamma <= 0 || putG.Vega <= 0 || putG.Theta >= 0 {
		t.Fatalf("unexpected put greeks: %+v", putG)
	}
}

func TestEvaluateStrategy_RawZeroGreeks(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := "2027-01-07" // 30 DTE
	spot := 190.0
	tYears := 30.0 / 365.0
	sigma := 0.30

	mkRaw := func(sym, optType string, strike float64) domain.OptionContract {
		mid := BSPrice(optType, spot, strike, tYears, DefaultRiskFreeRate, sigma)
		return domain.OptionContract{
			Symbol:         sym,
			Underlying:     "AAPL",
			OptionType:     optType,
			Strike:         strike,
			ExpirationDate: exp,
			Bid:            math.Max(0.05, mid-0.05),
			Ask:            mid + 0.05,
			OpenInterest:   500,
			Volume:         120,
			// Intentionally zero Greeks — must be computed locally.
		}
	}

	chains := map[string][]domain.OptionContract{
		exp: {
			mkRaw("AAPL_170P", "put", 170),
			mkRaw("AAPL_175P", "put", 175),
			mkRaw("AAPL_180P", "put", 180),
			mkRaw("AAPL_200C", "call", 200),
			mkRaw("AAPL_205C", "call", 205),
		},
	}

	ctx := MarketContext{
		UnderlyingPrice: spot,
		Now:             now,
	}

	for _, strat := range []string{"csp", "bull_put_spread", "iron_condor"} {
		spec, err := BuildPreset(strat, PresetOptions{
			Symbols:   []string{"AAPL"},
			MinDTE:    15,
			MaxDTE:    45,
			MinDelta:  0.10,
			MaxDelta:  0.40,
			WingWidth: 5,
		})
		if err != nil {
			t.Fatalf("BuildPreset(%s): %v", strat, err)
		}
		spec.Constraints.MinAnnualReturn = 0.05
		for i := range spec.Legs {
			spec.Legs[i].Liquidity.MaxSpreadPct = 0.20
		}
		cands, err := EvaluateStrategySpec(spec, "AAPL", ctx, chains)
		if err != nil {
			t.Fatalf("EvaluateStrategySpec(%s) error: %v", strat, err)
		}
		if len(cands) == 0 {
			t.Fatalf("expected candidates for %s from raw zero-Greek chain, got 0", strat)
		}
		for _, leg := range cands[0].Legs {
			if leg.IV <= 0 || leg.Delta == 0 {
				t.Fatalf("expected locally computed IV and Delta on leg %+v", leg)
			}
		}
	}
}

func TestTimeToExpirationYears_0DTE(t *testing.T) {
	loc := nyLocation()
	exp := "2026-12-08"

	morning := time.Date(2026, 12, 8, 10, 0, 0, 0, loc)
	tMorning, err := TimeToExpirationYears(exp, morning)
	if err != nil {
		t.Fatalf("TimeToExpirationYears morning error: %v", err)
	}
	wantMorning := 6.0 / (365.0 * 24.0)
	if math.Abs(tMorning-wantMorning) > 1e-6 {
		t.Fatalf("morning tYears = %v, want %v", tMorning, wantMorning)
	}

	afterClose := time.Date(2026, 12, 8, 16, 5, 0, 0, loc)
	tClose, err := TimeToExpirationYears(exp, afterClose)
	if err != nil {
		t.Fatalf("TimeToExpirationYears afterClose error: %v", err)
	}
	if tClose != 0 {
		t.Fatalf("expected 0 after market close, got %v", tClose)
	}
}

func TestEvaluateStrategy_0DTE_Intraday(t *testing.T) {
	loc := nyLocation()
	expToday := "2026-12-08"
	expLater := "2027-01-07"
	morning := time.Date(2026, 12, 8, 10, 0, 0, 0, loc)
	tIntraday := 6.0 / (365.0 * 24.0)
	spot := 580.0
	sigma := 0.28

	mkRaw := func(sym, exp, optType string, strike, tYears float64) domain.OptionContract {
		mid := BSPrice(optType, spot, strike, tYears, DefaultRiskFreeRate, sigma)
		spread := math.Max(0.01, mid*0.05)
		bid := math.Max(0.01, mid-spread)
		ask := mid + spread
		return domain.OptionContract{
			Symbol:         sym,
			Underlying:     "SPY",
			OptionType:     optType,
			Strike:         strike,
			ExpirationDate: exp,
			Bid:            bid,
			Ask:            ask,
			OpenInterest:   1000,
			Volume:         500,
		}
	}

	chains := map[string][]domain.OptionContract{
		expToday: {
			mkRaw("SPY_0DTE_573P", expToday, "put", 573, tIntraday),
			mkRaw("SPY_0DTE_578P", expToday, "put", 578, tIntraday),
			mkRaw("SPY_0DTE_582C", expToday, "call", 582, tIntraday),
			mkRaw("SPY_0DTE_587C", expToday, "call", 587, tIntraday),
		},
		expLater: {
			mkRaw("SPY_30D_555P", expLater, "put", 555, 30.0/365.0),
			mkRaw("SPY_30D_560P", expLater, "put", 560, 30.0/365.0),
			mkRaw("SPY_30D_600C", expLater, "call", 600, 30.0/365.0),
			mkRaw("SPY_30D_605C", expLater, "call", 605, 30.0/365.0),
		},
	}

	spec, err := BuildPreset("iron_condor", PresetOptions{
		Symbols:   []string{"SPY"},
		MinDTE:    0,
		MaxDTE:    0,
		MinDelta:  0.10,
		MaxDelta:  0.45,
		WingWidth: 5,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	spec.Constraints.MinAnnualReturn = 0.05
	for i := range spec.Legs {
		spec.Legs[i].Liquidity.MaxSpreadPct = 0.30
	}

	cands, err := EvaluateStrategySpec(spec, "SPY", MarketContext{UnderlyingPrice: spot, Now: morning}, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategySpec 0DTE error: %v", err)
	}
	if len(cands) == 0 {
		t.Fatal("expected at least 1 0DTE iron condor candidate at 10:00 ET, got 0")
	}
	for _, c := range cands {
		if c.DTE != 0 || c.Expiration != expToday {
			t.Fatalf("expected only 0DTE (%s), got DTE=%d exp=%s", expToday, c.DTE, c.Expiration)
		}
		if c.AnnualizedReturn <= 0 {
			t.Fatalf("expected positive annualized return for 0DTE, got %v", c.AnnualizedReturn)
		}
		for _, leg := range c.Legs {
			if leg.IV <= 0 || leg.Delta == 0 || leg.Theta >= 0 {
				t.Fatalf("expected intraday BS Greeks on 0DTE leg %+v", leg)
			}
		}
	}

	// After 16:00 ET close, 0DTE must return 0 candidates.
	afterClose := time.Date(2026, 12, 8, 16, 5, 0, 0, loc)
	closedCands, err := EvaluateStrategySpec(spec, "SPY", MarketContext{UnderlyingPrice: spot, Now: afterClose}, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategySpec after close error: %v", err)
	}
	if len(closedCands) != 0 {
		t.Fatalf("expected 0 candidates after 16:00 ET close, got %d", len(closedCands))
	}
}

func TestBSPriceAndGreeks_GoldenVectors(t *testing.T) {
	// Hull textbook example: S=42, K=40, T=0.5, r=0.10, sigma=0.20
	// d1 = (ln(42/40) + (0.10 + 0.02)*0.5) / (0.20*sqrt(0.5)) = 0.7692626
	// d2 = d1 - 0.141421356 = 0.6278412
	// Call = 4.759422, Put = 0.808599
	// CallDelta = 0.77913, PutDelta = -0.22087
	// Gamma = 0.04996, Vega(per 1%) = 0.08813
	// CallTheta(annual) = -4.55909 (/365 = -0.012491), PutTheta(annual) = -0.75399 (/365 = -0.002066)
	s, k, tYears, r, sigma := 42.0, 40.0, 0.5, 0.10, 0.20

	callPrice := BSPrice("call", s, k, tYears, r, sigma)
	putPrice := BSPrice("put", s, k, tYears, r, sigma)
	if math.Abs(callPrice-4.7594) > 1e-3 {
		t.Fatalf("Hull call price = %v, want ~4.7594", callPrice)
	}
	if math.Abs(putPrice-0.8086) > 1e-3 {
		t.Fatalf("Hull put price = %v, want ~0.8086", putPrice)
	}

	cg := BSGreeks("call", s, k, tYears, r, sigma)
	pg := BSGreeks("put", s, k, tYears, r, sigma)

	if math.Abs(cg.Delta-0.7791) > 1e-3 {
		t.Fatalf("Hull call delta = %v, want ~0.7791", cg.Delta)
	}
	if math.Abs(pg.Delta-(-0.2209)) > 1e-3 {
		t.Fatalf("Hull put delta = %v, want ~-0.2209", pg.Delta)
	}
	if math.Abs(cg.Gamma-0.0500) > 1e-3 || math.Abs(pg.Gamma-0.0500) > 1e-3 {
		t.Fatalf("Hull gamma call=%v put=%v, want ~0.0500", cg.Gamma, pg.Gamma)
	}
	if math.Abs(cg.Vega-0.0881) > 1e-3 || math.Abs(pg.Vega-0.0881) > 1e-3 {
		t.Fatalf("Hull vega call=%v put=%v, want ~0.0881", cg.Vega, pg.Vega)
	}
	if math.Abs(cg.Theta-(-4.5591/365.0)) > 1e-4 {
		t.Fatalf("Hull call theta = %v, want ~%v", cg.Theta, -4.5591/365.0)
	}
	if math.Abs(pg.Theta-(-0.7540/365.0)) > 1e-4 {
		t.Fatalf("Hull put theta = %v, want ~%v", pg.Theta, -0.7540/365.0)
	}
}

func TestBSGreeks_FiniteDifference(t *testing.T) {
	cases := []struct {
		name       string
		optionType string
		spot       float64
		strike     float64
		tYears     float64
		r          float64
		sigma      float64
	}{
		{"OTM Call", "call", 190, 200, 30.0 / 365.0, 0.045, 0.30},
		{"ATM Put", "put", 190, 190, 21.0 / 365.0, 0.045, 0.28},
		{"ITM Put", "put", 190, 205, 45.0 / 365.0, 0.045, 0.35},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := BSGreeks(tc.optionType, tc.spot, tc.strike, tc.tYears, tc.r, tc.sigma)

			ds := 1e-3
			pUp := BSPrice(tc.optionType, tc.spot+ds, tc.strike, tc.tYears, tc.r, tc.sigma)
			pMid := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears, tc.r, tc.sigma)
			pDn := BSPrice(tc.optionType, tc.spot-ds, tc.strike, tc.tYears, tc.r, tc.sigma)

			fdDelta := (pUp - pDn) / (2 * ds)
			fdGamma := (pUp - 2*pMid + pDn) / (ds * ds)

			dv := 1e-4
			vUp := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears, tc.r, tc.sigma+dv)
			vDn := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears, tc.r, tc.sigma-dv)
			fdVega := ((vUp - vDn) / (2 * dv)) / 100.0

			dt := 1e-5
			tUp := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears+dt, tc.r, tc.sigma)
			tDn := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears-dt, tc.r, tc.sigma)
			fdTheta := (-(tUp - tDn) / (2 * dt)) / 365.0

			if math.Abs(g.Delta-fdDelta) > 1e-5 {
				t.Errorf("Delta=%v, FD=%v", g.Delta, fdDelta)
			}
			if math.Abs(g.Gamma-fdGamma) > 1e-4 {
				t.Errorf("Gamma=%v, FD=%v", g.Gamma, fdGamma)
			}
			if math.Abs(g.Vega-fdVega) > 1e-5 {
				t.Errorf("Vega=%v, FD=%v", g.Vega, fdVega)
			}
			if math.Abs(g.Theta-fdTheta) > 1e-5 {
				t.Errorf("Theta=%v, FD=%v", g.Theta, fdTheta)
			}
		})
	}
}

func TestImpliedVolatility_EdgeCases(t *testing.T) {
	// Invalid inputs -> false, never NaN/Inf
	invalidCases := []struct {
		name       string
		optionType string
		price      float64
		spot       float64
		strike     float64
		tYears     float64
	}{
		{"zero price", "put", 0, 190, 185, 30.0 / 365.0},
		{"negative spot", "call", 5, -190, 185, 30.0 / 365.0},
		{"zero strike", "call", 5, 190, 0, 30.0 / 365.0},
		{"zero time", "put", 5, 190, 185, 0},
		{"below intrinsic put", "put", 5.0, 180, 190, 30.0 / 365.0},
		{"above upper bound call", "call", 195.0, 190, 185, 30.0 / 365.0},
		{"above max vol 500%", "call", BSPrice("call", 190, 190, 30.0/365.0, DefaultRiskFreeRate, 5.5), 190, 190, 30.0 / 365.0},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			iv, ok := ImpliedVolatility(tc.optionType, tc.price, tc.spot, tc.strike, tc.tYears, DefaultRiskFreeRate)
			if ok || math.IsNaN(iv) || math.IsInf(iv, 0) {
				t.Fatalf("expected (0, false), got (%v, %v)", iv, ok)
			}
		})
	}

	// Short 0DTE windows (5 min and 1 min) and extreme valid vols (5% and 250%)
	validCases := []struct {
		name       string
		optionType string
		spot       float64
		strike     float64
		tYears     float64
		sigma      float64
	}{
		{"0DTE 5 minutes", "call", 580, 581, 5.0 / (365.0 * 24.0 * 60.0), 0.30},
		{"0DTE 1 minute", "put", 580, 579.5, 1.0 / (365.0 * 24.0 * 60.0), 0.35},
		{"low vol 5%", "put", 190, 188, 30.0 / 365.0, 0.05},
		{"high vol 250%", "call", 190, 210, 30.0 / 365.0, 2.50},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			px := BSPrice(tc.optionType, tc.spot, tc.strike, tc.tYears, DefaultRiskFreeRate, tc.sigma)
			iv, ok := ImpliedVolatility(tc.optionType, px, tc.spot, tc.strike, tc.tYears, DefaultRiskFreeRate)
			if !ok {
				t.Fatalf("expected convergence for %s (px=%v)", tc.name, px)
			}
			if math.Abs(iv-tc.sigma) > 5e-4 {
				t.Fatalf("recovered IV=%v, want %v", iv, tc.sigma)
			}
		})
	}
}

func TestComputeAndEnrichGreeks_FallbacksAndOverwrite(t *testing.T) {
	spot := 190.0
	dte := 30
	tYears := float64(dte) / 365.0
	lastPx := BSPrice("put", spot, 180, tYears, DefaultRiskFreeRate, 0.30)

	// Bid=0, Ask=0, Last>0 falls back to Last
	cLast := ComputeContractGreeks(domain.OptionContract{
		OptionType: "put",
		Strike:     180,
		Last:       lastPx,
	}, spot, dte, 0)
	if cLast.Greeks.Delta == 0 || math.Abs(cLast.Greeks.MidIV-0.30) > 1e-3 {
		t.Fatalf("expected Last fallback to compute Greeks, got %+v", cLast.Greeks)
	}

	// All-zero prices leave Greeks zeroed without panic
	cZero := ComputeContractGreeks(domain.OptionContract{
		OptionType: "put",
		Strike:     180,
	}, spot, dte, DefaultRiskFreeRate)
	if cZero.Greeks.Delta != 0 || cZero.Greeks.MidIV != 0 {
		t.Fatalf("expected zero Greeks for zero-price contract, got %+v", cZero.Greeks)
	}

	// overwrite=false preserves existing Greeks; overwrite=true recomputes
	existing := domain.OptionContract{
		OptionType: "put",
		Strike:     180,
		Bid:        lastPx - 0.05,
		Ask:        lastPx + 0.05,
		Greeks:     domain.Greeks{Delta: -0.99, MidIV: 0.99},
	}
	kept := EnrichChainGreeksWithTime([]domain.OptionContract{existing}, spot, tYears, DefaultRiskFreeRate, false)
	if kept[0].Greeks.Delta != -0.99 || kept[0].Greeks.MidIV != 0.99 {
		t.Fatalf("expected overwrite=false to preserve existing Greeks, got %+v", kept[0].Greeks)
	}
	recomputed := EnrichChainGreeksWithTime([]domain.OptionContract{existing}, spot, tYears, DefaultRiskFreeRate, true)
	if math.Abs(recomputed[0].Greeks.MidIV-0.30) > 1e-3 {
		t.Fatalf("expected overwrite=true to recompute IV~0.30, got %+v", recomputed[0].Greeks)
	}
}

func TestProbAboveAndComputeCandidatePOP(t *testing.T) {
	spot := 100.0
	tYears := 30.0 / 365.0
	r := 0.045
	sigma := 0.25

	// ATM target has ~50% probability, OTM put BE has >50%, ITM has <50%
	pATM := ProbAbove(spot, 100, tYears, r, sigma)
	pBelow := ProbAbove(spot, 90, tYears, r, sigma)
	pAbove := ProbAbove(spot, 110, tYears, r, sigma)
	if pBelow <= pATM || pATM <= pAbove {
		t.Fatalf("unexpected ProbAbove ordering: pBelow=%.4f pATM=%.4f pAbove=%.4f", pBelow, pATM, pAbove)
	}
	if ProbAbove(spot, 0, tYears, r, sigma) != 1.0 {
		t.Fatalf("expected ProbAbove(target<=0) = 1.0")
	}

	// CSP POP > 0.5 for OTM put
	popCSP := ComputeCandidatePOP(StrategyCSP, []Leg{{Action: "sell", OptionType: "put", Strike: 95, IV: sigma}}, spot, 0, 1.5, tYears, r)
	if popCSP <= 0.6 || popCSP >= 1.0 {
		t.Fatalf("unexpected CSP POP: %.4f", popCSP)
	}

	// CC POP uses CostBasis - NetCredit
	popCC := ComputeCandidatePOP(StrategyCC, []Leg{{Action: "sell", OptionType: "call", Strike: 105, IV: sigma}}, spot, 98, 2.0, tYears, r)
	if popCC <= 0.5 || popCC >= 1.0 {
		t.Fatalf("unexpected CC POP: %.4f", popCC)
	}

	// Bull Put Spread POP = P(S_T > shortPut - netCredit)
	popBPS := ComputeCandidatePOP(StrategyBullPutSpread, []Leg{
		{Action: "buy", OptionType: "put", Strike: 90, IV: sigma},
		{Action: "sell", OptionType: "put", Strike: 95, IV: sigma},
	}, spot, 0, 1.2, tYears, r)
	if popBPS <= 0.6 || popBPS >= 1.0 {
		t.Fatalf("unexpected Bull Put Spread POP: %.4f", popBPS)
	}

	// Bear Call Spread POP = P(S_T <= shortCall + netCredit)
	popBCS := ComputeCandidatePOP(StrategyBearCallSpread, []Leg{
		{Action: "sell", OptionType: "call", Strike: 105, IV: sigma},
		{Action: "buy", OptionType: "call", Strike: 110, IV: sigma},
	}, spot, 0, 1.2, tYears, r)
	if popBCS <= 0.6 || popBCS >= 1.0 {
		t.Fatalf("unexpected Bear Call Spread POP: %.4f", popBCS)
	}

	// Iron Condor POP < min(popBPS, popBCS) because both tails lose
	popIC := ComputeCandidatePOP(StrategyIronCondor, []Leg{
		{Action: "buy", OptionType: "put", Strike: 90, IV: sigma},
		{Action: "sell", OptionType: "put", Strike: 95, IV: sigma},
		{Action: "sell", OptionType: "call", Strike: 105, IV: sigma},
		{Action: "buy", OptionType: "call", Strike: 110, IV: sigma},
	}, spot, 0, 2.4, tYears, r)
	if popIC <= 0.4 || popIC >= 0.9 {
		t.Fatalf("unexpected Iron Condor POP: %.4f", popIC)
	}
}

func TestTimeToExpirationYears_EarlyClose(t *testing.T) {
	loc := nyLocation()
	earlyCloseDates := []string{
		"2025-11-28", // Black Friday
		"2025-12-24", // Christmas Eve (Wednesday)
		"2025-07-03", // July 3 (Thursday)
	}

	for _, exp := range earlyCloseDates {
		t.Run(exp, func(t *testing.T) {
			d, err := time.Parse("2006-01-02", exp)
			if err != nil {
				t.Fatalf("parse %s: %v", exp, err)
			}
			at1200 := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, loc)
			tYears, err := TimeToExpirationYears(exp, at1200)
			if err != nil {
				t.Fatalf("TimeToExpirationYears(%s, 12:00): %v", exp, err)
			}
			want := 1.0 / (365.0 * 24.0)
			if math.Abs(tYears-want) > 1e-6 {
				t.Fatalf("TimeToExpirationYears(%s, 12:00) = %v, want %v (1h to 13:00 ET close)", exp, tYears, want)
			}

			at1300 := time.Date(d.Year(), d.Month(), d.Day(), 13, 0, 0, 0, loc)
			tAtClose, err := TimeToExpirationYears(exp, at1300)
			if err != nil {
				t.Fatalf("TimeToExpirationYears(%s, 13:00): %v", exp, err)
			}
			if tAtClose != 0 {
				t.Fatalf("TimeToExpirationYears(%s, 13:00) = %v, want 0", exp, tAtClose)
			}
		})
	}
}

func TestEvaluateStrategy_FailedIVSolverRejectedWhenMinDeltaZero(t *testing.T) {
	loc := nyLocation()
	exp := "2026-12-08"
	now := time.Date(2026, 12, 8, 15, 45, 0, 0, loc) // 15 min before close (0DTE)
	spot := 580.0

	// Contract whose mid is below intrinsic (deep ITM put: K=590, intrinsic=10, mid=9.50)
	// and contract whose implied vol exceeds maxBSVol=5.0 -> both fail IV inversion, leaving Delta=0, MidIV=0.
	failedPut := domain.OptionContract{
		Symbol: "SPY_FAILED_ITM_P", Underlying: "SPY", OptionType: "put", Strike: 590,
		ExpirationDate: exp, Bid: 9.40, Ask: 9.60, OpenInterest: 1000, Volume: 500,
	}
	failedVolPut := domain.OptionContract{
		Symbol: "SPY_FAILED_VOL_P", Underlying: "SPY", OptionType: "put", Strike: 560,
		ExpirationDate: exp, Bid: 5.00, Ask: 5.20, OpenInterest: 1000, Volume: 500,
	}
	failedCall := domain.OptionContract{
		Symbol: "SPY_FAILED_VOL_C", Underlying: "SPY", OptionType: "call", Strike: 600,
		ExpirationDate: exp, Bid: 5.00, Ask: 5.20, OpenInterest: 1000, Volume: 500,
	}

	chains := map[string][]domain.OptionContract{
		exp: {failedPut, failedVolPut, failedCall},
	}
	ctx := MarketContext{
		UnderlyingPrice: spot,
		Now:             now,
	}

	for _, strat := range []string{"csp", "cc", "bull_put_spread", "bear_call_spread", "iron_condor"} {
		spec, err := BuildPreset(strat, PresetOptions{
			Symbols:  []string{"SPY"},
			MinDTE:   0,
			MaxDTE:   0,
			MinDelta: 0.0,
			MaxDelta: 0.40,
		})
		if err != nil {
			t.Fatalf("BuildPreset(%s): %v", strat, err)
		}
		for i := range spec.Legs {
			if spec.Legs[i].Selector.Mode == "offset_from" {
				spec.Legs[i].Selector = LegSelector{
					Mode:        "delta_from",
					AnchorLegID: spec.Legs[i].Selector.AnchorLegID,
					MinDelta:    0.0,
					MaxDelta:    0.15,
				}
			}
			spec.Legs[i].Liquidity.MaxSpreadPct = 0.50
		}
		cands, err := EvaluateStrategySpec(spec, "SPY", ctx, chains)
		if err != nil {
			t.Fatalf("EvaluateStrategySpec(%s) error: %v", strat, err)
		}
		if len(cands) != 0 {
			t.Fatalf("EvaluateStrategySpec(%s) accepted %d failed-IV candidate(s) with MinDelta=0: %+v", strat, len(cands), cands[0])
		}
	}

	// overwrite=true must also clear stale Greeks when IV inversion fails.
	stale := failedVolPut
	stale.Greeks = domain.Greeks{Delta: -0.25, MidIV: 0.30}
	tYears, _ := TimeToExpirationYears(exp, now)
	enriched := EnrichChainGreeksWithTime([]domain.OptionContract{stale}, spot, tYears, DefaultRiskFreeRate, true)
	if enriched[0].Greeks.Delta != 0 || enriched[0].Greeks.MidIV != 0 {
		t.Fatalf("expected overwrite=true to clear stale Greeks on IV failure, got %+v", enriched[0].Greeks)
	}
}

func TestZeroBidSellRejected_BuyAllowed_AndNoStaleLastDelta(t *testing.T) {
	// 1. passLegLiquidity + legPriceForSide: zero-bid SELL must be rejected under ValuationMid,
	// while zero-bid BUY (e.g. bid=0, ask=0.01 protective wing) must be allowed.
	zeroBidContract := domain.OptionContract{
		Symbol: "SPY_500P", OptionType: "put", Strike: 500, Bid: 0.0, Ask: 0.02, Last: 0.85, Volume: 100,
	}
	if passLegLiquidity(zeroBidContract, LegLiquidity{}, "sell", ValuationMid) {
		t.Fatal("zero-bid SELL leg passed passLegLiquidity under ValuationMid; must be rejected")
	}
	if px := legPriceForSide(zeroBidContract, "sell", ValuationMid); px != 0 {
		t.Fatalf("zero-bid SELL legPriceForSide(ValuationMid)=%.4f, want 0", px)
	}
	if !passLegLiquidity(zeroBidContract, LegLiquidity{}, "buy", ValuationMid) {
		t.Fatal("zero-bid BUY protective wing (bid=0, ask=0.02) was rejected; must be allowed")
	}
	if px := legPriceForSide(zeroBidContract, "buy", ValuationMid); math.Abs(px-0.01) > 1e-9 {
		t.Fatalf("zero-bid BUY legPriceForSide(ValuationMid)=%.4f, want 0.01", px)
	}

	// 2. ComputeContractGreeksWithTime: when Bid==0 && Ask>0, must NOT fall back to stale Last=0.85
	// which would fabricate a phantom ~0.20+ delta on a worthless $0.00/$0.02 option.
	spot := 510.0
	tYears := 3.0 / (365.0 * 24.0) // 3 hours to expiry
	g := ComputeContractGreeksWithTime(zeroBidContract, spot, tYears, DefaultRiskFreeRate)
	if math.Abs(g.Greeks.Delta) > 0.05 {
		t.Fatalf("zero-bid $0.00/$0.02 option with stale Last=0.85 got phantom delta=%.4f (want <= 0.05)", g.Greeks.Delta)
	}
}

func TestComputeContractGreeksWithTime_ITMZeroTimeValueFallback(t *testing.T) {
	tYears := 2.0 / (365.0 * 24.0 * 60.0) // 2 minutes to expiry

	// Deep ITM put trading at/below intrinsic (mid = 1.995 <= intrinsic ≈ 1.9999) -> must fall back to Delta = -1.0.
	itmPut := domain.OptionContract{
		Symbol: "SPY_600P", OptionType: "put", Strike: 600, Bid: 1.98, Ask: 2.01,
	}
	gp := ComputeContractGreeksWithTime(itmPut, 598.0, tYears, DefaultRiskFreeRate)
	if gp.Greeks.Delta != -1.0 {
		t.Fatalf("ITM put at intrinsic near expiry: Delta = %v, want -1.0", gp.Greeks.Delta)
	}

	// Deep ITM call trading slightly below intrinsic due to quote lag -> must fall back to Delta = +1.0.
	itmCall := domain.OptionContract{
		Symbol: "SPY_600C", OptionType: "call", Strike: 600, Bid: 1.90, Ask: 2.00,
	}
	gc := ComputeContractGreeksWithTime(itmCall, 602.0, tYears, DefaultRiskFreeRate)
	if gc.Greeks.Delta != 1.0 {
		t.Fatalf("ITM call below intrinsic near expiry: Delta = %v, want 1.0", gc.Greeks.Delta)
	}

	// OTM put near expiry must NOT trigger ITM fallback.
	otmPut := domain.OptionContract{
		Symbol: "SPY_600P_OTM", OptionType: "put", Strike: 600, Bid: 0.0, Ask: 0.02,
	}
	goPut := ComputeContractGreeksWithTime(otmPut, 602.0, tYears, DefaultRiskFreeRate)
	if math.Abs(goPut.Greeks.Delta) > 0.05 {
		t.Fatalf("OTM put near expiry: Delta = %v, want ~0", goPut.Greeks.Delta)
	}

	// Corrupt quote above upper bound must stay 0.
	badPut := domain.OptionContract{
		Symbol: "SPY_600P_BAD", OptionType: "put", Strike: 600, Bid: 610.0, Ask: 620.0,
	}
	gb := ComputeContractGreeksWithTime(badPut, 598.0, tYears, DefaultRiskFreeRate)
	if gb.Greeks.Delta != 0 {
		t.Fatalf("corrupt quote above upper bound: Delta = %v, want 0", gb.Greeks.Delta)
	}
}
