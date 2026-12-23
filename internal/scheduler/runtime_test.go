package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/store"
)

// fakeClock is a thread-safe controllable clock for deterministic Runtime tests.
type fakeClock struct {
	mu  sync.RWMutex
	now time.Time
}

func newFakeClock(t time.Time) *fakeClock {
	return &fakeClock{now: t}
}

func (c *fakeClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.now
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestRuntimeNilAndLifecycleIdempotency(t *testing.T) {
	// Nil receiver should be completely safe.
	var nilRT *Runtime
	nilRT.Start(context.Background())
	nilRT.Reconcile()
	nilRT.Stop()
	if s, p := nilRT.Stats(); s != 0 || p != 0 {
		t.Fatalf("nil Stats() = (%d, %d), want (0, 0)", s, p)
	}

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	rt := NewRuntime(RuntimeConfig{
		Store:                st,
		StrategyTickInterval: 20 * time.Millisecond,
		PositionTickInterval: 20 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})

	// Reconcile before Start is a no-op.
	rt.Reconcile()
	if s, p := rt.Stats(); s != 0 || p != 0 {
		t.Fatalf("before Start Stats() = (%d, %d), want (0, 0)", s, p)
	}

	// Start twice and Stop twice should be idempotent.
	if st := rt.Status(); st.Running || st.ActiveStrategyWorkers != 0 || st.ActivePositionWorkers != 0 {
		t.Fatalf("before Start Status() = %+v, want stopped with zero workers", st)
	}
	rt.Start(context.Background())
	if st := rt.Status(); !st.Running {
		t.Fatalf("while running Status() = %+v, want Running=true", st)
	}
	rt.Start(context.Background())
	rt.Stop()
	if st := rt.Status(); st.Running {
		t.Fatalf("after Stop Status() = %+v, want Running=false", st)
	}
	rt.Stop()
}

func TestRuntimeSpawnsPerStrategyAndPerTradeGroupWorkers(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:     "Sandbox",
		Provider: "alpaca",
		Env:      "sandbox",
	})
	if err != nil {
		t.Fatalf("create broker account: %v", err)
	}

	// Create 1 interval strategy (with exit rules) and 1 manual strategy.
	sInterval, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Interval CSP",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "interval", IntervalMin: 5},
			Exits:    []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.5}, OrderType: "limit"}},
		},
	})
	if err != nil {
		t.Fatalf("create interval strategy: %v", err)
	}
	bindInterval, err := st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID,
		StrategyID:      sInterval.ID,
		Mode:            store.AccountStrategyModeSignalOnly,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("bind interval strategy: %v", err)
	}
	sManual, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Manual CC",
		Structure: "cc",
		Spec: engine.StrategySpec{
			Symbols:  []string{"AAPL"},
			Schedule: engine.ScheduleSpec{Mode: "manual"},
		},
	})
	if err != nil {
		t.Fatalf("create manual strategy: %v", err)
	}
	if _, err := st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID,
		StrategyID:      sManual.ID,
		Mode:            store.AccountStrategyModeSignalOnly,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("bind manual strategy: %v", err)
	}

	// Create an open TradeGroup tied to the exit-enabled strategy.
	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &sInterval.ID,
		StrategyName:      sInterval.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-08-21",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.20,
		Status:            "open",
	})
	if err != nil {
		t.Fatalf("create trade group: %v", err)
	}

	var scanCount atomic.Int32
	var monitorCount atomic.Int32

	rt := NewRuntime(RuntimeConfig{
		Store: st,
		OnStrategyScan: func(ctx context.Context, strategyID int64) {
			if strategyID == sInterval.ID {
				scanCount.Add(1)
			}
		},
		OnMonitorTradeGroup: func(ctx context.Context, groupID int64) bool {
			if groupID == tg.ID {
				n := monitorCount.Add(1)
				// Self-terminate after 2nd check (simulating trade group closing).
				return n < 2
			}
			return false
		},
		StrategyTickInterval:    15 * time.Millisecond,
		PositionTickInterval:    15 * time.Millisecond,
		ReconcileInterval:       500 * time.Millisecond,
		DisableMarketHoursCheck: true,
	})

	rt.Start(context.Background())
	defer rt.Stop()

	stratWorkers, _ := rt.Stats()
	if stratWorkers != 1 {
		t.Fatalf("expected 1 active strategy worker (manual skipped), got %d", stratWorkers)
	}

	waitUntil(t, 2*time.Second, func() bool {
		return scanCount.Load() >= 1 && monitorCount.Load() >= 2
	}, "expected strategy scan and position monitor ticks")

	// Position worker should have self-terminated once OnMonitorTradeGroup returned false.
	waitUntil(t, 500*time.Millisecond, func() bool {
		_, posWorkers := rt.Stats()
		return posWorkers == 0
	}, "expected closed position worker to self-terminate")

	// Disabling the account-strategy binding should stop its worker on Reconcile().
	bindInterval.Enabled = false
	if _, err := st.UpsertAccountStrategy(bindInterval); err != nil {
		t.Fatalf("disable account strategy: %v", err)
	}
	rt.Reconcile()
	if stratWorkers, _ := rt.Stats(); stratWorkers != 0 {
		t.Fatalf("expected 0 strategy workers after disabling, got %d", stratWorkers)
	}
}

func TestRuntimeFixedTimesDedupeDelayAndNextDayRollover(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:     "Sandbox",
		Provider: "alpaca",
		Env:      "sandbox",
	})
	if err != nil {
		t.Fatalf("create broker account: %v", err)
	}

	// Empty fixed_times should be skipped (no worker).
	sEmpty, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Empty Fixed",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{}},
		},
	})
	if err != nil {
		t.Fatalf("create empty fixed strategy: %v", err)
	}
	_, _ = st.UpsertAccountStrategy(store.AccountStrategyRecord{BrokerAccountID: acc.ID, StrategyID: sEmpty.ID, Mode: store.AccountStrategyModeSignalOnly, Enabled: true})

	sFixed, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Fixed 10:00",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}},
		},
	})
	if err != nil {
		t.Fatalf("create fixed strategy: %v", err)
	}
	if _, err := st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID,
		StrategyID:      sFixed.ID,
		Mode:            store.AccountStrategyModeAuto,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("bind fixed strategy: %v", err)
	}

	loc := marketclock.NYLocation()
	// Start at 09:45 ET (not 10:00).
	clk := newFakeClock(time.Date(2026, 7, 7, 9, 45, 0, 0, loc))

	var scans atomic.Int32
	rt := NewRuntime(RuntimeConfig{
		Store: st,
		Clock: clk.Now,
		OnStrategyScan: func(ctx context.Context, strategyID int64) {
			if strategyID == sFixed.ID {
				scans.Add(1)
			}
		},
		StrategyTickInterval: 10 * time.Millisecond,
		PositionTickInterval: 50 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})

	rt.Start(context.Background())
	defer rt.Stop()

	if sw, _ := rt.Stats(); sw != 1 {
		t.Fatalf("expected 1 strategy worker (empty fixed_times skipped), got %d", sw)
	}

	// Should NOT fire at 09:45 ET.
	time.Sleep(40 * time.Millisecond)
	if got := scans.Load(); got != 0 {
		t.Fatalf("expected 0 scans at 09:45 ET, got %d", got)
	}

	// Advance to 10:00 ET -> fires ONCE even across multiple ticks.
	clk.Set(time.Date(2026, 7, 7, 10, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 1 }, "expected fixed_times scan at 10:00 ET")
	time.Sleep(40 * time.Millisecond)
	if got := scans.Load(); got != 1 {
		t.Fatalf("expected deduplicated 1 scan in same 10:00 slot, got %d", got)
	}

	// Advance to next trading day 10:00 ET -> prunes old slot and fires 2nd time.
	clk.Set(time.Date(2026, 7, 8, 10, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 2 }, "expected fixed_times scan on next day")
}

func TestRuntimeIntervalGatingAndClockAdvance(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:     "Live",
		Provider: "alpaca",
		Env:      "sandbox",
	})
	if err != nil {
		t.Fatalf("create broker account: %v", err)
	}

	// ScheduleIntervalMin=0 should fall back to default 15 minutes.
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Default Interval",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "interval", IntervalMin: 0},
		},
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}
	if _, err := st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID,
		StrategyID:      strat.ID,
		Mode:            store.AccountStrategyModeAuto,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("bind strategy: %v", err)
	}

	loc := marketclock.NYLocation()
	// Start outside regular market hours: 09:20 ET (< 09:30 open).
	clk := newFakeClock(time.Date(2026, 7, 7, 9, 20, 0, 0, loc))

	var scans atomic.Int32
	rt := NewRuntime(RuntimeConfig{
		Store: st,
		Clock: clk.Now,
		OnStrategyScan: func(ctx context.Context, strategyID int64) {
			if strategyID == strat.ID {
				scans.Add(1)
			}
		},
		StrategyTickInterval: 10 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})

	rt.Start(context.Background())
	defer rt.Stop()

	// Outside strategy window -> 0 scans.
	time.Sleep(40 * time.Millisecond)
	if got := scans.Load(); got != 0 {
		t.Fatalf("expected 0 scans outside strategy window, got %d", got)
	}

	// Enter window at 09:45 ET -> fires immediately (1st scan).
	clk.Set(time.Date(2026, 7, 7, 9, 45, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 1 }, "expected 1st scan upon entering window")

	// Advance 10 min (09:55 ET) -> still < 15m fallback interval -> stays 1.
	clk.Set(time.Date(2026, 7, 7, 9, 55, 0, 0, loc))
	time.Sleep(40 * time.Millisecond)
	if got := scans.Load(); got != 1 {
		t.Fatalf("expected still 1 scan before 15m interval elapsed, got %d", got)
	}

	// Advance to 10:00 ET (15m elapsed) -> fires 2nd scan.
	clk.Set(time.Date(2026, 7, 7, 10, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 2 }, "expected 2nd scan after 15m fallback interval")
}

func TestRuntimeReconcileSpecChangeAndTradeGroupFiltering(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:     "Paper",
		Provider: "alpaca",
		Env:      "sandbox",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}

	// Strategy with ExitEnabled=true but NO exit thresholds -> should NOT spawn position worker.
	stratNoThresholds, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "No Thresholds",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}

	stratExitTime, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "0DTE ExitTime",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "interval", IntervalMin: 30},
			Exits:    []engine.ExitRuleSpec{{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}},
		},
	})
	if err != nil {
		t.Fatalf("create exit-time strategy: %v", err)
	}
	if _, err := st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID,
		StrategyID:      stratExitTime.ID,
		Mode:            store.AccountStrategyModeAuto,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("bind exit-time strategy: %v", err)
	}

	// 1) TradeGroup without StrategyID -> skipped.
	if _, err := st.CreateTradeGroup(store.TradeGroupRecord{
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-08-21",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		Status:            "open",
	}); err != nil {
		t.Fatalf("create orphan trade group: %v", err)
	}
	// 2) TradeGroup tied to stratNoThresholds -> skipped.
	if _, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &stratNoThresholds.ID,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-08-21",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		Status:            "open",
	}); err != nil {
		t.Fatalf("create no-threshold trade group: %v", err)
	}
	// 3) TradeGroup with RemainingQuantity=0 -> skipped.
	if _, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &stratExitTime.ID,
		Symbol:            "SPY",
		Structure:         "bull_put_spread",
		Expiration:        "2026-07-07",
		OpenQuantity:      1,
		RemainingQuantity: 0,
		Status:            "open",
	}); err != nil {
		t.Fatalf("create zero-qty trade group: %v", err)
	}
	// 4) Valid open TradeGroup tied to stratExitTime -> MUST spawn worker.
	tgValid, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &stratExitTime.ID,
		BrokerAccountID:   &acc.ID,
		Symbol:            "SPY",
		Structure:         "bull_put_spread",
		Expiration:        "2026-07-07",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		Status:            "open",
	})
	if err != nil {
		t.Fatalf("create valid trade group: %v", err)
	}

	loc := marketclock.NYLocation()
	// Start on a Saturday (market closed) -> position worker spawns, but callback is NOT invoked.
	clk := newFakeClock(time.Date(2026, 7, 11, 11, 0, 0, 0, loc))

	var monitored atomic.Int32
	rt := NewRuntime(RuntimeConfig{
		Store: st,
		Clock: clk.Now,
		OnMonitorTradeGroup: func(ctx context.Context, groupID int64) bool {
			if groupID == tgValid.ID {
				monitored.Add(1)
			}
			return true
		},
		StrategyTickInterval: 10 * time.Millisecond,
		PositionTickInterval: 10 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})

	rt.Start(context.Background())
	defer rt.Stop()

	sw, pw := rt.Stats()
	if sw != 1 || pw != 1 {
		t.Fatalf("expected (1 strategy worker, 1 position worker), got (%d, %d)", sw, pw)
	}

	// Weekend: market closed -> position monitor should not fire.
	time.Sleep(40 * time.Millisecond)
	if got := monitored.Load(); got != 0 {
		t.Fatalf("expected 0 monitor calls on weekend, got %d", got)
	}

	// Move clock to regular market hours (Tuesday 11:00 ET) -> monitor fires.
	clk.Set(time.Date(2026, 7, 7, 11, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return monitored.Load() >= 1 }, "expected monitor call during regular market hours")

	// Change strategy schedule spec (interval 30 -> 5) and Reconcile -> worker restarts cleanly.
	stratExitTime.Spec.Schedule.IntervalMin = 5
	if _, err := st.UpdateStrategy(stratExitTime); err != nil {
		t.Fatalf("update strategy interval: %v", err)
	}
	rt.Reconcile()
	if sw, pw := rt.Stats(); sw != 1 || pw != 1 {
		t.Fatalf("after spec change expected (1, 1), got (%d, %d)", sw, pw)
	}

	// Clear exits on strategy and Reconcile -> position worker stops.
	stratExitTime.Spec.Exits = nil
	if _, err := st.UpdateStrategy(stratExitTime); err != nil {
		t.Fatalf("disable exit rules: %v", err)
	}
	rt.Reconcile()
	if sw, pw := rt.Stats(); sw != 1 || pw != 0 {
		t.Fatalf("after disabling ExitEnabled expected (1, 0), got (%d, %d)", sw, pw)
	}
}

func TestRuntime_NextPositionTick_AcceleratesNearClose(t *testing.T) {
	loc := marketclock.NYLocation()
	rt := NewRuntime(RuntimeConfig{
		PositionTickInterval:    time.Minute,
		EODPositionTickInterval: 10 * time.Second,
	})

	cases := []struct {
		name string
		now  time.Time
		want time.Duration
	}{
		{"midday regular session", time.Date(2026, 7, 7, 11, 0, 0, 0, loc), time.Minute},
		{"just before EOD window caps to boundary", time.Date(2026, 7, 7, 15, 44, 30, 0, loc), 30 * time.Second},
		{"within last 10m regular close", time.Date(2026, 7, 7, 15, 50, 0, 0, loc), 10 * time.Second},
		{"within last 2m regular close", time.Date(2026, 7, 7, 15, 58, 30, 0, loc), 10 * time.Second},
		{"within last 10m early close (day after Thanksgiving)", time.Date(2026, 11, 27, 12, 50, 0, 0, loc), 10 * time.Second},
		{"after market close", time.Date(2026, 7, 7, 16, 5, 0, 0, loc), time.Minute},
	}

	for _, tc := range cases {
		if got := rt.nextPositionTick(tc.now); got != tc.want {
			t.Errorf("%s (%s): nextPositionTick = %v, want %v", tc.name, tc.now.Format(time.RFC3339), got, tc.want)
		}
	}
}

func TestRuntime_TimeBeforeCloseCutoffAndPanicRecovery(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox"})
	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name:      "0DTE Cutoff",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "interval", IntervalMin: 5},
			Exits:    []engine.ExitRuleSpec{{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}},
		},
	})
	_, _ = st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID, StrategyID: strat.ID, Mode: store.AccountStrategyModeAuto, Enabled: true,
	})

	loc := marketclock.NYLocation()
	// Day after Thanksgiving 2026-11-27 has 13:00 ET early close -> 15m cutoff is 12:45 ET.
	// At 12:46 ET, entry must be skipped!
	clk := newFakeClock(time.Date(2026, 11, 27, 12, 46, 0, 0, loc))
	var scans atomic.Int32
	rt := NewRuntime(RuntimeConfig{
		Store: st,
		Clock: clk.Now,
		OnStrategyScan: func(_ context.Context, _ int64) {
			n := scans.Add(1)
			if n == 1 {
				panic("simulated scan panic")
			}
		},
		StrategyTickInterval: 10 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})
	rt.Start(context.Background())
	defer rt.Stop()

	time.Sleep(40 * time.Millisecond)
	if got := scans.Load(); got != 0 {
		t.Fatalf("expected 0 scans past 12:45 ET early-close cutoff, got %d", got)
	}

	// Move clock to 11:00 ET -> fires scan #1 which panics, recovered cleanly, then fires scan #2 at 11:06 ET.
	clk.Set(time.Date(2026, 11, 27, 11, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 1 }, "expected scan #1 at 11:00 ET")

	clk.Set(time.Date(2026, 11, 27, 11, 6, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return scans.Load() == 2 }, "expected scan #2 after recovered panic")
}

func TestRuntime_IntervalGridAlignment_RestartDedupe_And_ExitsSpecHotReload(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	loc := marketclock.NYLocation()
	clk := newFakeClock(time.Date(2026, 7, 7, 9, 36, 0, 0, loc))
	if sqlSt, ok := st.(*store.SQLiteStore); ok {
		sqlSt.SetClock(clk.Now)
	}

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox"})
	// Interval=15m anchored to 09:30 ET -> grid slots are 09:30, 09:45, 10:00, 10:15, ...
	// EntryWindow starts at "9:35" (unpadded H:MM!) -> 09:30 grid slot is outside EntryWindow,
	// so at 09:36 ET it MUST wait for the 09:45 ET grid slot (matching Replay 100%)!
	stratInterval, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Grid Interval 15m",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Schedule: engine.ScheduleSpec{
				Mode:        "interval",
				IntervalMin: 15,
				EntryWindow: &engine.TimeWindow{Start: "9:35", End: "15:45"},
			},
			Exits: []engine.ExitRuleSpec{
				{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 14.6}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("create interval strategy: %v", err)
	}
	_, _ = st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID, StrategyID: stratInterval.ID, Mode: store.AccountStrategyModeAuto, Enabled: true,
	})

	stratFixed, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Fixed 09:45",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:  []string{"SPY"},
			Schedule: engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"9:45"}},
		},
	})
	if err != nil {
		t.Fatalf("create fixed strategy: %v", err)
	}
	_, _ = st.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: acc.ID, StrategyID: stratFixed.ID, Mode: store.AccountStrategyModeAuto, Enabled: true,
	})

	var intervalScans, fixedScans atomic.Int32
	recordScan := func(_ context.Context, strategyID int64) {
		run, cErr := st.CreateScanRun("scheduled", &strategyID, "sandbox")
		if cErr == nil {
			_ = st.FinishScanRun(run.ID, "completed", 0, 0, "")
		}
		if strategyID == stratInterval.ID {
			intervalScans.Add(1)
		} else if strategyID == stratFixed.ID {
			fixedScans.Add(1)
		}
	}

	rt1 := NewRuntime(RuntimeConfig{
		Store:                st,
		Clock:                clk.Now,
		OnStrategyScan:       recordScan,
		StrategyTickInterval: 10 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})
	rt1.Start(context.Background())

	// 1) At 09:36 ET, 09:30 slot < 09:35 EntryWindow.Start -> 0 scans!
	time.Sleep(40 * time.Millisecond)
	if intervalScans.Load() != 0 || fixedScans.Load() != 0 {
		rt1.Stop()
		t.Fatalf("at 09:36 ET expected (0, 0) scans, got (%d, %d)", intervalScans.Load(), fixedScans.Load())
	}

	// 2) Advance to 09:45:10 ET -> both interval (09:45 grid slot) and fixed ("9:45" -> "09:45") fire ONCE!
	clk.Set(time.Date(2026, 7, 7, 9, 45, 10, 0, loc))
	waitUntil(t, time.Second, func() bool {
		return intervalScans.Load() == 1 && fixedScans.Load() == 1
	}, "expected both interval and fixed_times to fire at 09:45 ET")

	// 3) Simulate mid-day process restart at 09:45:40 ET (for fixed_times) and 09:52:00 ET (mid-slot for interval):
	//    Seeded from Store.ListScanRuns, NEITHER strategy may double-fire!
	rt1.Stop()

	clk.Set(time.Date(2026, 7, 7, 9, 45, 40, 0, loc))
	rt2 := NewRuntime(RuntimeConfig{
		Store:                st,
		Clock:                clk.Now,
		OnStrategyScan:       recordScan,
		StrategyTickInterval: 10 * time.Millisecond,
		ReconcileInterval:    500 * time.Millisecond,
	})
	rt2.Start(context.Background())
	defer rt2.Stop()

	time.Sleep(45 * time.Millisecond)
	if intervalScans.Load() != 1 || fixedScans.Load() != 1 {
		t.Fatalf("after restart at 09:45:40 ET expected no duplicate scans (1, 1), got (%d, %d)", intervalScans.Load(), fixedScans.Load())
	}

	clk.Set(time.Date(2026, 7, 7, 9, 52, 0, 0, loc))
	time.Sleep(40 * time.Millisecond)
	if intervalScans.Load() != 1 {
		t.Fatalf("at 09:52 ET expected interval scan still 1, got %d", intervalScans.Load())
	}

	// 4) Next interval scan fires on the exact 10:00:00 ET grid (NOT 09:45:10 + 15m = 10:00:10)!
	clk.Set(time.Date(2026, 7, 7, 10, 0, 0, 0, loc))
	waitUntil(t, time.Second, func() bool { return intervalScans.Load() == 2 }, "expected grid-aligned interval scan at 10:00:00 ET")

	// 5) Exits Value=14.6 rounds to 15m -> 15:45 ET cutoff blocks the 15:45 slot;
	//    updating Exits to Value=30 changes strategySpecHash and hot-reloads the worker to block 15:30 ET too!
	clk.Set(time.Date(2026, 7, 7, 15, 45, 0, 0, loc))
	time.Sleep(40 * time.Millisecond)
	if intervalScans.Load() != 2 {
		t.Fatalf("expected 14.6m->15m rounded cutoff to block 15:45 ET scan, got %d", intervalScans.Load())
	}

	stratInterval.Spec.Exits = []engine.ExitRuleSpec{
		{Name: "EOD30", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 30}, OrderType: "market"},
	}
	if _, err := st.UpdateStrategy(stratInterval); err != nil {
		t.Fatalf("update strategy exits: %v", err)
	}
	rt2.Reconcile()

	clk.Set(time.Date(2026, 7, 7, 15, 30, 0, 0, loc))
	time.Sleep(45 * time.Millisecond)
	if intervalScans.Load() != 2 {
		t.Fatalf("expected hot-reloaded 30m EOD exit cutoff to block 15:30 ET scan, got %d", intervalScans.Load())
	}
}
