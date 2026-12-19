package store

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"lazyoption/internal/engine"
	_ "modernc.org/sqlite"
)

func TestSchemaInitIdempotency(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "lazyoption.db")

	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open fresh store: %v", err)
	}
	_ = st.Close()

	// Re-open again to verify schema initialization idempotency.
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-open store (idempotency): %v", err)
	}
	_ = st2.Close()

	checkDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db for table check: %v", err)
	}
	defer checkDB.Close()

	expectedTables := []string{
		"settings", "strategies", "scan_runs", "signals", "trade_orders", "trade_groups",
		"experiment_scan_runs", "experiment_signals", "experiment_trade_orders", "experiment_trade_groups",
	}
	for _, tbl := range expectedTables {
		var c int
		if err := checkDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, tbl).Scan(&c); err != nil {
			t.Fatalf("check table %s: %v", tbl, err)
		}
		if c != 1 {
			t.Fatalf("expected table %s to exist, count=%d", tbl, c)
		}
	}

	for _, removed := range []string{"rules", "signal_legs"} {
		var c int
		if err := checkDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, removed).Scan(&c); err != nil {
			t.Fatalf("check removed table %s: %v", removed, err)
		}
		if c != 0 {
			t.Fatalf("expected table %s not to exist, count=%d", removed, c)
		}
	}
}

func TestStrategiesCRUD(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	bpsSpec, err := engine.BuildPreset("bull_put_spread", engine.PresetOptions{
		Symbols:   []string{" aapl ", "msft", "AAPL"},
		MinDTE:    21,
		MaxDTE:    45,
		MinDelta:  0.15,
		MaxDelta:  0.30,
		WingWidth: 5.0,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	bpsSpec.Entry.ValuationMode = engine.ValuationNatural
	bpsSpec.Sizing = engine.SizingSpec{Mode: "fixed", Quantity: 2}
	bpsSpec.MaxOpenPositions = 3

	created, err := st.CreateStrategy(StrategyRecord{
		Name: "Tech Bull Put",
		Spec: bpsSpec,
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}
	if created.ID == 0 {
		t.Fatalf("expected non-zero strategy ID")
	}
	if len(created.Spec.Symbols) != 2 || created.Spec.Symbols[0] != "AAPL" || created.Spec.Symbols[1] != "MSFT" {
		t.Fatalf("expected normalized symbols [AAPL MSFT], got %v", created.Spec.Symbols)
	}
	if created.Structure != "bull_put_spread" || created.Spec.Entry.ValuationMode != engine.ValuationNatural ||
		created.Spec.Sizing.Quantity != 2 || created.Spec.MaxOpenPositions != 3 ||
		created.Spec.Entry.OrderType != "limit" {
		t.Fatalf("unexpected strategy fields: %+v", created)
	}

	got, err := st.GetStrategy(created.ID)
	if err != nil || got == nil || got.Name != "Tech Bull Put" {
		t.Fatalf("get strategy failed: got=%+v err=%v", got, err)
	}

	created.Name = "Updated Bull Put"
	created.Spec.Entry.OrderType = "market"
	updated, err := st.UpdateStrategy(created)
	if err != nil {
		t.Fatalf("update strategy: %v", err)
	}
	if updated.Name != "Updated Bull Put" || updated.Spec.Entry.OrderType != "market" {
		t.Fatalf("unexpected updated strategy: %+v", updated)
	}

	list, err := st.ListStrategies()
	if err != nil || len(list) != 1 {
		t.Fatalf("list strategies: len=%d err=%v", len(list), err)
	}

	if err := st.DeleteStrategy(created.ID); err != nil {
		t.Fatalf("delete strategy: %v", err)
	}
	missing, err := st.GetStrategy(created.ID)
	if err != nil || missing != nil {
		t.Fatalf("expected nil after delete, got=%+v err=%v", missing, err)
	}
}

func TestScanRunsAndMultiLegSignals(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	strat, err := st.CreateStrategy(StrategyRecord{
		Name:      "Condor Strategy",
		Structure: "iron_condor",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY", "AAPL"}},
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}

	run1, err := st.CreateScanRun("manual", &strat.ID, "demo")
	if err != nil {
		t.Fatalf("create scan run 1: %v", err)
	}
	if run1.Status != "running" || run1.FinishedAt != nil {
		t.Fatalf("unexpected initial scan run: %+v", run1)
	}

	run2, err := st.CreateScanRun("scheduled", nil, "demo")
	if err != nil {
		t.Fatalf("create scan run 2: %v", err)
	}

	signals := []SignalRecord{
		{
			StrategyID:      &strat.ID,
			Symbol:          "AAPL",
			UnderlyingPrice: 190.0,
			Structure:       "bull_put_spread",
			Expiration:      "2026-01-16",
			DTE:             30,
			ValuationMode:   "mid",
			NetCredit:       1.25,
			MaxProfit:       125.0,
			MaxLoss:         375.0,
			Collateral:      375.0,
			AnnualReturn:    0.22,
			Breakevens:      []float64{183.75},
			NetDelta:        0.14,
			NetTheta:        0.04,
			SufficientBP:    true,
			Legs: []SignalLegRecord{
				{
					LegIndex:       0,
					Action:         "sell",
					OptionType:     "put",
					ContractSymbol: "AAPL260116P00185000",
					Strike:         185,
					Expiration:     "2026-01-16",
					Quantity:       1,
					Bid:            2.40,
					Ask:            2.50,
					Mid:            2.45,
					Delta:          -0.24,
					Theta:          -0.08,
					IV:             0.28,
					OpenInterest:   500,
					Volume:         120,
					SpreadPct:      0.04,
				},
				{
					LegIndex:       1,
					Action:         "buy",
					OptionType:     "put",
					ContractSymbol: "AAPL260116P00180000",
					Strike:         180,
					Expiration:     "2026-01-16",
					Quantity:       1,
					Bid:            1.15,
					Ask:            1.25,
					Mid:            1.20,
					Delta:          -0.10,
					Theta:          -0.04,
					IV:             0.29,
					OpenInterest:   420,
					Volume:         80,
					SpreadPct:      0.08,
				},
			},
		},
		{
			StrategyID:      &strat.ID,
			Symbol:          "SPY",
			UnderlyingPrice: 580.0,
			Structure:       "iron_condor",
			Expiration:      "2026-01-16",
			DTE:             30,
			ValuationMode:   "mid",
			NetCredit:       2.40,
			MaxProfit:       240.0,
			MaxLoss:         760.0,
			Collateral:      760.0,
			AnnualReturn:    0.35,
			Breakevens:      []float64{562.60, 597.40},
			NetDelta:        0.01,
			NetTheta:        0.09,
			SufficientBP:    false,
			Legs: []SignalLegRecord{
				{LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: "SPY260116P00565000", Strike: 565, Expiration: "2026-01-16", Quantity: 1, Mid: 2.10, Delta: -0.20, OpenInterest: 1000},
				{LegIndex: 1, Action: "buy", OptionType: "put", ContractSymbol: "SPY260116P00555000", Strike: 555, Expiration: "2026-01-16", Quantity: 1, Mid: 0.90, Delta: -0.09, OpenInterest: 900},
				{LegIndex: 2, Action: "sell", OptionType: "call", ContractSymbol: "SPY260116C00595000", Strike: 595, Expiration: "2026-01-16", Quantity: 1, Mid: 2.00, Delta: 0.21, OpenInterest: 1100},
				{LegIndex: 3, Action: "buy", OptionType: "call", ContractSymbol: "SPY260116C00605000", Strike: 605, Expiration: "2026-01-16", Quantity: 1, Mid: 0.80, Delta: 0.09, OpenInterest: 850},
			},
		},
	}

	if err := st.SaveScanSignals(run1.ID, signals); err != nil {
		t.Fatalf("save scan signals: %v", err)
	}
	if err := st.FinishScanRun(run1.ID, "completed", len(signals), 0, ""); err != nil {
		t.Fatalf("finish scan run 1: %v", err)
	}
	if err := st.FinishScanRun(run2.ID, "failed", 0, 0, "broker timeout"); err != nil {
		t.Fatalf("finish scan run 2: %v", err)
	}

	latest, err := st.GetLatestCompletedScanRun()
	if err != nil || latest == nil || latest.ID != run1.ID {
		t.Fatalf("expected latest completed run %d, got %+v err=%v", run1.ID, latest, err)
	}

	runs, err := st.ListScanRuns(10)
	if err != nil || len(runs) != 2 || runs[0].ID != run2.ID {
		t.Fatalf("expected 2 runs newest first, got %+v err=%v", runs, err)
	}

	// Query all for run1 -> preserves persisted insertion/rank order (AAPL first, SPY second).
	list, err := st.ListSignals(SignalFilter{RunID: &run1.ID})
	if err != nil {
		t.Fatalf("list signals: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 signals, got %d", len(list))
	}
	if list[0].Symbol != "AAPL" || len(list[0].Legs) != 2 || list[0].ContractSymbol != "AAPL260116P00185000" || list[0].Premium != 1.25 {
		t.Fatalf("unexpected first signal (AAPL spread): %+v", list[0])
	}
	if list[1].Symbol != "SPY" || len(list[1].Legs) != 4 || len(list[1].Breakevens) != 2 {
		t.Fatalf("unexpected second signal (SPY condor): %+v", list[1])
	}

	// Filter OnlyAffordable -> only AAPL
	affordable, err := st.ListSignals(SignalFilter{RunID: &run1.ID, OnlyAffordable: true})
	if err != nil || len(affordable) != 1 || affordable[0].Symbol != "AAPL" {
		t.Fatalf("expected only AAPL affordable, got %+v err=%v", affordable, err)
	}

	// Filter Structure + Symbol
	byStrat, err := st.ListSignals(SignalFilter{RunID: &run1.ID, Structure: "iron_condor", Symbol: "spy"})
	if err != nil || len(byStrat) != 1 || byStrat[0].Symbol != "SPY" {
		t.Fatalf("expected 1 SPY iron_condor, got %+v err=%v", byStrat, err)
	}

	aaplID := list[0].ID
	single, err := st.GetSignalByID(aaplID)
	if err != nil || single == nil {
		t.Fatalf("get signal by id: %+v err=%v", single, err)
	}
}

func TestTradeOrdersAndStrategyPerformance(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	strat, err := st.CreateStrategy(StrategyRecord{
		Name:      "Auto CSP",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"AAPL"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 2},
			MaxOpenPositions: 3,
		},
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}

	o1, err := st.CreateTradeOrder(TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "1001",
		Mode:          "sandbox",
		Symbol:        "AAPL",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		ContractKey:   "sell:AAPL261218P00185000",
		Quantity:      2,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.50,
		Collateral:    37000,
		MaxProfit:     500,
		MaxLoss:       36500,
		Status:        "open",
		TriggerSource: "auto",
	})
	if err != nil {
		t.Fatalf("create trade order: %v", err)
	}

	cnt, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-12-08")
	if err != nil || cnt != 1 {
		t.Fatalf("expected 1 active order, got %d (err=%v)", cnt, err)
	}
	dup, err := st.HasActiveOrderForContracts(strat.ID, "sell:AAPL261218P00185000", "2026-12-08")
	if err != nil || !dup {
		t.Fatalf("expected dup=true, got %v (err=%v)", dup, err)
	}

	if err := st.UpdateTradeOrderStatus(o1.ID, "filled", 2, 2.55, "", "", nil); err != nil {
		t.Fatalf("update trade order status: %v", err)
	}

	perfs, err := st.GetStrategyPerformance(nil)
	if err != nil || len(perfs) != 1 {
		t.Fatalf("get strategy performance: %+v err=%v", perfs, err)
	}
	if perfs[0].FilledOrders != 1 || math.Abs(perfs[0].CreditCollected-510) > 1e-6 || perfs[0].CollateralDeployed != 37000 {
		t.Fatalf("unexpected performance: %+v", perfs[0])
	}
}

func TestGetStrategyPerformance_UncappedOver1000Orders(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	strat, err := st.CreateStrategy(StrategyRecord{
		Name:      "High Volume 0DTE",
		Structure: "bull_put_spread",
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	const nOrders = 1050
	sqlSt := st.(*SQLiteStore)
	tx, err := sqlSt.db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO trade_orders
		(strategy_id, strategy_name, symbol, structure, quantity, filled_quantity, order_type, limit_price, avg_fill_price, collateral, status, order_intent, created_at, updated_at)
		VALUES (?, ?, 'SPY', 'bull_put_spread', 1, 1, 'limit', 1.0, 1.0, 400.0, 'filled', 'open', '2026-05-01T14:00:00Z', '2026-05-01T14:00:00Z')`)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	for i := 0; i < nOrders; i++ {
		if _, err := stmt.Exec(strat.ID, strat.Name); err != nil {
			t.Fatalf("Exec #%d: %v", i, err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	perfs, err := st.GetStrategyPerformance(nil)
	if err != nil || len(perfs) != 1 {
		t.Fatalf("GetStrategyPerformance: %+v err=%v", perfs, err)
	}
	if perfs[0].TotalOrders != nOrders || perfs[0].FilledOrders != nOrders {
		t.Fatalf("GetStrategyPerformance truncated: got total=%d filled=%d, want %d", perfs[0].TotalOrders, perfs[0].FilledOrders, nOrders)
	}
	wantCredit := float64(nOrders) * 100.0
	if math.Abs(perfs[0].CreditCollected-wantCredit) > 1e-6 {
		t.Fatalf("CreditCollected=%.2f, want %.2f", perfs[0].CreditCollected, wantCredit)
	}
}

func TestExperimentTables_PhysicalIsolation(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	stratID := int64(77)
	exp, err := st.CreateExperiment(ExperimentRecord{
		Name: "Physical Isolation Test", FromDate: "2026-05-04", ToDate: "2026-05-04", Status: "running", InitialCash: 100000,
		StrategiesSnapshot: []StrategyRecord{
			{ID: stratID, Name: "Frozen Replay Strat", Structure: "iron_condor"},
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	if err := st.PersistExperimentRun(exp.ID, ExperimentRunData{
		Experiment: ExperimentRecord{ID: exp.ID, Status: "completed"},
		ScanRuns: []ScanRunRecord{
			{ID: 1, TriggerType: "replay", StrategyID: &stratID, Mode: "replay", Status: "completed", SignalCount: 1},
		},
		Signals: []SignalRecord{
			{ID: 1, StrategyID: &stratID, RunID: 1, Symbol: "SPY", Structure: "iron_condor", Expiration: "2026-06-19", Strike: 500, SufficientBP: true},
		},
		TradeOrders: []TradeOrderRecord{
			{ID: 1, StrategyID: &stratID, Symbol: "SPY", Structure: "iron_condor", Status: "filled", OrderIntent: "open"},
		},
		TradeGroups: []TradeGroupRecord{
			{ID: 1, StrategyID: &stratID, Symbol: "SPY", Structure: "iron_condor", Status: "open"},
		},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	// Live tables must remain completely empty.
	if liveRuns, err := st.ListScanRuns(10); err != nil || len(liveRuns) != 0 {
		t.Fatalf("live scan_runs leaked: %+v (err=%v)", liveRuns, err)
	}
	if liveSigs, err := st.ListSignals(SignalFilter{}); err != nil || len(liveSigs) != 0 {
		t.Fatalf("live signals leaked: %+v (err=%v)", liveSigs, err)
	}
	if liveOrders, err := st.ListTradeOrders(TradeOrderFilter{Limit: 10}); err != nil || len(liveOrders) != 0 {
		t.Fatalf("live trade_orders leaked: %+v (err=%v)", liveOrders, err)
	}
	if liveGroups, err := st.ListTradeGroups(TradeGroupFilter{Limit: 10}); err != nil || len(liveGroups) != 0 {
		t.Fatalf("live trade_groups leaked: %+v (err=%v)", liveGroups, err)
	}

	// Experiment tables contain the persisted records with strategy_name populated from StrategiesSnapshot.
	expRuns, err := st.ListExperimentScanRuns(exp.ID, 10)
	if err != nil || len(expRuns) != 1 || expRuns[0].StrategyName != "Frozen Replay Strat" {
		t.Fatalf("ListExperimentScanRuns = (%+v, %v), want 1 with Frozen Replay Strat", expRuns, err)
	}
	expSigs, totalSigs, err := st.QueryExperimentSignals(exp.ID, SignalFilter{})
	if err != nil || len(expSigs) != 1 || totalSigs != 1 || expSigs[0].StrategyName != "Frozen Replay Strat" {
		t.Fatalf("QueryExperimentSignals = (%+v, total=%d, %v), want 1 with Frozen Replay Strat", expSigs, totalSigs, err)
	}
}

func TestTreasuryYieldCurvesHistory(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Empty table returns nil without error
	if got, err := st.GetLatestTreasuryCurve(); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) on empty table, got (%+v, %v)", got, err)
	}

	err = st.SaveTreasuryCurves([]TreasuryCurveRecord{
		{
			AsOf:       "2026-12-04",
			Source:     "us_treasury",
			PointsJSON: `[{"days":30,"rate":0.0430}]`,
			FetchedAt:  "2026-12-08T12:00:00Z",
		},
		{
			AsOf:       "2026-12-07",
			Source:     "us_treasury",
			PointsJSON: `[{"days":30,"rate":0.0420}]`,
			FetchedAt:  "2026-12-08T12:00:00Z",
		},
	})
	if err != nil {
		t.Fatalf("save treasury curves: %v", err)
	}

	// Upsert overwrites existing date without duplicating rows
	err = st.SaveTreasuryCurves([]TreasuryCurveRecord{
		{
			AsOf:       "2026-12-07",
			Source:     "us_treasury",
			PointsJSON: `[{"days":30,"rate":0.0421}]`,
			FetchedAt:  "2026-12-08T13:00:00Z",
		},
	})
	if err != nil {
		t.Fatalf("upsert treasury curve: %v", err)
	}

	latest, err := st.GetLatestTreasuryCurve()
	if err != nil || latest == nil || latest.AsOf != "2026-12-07" || latest.PointsJSON != `[{"days":30,"rate":0.0421}]` {
		t.Fatalf("unexpected latest curve: %+v (err=%v)", latest, err)
	}

	// Weekend/holiday lookup falls back to prior trading day
	weekend, err := st.GetTreasuryCurveOnOrBefore("2026-12-06")
	if err != nil || weekend == nil || weekend.AsOf != "2026-12-04" {
		t.Fatalf("expected fallback to 2026-12-04 on weekend, got %+v (err=%v)", weekend, err)
	}

	// Exact date match
	exact, err := st.GetTreasuryCurveOnOrBefore("2026-12-07")
	if err != nil || exact == nil || exact.AsOf != "2026-12-07" {
		t.Fatalf("expected exact 2026-12-07, got %+v (err=%v)", exact, err)
	}

	// Before earliest stored date returns nil
	before, err := st.GetTreasuryCurveOnOrBefore("2026-12-01")
	if err != nil || before != nil {
		t.Fatalf("expected (nil, nil) before earliest date, got (%+v, %v)", before, err)
	}

	// ListTreasuryCurves with date bounds and limit
	all, err := st.ListTreasuryCurves("", "", 0)
	if err != nil || len(all) != 2 || all[0].AsOf != "2026-12-07" || all[1].AsOf != "2026-12-04" {
		t.Fatalf("unexpected ListTreasuryCurves all: %+v (err=%v)", all, err)
	}
	bounded, err := st.ListTreasuryCurves("2026-12-05", "2026-12-07", 1)
	if err != nil || len(bounded) != 1 || bounded[0].AsOf != "2026-12-07" {
		t.Fatalf("unexpected ListTreasuryCurves bounded: %+v (err=%v)", bounded, err)
	}
}

func TestCountActiveOrdersForStrategy_IgnoresExpiredOpenTradeGroup(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	strat, err := st.CreateStrategy(StrategyRecord{
		Name:      "0DTE CSP",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	ord, err := st.CreateTradeOrder(TradeOrderRecord{
		StrategyID:     &strat.ID,
		StrategyName:   strat.Name,
		Symbol:         "SPY",
		Structure:      "csp",
		Expiration:     "2026-05-04",
		Quantity:       1,
		FilledQuantity: 1,
		Status:         "filled",
		OrderIntent:    "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	_, err = st.CreateTradeGroup(TradeGroupRecord{
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		OpenOrderID:       &ord.ID,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-04",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	// On the same day, the open TradeGroup counts as 1 active slot.
	cntToday, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-05-04")
	if err != nil {
		t.Fatalf("CountActiveOrdersForStrategy today: %v", err)
	}
	if cntToday != 1 {
		t.Fatalf("expected 1 active slot on expiration day, got %d", cntToday)
	}

	// On the next day, an expired TradeGroup must NOT leak a slot.
	cntNext, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-05-05")
	if err != nil {
		t.Fatalf("CountActiveOrdersForStrategy next day: %v", err)
	}
	if cntNext != 0 {
		t.Fatalf("expected 0 active slots after expiration day, got %d", cntNext)
	}
}
