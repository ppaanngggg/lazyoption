package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	databentosrc "lazyoption/internal/marketdata/sources/databento"
	"lazyoption/internal/replay"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func defaultTestServiceOptions(dataDir string) Options {
	return Options{
		DataDir: dataDir,
		CacheStoreFactory: func(dir string) (marketdata.CacheStore, error) {
			return parquet.Open(dir)
		},
		HistoricalSourceFactory: func(cfg marketdata.SourceConfig) (marketdata.HistoricalSource, error) {
			switch cfg.Provider {
			case "", "databento":
				return databentosrc.New(databentosrc.Config{
					APIKey:  cfg.APIKey,
					BaseURL: cfg.BaseURL,
				}), nil
			default:
				return nil, invalidInput(fmt.Sprintf("unsupported historical market data source %q", cfg.Provider))
			}
		},
	}
}

func setupTestAppService(t *testing.T) (*Service, store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := New(st, cfg, defaultTestServiceOptions(dir))
	return svc, st, dir
}

func seedMinimalLake(t *testing.T, dataDir string) {
	t.Helper()
	cache, err := parquet.Open(filepath.Join(dataDir, "market"))
	if err != nil {
		t.Fatal(err)
	}
	loc := nyLocation()
	ts := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-04", []marketdata.UnderlyingBar{
		{TsNs: ts.UnixNano(), Open: 510, High: 510, Low: 510, Close: 510, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateExperiment_ValidationErrors(t *testing.T) {
	svc, st, dir := setupTestAppService(t)

	// 1. Invalid from_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "bad", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad from_date, got %v", err)
	}
	// 2. Invalid to_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad to_date, got %v", err)
	}
	// 3. to_date < from_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-05", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for to_date < from_date, got %v", err)
	}
	// 4. No enabled or selected strategies
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput with no strategies, got %v", err)
	}

	// Create an enabled strategy; omitting both strategy_ids and strategies_snapshot must still fail.
	cspSpec, err := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols:  []string{"SPY"},
		MinDTE:   1,
		MaxDTE:   21,
		MinDelta: 0.1,
		MaxDelta: 0.4,
	})
	if err != nil {
		t.Fatal(err)
	}
	stratRec, err := st.CreateStrategy(store.StrategyRecord{
		Name: "SPY CSP", Structure: "csp", Spec: cspSpec,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when no strategies explicitly provided, got %v", err)
	}

	// 5. Missing market data lake without auto_download + api_key
	if _, err := svc.CreateExperiment(CreateExperimentInput{
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-05",
		StrategyIDs: []int64{stratRec.ID},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput with missing market lake, got %v", err)
	}

	// 6. Invalid inline strategy in strategies_snapshot
	if _, err := svc.CreateExperiment(CreateExperimentInput{
		FromDate: "2026-05-04",
		ToDate:   "2026-05-05",
		StrategiesSnapshot: []store.StrategyRecord{
			{Name: "", Structure: "csp", Spec: cspSpec},
		},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid strategies_snapshot entry, got %v", err)
	}

	// 7. Seed lake, verify omitted Commission defaults to 0.65, and explicit 0 stays 0.
	seedMinimalLake(t, dir)
	created, err := svc.CreateExperiment(CreateExperimentInput{
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-04",
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	if created.InitialCash != 100000 || created.Commission != 0.65 {
		t.Fatalf("expected normalized defaults, got %+v", created)
	}

	deadline := time.Now().Add(5 * time.Second)
	var detail ExperimentDetail
	for time.Now().Before(deadline) {
		detail, err = svc.GetExperiment(created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Status == "failed" || detail.Status == "completed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if detail.Status != "completed" {
		t.Fatalf("expected completed experiment, got status=%q err=%q", detail.Status, detail.ErrorMsg)
	}

	zero := 0.0
	zeroExp, err := svc.CreateExperiment(CreateExperimentInput{
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-04",
		Commission:  &zero,
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment(zero fees): %v", err)
	}
	if zeroExp.Commission != 0 {
		t.Fatalf("expected explicit 0 commission preserved, got comm=%v", zeroExp.Commission)
	}
	for time.Now().Before(time.Now().Add(5 * time.Second)) {
		d, _ := svc.GetExperiment(zeroExp.ID)
		if d.Status == "completed" || d.Status == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = svc.DeleteExperiment(zeroExp.ID)

	// ListExperiments returns the created experiment.
	list, err := svc.ListExperiments(0)
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListExperiments: list=%+v err=%v", list, err)
	}
}

func TestExperimentGettersAndDelete_InvalidAndNotFound(t *testing.T) {
	svc, _, _ := setupTestAppService(t)

	if _, err := svc.GetExperiment(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for GetExperiment(0), got %v", err)
	}
	if _, err := svc.GetExperiment(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for GetExperiment(999), got %v", err)
	}
	if _, err := svc.ListExperimentOrders(0, ExperimentOrdersQuery{Limit: 10}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentOrders(0), got %v", err)
	}
	if _, err := svc.ListExperimentOrders(999, ExperimentOrdersQuery{Limit: 10}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentOrders(999), got %v", err)
	}
	if _, err := svc.ListExperimentSignals(0, ExperimentSignalsQuery{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentSignals(0), got %v", err)
	}
	if _, err := svc.ListExperimentSignals(999, ExperimentSignalsQuery{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentSignals(999), got %v", err)
	}
	if _, err := svc.ListExperimentLedger(0, ExperimentLedgerQuery{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentLedger(0), got %v", err)
	}
	if _, err := svc.ListExperimentLedger(999, ExperimentLedgerQuery{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentLedger(999), got %v", err)
	}
	if err := svc.DeleteExperiment(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for DeleteExperiment(0), got %v", err)
	}
	if err := svc.DeleteExperiment(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for DeleteExperiment(999), got %v", err)
	}
}

func TestMarketDataService_StatusDownloadAndClear(t *testing.T) {
	svc, _, _ := setupTestAppService(t)
	ctx := context.Background()

	// Validation errors
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty symbols, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "bad", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad from_date, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad to_date, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "2026-05-04", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for missing api key, got %v", err)
	}

	// Mock Databento HTTP endpoint
	loc := nyLocation()
	ts := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	tsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		schema := r.FormValue("schema")
		w.WriteHeader(http.StatusOK)
		switch schema {
		case "ohlcv-1m":
			_, _ = w.Write([]byte(`{"hd":{"ts_event":"` + fmt.Sprintf("%d", ts.UnixNano()) + `"},"symbol":"SPY","open":510,"high":511,"low":509,"close":510.5,"volume":100}` + "\n"))
		case "definition":
			_, _ = w.Write([]byte(`{"raw_symbol":"SPY   260515P00500000"}` + "\n"))
		case "cbbo-1m":
			_, _ = w.Write([]byte(`{"hd":{"ts_event":"` + fmt.Sprintf("%d", ts.UnixNano()) + `"},"symbol":"SPY   260515P00500000","levels":[{"bid_px":2.4,"ask_px":2.6}],"price":2.5,"size":10}` + "\n"))
		}
	}))
	defer tsSrv.Close()
	svc.databentoBaseURL = tsSrv.URL

	res, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{
		APIKey:   "db-test-key",
		Symbols:  []string{"SPY"},
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
	})
	if err != nil {
		t.Fatalf("DownloadMarketData: %v", err)
	}
	if !res.Status.Exists || res.Status.MinDate != "2026-05-04" || res.Summary.DownloadedFiles != 1 {
		t.Fatalf("unexpected download result: %+v", res)
	}

	status, err := svc.GetMarketDataStatus()
	if err != nil || !status.Exists {
		t.Fatalf("GetMarketDataStatus: status=%+v err=%v", status, err)
	}

	if err := svc.ClearMarketData(); err != nil {
		t.Fatalf("ClearMarketData: %v", err)
	}
	statusAfter, err := svc.GetMarketDataStatus()
	if err != nil || statusAfter.Exists {
		t.Fatalf("expected empty lake after ClearMarketData, got %+v err=%v", statusAfter, err)
	}
}

func TestCreateExperiment_BacktestOnlyStrategiesSnapshot(t *testing.T) {
	svc, st, dir := setupTestAppService(t)
	seedMinimalLake(t, dir)

	specA, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.1, MaxDelta: 0.4})
	specA.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	specB, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.2, MaxDelta: 0.35})
	specB.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"14:30"}}

	// Zero persisted strategies in DB.
	created, err := svc.CreateExperiment(CreateExperimentInput{
		Name:     "Ad-hoc Snapshot Replay",
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
		StrategiesSnapshot: []store.StrategyRecord{
			{
				Name:      "Backtest CSP A",
				Structure: "csp",
				Spec:      specA,
			},
			{
				Name:      "Backtest CSP B",
				Structure: "csp",
				Spec:      specB,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment with strategies_snapshot: %v", err)
	}
	if len(created.StrategiesSnapshot) != 2 {
		t.Fatalf("expected 2 strategies in snapshot, got %d", len(created.StrategiesSnapshot))
	}
	if created.StrategiesSnapshot[0].ID != 1 || created.StrategiesSnapshot[1].ID != 2 {
		t.Fatalf("expected sequential positive experiment-local IDs 1 and 2, got %d and %d",
			created.StrategiesSnapshot[0].ID, created.StrategiesSnapshot[1].ID)
	}
	if len(created.StrategyIDs) != 2 || created.StrategyIDs[0] != 1 || created.StrategyIDs[1] != 2 {
		t.Fatalf("expected StrategyIDs=[1, 2], got %v", created.StrategyIDs)
	}

	// Non-positive strategy_id filters on experiment queries must be rejected.
	negID := int64(-1)
	zeroID := int64(0)
	if _, err := svc.ListExperimentOrders(created.ID, ExperimentOrdersQuery{StrategyID: &negID}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ListExperimentOrders(strategy_id=-1) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListExperimentSignals(created.ID, ExperimentSignalsQuery{StrategyID: &zeroID}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ListExperimentSignals(strategy_id=0) err=%v, want ErrInvalidInput", err)
	}
	if _, err := svc.GetExperimentTimeline(created.ID, ExperimentTimelineQuery{StrategyID: &negID}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("GetExperimentTimeline(strategy_id=-1) err=%v, want ErrInvalidInput", err)
	}

	// Global strategies table must remain completely untouched.
	globalStrats, err := st.ListStrategies()
	if err != nil {
		t.Fatalf("ListStrategies: %v", err)
	}
	if len(globalStrats) != 0 {
		t.Fatalf("expected 0 global strategies, got %d", len(globalStrats))
	}

	// Wait for experiment to complete cleanly.
	deadline := time.Now().Add(5 * time.Second)
	var detail ExperimentDetail
	for time.Now().Before(deadline) {
		detail, err = svc.GetExperiment(created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Status == "completed" || detail.Status == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if detail.Status != "completed" {
		t.Fatalf("expected completed backtest-only experiment, got status=%q err=%q", detail.Status, detail.ErrorMsg)
	}
	if detail.ScanRuns != 2 {
		t.Fatalf("expected 2 scan runs (10:00 + 14:30), got %d", detail.ScanRuns)
	}
}

type blockingCacheStore struct {
	marketdata.CacheStore
	entered  chan struct{}
	release  chan struct{}
	active   atomic.Int32
	maxSeen  atomic.Int32
	totalRan atomic.Int32
}

func (b *blockingCacheStore) ReadUnderlyingBars(symbol, date string) ([]marketdata.UnderlyingBar, error) {
	cur := b.active.Add(1)
	for {
		prev := b.maxSeen.Load()
		if cur <= prev || b.maxSeen.CompareAndSwap(prev, cur) {
			break
		}
	}
	b.totalRan.Add(1)
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-b.release
	defer b.active.Add(-1)
	return b.CacheStore.ReadUnderlyingBars(symbol, date)
}

func TestCreateExperiment_ConcurrencyLimitAndQueue(t *testing.T) {
	svc, _, dir := setupTestAppService(t)
	seedMinimalLake(t, dir)

	if got := svc.MaxConcurrentExperiments(); got != 8 {
		t.Fatalf("expected default max concurrent experiments = 8, got %d", got)
	}

	// Wrap the real parquet store with a gate so we can deterministically observe
	// queued vs running status and verify active concurrency never exceeds 8.
	realCache, err := svc.openCacheStore()
	if err != nil {
		t.Fatalf("openCacheStore: %v", err)
	}
	gate := &blockingCacheStore{
		CacheStore: realCache,
		entered:    make(chan struct{}, 16),
		release:    make(chan struct{}),
	}
	svc.cacheStore = gate

	queuedSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.1, MaxDelta: 0.4})
	queuedSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	makeReq := func(name string) CreateExperimentInput {
		return CreateExperimentInput{
			Name:     name,
			FromDate: "2026-05-04",
			ToDate:   "2026-05-04",
			StrategiesSnapshot: []store.StrategyRecord{
				{
					Name:      "Queued Test CSP",
					Structure: "csp",
					Spec:      queuedSpec,
				},
			},
		}
	}

	// Launch 10 experiments: first 8 must start running immediately, last 2 must be queued.
	created := make([]ExperimentDetail, 10)
	for i := range created {
		exp, err := svc.CreateExperiment(makeReq(fmt.Sprintf("Exp %d", i+1)))
		if err != nil {
			t.Fatalf("CreateExperiment(%d): %v", i+1, err)
		}
		created[i] = exp
	}

	for i := 0; i < 8; i++ {
		if created[i].Status != "running" {
			t.Fatalf("expected experiment %d status=running, got %q", i+1, created[i].Status)
		}
	}
	for i := 8; i < 10; i++ {
		if created[i].Status != "queued" {
			t.Fatalf("expected experiment %d status=queued, got %q", i+1, created[i].Status)
		}
	}

	// Wait until all 8 running experiments reach the barrier.
	for i := 0; i < 8; i++ {
		select {
		case <-gate.entered:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for running experiment %d to enter gate", i+1)
		}
	}
	if got := gate.maxSeen.Load(); got != 8 {
		t.Fatalf("expected max active = 8 while gated, got %d", got)
	}

	// Delete the 10th (queued) experiment before releasing; it must never execute.
	if err := svc.DeleteExperiment(created[9].ID); err != nil {
		t.Fatalf("DeleteExperiment(queued): %v", err)
	}

	// Release all running + remaining queued experiments.
	close(gate.release)

	// Experiments 0..8 should all complete cleanly.
	for i := 0; i < 9; i++ {
		deadline := time.Now().Add(5 * time.Second)
		var detail ExperimentDetail
		for time.Now().Before(deadline) {
			detail, err = svc.GetExperiment(created[i].ID)
			if err != nil {
				t.Fatalf("GetExperiment(%d): %v", created[i].ID, err)
			}
			if detail.Status == "completed" || detail.Status == "failed" {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if detail.Status != "completed" {
			t.Fatalf("experiment %d expected completed, got status=%q err=%q", i+1, detail.Status, detail.ErrorMsg)
		}
	}

	if maxSeen := gate.maxSeen.Load(); maxSeen > 8 {
		t.Fatalf("concurrency limit exceeded: maxSeen=%d > 8", maxSeen)
	}
	if total := gate.totalRan.Load(); total != 9 {
		t.Fatalf("expected exactly 9 experiments to execute (deleted queued one skipped), got %d", total)
	}
}

func TestService_RecoverInterruptedExperimentsOnStartupAndStop(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	// Seed leftover running, queued, and completed experiments from a prior crashed process.
	runningExp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:     "Zombie Running",
		Status:   "running",
		FromDate: "2025-01-01",
		ToDate:   "2025-12-31",
	})
	if err != nil {
		t.Fatalf("CreateExperiment running: %v", err)
	}
	queuedExp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:     "Zombie Queued",
		Status:   "queued",
		FromDate: "2025-01-01",
		ToDate:   "2025-12-31",
	})
	if err != nil {
		t.Fatalf("CreateExperiment queued: %v", err)
	}
	doneExp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:     "Completed",
		Status:   "completed",
		FromDate: "2025-01-01",
		ToDate:   "2025-12-31",
	})
	if err != nil {
		t.Fatalf("CreateExperiment completed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartSupervisor(ctx)
	defer svc.StopSupervisor()

	for _, id := range []int64{runningExp.ID, queuedExp.ID} {
		got, err := svc.GetExperiment(id)
		if err != nil {
			t.Fatalf("GetExperiment(%d): %v", id, err)
		}
		if got.Status != "failed" || got.FinishedAt == nil || got.ErrorMsg == "" {
			t.Fatalf("expected interrupted experiment %d to be marked failed, got status=%q err=%q finished=%v",
				id, got.Status, got.ErrorMsg, got.FinishedAt)
		}
	}
	gotDone, err := svc.GetExperiment(doneExp.ID)
	if err != nil || gotDone.Status != "completed" {
		t.Fatalf("expected completed experiment untouched, got %+v (err=%v)", gotDone, err)
	}
}

func TestCreateExperiment_SlippageValidationAndPersistence(t *testing.T) {
	svc, _, dir := setupTestAppService(t)
	seedMinimalLake(t, dir)

	slipSpec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0, MinDelta: 0.1, MaxDelta: 0.4})
	slipSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	baseSnap := []store.StrategyRecord{
		{
			Name:      "Slippage Test CSP",
			Structure: "csp",
			Spec:      slipSpec,
		},
	}

	for _, bad := range []float64{-0.1, 1.5} {
		v := bad
		if _, err := svc.CreateExperiment(CreateExperimentInput{
			Name:               "Bad Slippage",
			FromDate:           "2026-05-04",
			ToDate:             "2026-05-04",
			Slippage:           &v,
			StrategiesSnapshot: baseSnap,
		}); err == nil {
			t.Fatalf("expected error for invalid slippage=%v", bad)
		}
	}

	valid := 0.5
	created, err := svc.CreateExperiment(CreateExperimentInput{
		Name:               "Half-Spread Slippage",
		FromDate:           "2026-05-04",
		ToDate:             "2026-05-04",
		Slippage:           &valid,
		StrategiesSnapshot: baseSnap,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(slippage=0.5): %v", err)
	}
	if created.Slippage != 0.5 {
		t.Fatalf("expected created.Slippage=0.5, got %v", created.Slippage)
	}

	got, err := svc.GetExperiment(created.ID)
	if err != nil || got.Slippage != 0.5 {
		t.Fatalf("expected persisted Slippage=0.5, got %+v (err=%v)", got, err)
	}
}

func TestService_ExperimentProgressHydration(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	runningExp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:        "Running Progress Test",
		Status:      "running",
		FromDate:    "2026-01-02",
		ToDate:      "2026-03-31",
		InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(running): %v", err)
	}
	doneExp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:        "Completed Progress Test",
		Status:      "completed",
		FromDate:    "2026-01-02",
		ToDate:      "2026-01-02",
		InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(completed): %v", err)
	}

	svc.setExperimentProgress(runningExp.ID, replay.Progress{
		CompletedDays: 298,
		TotalDays:     479,
		CurrentDate:   "2026-03-18",
		ProgressPct:   62.2,
	})

	detail, err := svc.GetExperiment(runningExp.ID)
	if err != nil {
		t.Fatalf("GetExperiment(running): %v", err)
	}
	if detail.ProgressPct != 62.2 || detail.CompletedDays != 298 || detail.TotalDays != 479 || detail.CurrentDate != "2026-03-18" {
		t.Fatalf("unexpected running detail progress: %+v", detail)
	}

	list, err := svc.ListExperiments(20)
	if err != nil {
		t.Fatalf("ListExperiments: %v", err)
	}
	foundRunning, foundDone := false, false
	for _, item := range list {
		if item.ID == runningExp.ID {
			foundRunning = true
			if item.ProgressPct != 62.2 || item.CompletedDays != 298 || item.TotalDays != 479 || item.CurrentDate != "2026-03-18" {
				t.Fatalf("unexpected running list progress: %+v", item)
			}
		}
		if item.ID == doneExp.ID {
			foundDone = true
			if item.ProgressPct != 100 {
				t.Fatalf("expected completed experiment ProgressPct=100, got %v", item.ProgressPct)
			}
		}
	}
	if !foundRunning || !foundDone {
		t.Fatalf("missing experiments in list: running=%v done=%v", foundRunning, foundDone)
	}

	svc.clearExperimentProgress(runningExp.ID)
	cleared, err := svc.GetExperiment(runningExp.ID)
	if err != nil {
		t.Fatalf("GetExperiment(cleared): %v", err)
	}
	if cleared.ProgressPct != 0 || cleared.CompletedDays != 0 || cleared.TotalDays != 0 || cleared.CurrentDate != "" {
		t.Fatalf("expected cleared progress to be zeroed, got %+v", cleared)
	}
}

func TestCreateExperiment_ZeroSQLiteWritesDuringRunAndIsolatedFromLiveAccounts(t *testing.T) {
	svc, st, dir := setupTestAppService(t)
	seedMinimalLake(t, dir)

	// Seed a live broker account + live settings while replays run concurrently.
	_, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Live Alpaca Paper",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PA-LIVE",
		Token:     "secret",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	if err := st.SetSetting(store.KeyRiskFreeRateMode, "auto"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	realCache, err := svc.openCacheStore()
	if err != nil {
		t.Fatalf("openCacheStore: %v", err)
	}
	gate := &blockingCacheStore{
		CacheStore: realCache,
		entered:    make(chan struct{}, 8),
		release:    make(chan struct{}),
	}
	svc.cacheStore = gate

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 1, MaxDTE: 30, MinDelta: 0.1, MaxDelta: 0.4})
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	spec.Entry.OrderType = "market"

	// Strategy snapshot is purely static and replay must run purely in-memory without touching live broker_accounts.
	created, err := svc.CreateExperiment(CreateExperimentInput{
		Name:     "Pure In-Memory Replay",
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
		StrategiesSnapshot: []store.StrategyRecord{
			{
				Name:      "Replay CSP",
				Structure: "csp",
				Spec:      spec,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	// Wait until experiment is actively inside the simulation loop.
	select {
	case <-gate.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for experiment to enter simulation")
	}

	// Mid-run: ZERO rows should have been written to SQLite for this experiment yet!
	if orders, _, err := st.QueryExperimentOrders(created.ID, store.TradeOrderFilter{Limit: 10}); err != nil || len(orders) != 0 {
		t.Fatalf("expected 0 SQLite orders mid-run, got %d (err=%v)", len(orders), err)
	}
	if groups, err := st.ListExperimentTradeGroups(created.ID, store.TradeGroupFilter{Limit: 10}); err != nil || len(groups) != 0 {
		t.Fatalf("expected 0 SQLite trade_groups mid-run, got %d (err=%v)", len(groups), err)
	}

	// Release and wait for completion -> atomic PersistExperimentRun writes all artifacts at once.
	close(gate.release)
	deadline := time.Now().Add(5 * time.Second)
	var detail ExperimentDetail
	for time.Now().Before(deadline) {
		detail, err = svc.GetExperiment(created.ID)
		if err != nil {
			t.Fatalf("GetExperiment: %v", err)
		}
		if detail.Status == "completed" || detail.Status == "failed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if detail.Status != "completed" {
		t.Fatalf("expected completed experiment, got status=%q err=%q", detail.Status, detail.ErrorMsg)
	}
	// Persisted orders must have broker_account_id == nil (never bound to liveAcc.ID).
	postOrders, _, err := st.QueryExperimentOrders(created.ID, store.TradeOrderFilter{Limit: 10})
	if err != nil {
		t.Fatalf("QueryExperimentOrders post-run: %v", err)
	}
	for _, o := range postOrders {
		if o.BrokerAccountID != nil {
			t.Fatalf("replay order leaked live broker_account_id=%d", *o.BrokerAccountID)
		}
	}
}

func TestExperimentSummary_MonthlyBreakdownUsesClosedAtNotExpiration(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:          "Monthly Grouping Regression",
		Status:        "completed",
		FromDate:      "2026-11-01",
		ToDate:        "2026-11-30",
		InitialCash:   100000,
		InitialEquity: 100000,
		FinalEquity:   100094.6,
		RealizedPL:    94.6,
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	stratID := int64(-1)
	closedAt := "2026-11-30T14:30:00Z"
	if err := st.PersistExperimentRun(expRec.ID, store.ExperimentRunData{
		Experiment: expRec,
		TradeGroups: []store.TradeGroupRecord{
			{
				ID:           1,
				StrategyID:   &stratID,
				StrategyName: "Weekly BPS",
				Symbol:       "SPY",
				Structure:    "bull_put_spread",
				Expiration:   "2026-12-02",
				EntryCredit:  1.75,
				RealizedPL:   94.6,
				Status:       "closed",
				CloseReason:  "auto_tp",
				OpenedAt:     "2026-11-27T15:30:00Z",
				ClosedAt:     &closedAt,
			},
		},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	tl, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if len(tl.Summary.MonthlyBreakdown) != 1 {
		t.Fatalf("expected 1 month in breakdown, got %+v", tl.Summary.MonthlyBreakdown)
	}
	if tl.Summary.MonthlyBreakdown[0].Month != "2026-11" {
		t.Fatalf("expected closed trade with Dec expiration to bucket under 2026-11, got %q", tl.Summary.MonthlyBreakdown[0].Month)
	}
}

func TestGetExperimentSignalPayoff_StrictIsolation(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:        "Payoff Isolation",
		Status:      "completed",
		FromDate:    "2026-11-01",
		ToDate:      "2026-11-02",
		InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	stratID := int64(-1)
	if err := st.PersistExperimentRun(expRec.ID, store.ExperimentRunData{
		Experiment: expRec,
		ScanRuns: []store.ScanRunRecord{
			{ID: 1, TriggerType: "replay", StrategyID: &stratID, Mode: "replay", Status: "completed", SignalCount: 1},
		},
		Signals: []store.SignalRecord{
			{
				ID:              1,
				StrategyID:      &stratID,
				RunID:           1,
				Symbol:          "SPY",
				Structure:       "csp",
				UnderlyingPrice: 500,
				Strike:          490,
				Expiration:      "2026-11-20",
				DTE:             19,
				NetCredit:       2.50,
				MaxProfit:       250,
				MaxLoss:         48750,
				Breakevens:      []float64{487.5},
				Legs: []store.SignalLegRecord{
					{LegIndex: 0, Action: "sell", OptionType: "put", Strike: 490, Expiration: "2026-11-20", ContractSymbol: "SPY261120P00490000", Quantity: 1, Mid: 2.50},
				},
				SufficientBP: true,
			},
		},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	sigs, _, err := st.QueryExperimentSignals(expRec.ID, store.SignalFilter{})
	if err != nil || len(sigs) != 1 {
		t.Fatalf("QueryExperimentSignals = (%d, %v)", len(sigs), err)
	}
	expSigID := sigs[0].ID

	payoff, err := svc.GetExperimentSignalPayoff(expRec.ID, expSigID)
	if err != nil {
		t.Fatalf("GetExperimentSignalPayoff: %v", err)
	}
	if payoff.SignalID != expSigID || payoff.Symbol != "SPY" || len(payoff.Series) < 20 {
		t.Fatalf("unexpected experiment signal payoff: %+v", payoff)
	}

	// Live GetSignalPayoff must NOT see experiment signals.
	if _, err := svc.GetSignalPayoff(expSigID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound from live GetSignalPayoff, got %v", err)
	}
	// Cross-experiment lookup must return ErrNotFound.
	if _, err := svc.GetExperimentSignalPayoff(expRec.ID+999, expSigID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for wrong experiment ID, got %v", err)
	}
}

func TestGetExperimentDetailOptions(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	cspSpec, err := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"SPY"}})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:        "Detail Options Test",
		Status:      "completed",
		FromDate:    "2026-11-01",
		ToDate:      "2026-11-02",
		InitialCash: 100000,
		StrategiesSnapshot: []store.StrategyRecord{
			{ID: 1, Name: "Snap", Spec: cspSpec},
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	if err := st.PersistExperimentRun(expRec.ID, store.ExperimentRunData{
		Experiment: expRec,
		EquityPoints: []store.EquityPointRecord{
			{ExperimentID: expRec.ID, Timestamp: "2026-11-01T21:00:00Z", TotalEquity: 100000},
			{ExperimentID: expRec.ID, Timestamp: "2026-11-02T21:00:00Z", TotalEquity: 100250},
		},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	// Default options omit equity curve, strategy snapshots, and trade summary, while preserving equity_curve_points.
	compact, err := svc.GetExperimentDetail(expRec.ID, ExperimentDetailOptions{})
	if err != nil {
		t.Fatalf("GetExperimentDetail(compact): %v", err)
	}
	if compact.EquityCurvePoints != 2 {
		t.Fatalf("expected EquityCurvePoints=2, got %d", compact.EquityCurvePoints)
	}
	if len(compact.EquityCurve) != 0 {
		t.Fatalf("expected omitted equity curve, got %d points", len(compact.EquityCurve))
	}
	if len(compact.StrategiesSnapshot) != 0 {
		t.Fatalf("expected omitted strategies snapshot, got %d", len(compact.StrategiesSnapshot))
	}
	if compact.TradeSummary != nil {
		t.Fatalf("expected nil TradeSummary when IncludeSummary=false")
	}

	// Requesting all optional payloads populates them.
	full, err := svc.GetExperimentDetail(expRec.ID, ExperimentDetailOptions{
		IncludeEquityCurve:        true,
		IncludeStrategiesSnapshot: true,
		IncludeSummary:            true,
	})
	if err != nil {
		t.Fatalf("GetExperimentDetail(full): %v", err)
	}
	if len(full.EquityCurve) != 2 || len(full.StrategiesSnapshot) != 1 || full.TradeSummary == nil {
		t.Fatalf("expected full payloads, got curve=%d snaps=%d summary=%v",
			len(full.EquityCurve), len(full.StrategiesSnapshot), full.TradeSummary != nil)
	}
}

func TestWaitForExperiment_EventDriven(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	// 1. Already completed returns immediately.
	doneRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Already Done", Status: "completed", FromDate: "2026-11-01", ToDate: "2026-11-02", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	got, err := svc.WaitForExperiment(context.Background(), doneRec.ID, 5*time.Second)
	if err != nil || got.Status != "completed" {
		t.Fatalf("WaitForExperiment(done) = (%q, %v)", got.Status, err)
	}

	// 2. Running experiment wakes promptly via EventBus when completed.
	runRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Running Exp", Status: "running", FromDate: "2026-11-01", ToDate: "2026-11-02", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(running): %v", err)
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		runRec.Status = "completed"
		_ = st.UpdateExperiment(runRec)
		svc.publish(TopicExperiments, "completed", runRec.ID, "completed")
	}()

	start := time.Now()
	waited, err := svc.WaitForExperiment(context.Background(), runRec.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("WaitForExperiment(running): %v", err)
	}
	if waited.Status != "completed" {
		t.Fatalf("expected status=completed, got %q", waited.Status)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("expected event-driven wakeup well under 1s, took %v", time.Since(start))
	}

	// 3. Context cancellation returns promptly with current status.
	stuckRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Stuck Exp", Status: "running", FromDate: "2026-11-01", ToDate: "2026-11-02", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment(stuck): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	stillRunning, err := svc.WaitForExperiment(ctx, stuckRec.ID, 5*time.Second)
	if err != nil || stillRunning.Status != "running" {
		t.Fatalf("WaitForExperiment(canceled) = (%q, %v)", stillRunning.Status, err)
	}
}

func TestClassifyError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want ErrorKind
	}{
		{"not_found", fmt.Errorf("wrap: %w", ErrNotFound), ErrorKindNotFound},
		{"conflict", fmt.Errorf("wrap: %w", ErrConflict), ErrorKindConflict},
		{"invalid_input", fmt.Errorf("wrap: %w", ErrInvalidInput), ErrorKindInvalidInput},
		{"settings_invalid", fmt.Errorf("wrap: %w", settings.ErrInvalidInput), ErrorKindInvalidInput},
		{"broker_unconfigured", fmt.Errorf("wrap: %w", broker.ErrNotConfigured), ErrorKindInvalidInput},
		{"executor_no_legs", fmt.Errorf("wrap: %w", executor.ErrNoLegs), ErrorKindInvalidInput},
		{"executor_no_account", fmt.Errorf("wrap: %w", executor.ErrNoBrokerAccount), ErrorKindInvalidInput},
		{"upstream", fmt.Errorf("wrap: %w", ErrUpstream), ErrorKindUpstream},
		{"broker_rejected", fmt.Errorf("wrap: %w", executor.ErrBrokerRejected), ErrorKindUpstream},
		{"unknown", errors.New("boom"), ErrorKindInternal},
	}
	for _, tc := range cases {
		if got := ClassifyError(tc.err); got != tc.want {
			t.Errorf("ClassifyError(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
