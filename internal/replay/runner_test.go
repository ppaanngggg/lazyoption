package replay

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type barSnapshot struct {
	ts     time.Time
	spot   float64
	high   float64
	low    float64
	chains map[string][]broker.OptionContract
}

type fakeMarketSource struct {
	clock *domain.Clock
	bars  []barSnapshot
}

func (f *fakeMarketSource) Name() string { return "fake-replay" }

func (f *fakeMarketSource) latestBar() (barSnapshot, bool) {
	now := f.clock.Now()
	var best barSnapshot
	found := false
	for _, b := range f.bars {
		if !b.ts.After(now) {
			if !found || b.ts.After(best.ts) {
				best = b
				found = true
			}
		}
	}
	return best, found
}

func (f *fakeMarketSource) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	b, ok := f.latestBar()
	if !ok {
		return map[string]float64{}, nil
	}
	out := make(map[string]float64, len(symbols))
	for _, s := range symbols {
		out[s] = b.spot
	}
	return out, nil
}

func (f *fakeMarketSource) GetExpirations(_ context.Context, _ string) ([]string, error) {
	b, ok := f.latestBar()
	if !ok {
		return nil, nil
	}
	var exps []string
	for exp := range b.chains {
		exps = append(exps, exp)
	}
	return exps, nil
}

func (f *fakeMarketSource) GetOptionChain(_ context.Context, _ string, expiration string) ([]broker.OptionContract, error) {
	b, ok := f.latestBar()
	if !ok {
		return nil, nil
	}
	return b.chains[expiration], nil
}

func (f *fakeMarketSource) GetIntradayBars(_ context.Context, _ string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	effectiveTo := to
	if now := f.clock.Now(); now.Before(effectiveTo) {
		effectiveTo = now
	}
	if !effectiveTo.After(from) {
		return nil, nil
	}
	var out []broker.UnderlyingBar
	for _, b := range f.bars {
		if b.ts.Before(from) || !b.ts.Before(effectiveTo) {
			continue
		}
		h := b.high
		if h <= 0 {
			h = b.spot
		}
		l := b.low
		if l <= 0 {
			l = b.spot
		}
		out = append(out, broker.UnderlyingBar{
			Timestamp: b.ts,
			Open:      b.spot,
			High:      h,
			Low:       l,
			Close:     b.spot,
			Volume:    100,
		})
	}
	return out, nil
}

func (f *fakeMarketSource) Timestamps(from, to time.Time) ([]time.Time, error) {
	var out []time.Time
	for _, b := range f.bars {
		if !b.ts.Before(from) && !b.ts.After(to) {
			out = append(out, b.ts)
		}
	}
	return out, nil
}

func (f *fakeMarketSource) TradingDates(from, to time.Time) (map[string]bool, error) {
	loc := nyLocation()
	out := make(map[string]bool)
	for _, b := range f.bars {
		if !b.ts.Before(from) && !b.ts.After(to) {
			out[b.ts.In(loc).Format("2006-01-02")] = true
		}
	}
	return out, nil
}

func TestReplayRunner_EndToEndWheelCycle(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Create a CSP strategy and a CC strategy to test full Wheel transition.
	cspSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 21, MinDelta: 0.10, MaxDelta: 0.45})
	cspSpec.Constraints.MinAnnualReturn = 0.05
	cspSpec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	cspSpec.Entry.OrderType = "market"
	cspSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name: "SPY Weekly CSP",
		Spec: cspSpec,
	})
	if err != nil {
		t.Fatal(err)
	}

	ccSpec, _ := engine.BuildPreset("cc", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 21, MinDelta: 0.10, MaxDelta: 0.45})
	ccSpec.Constraints.MinAnnualReturn = 0.05
	ccSpec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	ccSpec.Entry.OrderType = "market"
	ccSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name: "SPY Weekly CC",
		Spec: ccSpec,
	})
	if err != nil {
		t.Fatal(err)
	}


	loc := nyLocation()
	// Day 1 (May 4, 2026): SPY=510, 500P expiring 2026-05-15 (11 DTE), ~25-30 delta.
	d1 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	// Day 2 (May 15, 2026 16:00): SPY drops to 490 -> 500P is ITM and gets assigned!
	d2 := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)
	// Day 3 (May 18, 2026 10:00): SPY=495, 505C expiring 2026-05-29 (11 DTE) -> Auto CC opens!
	d3 := time.Date(2026, 5, 18, 10, 0, 0, 0, loc)
	// Day 4 (May 29, 2026 16:00): SPY=500 -> 505C expires OTM, keeping shares & premium.
	d4 := time.Date(2026, 5, 29, 16, 0, 0, 0, loc)

	clock := domain.NewClock(d1)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:   d1,
				spot: 510.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-15": {
						{
							Symbol:         "SPY   260515P00500000",
							Underlying:     "SPY",
							OptionType:     "put",
							Strike:         500.0,
							ExpirationDate: "2026-05-15",
							Bid:            2.40,
							Ask:            2.60,
							OpenInterest:   500,
						},
					},
				},
			},
			{
				ts:     d2,
				spot:   490.0,
				chains: map[string][]broker.OptionContract{},
			},
			{
				ts:   d3,
				spot: 495.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-29": {
						{
							Symbol:         "SPY   260529C00505000",
							Underlying:     "SPY",
							OptionType:     "call",
							Strike:         505.0,
							ExpirationDate: "2026-05-29",
							Bid:            2.10,
							Ask:            2.30,
							OpenInterest:   400,
						},
					},
				},
			},
			{
				ts:     d4,
				spot:   500.0,
				chains: map[string][]broker.OptionContract{},
			},
		},
	}

	runner := New(st, clock, md, Config{
		From:                  time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:                    time.Date(2026, 5, 29, 23, 59, 59, 0, loc),
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		RiskFreeRate:          0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}

	if res.ScanRuns != 8 {
		t.Fatalf("expected 8 per-strategy scan runs across 4 trading dates (2 strategies × 4 days), got %d", res.ScanRuns)
	}
	if res.OrdersPlaced != 2 || res.OrdersFilled != 2 {
		t.Fatalf("expected 2 placed & 2 filled orders (CSP + CC), got %+v", res)
	}
	if res.Assignments != 1 || res.Expirations != 2 {
		t.Fatalf("expected 1 assignment & 2 expirations, got %+v", res)
	}

	// Market orders fill at natural bid:
	// Equity at end: 100000 + 240 (CSP) - 0.65 + 210 (CC) - 0.65 + (500-500)*100 = 100448.70
	expectedEquity := 100448.70
	if math.Abs(res.FinalEquity-expectedEquity) > 0.05 {
		t.Fatalf("expected final equity %.2f, got %.2f", expectedEquity, res.FinalEquity)
	}

	// Verify persisted orders & strategy performance in SQLite store.
	perf, err := st.GetStrategyPerformance(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(perf) != 2 || perf[0].FilledOrders != 1 || perf[1].FilledOrders != 1 {
		t.Fatalf("expected 1 filled order per strategy in performance, got %+v", perf)
	}

	runs, err := st.ListScanRuns(10)
	if err != nil || len(runs) != 8 {
		t.Fatalf("expected 8 persisted scan runs, got %d err=%v", len(runs), err)
	}
	if runs[0].Mode != "replay" {
		t.Fatalf("expected scan run mode 'replay', got %q", runs[0].Mode)
	}
}

func TestRunner_0DTE_ORBAndForcedExitTime(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	orbSpec, _ := engine.BuildPreset("bull_put_spread", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.05, MaxDelta: 0.45, WingWidth: 5})
	orbSpec.Constraints.MinAnnualReturn = 0.01
	orbSpec.Legs[0].Liquidity.MaxSpreadPct = 0.50
	orbSpec.Legs[1].Liquidity.MaxSpreadPct = 0.50
	orbSpec.Entry.OrderType = "market"
	orbSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	orbSpec.Filters = []engine.FilterSpec{{Type: "orb", WindowMin: 30, Mode: "breakout_up"}}
	orbSpec.Exits = []engine.ExitRuleSpec{{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:        "0DTE ORB Bull Put",
		Spec:        orbSpec,
	})
	if err != nil {
		t.Fatal(err)
	}


	loc := nyLocation()
	t0935 := time.Date(2026, 5, 4, 9, 35, 0, 0, loc)
	t0950 := time.Date(2026, 5, 4, 9, 50, 0, 0, loc)
	t1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1545 := time.Date(2026, 5, 4, 15, 45, 0, 0, loc)
	t1600 := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)

	chain1000 := map[string][]broker.OptionContract{
		"2026-05-04": {
			{Symbol: "SPY   260504P00495000", Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-04", Bid: 0.35, Ask: 0.45, OpenInterest: 500},
			{Symbol: "SPY   260504P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-04", Bid: 1.15, Ask: 1.25, OpenInterest: 500},
		},
	}
	chain1545 := map[string][]broker.OptionContract{
		"2026-05-04": {
			{Symbol: "SPY   260504P00495000", Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-04", Bid: 0.05, Ask: 0.07, OpenInterest: 500},
			{Symbol: "SPY   260504P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-04", Bid: 0.15, Ask: 0.19, OpenInterest: 500},
		},
	}

	clock := domain.NewClock(t0935)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			// ORB range [499.0, 503.0]
			{ts: t0935, spot: 500.0, high: 502.0, low: 499.0},
			{ts: t0950, spot: 501.5, high: 503.0, low: 500.0},
			// 10:00 ET: spot 504.5 > ORB high 503.0 -> breakout_up passes!
			{ts: t1000, spot: 504.5, high: 505.0, low: 504.0, chains: chain1000},
			// 15:45 ET: forced time close executes before 16:00 expiry!
			{ts: t1545, spot: 505.0, high: 505.2, low: 504.8, chains: chain1545},
			{ts: t1600, spot: 505.0, high: 505.0, low: 505.0, chains: chain1545},
		},
	}

	runner := New(st, clock, md, Config{
		From:                  time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:                    time.Date(2026, 5, 4, 23, 59, 59, 0, loc),
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		RiskFreeRate:          0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	// Expect 1 open order (at 10:00) + 1 close order (at 15:45), and 0 expirations because closed before 16:00.
	if res.OrdersPlaced != 2 || res.OrdersFilled != 2 {
		t.Fatalf("expected 2 placed & 2 filled orders (open + 15:45 forced close), got %+v", res)
	}
	if res.Expirations != 0 {
		t.Fatalf("expected 0 expirations (closed at 15:45 ET), got %d", res.Expirations)
	}
	if len(res.FinalPositions) != 0 {
		t.Fatalf("expected flat final positions, got %+v", res.FinalPositions)
	}
}

func TestCopyStrategiesAndCopySelectedStrategies(t *testing.T) {
	src, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()

	s1Spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 7, MaxDTE: 21, MinDelta: 0.1, MaxDelta: 0.3})
	s1, err := src.CreateStrategy(store.StrategyRecord{
		Name: "CSP One", Spec: s1Spec,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2Spec, _ := engine.BuildPreset("cc", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 7, MaxDTE: 21, MinDelta: 0.1, MaxDelta: 0.3})
	s2, err := src.CreateStrategy(store.StrategyRecord{
		Name: "CC Two", Spec: s2Spec,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. CopyStrategies copies all.
	dstAll, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dstAll.Close()
	n, err := CopyStrategies(src, dstAll)
	if err != nil || n != 2 {
		t.Fatalf("CopyStrategies: n=%d err=%v", n, err)
	}
	allCopied, _ := dstAll.ListStrategies()
	if len(allCopied) != 2 {
		t.Fatalf("expected 2 copied strategies, got %d", len(allCopied))
	}

	// 2. CopySelectedStrategies with nil ids copies all strategies.
	dstEnabled, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dstEnabled.Close()
	snaps, err := CopySelectedStrategies(src, dstEnabled, nil)
	if err != nil || len(snaps) != 2 || snaps[0].ID != s1.ID {
		t.Fatalf("CopySelectedStrategies(nil): snaps=%+v err=%v", snaps, err)
	}

	// 3. CopySelectedStrategies with explicit ID copies only that strategy.
	dstSelected, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dstSelected.Close()
	snaps2, err := CopySelectedStrategies(src, dstSelected, []int64{s2.ID})
	if err != nil || len(snaps2) != 1 || snaps2[0].ID != s2.ID {
		t.Fatalf("CopySelectedStrategies([s2]): snaps=%+v err=%v", snaps2, err)
	}
	dstList, _ := dstSelected.ListStrategies()
	if len(dstList) != 1 || dstList[0].Name != "CC Two" {
		t.Fatalf("expected copy of s2, got %+v", dstList)
	}
}

func TestRunner_ValidationAndCancellation(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	loc := nyLocation()
	t1 := time.Date(2026, 5, 4, 0, 0, 0, 0, loc)
	t2 := time.Date(2026, 5, 5, 0, 0, 0, 0, loc)
	md := &fakeMarketSource{clock: domain.NewClock(t1)}

	// nil market data source
	if _, err := New(st, nil, nil, Config{From: t1, To: t2}).Run(context.Background()); err == nil {
		t.Fatalf("expected error for nil market data source")
	}
	// To < From
	if _, err := New(st, nil, md, Config{From: t2, To: t1}).Run(context.Background()); err == nil {
		t.Fatalf("expected error when To < From")
	}
	// Empty trading dates -> succeeds with 0 scans
	res, err := New(st, nil, md, Config{From: t1, To: t2, InitialCash: 50000}).Run(context.Background())
	if err != nil || res.ScanRuns != 0 || math.Abs(res.FinalEquity-50000) > 0.01 {
		t.Fatalf("expected empty run with 50000 equity, got res=%+v err=%v", res, err)
	}
	// Canceled context
	mdWithBar := &fakeMarketSource{
		clock: domain.NewClock(t1),
		bars:  []barSnapshot{{ts: time.Date(2026, 5, 4, 10, 0, 0, 0, loc), spot: 500}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(st, mdWithBar.clock, mdWithBar, Config{From: t1, To: t2}).Run(ctx); err == nil {
		t.Fatalf("expected context cancellation error")
	}

	// computeMaxDrawdownPct edge cases
	if dd := computeMaxDrawdownPct(nil, 100); dd != 0 {
		t.Fatalf("expected 0 drawdown for empty curve, got %f", dd)
	}
	dd := computeMaxDrawdownPct([]domain.EquityPoint{
		{TotalEquity: 100},
		{TotalEquity: 120},
		{TotalEquity: 90}, // 25% drawdown from 120
		{TotalEquity: 110},
	}, 100)
	if math.Abs(dd-25.0) > 1e-6 {
		t.Fatalf("expected 25%% max drawdown, got %.4f%%", dd)
	}
	// Day-1 drawdown from initialEquity > curve[0].TotalEquity must be captured.
	ddDay1 := computeMaxDrawdownPct([]domain.EquityPoint{
		{TotalEquity: 95000}, // 5% loss on day 1 from 100,000 initial equity
		{TotalEquity: 98000},
	}, 100000)
	if math.Abs(ddDay1-5.0) > 1e-6 {
		t.Fatalf("expected 5%% Day-1 drawdown from initialEquity, got %.4f%%", ddDay1)
	}
}

func TestRunner_TakeProfitExit_StrategyIDFilter_And_InitialPositions(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Strategy 1: targeted CSP with 50% take profit.
	tpSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 21, MinDelta: 0.10, MaxDelta: 0.45})
	tpSpec.Constraints.MinAnnualReturn = 0.05
	tpSpec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	tpSpec.Entry.OrderType = "market"
	tpSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	tpSpec.Exits = []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "market"}}
	s1, err := st.CreateStrategy(store.StrategyRecord{
		Name:        "Target CSP TP",
		Spec:        tpSpec,
	})
	if err != nil {
		t.Fatal(err)
	}
	ignSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 21, MinDelta: 0.10, MaxDelta: 0.45})
	ignSpec.Constraints.MinAnnualReturn = 0.05
	ignSpec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	ignSpec.Entry.OrderType = "market"
	ignSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:        "Ignored CSP",
		Spec:        ignSpec,
	}); err != nil {
		t.Fatal(err)
	}


	loc := nyLocation()
	t1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1400 := time.Date(2026, 5, 4, 14, 0, 0, 0, loc)

	clock := domain.NewClock(t1000)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:   t1000,
				spot: 510.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-15": {
						{
							Symbol: "SPY   260515P00500000", Underlying: "SPY", OptionType: "put",
							Strike: 500, ExpirationDate: "2026-05-15", Bid: 1.95, Ask: 2.05, OpenInterest: 500,
						},
					},
				},
			},
			{
				ts:   t1400,
				spot: 520.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-15": {
						{
							// Mid dropped from 2.00 to 0.80 -> 60% profit >= 50% TP!
							Symbol: "SPY   260515P00500000", Underlying: "SPY", OptionType: "put",
							Strike: 500, ExpirationDate: "2026-05-15", Bid: 0.78, Ask: 0.82, OpenInterest: 500,
						},
					},
				},
			},
		},
	}

	stratID := s1.ID
	runner := New(st, clock, md, Config{
		From:             time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:               time.Date(2026, 5, 4, 23, 59, 59, 0, loc),
		InitialCash:      100000,
		InitialPositions: []broker.Position{{Symbol: "AAPL", Quantity: 10, CostBasis: 2000}},
		RiskFreeRate:     0.045,
		StrategyID:       &stratID,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}

	// Only Strategy 1 opened (1 order) and closed on 50% take profit (1 order) -> total 2 filled orders.
	if res.OrdersPlaced != 2 || res.OrdersFilled != 2 {
		t.Fatalf("expected 2 orders (open + TP close) for targeted strategy only, got %+v", res)
	}
	if res.RealizedPL <= 100.0 {
		t.Fatalf("expected positive realized PL from 60%% take profit (~$120), got %.2f", res.RealizedPL)
	}
	// Initial AAPL equity position should still be present.
	if len(res.FinalPositions) != 1 || res.FinalPositions[0].Symbol != "AAPL" {
		t.Fatalf("expected initial AAPL position preserved, got %+v", res.FinalPositions)
	}
}

func TestRunner_PerStrategySchedules(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()


	// 1. Fixed-times strategy: triggers at 09:45 and 14:30 ET (2 scans; offsets ignored in replay).
	fixedSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45})
	fixedSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"09:45", "14:30"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Fixed Times CSP", Spec: fixedSpec,
	}); err != nil {
		t.Fatal(err)
	}

	intSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45})
	intSpec.Schedule = engine.ScheduleSpec{Mode: "interval", IntervalMin: 120}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Interval CSP", Spec: intSpec,
	}); err != nil {
		t.Fatal(err)
	}

	manSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45})
	manSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Manual CSP", Spec: manSpec,
	}); err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	day := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	clock := domain.NewClock(day)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:     time.Date(2026, 5, 4, 9, 30, 0, 0, loc),
				spot:   500.0,
				chains: map[string][]broker.OptionContract{},
			},
			{
				ts:     time.Date(2026, 5, 4, 16, 0, 0, 0, loc),
				spot:   500.0,
				chains: map[string][]broker.OptionContract{},
			},
		},
	}

	runner := New(st, clock, md, Config{
		From:         time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:           time.Date(2026, 5, 4, 23, 59, 59, 0, loc),
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}

	// 2 (fixed_times) + 4 (interval) + 1 (manual fallback) = 7 scans total.
	if res.ScanRuns != 7 {
		t.Fatalf("expected 7 per-strategy scan runs (2 fixed + 4 interval + 1 manual), got %d", res.ScanRuns)
	}
}

func TestRunnerCancelAfterMin(t *testing.T) {
	// Strategy places a limit order at mid (~2.00) with CancelAfterMin=10.
	// Market quotes drop right after the scan so the limit order stays unfilled until TTL cancels it at 10:10.
	ttlSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.05, MaxDelta: 0.50})
	ttlSpec.Legs[0].Liquidity.MaxSpreadPct = 0.50
	ttlSpec.Entry.CancelAfterMin = 10
	ttlSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}

	loc := nyLocation()
	clock := domain.NewClock(time.Date(2026, 5, 4, 10, 0, 0, 0, loc))
	st := store.NewReplayStore([]store.StrategyRecord{
		{
			ID:          1,
			Name:        "TTL Cancel CSP",
			Structure:   "csp",
			Spec:        ttlSpec,
		},
	}, clock.Now)

	scanChain := map[string][]broker.OptionContract{
		"2026-05-04": {
			{
				Symbol:         "SPY260504P00495000",
				Underlying:     "SPY",
				OptionType:     "put",
				Strike:         495,
				ExpirationDate: "2026-05-04",
				Bid:            1.80,
				Ask:            2.20,
				Volume:         100,
				OpenInterest:   500,
			},
		},
	}
	lowerChain := map[string][]broker.OptionContract{
		"2026-05-04": {
			{
				Symbol:         "SPY260504P00495000",
				Underlying:     "SPY",
				OptionType:     "put",
				Strike:         495,
				ExpirationDate: "2026-05-04",
				Bid:            1.50,
				Ask:            1.70,
				Volume:         100,
				OpenInterest:   500,
			},
		},
	}

	baseMD := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{ts: time.Date(2026, 5, 4, 10, 0, 0, 0, loc), spot: 500.0, chains: scanChain},
			{ts: time.Date(2026, 5, 4, 10, 5, 0, 0, loc), spot: 500.0, chains: lowerChain},
			{ts: time.Date(2026, 5, 4, 10, 10, 0, 0, loc), spot: 500.0, chains: lowerChain},
			{ts: time.Date(2026, 5, 4, 16, 0, 0, 0, loc), spot: 500.0, chains: lowerChain},
		},
	}
	md := &dropAfterFirstChainSource{fakeMarketSource: baseMD, dropChain: lowerChain}

	runner := New(st, clock, md, Config{
		From:         time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:           time.Date(2026, 5, 4, 23, 59, 59, 0, loc),
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if res.OrdersPlaced != 1 || res.OrdersFilled != 0 || res.OrdersExpired != 0 {
		t.Fatalf("expected 1 placed, 0 filled, 0 expired (canceled by TTL), got placed=%d filled=%d expired=%d",
			res.OrdersPlaced, res.OrdersFilled, res.OrdersExpired)
	}

	orders, err := st.ListTradeOrders(store.TradeOrderFilter{Limit: 10})
	if err != nil || len(orders) != 1 || orders[0].Status != "canceled" {
		t.Fatalf("expected 1 canceled order, got %+v (err=%v)", orders, err)
	}
}

type dropAfterFirstChainSource struct {
	*fakeMarketSource
	calls     int
	dropChain map[string][]broker.OptionContract
}

func (d *dropAfterFirstChainSource) GetOptionChain(ctx context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	d.calls++
	if d.calls > 1 {
		return d.dropChain[expiration], nil
	}
	return d.fakeMarketSource.GetOptionChain(ctx, symbol, expiration)
}

func TestRunner_0DTE_HoldToExpiration_ClosesTradeGroupsAndReusesSlots(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	holdSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.05, MaxDelta: 0.50})
	holdSpec.Constraints.MinAnnualReturn = 0.01
	holdSpec.Legs[0].Liquidity.MaxSpreadPct = 0.50
	holdSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:        "SPY 0DTE CSP Hold",
		Spec:        holdSpec,
	})
	if err != nil {
		t.Fatal(err)
	}


	loc := nyLocation()
	// Day 1 (2026-05-04): 0DTE 495P sells @ $1.00, expires OTM at 16:00 ET (spot 502).
	d1Open := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	d1Close := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	// Day 2 (2026-05-05): MaxOpenPositions=1 must allow a new 0DTE 500P @ $1.00, expires ITM (spot 495 -> assigned).
	d2Open := time.Date(2026, 5, 5, 10, 0, 0, 0, loc)
	d2Close := time.Date(2026, 5, 5, 16, 0, 0, 0, loc)

	clock := domain.NewClock(d1Open)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:   d1Open,
				spot: 500.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-04": {
						{
							Symbol:         "SPY   260504P00498000",
							Underlying:     "SPY",
							OptionType:     "put",
							Strike:         498.0,
							ExpirationDate: "2026-05-04",
							Bid:            0.95,
							Ask:            1.05,
						},
					},
				},
			},
			{ts: d1Close, spot: 502.0, chains: map[string][]broker.OptionContract{}},
			{
				ts:   d2Open,
				spot: 502.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{
							Symbol:         "SPY   260505P00500000",
							Underlying:     "SPY",
							OptionType:     "put",
							Strike:         500.0,
							ExpirationDate: "2026-05-05",
							Bid:            0.95,
							Ask:            1.05,
						},
					},
				},
			},
			{ts: d2Close, spot: 495.0, chains: map[string][]broker.OptionContract{}},
		},
	}

	runner := New(st, clock, md, Config{
		From:         time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:           time.Date(2026, 5, 5, 23, 59, 59, 0, loc),
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if res.OrdersFilled != 2 {
		t.Fatalf("expected 2 filled orders across 2 days (MaxOpenPositions=1 must free after Day 1 expiry), got %d", res.OrdersFilled)
	}

	groups, err := st.ListTradeGroups(store.TradeGroupFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListTradeGroups: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 TradeGroups, got %d", len(groups))
	}

	byExp := make(map[string]store.TradeGroupRecord, len(groups))
	for _, g := range groups {
		byExp[g.Expiration] = g
	}

	g1 := byExp["2026-05-04"]
	if g1.Status != "expired" || g1.RemainingQuantity != 0 || g1.ClosedAt == nil || math.Abs(g1.RealizedPL-100.0) > 1e-6 {
		t.Fatalf("Day 1 expired TradeGroup mismatch: status=%q rem=%d closedAt=%v pl=%.2f", g1.Status, g1.RemainingQuantity, g1.ClosedAt, g1.RealizedPL)
	}

	g2 := byExp["2026-05-05"]
	if g2.Status != "assigned" || g2.RemainingQuantity != 0 || g2.ClosedAt == nil || math.Abs(g2.RealizedPL-(-400.0)) > 1e-6 {
		t.Fatalf("Day 2 assigned TradeGroup mismatch: status=%q rem=%d closedAt=%v pl=%.2f", g2.Status, g2.RemainingQuantity, g2.ClosedAt, g2.RealizedPL)
	}
}

func TestRunner_IntervalSchedule_NoScanAtOrAfterExitMinutesBeforeClose(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Interval=15m with ExitEnabled=true and ExitMinutesBeforeClose=15 on regular 09:30-16:00 ET day.
	// Cutoff is 15:45 ET -> scans must only fire strictly BEFORE 15:45 ET (09:30..15:30 = 25 scans),
	// NOT at 15:45 or 16:00 (which would cause close -> immediate re-open loop!).
	intExitSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.05, MaxDelta: 0.50})
	intExitSpec.Constraints.MinAnnualReturn = 0.01
	intExitSpec.Legs[0].Liquidity.MaxSpreadPct = 0.50
	intExitSpec.Schedule = engine.ScheduleSpec{Mode: "interval", IntervalMin: 15}
	intExitSpec.Entry.OrderType = "market"
	intExitSpec.Exits = []engine.ExitRuleSpec{{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}}
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:        "SPY 0DTE Interval",
		Spec:        intExitSpec,
	})
	if err != nil {
		t.Fatal(err)
	}


	loc := nyLocation()
	// Restrict replay window to 15:30..16:00 ET on 2026-05-04.
	// Only 15:30 should scan (1 scan run); 15:45 (exit time) and 16:00 (close) must NOT scan!
	t1530 := time.Date(2026, 5, 4, 15, 30, 0, 0, loc)
	t1545 := time.Date(2026, 5, 4, 15, 45, 0, 0, loc)
	t1600 := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)

	clock := domain.NewClock(t1530)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{ts: t1530, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: t1545, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: t1600, spot: 500.0, chains: map[string][]broker.OptionContract{}},
		},
	}

	runner := New(st, clock, md, Config{
		From:         t1530,
		To:           t1600,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if res.ScanRuns != 1 {
		t.Fatalf("expected exactly 1 scan run (at 15:30, none at 15:45 or 16:00), got %d", res.ScanRuns)
	}
}

func TestRunner_OnProgress_ReportsStartAndCompletion(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	loc := nyLocation()

	spec, err := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols:  []string{"SPY"},
		MinDTE:   0,
		MaxDTE:   0,
		MinDelta: 0.10,
		MaxDelta: 0.30,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:        "Progress Test",
		Spec:        spec,
	}); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	d1Open := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	d1Close := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	d2Open := time.Date(2026, 5, 5, 10, 0, 0, 0, loc)
	d2Close := time.Date(2026, 5, 5, 16, 0, 0, 0, loc)

	clock := domain.NewClock(d1Open)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{ts: d1Open, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: d1Close, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: d2Open, spot: 501.0, chains: map[string][]broker.OptionContract{}},
			{ts: d2Close, spot: 501.0, chains: map[string][]broker.OptionContract{}},
		},
	}

	var updates []Progress
	runner := New(st, clock, md, Config{
		From:         d1Open,
		To:           d2Close,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
		OnProgress: func(p Progress) {
			updates = append(updates, p)
		},
	})
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if len(updates) < 2 {
		t.Fatalf("expected >= 2 progress updates (start + completion), got %+v", updates)
	}
	first := updates[0]
	if first.CompletedDays != 0 || first.TotalDays != 2 || first.ProgressPct != 0 || first.CurrentDate != "2026-05-04" {
		t.Fatalf("unexpected initial progress: %+v", first)
	}
	last := updates[len(updates)-1]
	if last.CompletedDays != 2 || last.TotalDays != 2 || last.ProgressPct != 100 || last.CurrentDate != "2026-05-05" {
		t.Fatalf("unexpected final progress: %+v", last)
	}
}

func TestRunner_EarlyCloseSkipsExactCloseTrigger(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Strategy scheduled strictly at 13:00 ET. On 2025-07-03 (NYSE 13:00 ET early close),
	// 13:00 ET == closeT must be skipped so zero wasted scan runs execute at close.
	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.10, MaxDelta: 0.30})
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"13:00"}}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:        "13:00 Fixed",
		Spec:        spec,
	}); err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	openT := time.Date(2025, 7, 3, 9, 30, 0, 0, loc)
	closeT := time.Date(2025, 7, 3, 13, 0, 0, 0, loc)
	clock := domain.NewClock(openT)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{ts: openT, spot: 600.0, chains: map[string][]broker.OptionContract{}},
			{ts: closeT, spot: 600.0, chains: map[string][]broker.OptionContract{}},
		},
	}
	res, err := New(st, clock, md, Config{
		From:         openT,
		To:           closeT,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	}).Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if res.ScanRuns != 0 {
		t.Fatalf("early-close 13:00 ET exact-close trigger ran %d scan(s), want 0", res.ScanRuns)
	}
}

func TestRunner_ConditionalEODBreachExit_IgnoresMiddayBreachAndClosesAtEOD(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	bpsSpec, err := engine.BuildPreset("bull_put_spread", engine.PresetOptions{
		Symbols:   []string{"SPY"},
		MinDTE:    0,
		MaxDTE:    0,
		MinDelta:  0.05,
		MaxDelta:  0.45,
		WingWidth: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	bpsSpec.Constraints.MinAnnualReturn = 0.01
	bpsSpec.Legs[0].Liquidity.MaxSpreadPct = 0.50
	bpsSpec.Legs[1].Liquidity.MaxSpreadPct = 0.50
	bpsSpec.Entry.OrderType = "market"
	bpsSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	// Conditional EOD pin-risk guard: only evaluate underlying_breach (buffer=$2) in last 10 minutes before close.
	bpsSpec.Exits = []engine.ExitRuleSpec{
		{
			Name:      "EOD Pin Guard",
			Trigger:   engine.ExitTrigger{Type: "underlying_breach", Buffer: 2.0, OnlyWithinMinOfClose: 10},
			OrderType: "market",
		},
	}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Conditional EOD BPS",
		Spec: bpsSpec,
	}); err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	t1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1200 := time.Date(2026, 5, 4, 12, 0, 0, 0, loc)
	t1550 := time.Date(2026, 5, 4, 15, 50, 0, 0, loc)
	t1600 := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)

	shortPut := "SPY   260504P00500000"
	longPut := "SPY   260504P00495000"
	mkChain := func(spBid, spAsk, lpBid, lpAsk float64) map[string][]broker.OptionContract {
		return map[string][]broker.OptionContract{
			"2026-05-04": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-04", Bid: spBid, Ask: spAsk, OpenInterest: 500},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-04", Bid: lpBid, Ask: lpAsk, OpenInterest: 500},
			},
		}
	}

	clock := domain.NewClock(t1000)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			// 10:00 ET: spot 505 -> enters 500/495 BPS.
			{ts: t1000, spot: 505.0, chains: mkChain(1.40, 1.50, 0.40, 0.50)},
			// 12:00 ET: midday dip to 498 (BELOW 500 short put!) -> MUST BE IGNORED (240m to close > 10m)!
			{ts: t1200, spot: 498.0, chains: mkChain(2.80, 2.90, 0.50, 0.60)},
			// 15:50 ET: 10m to close, spot 501.5 (within $2 buffer of 500 short put) -> MUST CLOSE via auto_breach!
			{ts: t1550, spot: 501.5, chains: mkChain(0.30, 0.35, 0.01, 0.02)},
			{ts: t1600, spot: 501.5, chains: mkChain(0.00, 0.01, 0.00, 0.01)},
		},
	}

	res, err := New(st, clock, md, Config{
		From:         t1000,
		To:           t1600,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	}).Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	if res.OrdersFilled != 2 || res.Expirations != 0 {
		t.Fatalf("expected 2 filled orders (open + EOD breach close) and 0 expirations, got %+v", res)
	}

	orders, err := st.ListTradeOrders(store.TradeOrderFilter{})
	if err != nil {
		t.Fatalf("ListTradeOrders: %v", err)
	}
	var closeOrd *store.TradeOrderRecord
	for i := range orders {
		if orders[i].OrderIntent == "close" {
			closeOrd = &orders[i]
			break
		}
	}
	if closeOrd == nil {
		t.Fatalf("expected a close order, got %+v", orders)
	}
	if closeOrd.TriggerSource != "auto_breach" {
		t.Fatalf("close order TriggerSource = %q, want auto_breach", closeOrd.TriggerSource)
	}
	// Verify close happened at 15:50 ET (AvgFillPrice ~0.34), NOT at 12:00 ET midday dip (~2.40).
	if closeOrd.AvgFillPrice > 0.50 {
		t.Fatalf("close order filled at %.2f (looks like midday dip instead of 15:50 ET EOD guard)", closeOrd.AvgFillPrice)
	}
}
