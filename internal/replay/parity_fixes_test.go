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

func TestReplayRunner_PreMarketFakeQuotesIgnored_And_EODTrailingStopTracksIntradayPeak(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Strategy has ONLY an EOD-gated trailing_stop (OnlyWithinMinOfClose = 30):
	// - Day 1 10:00 ET: opens SPY 500P @ $2.00 credit.
	// - Day 2 04:00 ET (pre-market): fake $0.01 quote MUST be ignored (no pre-market supervision/fill, no fake 99.5% peak!).
	// - Day 2 12:00 ET (regular hours, outside 30m EOD window, NOT a scan time): option drops to $0.80 (60% profit) ->
	//   Runner MUST NOT fast-skip 12:00 ET so PeakProfitFrac records 0.60!
	// - Day 2 15:35 ET (inside 30m EOD window): option rebounds to $1.20 (40% profit; drawdown 0.20 >= 0.15 from 0.60 peak) ->
	//   trailing_stop triggers and closes at $1.20!
	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 10, MinDelta: 0.05, MaxDelta: 0.49,
	})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	spec.Entry.OrderType = "market"
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	spec.Exits = []engine.ExitRuleSpec{
		{
			Name:      "EOD Trail",
			OrderType: "market",
			Trigger: engine.ExitTrigger{
				Type:                 "trailing_stop",
				ArmAt:                0.40,
				Value:                0.15,
				OnlyWithinMinOfClose: 30,
			},
		},
	}
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "EOD Trailing CSP",
		Structure: "csp",
		Spec:      spec,
	})
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	d1Open := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	d2PreMarket := time.Date(2026, 5, 5, 4, 0, 0, 0, loc)
	d2Morning := time.Date(2026, 5, 5, 9, 31, 0, 0, loc)
	d2MiddayPeak := time.Date(2026, 5, 5, 12, 0, 0, 0, loc)
	d2EODPullback := time.Date(2026, 5, 5, 15, 35, 0, 0, loc)

	putSym := "SPY   260505P00500000"
	clock := domain.NewClock(d1Open)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:   d1Open,
				spot: 508.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-05", Bid: 2.00, Ask: 2.10, OpenInterest: 500},
					},
				},
			},
			{
				// Pre-market fake $0.01 quote: must NOT be evaluated by SuperviseExitRules or filled by sim.Broker!
				ts:   d2PreMarket,
				spot: 525.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-05", Bid: 0.01, Ask: 0.01, OpenInterest: 500},
					},
				},
			},
			{
				// Regular session open: quote back to normal $1.90 (5% profit, below 40% activation).
				ts:   d2Morning,
				spot: 508.5,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-05", Bid: 1.85, Ask: 1.95, OpenInterest: 500},
					},
				},
			},
			{
				// 12:00 ET intraday peak: mid = $0.80 -> 60% profit (>= 40% activation).
				ts:   d2MiddayPeak,
				spot: 515.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-05", Bid: 0.78, Ask: 0.82, OpenInterest: 500},
					},
				},
			},
			{
				// 15:35 ET (within 30m of 16:00 close on expiration day): mid = $1.20 -> 40% profit (20% pullback from 60% peak >= 15% trail).
				ts:   d2EODPullback,
				spot: 511.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-05": {
						{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-05", Bid: 1.18, Ask: 1.22, OpenInterest: 500},
					},
				},
			},
		},
	}

	runner := New(st, clock, md, Config{
		From:         time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:           time.Date(2026, 5, 5, 23, 59, 59, 0, loc),
		StrategyID:   &strat.ID,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("runner.Run: %v", err)
	}

	groups, err := st.ListTradeGroups(store.TradeGroupFilter{StrategyID: &strat.ID})
	if err != nil || len(groups) != 1 {
		t.Fatalf("expected 1 trade group, got len=%d err=%v", len(groups), err)
	}
	tg := groups[0]
	if tg.Status != "closed" || tg.CloseReason != "trailing_stop" {
		t.Fatalf("expected trade group closed by trailing_stop at 15:35 ET, got status=%q reason=%q", tg.Status, tg.CloseReason)
	}
	// PeakProfitFrac must equal 0.60 (from 12:00 ET $0.80 mid), NOT 0.995 from the 04:00 ET pre-market $0.01 bar!
	if math.Abs(tg.PeakProfitFrac-0.60) > 0.02 {
		t.Fatalf("PeakProfitFrac = %.4f, want ~0.6000 (04:00 pre-market ignored, 12:00 peak tracked)", tg.PeakProfitFrac)
	}
}

func TestReplayRunner_LegacyUnpaddedEntryWindowZeroPaddedOnLoad(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 10, MinDelta: 0.05, MaxDelta: 0.49,
	})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	// Store unpadded "9:45" directly via Store.CreateStrategy (simulating legacy SQLite row).
	spec.Schedule = engine.ScheduleSpec{
		Mode:        "interval",
		IntervalMin: 15,
		EntryWindow: &engine.TimeWindow{Start: "9:45", End: "10:00"},
	}
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Legacy Unpadded EntryWindow",
		Structure: "csp",
		Spec:      spec,
	})
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	t0930 := time.Date(2026, 5, 4, 9, 30, 0, 0, loc)
	clock := domain.NewClock(t0930)
	md := &fakeMarketSource{
		clock: clock,
		bars: []barSnapshot{
			{
				ts:   t0930,
				spot: 508.0,
				chains: map[string][]broker.OptionContract{
					"2026-05-08": {
						{Symbol: "SPY   260508P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-08", Bid: 2.00, Ask: 2.10, OpenInterest: 500},
					},
				},
			},
		},
	}

	runner := New(st, clock, md, Config{
		From:         time.Date(2026, 5, 4, 0, 0, 0, 0, loc),
		To:           time.Date(2026, 5, 4, 23, 59, 59, 0, loc),
		StrategyID:   &strat.ID,
		InitialCash:  100000,
		RiskFreeRate: 0.045,
	})
	out, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("runner.Run: %v", err)
	}
	// With "9:45" normalized to "09:45", 15m interval grid [09:45, 10:00] must trigger BOTH 09:45 and 10:00 (2 scan runs, not 1!).
	if out.ScanRuns != 2 {
		t.Fatalf("expected 2 scan runs (09:45 and 10:00) after normalizing legacy '9:45' EntryWindow, got %d", out.ScanRuns)
	}
}
