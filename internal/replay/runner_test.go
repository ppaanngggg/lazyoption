package replay

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/settings"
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
	clock *sim.Clock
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

	// Create a CSP strategy and a CC strategy (AutoCCPositions=true) to test full Wheel transition.
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:             "SPY Weekly CSP",
		Structure:        "csp",
		Symbols:          []string{"SPY"},
		MinDTE:           1,
		MaxDTE:           21,
		MinDelta:         0.10,
		MaxDelta:         0.45,
		MinAnnualReturn:  0.05,
		PricingMode:      "mid",
		MaxSpreadPct:     0.25,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:             "SPY Auto CC",
		Structure:        "cc",
		Symbols:          []string{},
		MinDTE:           1,
		MaxDTE:           21,
		MinDelta:         0.10,
		MaxDelta:         0.45,
		MinAnnualReturn:  0.05,
		PricingMode:      "mid",
		MaxSpreadPct:     0.25,
		AutoCCPositions:  true,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
	})
	if err != nil {
		t.Fatal(err)
	}

	cfgMgr, err := settings.NewManager(st)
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

	clock := sim.NewClock(d1)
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

	runner := New(st, cfgMgr, clock, md, Config{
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
	perf, err := st.GetStrategyPerformance()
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

	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:             "0DTE ORB Bull Put",
		Structure:        "bull_put_spread",
		Symbols:          []string{"SPY"},
		MinDTE:           0,
		MaxDTE:           0,
		MinDelta:         0.05,
		MaxDelta:         0.45,
		WingMode:         "width",
		WingWidth:        5,
		MinAnnualReturn:  0.01,
		PricingMode:      "mid",
		MaxSpreadPct:     0.50,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
		ExitEnabled:            true,
		ExitMinutesBeforeClose: 15,
		ExitOrderType:          "market",
		ORBFilter:        "breakout_up",
		ORBWindowMin:     30,
	})
	if err != nil {
		t.Fatal(err)
	}

	cfgMgr, err := settings.NewManager(st)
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

	clock := sim.NewClock(t0935)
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

	runner := New(st, cfgMgr, clock, md, Config{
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

	s1, err := src.CreateStrategy(store.StrategyRecord{
		Name: "Enabled CSP", Structure: "csp", Symbols: []string{"SPY"},
		MinDTE: 7, MaxDTE: 21, MinDelta: 0.1, MaxDelta: 0.3, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := src.CreateStrategy(store.StrategyRecord{
		Name: "Disabled CC", Structure: "cc", Symbols: []string{"SPY"},
		MinDTE: 7, MaxDTE: 21, MinDelta: 0.1, MaxDelta: 0.3, Enabled: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. CopyStrategies copies all regardless of Enabled.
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

	// 2. CopySelectedStrategies with nil ids copies only enabled strategies.
	dstEnabled, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dstEnabled.Close()
	snaps, err := CopySelectedStrategies(src, dstEnabled, nil)
	if err != nil || len(snaps) != 1 || snaps[0].ID != s1.ID {
		t.Fatalf("CopySelectedStrategies(nil): snaps=%+v err=%v", snaps, err)
	}

	// 3. CopySelectedStrategies with explicit disabled ID copies and enables it.
	dstSelected, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dstSelected.Close()
	snaps2, err := CopySelectedStrategies(src, dstSelected, []int64{s2.ID})
	if err != nil || len(snaps2) != 1 || snaps2[0].ID != s2.ID || !snaps2[0].Enabled {
		t.Fatalf("CopySelectedStrategies([s2]): snaps=%+v err=%v", snaps2, err)
	}
	dstList, _ := dstSelected.ListStrategies()
	if len(dstList) != 1 || !dstList[0].Enabled || dstList[0].Name != "Disabled CC" {
		t.Fatalf("expected enabled copy of s2, got %+v", dstList)
	}
}

func TestRunner_ValidationAndCancellation(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	t1 := time.Date(2026, 5, 4, 0, 0, 0, 0, loc)
	t2 := time.Date(2026, 5, 5, 0, 0, 0, 0, loc)
	md := &fakeMarketSource{clock: sim.NewClock(t1)}

	// nil market data source
	if _, err := New(st, cfgMgr, nil, nil, Config{From: t1, To: t2}).Run(context.Background()); err == nil {
		t.Fatalf("expected error for nil market data source")
	}
	// To < From
	if _, err := New(st, cfgMgr, nil, md, Config{From: t2, To: t1}).Run(context.Background()); err == nil {
		t.Fatalf("expected error when To < From")
	}
	// Empty trading dates -> succeeds with 0 scans
	res, err := New(st, cfgMgr, nil, md, Config{From: t1, To: t2, InitialCash: 50000}).Run(context.Background())
	if err != nil || res.ScanRuns != 0 || math.Abs(res.FinalEquity-50000) > 0.01 {
		t.Fatalf("expected empty run with 50000 equity, got res=%+v err=%v", res, err)
	}
	// Canceled context
	mdWithBar := &fakeMarketSource{
		clock: sim.NewClock(t1),
		bars:  []barSnapshot{{ts: time.Date(2026, 5, 4, 10, 0, 0, 0, loc), spot: 500}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(st, cfgMgr, mdWithBar.clock, mdWithBar, Config{From: t1, To: t2}).Run(ctx); err == nil {
		t.Fatalf("expected context cancellation error")
	}

	// computeMaxDrawdownPct edge cases
	if dd := computeMaxDrawdownPct(nil); dd != 0 {
		t.Fatalf("expected 0 drawdown for empty curve, got %f", dd)
	}
	dd := computeMaxDrawdownPct([]sim.EquityPoint{
		{TotalEquity: 100},
		{TotalEquity: 120},
		{TotalEquity: 90}, // 25% drawdown from 120
		{TotalEquity: 110},
	})
	if math.Abs(dd-25.0) > 1e-6 {
		t.Fatalf("expected 25%% max drawdown, got %.4f%%", dd)
	}
}

func TestRunner_TakeProfitExit_StrategyIDFilter_And_InitialPositions(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Strategy 1: targeted CSP with 50% take profit.
	s1, err := st.CreateStrategy(store.StrategyRecord{
		Name:             "Target CSP TP",
		Structure:        "csp",
		Symbols:          []string{"SPY"},
		MinDTE:           1,
		MaxDTE:           21,
		MinDelta:         0.10,
		MaxDelta:         0.45,
		MinAnnualReturn:  0.05,
		PricingMode:      "mid",
		MaxSpreadPct:     0.25,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
		ExitEnabled:      true,
		TakeProfitPct:    0.50,
		ExitOrderType:    "market",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Strategy 2: another enabled CSP that should NOT run when StrategyID=&s1.ID.
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:             "Ignored CSP",
		Structure:        "csp",
		Symbols:          []string{"SPY"},
		MinDTE:           1,
		MaxDTE:           21,
		MinDelta:         0.10,
		MaxDelta:         0.45,
		MinAnnualReturn:  0.05,
		PricingMode:      "mid",
		MaxSpreadPct:     0.25,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
	}); err != nil {
		t.Fatal(err)
	}

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	t1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1400 := time.Date(2026, 5, 4, 14, 0, 0, 0, loc)

	clock := sim.NewClock(t1000)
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
	runner := New(st, cfgMgr, clock, md, Config{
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

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("init settings: %v", err)
	}

	// 1. Fixed-times strategy: triggers at 09:45 and 14:30 ET (2 scans; offsets ignored in replay).
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Fixed Times CSP", Structure: "csp", Symbols: []string{"SPY"},
		MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45,
		PricingMode: "mid", Enabled: true, AutoExecute: false,
		ScheduleMode: "fixed_times", ScheduleFixedTimes: []string{"09:45", "14:30"},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Interval strategy: 120m interval across full [09:30, 16:00] ET -> 09:30, 11:30, 13:30, 15:30 (4 scans; offsets ignored in replay).
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Interval CSP", Structure: "csp", Symbols: []string{"SPY"},
		MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45,
		PricingMode: "mid", Enabled: true, AutoExecute: false,
		ScheduleMode: "interval", ScheduleIntervalMin: 120,
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Manual strategy with empty CronSpec -> falls back to 10:00 ET daily (1 scan).
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Manual CSP", Structure: "csp", Symbols: []string{"SPY"},
		MinDTE: 1, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.45,
		PricingMode: "mid", Enabled: true, AutoExecute: false,
		ScheduleMode: "manual",
	}); err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	day := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	clock := sim.NewClock(day)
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

	runner := New(st, cfgMgr, clock, md, Config{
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
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatal(err)
	}

	// Strategy places a limit order at mid (~2.00) with CancelAfterMin=10.
	// Market quotes drop right after the scan so the limit order stays unfilled until TTL cancels it at 10:10.
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:               "TTL Cancel CSP",
		Structure:          "csp",
		Symbols:            []string{"SPY"},
		MinDTE:             0,
		MaxDTE:             0,
		MinDelta:           0.05,
		MaxDelta:           0.50,
		PricingMode:        "mid",
		MaxSpreadPct:       0.50,
		Enabled:            true,
		AutoExecute:        true,
		OrderQuantity:      1,
		MaxOpenPositions:   1,
		MaxOrdersPerRun:    1,
		OrderType:          "limit",
		CancelAfterMin:     10,
		ScheduleMode:       "fixed_times",
		ScheduleFixedTimes: []string{"10:00"},
	}); err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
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

	clock := sim.NewClock(time.Date(2026, 5, 4, 10, 0, 0, 0, loc))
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

	runner := New(st, cfgMgr, clock, md, Config{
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

	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:               "SPY 0DTE CSP Hold",
		Structure:          "csp",
		Symbols:            []string{"SPY"},
		MinDTE:             0,
		MaxDTE:             0,
		MinDelta:           0.05,
		MaxDelta:           0.50,
		MinAnnualReturn:    0.01,
		PricingMode:        "mid",
		MaxSpreadPct:       0.50,
		ScheduleMode:       "fixed_times",
		ScheduleFixedTimes: []string{"10:00"},
		Enabled:            true,
		AutoExecute:        true,
		OrderQuantity:      1,
		MaxOpenPositions:   1,
		MaxOrdersPerRun:    1,
		OrderType:          "limit",
		ExitEnabled:        false,
	})
	if err != nil {
		t.Fatal(err)
	}

	cfgMgr, err := settings.NewManager(st)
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

	clock := sim.NewClock(d1Open)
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

	runner := New(st, cfgMgr, clock, md, Config{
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
	_, err = st.CreateStrategy(store.StrategyRecord{
		Name:                   "SPY 0DTE Interval",
		Structure:              "csp",
		Symbols:                []string{"SPY"},
		MinDTE:                 0,
		MaxDTE:                 0,
		MinDelta:               0.05,
		MaxDelta:               0.50,
		MinAnnualReturn:        0.01,
		PricingMode:            "mid",
		MaxSpreadPct:           0.50,
		ScheduleMode:           "interval",
		ScheduleIntervalMin:    15,
		Enabled:                true,
		AutoExecute:            true,
		OrderQuantity:          1,
		MaxOpenPositions:       1,
		MaxOrdersPerRun:        1,
		OrderType:              "market",
		ExitEnabled:            true,
		ExitMinutesBeforeClose: 15,
		ExitOrderType:          "market",
	})
	if err != nil {
		t.Fatal(err)
	}

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	// Restrict replay window to 15:30..16:00 ET on 2026-05-04.
	// Only 15:30 should scan (1 scan run); 15:45 (exit time) and 16:00 (close) must NOT scan!
	t1530 := time.Date(2026, 5, 4, 15, 30, 0, 0, loc)
	t1545 := time.Date(2026, 5, 4, 15, 45, 0, 0, loc)
	t1600 := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)

	clock := sim.NewClock(t1530)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{ts: t1530, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: t1545, spot: 500.0, chains: map[string][]broker.OptionContract{}},
			{ts: t1600, spot: 500.0, chains: map[string][]broker.OptionContract{}},
		},
	}

	runner := New(st, cfgMgr, clock, md, Config{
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
