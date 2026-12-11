package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/store"
)

func TestRuntimeSpawnsPerStrategyAndPerTradeGroupWorkers(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Create 1 interval strategy (with exit rules) and 1 manual strategy.
	sInterval, err := st.CreateStrategy(store.StrategyRecord{
		Name:                 "Interval CSP",
		Structure:            "csp",
		Symbols:              []string{"SPY"},
		Enabled:              true,
		ScheduleMode:         "interval",
		ScheduleIntervalMin:  5,
		MarketOpenOffsetMin:  15,
		MarketCloseOffsetMin: 15,
		ExitEnabled:          true,
		TakeProfitPct:        0.5,
	})
	if err != nil {
		t.Fatalf("create interval strategy: %v", err)
	}
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name:         "Manual CC",
		Structure:    "cc",
		Symbols:      []string{"AAPL"},
		Enabled:      true,
		ScheduleMode: "manual",
	}); err != nil {
		t.Fatalf("create manual strategy: %v", err)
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

	// Wait for strategy scan and position group monitor ticks.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if scanCount.Load() >= 1 && monitorCount.Load() >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if scanCount.Load() < 1 {
		t.Fatalf("expected strategy worker to trigger scan at least once")
	}
	if monitorCount.Load() < 2 {
		t.Fatalf("expected position worker to monitor at least twice, got %d", monitorCount.Load())
	}

	// Position worker should have self-terminated once OnMonitorTradeGroup returned false.
	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		_, posWorkers := rt.Stats()
		if posWorkers == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, posWorkers := rt.Stats(); posWorkers != 0 {
		t.Fatalf("expected closed position worker to self-terminate, still %d", posWorkers)
	}

	// Disabling the strategy should stop its worker on Reconcile().
	sInterval.Enabled = false
	if _, err := st.UpdateStrategy(sInterval); err != nil {
		t.Fatalf("disable strategy: %v", err)
	}
	rt.Reconcile()
	if stratWorkers, _ := rt.Stats(); stratWorkers != 0 {
		t.Fatalf("expected 0 strategy workers after disabling, got %d", stratWorkers)
	}
}
