package scanner

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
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

	t.Run("CC keeps only strategy symbols and populates costBasis for >=100 equity positions", func(t *testing.T) {
		strat := store.StrategyRecord{
			Structure: "cc",
			Spec:      engine.StrategySpec{Symbols: []string{"aapl", "QQQ"}},
		}
		syms, cb := resolveStrategyTargets(strat, positions)
		if len(syms) != 2 {
			t.Fatalf("expected 2 symbols, got %v", syms)
		}
		if syms[0] != "AAPL" || syms[1] != "QQQ" {
			t.Fatalf("unexpected symbol list: %v", syms)
		}
		if math.Abs(cb["AAPL"]-182.0) > 1e-6 || math.Abs(cb["NVDA"]-130.0) > 1e-6 {
			t.Fatalf("unexpected cost basis map: %+v", cb)
		}
		if _, ok := cb["MSFT"]; ok {
			t.Fatalf("expected odd-lot MSFT not to be in cost basis map: %+v", cb)
		}
	})

	t.Run("Non-CC strategy uses only strategy symbols", func(t *testing.T) {
		strat := store.StrategyRecord{
			Structure: "iron_condor",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY", "QQQ"}},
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
		if math.Abs(rec.NetDelta-(-0.01)) > 1e-6 || math.Abs(rec.NetTheta-0.06) > 1e-6 {
			t.Fatalf("IC net greeks = (delta=%v, theta=%v), want (-0.01, 0.06)", rec.NetDelta, rec.NetTheta)
		}
		if len(rec.Legs) != 4 {
			t.Fatalf("expected 4 legs, got %d", len(rec.Legs))
		}
	})
}

type fakeORBBarProvider struct {
	bars []broker.UnderlyingBar
}

func (f *fakeORBBarProvider) Name() string { return "fake-orb" }
func (f *fakeORBBarProvider) GetQuotes(context.Context, []string) (map[string]float64, error) {
	return nil, nil
}
func (f *fakeORBBarProvider) GetExpirations(context.Context, string) ([]string, error) {
	return nil, nil
}
func (f *fakeORBBarProvider) GetOptionChain(context.Context, string, string) ([]broker.OptionContract, error) {
	return nil, nil
}
func (f *fakeORBBarProvider) GetIntradayBars(_ context.Context, _ string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	var out []broker.UnderlyingBar
	for _, b := range f.bars {
		if !b.Timestamp.Before(from) && b.Timestamp.Before(to) {
			out = append(out, b)
		}
	}
	return out, nil
}

func TestCheckORBFilter(t *testing.T) {
	ctx := context.Background()
	loc := scannerNYLocation()
	prov := &fakeORBBarProvider{
		bars: []broker.UnderlyingBar{
			{Timestamp: time.Date(2026, 5, 1, 9, 30, 0, 0, loc), Open: 500, High: 502.0, Low: 499.0, Close: 501.0},
			{Timestamp: time.Date(2026, 5, 1, 9, 45, 0, 0, loc), Open: 501, High: 504.0, Low: 498.5, Close: 500.5},
			{Timestamp: time.Date(2026, 5, 1, 9, 59, 0, 0, loc), Open: 500, High: 503.0, Low: 499.5, Close: 502.0},
			// 10:00 bar must NOT be included in 30m ORB [09:30, 10:00)
			{Timestamp: time.Date(2026, 5, 1, 10, 0, 0, 0, loc), Open: 505, High: 510.0, Low: 490.0, Close: 505.0},
		},
	}

	at1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	at0955 := time.Date(2026, 5, 1, 9, 55, 0, 0, loc)

	tests := []struct {
		name   string
		filter string
		spot   float64
		now    time.Time
		want   bool
	}{
		{"disabled always passes", "", 500.0, at0955, true},
		{"before window completes blocked", "breakout_up", 510.0, at0955, false},
		{"breakout_up passes above ORB high", "breakout_up", 504.5, at1000, true},
		{"breakout_up blocked at ORB high", "breakout_up", 504.0, at1000, false},
		{"breakout_down passes below ORB low", "breakout_down", 498.0, at1000, true},
		{"breakout_down blocked inside range", "breakout_down", 500.0, at1000, false},
		{"inside_range passes inside", "inside_range", 501.0, at1000, true},
		{"inside_range blocked outside", "inside_range", 505.0, at1000, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			openET := time.Date(tc.now.Year(), tc.now.Month(), tc.now.Day(), 9, 30, 0, 0, loc)
			rawBars, err := prov.GetIntradayBars(ctx, "SPY", openET, tc.now)
			if err != nil {
				t.Fatalf("GetIntradayBars error: %v", err)
			}
			snapBars := make([]engine.IntradayBar, len(rawBars))
			for i, b := range rawBars {
				snapBars[i] = engine.IntradayBar{Timestamp: b.Timestamp, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
			}
			snap := engine.NewMarketSnapshot("SPY", tc.now, tc.spot, 0, openET, snapBars, nil, 0.045)
			var filters []engine.FilterSpec
			if tc.filter != "" && tc.filter != "none" {
				filters = []engine.FilterSpec{{Type: "orb", WindowMin: 30, Mode: tc.filter}}
			}
			got, _ := engine.EvaluateFilters(filters, snap)
			if got != tc.want {
				t.Fatalf("EvaluateFilters(orb=%s, spot=%.2f) = %v, want %v", tc.filter, tc.spot, got, tc.want)
			}
		})
	}
}

func TestCheckORBFilter_ReplayProvider_NoLookahead(t *testing.T) {
	ctx := context.Background()
	loc := scannerNYLocation()
	dateStr := "2026-05-01"
	t0930 := time.Date(2026, 5, 1, 9, 30, 0, 0, loc)
	t0959 := time.Date(2026, 5, 1, 9, 59, 0, 0, loc)
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)

	cs, err := parquet.Open(t.TempDir())
	if err != nil {
		t.Fatalf("parquet.Open: %v", err)
	}
	_, err = cs.WriteUnderlyingBars("SPY", dateStr, []marketdata.UnderlyingBar{
		{TsNs: t0930.UnixNano(), Open: 500, High: 504.0, Low: 499.0, Close: 501.0, Volume: 100},
		{TsNs: t0959.UnixNano(), Open: 501, High: 503.0, Low: 499.5, Close: 502.0, Volume: 100},
		// 10:00 bar opens inside the ORB range (502.0) and spikes to 515.0 by 10:01:00.
		{TsNs: t1000.UnixNano(), Open: 502.0, High: 515.0, Low: 490.0, Close: 515.0, Volume: 200},
	})
	if err != nil {
		t.Fatalf("WriteUnderlyingBars: %v", err)
	}

	clock := domain.NewClock(t1000)
	prov := marketdata.NewReplayProvider(cs, clock)
	quotes, err := prov.GetQuotes(ctx, []string{"SPY"})
	if err != nil {
		t.Fatalf("GetQuotes at 10:00: %v", err)
	}
	if quotes["SPY"] != 502.0 {
		t.Fatalf("spot at 10:00 = %v, want 502.0 (bar Open, not 10:01 Close 515.0)", quotes["SPY"])
	}

	evalORBAt := func(at time.Time, spot float64) bool {
		rawBars, err := prov.GetIntradayBars(ctx, "SPY", t0930, at)
		if err != nil {
			t.Fatalf("GetIntradayBars(%v): %v", at, err)
		}
		snapBars := make([]engine.IntradayBar, len(rawBars))
		for i, b := range rawBars {
			snapBars[i] = engine.IntradayBar{Timestamp: b.Timestamp, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
		}
		snap := engine.NewMarketSnapshot("SPY", at, spot, 0, t0930, snapBars, nil, 0.045)
		pass, _ := engine.EvaluateFilters([]engine.FilterSpec{{Type: "orb", WindowMin: 30, Mode: "breakout_up"}}, snap)
		return pass
	}
	if evalORBAt(t1000, quotes["SPY"]) {
		t.Fatalf("expected breakout_up=false at 10:00 (spot 502.0 <= ORB high 504.0), got true (lookahead!)")
	}

	// At 10:01:00, the 10:00 bar has completed (Close=515.0 > ORB high 504.0), so breakout_up now passes.
	clock.Set(t1000.Add(time.Minute))
	quotes, err = prov.GetQuotes(ctx, []string{"SPY"})
	if err != nil {
		t.Fatalf("GetQuotes at 10:01: %v", err)
	}
	if !evalORBAt(t1000.Add(time.Minute), quotes["SPY"]) {
		t.Fatalf("expected breakout_up=true at 10:01 (spot %.2f > ORB high 504.0), got false", quotes["SPY"])
	}
}

func TestCandidateToSignalRecord_PreservesQtyRatioAndWeightsGreeks(t *testing.T) {
	now := time.Date(2026, 5, 4, 14, 0, 0, 0, time.UTC)
	exp := "2026-05-04"
	spec := engine.StrategySpec{
		Symbols: []string{"SPY"},
		Legs: []engine.LegSpec{
			{
				ID:       "long_put",
				Side:     "buy",
				Right:    "put",
				QtyRatio: 1,
				DTE:      engine.DTERange{Min: 0, Max: 0},
				Selector: engine.LegSelector{Mode: "delta", MinDelta: 0.35, MaxDelta: 0.50},
			},
			{
				ID:       "short_put",
				Side:     "sell",
				Right:    "put",
				QtyRatio: 2,
				DTE:      engine.DTERange{Min: 0, Max: 0},
				Selector: engine.LegSelector{Mode: "offset_from", AnchorLegID: "long_put", StrikeOffset: -5},
			},
		},
		Entry: engine.EntrySpec{
			OrderType:   "limit",
			PricingMode: engine.PricingMid,
		},
		Sizing: engine.SizingSpec{Mode: "fixed", Quantity: 1},
	}

	chains := map[string][]broker.OptionContract{
		exp: {
			{
				Symbol: "SPY260504P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: exp,
				Bid: 1.90, Ask: 2.10, Volume: 500, OpenInterest: 1000,
				Greeks: broker.Greeks{Delta: -0.42, Theta: -0.80, MidIV: 0.20},
			},
			{
				Symbol: "SPY260504P00495000", Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: exp,
				Bid: 1.15, Ask: 1.25, Volume: 500, OpenInterest: 1000,
				Greeks: broker.Greeks{Delta: -0.22, Theta: -0.60, MidIV: 0.20},
			},
		},
	}
	mktCtx := engine.MarketContext{
		UnderlyingPrice: 501.0,
		OptionBP:        50000,
		HasAccountBP:    true,
		RiskFreeRate:    0.045,
		Now:             now,
	}

	cands, err := engine.EvaluateStrategySpec(spec, "SPY", mktCtx, chains)
	if err != nil {
		t.Fatalf("EvaluateStrategySpec: %v", err)
	}
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(cands))
	}
	sig := candidateToSignalRecord(1, 1, cands[0], mktCtx, engine.PricingMid)
	if len(sig.Legs) != 2 {
		t.Fatalf("expected 2 signal legs, got %d", len(sig.Legs))
	}
	if sig.Legs[0].Quantity != 1 || sig.Legs[1].Quantity != 2 {
		t.Fatalf("expected leg quantities [1, 2], got [%d, %d]", sig.Legs[0].Quantity, sig.Legs[1].Quantity)
	}
	// netDelta = +1*(-0.42) + (-2)*(-0.22) = +0.02
	// netTheta = +1*(-0.80) + (-2)*(-0.60) = +0.40
	if diff := sig.Delta - 0.02; diff < -1e-6 || diff > 1e-6 {
		t.Fatalf("expected weighted netDelta=0.02, got %.6f", sig.Delta)
	}
	if diff := sig.NetTheta - 0.40; diff < -1e-6 || diff > 1e-6 {
		t.Fatalf("expected weighted netTheta=0.40, got %.6f", sig.NetTheta)
	}
}

type fakeReplayBroker struct {
	quotes map[string]float64
	chains map[string][]broker.OptionContract
}

func (f *fakeReplayBroker) Name() string { return "fake-replay" }
func (f *fakeReplayBroker) GetBalances(context.Context, string) (broker.Balance, error) {
	return broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000}, nil
}
func (f *fakeReplayBroker) GetPositions(context.Context, string) ([]broker.Position, error) {
	return nil, nil
}
func (f *fakeReplayBroker) PlaceOrder(context.Context, string, broker.OrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{ID: "sim-1", Status: "open"}, nil
}
func (f *fakeReplayBroker) ModifyOrder(context.Context, string, string, broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}
func (f *fakeReplayBroker) CancelOrder(context.Context, string, string) error { return nil }
func (f *fakeReplayBroker) GetOrders(context.Context, string) ([]broker.BrokerOrder, error) {
	return nil, nil
}
func (f *fakeReplayBroker) GetOrder(context.Context, string, string) (*broker.BrokerOrder, error) {
	return nil, nil
}
func (f *fakeReplayBroker) GetQuotes(context.Context, []string) (map[string]float64, error) {
	return f.quotes, nil
}
func (f *fakeReplayBroker) GetExpirations(context.Context, string) ([]string, error) {
	return []string{"2026-05-04"}, nil
}
func (f *fakeReplayBroker) GetOptionChain(_ context.Context, sym, exp string) ([]broker.OptionContract, error) {
	return f.chains[sym+"|"+exp], nil
}

func TestNewReplay_RunsWithoutLiveStoreOrSettings(t *testing.T) {
	now := time.Date(2026, 5, 4, 14, 0, 0, 0, time.UTC)
	spec, err := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols:  []string{"SPY"},
		MinDTE:   0,
		MaxDTE:   0,
		MinDelta: 0.05,
		MaxDelta: 0.50,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	rs := store.NewReplayStore([]store.StrategyRecord{
		{ID: -1, Name: "Replay CSP", Structure: "csp", Spec: spec},
	}, func() time.Time { return now })

	tYears, _ := engine.TimeToExpirationYears("2026-05-04", now)
	mid := engine.BSPrice("put", 500.0, 498.0, tYears, 0.045, 0.25)
	fb := &fakeReplayBroker{
		quotes: map[string]float64{"SPY": 500.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-04": {
				{Symbol: "SPY   260504P00498000", Underlying: "SPY", OptionType: "put", Strike: 498, ExpirationDate: "2026-05-04", Bid: mid - 0.02, Ask: mid + 0.02, Volume: 500},
			},
		},
	}

	sc := NewReplay(rs, ReplayEnv{
		Clock:         func() time.Time { return now },
		RiskFreeRate:  0.045,
		MarketData:    fb,
		TradingBroker: fb,
	})
	if sc.liveStore != nil || sc.settings != nil || !sc.isReplay {
		t.Fatalf("NewReplay must have nil liveStore/settings and isReplay=true")
	}

	out, err := sc.Scan(context.Background(), "scheduled", nil) // non-"replay" triggerType still works because sc.isReplay is explicit!
	if err != nil {
		t.Fatalf("NewReplay.Run: %v", err)
	}
	if out.Mode != "replay" || out.Run.SignalCount != 1 {
		t.Fatalf("unexpected outcome: mode=%q signals=%d errs=%v", out.Mode, out.Run.SignalCount, out.ScanErrors)
	}
}

func TestScanner_NilFactoryReturnsErrNotConfigured(t *testing.T) {
	sc := New(nil, nil)
	creds := broker.Credentials{Provider: "alpaca", AccountID: "PK1", Token: "SK1"}

	if _, err := sc.ScanStrategy(context.Background(), "manual", store.StrategyRecord{ID: 1, Name: "S1"}, creds, "sandbox", nil, 0, false); err != broker.ErrNotConfigured {
		t.Fatalf("expected ErrNotConfigured from ScanStrategy without factory, got %v", err)
	}
	if _, err := sc.Scan(context.Background(), "manual", nil); err != broker.ErrNotConfigured {
		t.Fatalf("expected ErrNotConfigured from Scan without factory, got %v", err)
	}
}
