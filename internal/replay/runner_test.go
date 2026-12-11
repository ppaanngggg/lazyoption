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
		MinOpenInterest:  50,
		MaxSpreadPct:     0.25,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
		OrderDuration:    "day",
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
		MinOpenInterest:  50,
		MaxSpreadPct:     0.25,
		AutoCCPositions:  true,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
		OrderDuration:    "day",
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
		CronSpec:              "0 10 * * 1-5",
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		SlippagePerShare:      0.01,
		FillModel:             "mid",
		RiskFreeRate:          0.045,
	})

	res, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}

	if res.ScanRuns != 4 {
		t.Fatalf("expected 4 scan runs across 4 trading dates, got %d", res.ScanRuns)
	}
	if res.OrdersPlaced != 2 || res.OrdersFilled != 2 {
		t.Fatalf("expected 2 placed & 2 filled orders (CSP + CC), got %+v", res)
	}
	if res.Assignments != 1 || res.Expirations != 2 {
		t.Fatalf("expected 1 assignment & 2 expirations, got %+v", res)
	}

	// Equity at end: 100000 + 249 (CSP) - 0.65 + 219 (CC) - 0.65 + (500-500)*100 = 100466.70
	expectedEquity := 100466.70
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
	if err != nil || len(runs) != 4 {
		t.Fatalf("expected 4 persisted scan runs, got %d err=%v", len(runs), err)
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
		MinOpenInterest:  50,
		MaxSpreadPct:     0.50,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    1,
		MaxOpenPositions: 1,
		MaxOrdersPerRun:  1,
		OrderType:        "market",
		OrderDuration:    "day",
		ExitEnabled:      true,
		ExitTimeET:       "15:45",
		ExitOrderType:    "market",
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
		CronSpec:              "0 10 * * 1-5",
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		SlippagePerShare:      0.01,
		FillModel:             "mid",
		RiskFreeRate:          0.045,
		StepMode:              "every_bar",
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
