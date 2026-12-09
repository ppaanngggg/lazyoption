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
