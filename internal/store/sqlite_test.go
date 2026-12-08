package store

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrateIdempotencyAndLegacyUpgrade(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "lazyoption.db")

	// Create a legacy v1 database without the new columns or tables.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	legacySchema := `
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	strategy TEXT NOT NULL,
	symbols TEXT NOT NULL,
	min_dte INTEGER NOT NULL DEFAULT 21,
	max_dte INTEGER NOT NULL DEFAULT 45,
	min_delta REAL NOT NULL DEFAULT 0.15,
	max_delta REAL NOT NULL DEFAULT 0.30,
	min_annual_return REAL NOT NULL DEFAULT 0.12,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE signals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_id INTEGER,
	symbol TEXT NOT NULL,
	contract_symbol TEXT NOT NULL,
	strategy TEXT NOT NULL,
	strike REAL NOT NULL,
	expiration TEXT NOT NULL,
	dte INTEGER NOT NULL,
	delta REAL NOT NULL,
	premium REAL NOT NULL,
	annual_return REAL NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO rules (name, strategy, symbols) VALUES ('Legacy CSP', 'csp', 'AAPL,MSFT');
INSERT INTO signals (rule_id, symbol, contract_symbol, strategy, strike, expiration, dte, delta, premium, annual_return)
VALUES (1, 'AAPL', 'AAPL250516P00180000', 'csp', 180.0, '2025-05-16', 30, -0.22, 2.50, 0.168);`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy db: %v", err)
	}
	_ = rawDB.Close()

	// Open with Store (runs migration on legacy DB).
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open store on legacy db: %v", err)
	}

	strategies, err := st.ListStrategies()
	if err != nil {
		t.Fatalf("list strategies after upgrade: %v", err)
	}
	if len(strategies) != 1 || strategies[0].Name != "Legacy CSP" || strategies[0].PricingMode != "mid" || strategies[0].WingMode != "width" ||
		strategies[0].AutoExecute || strategies[0].OrderQuantity != 1 || strategies[0].OrderType != "limit" || strategies[0].OrderDuration != "day" {
		t.Fatalf("unexpected upgraded strategy: %+v", strategies)
	}

	sigs, err := st.ListSignals(SignalFilter{})
	if err != nil {
		t.Fatalf("list legacy signals after upgrade: %v", err)
	}
	if len(sigs) != 1 || sigs[0].ContractSymbol != "AAPL250516P00180000" || !sigs[0].SufficientBP {
		t.Fatalf("unexpected upgraded signal: %+v", sigs)
	}
	_ = st.Close()

	// Re-open again to verify migration idempotency.
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-open store (idempotency): %v", err)
	}
	defer st2.Close()

	strategies2, err := st2.ListStrategies()
	if err != nil || len(strategies2) != 1 {
		t.Fatalf("expected 1 strategy on second open, got %v, err=%v", strategies2, err)
	}
}

func TestStrategiesCRUD(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	created, err := st.CreateStrategy(StrategyRecord{
		Name:             "Tech Bull Put",
		Strategy:         "bull_put_spread",
		Symbols:          []string{" aapl ", "msft", "AAPL"},
		MinDTE:           21,
		MaxDTE:           45,
		MinDelta:         0.15,
		MaxDelta:         0.30,
		MinAnnualReturn:  0.15,
		PricingMode:      "natural",
		MinOpenInterest:  200,
		MaxSpreadPct:     0.12,
		WingMode:         "width",
		WingWidth:        5.0,
		LongMinDelta:     0.05,
		LongMaxDelta:     0.12,
		AutoCCPositions:  false,
		FilterByBP:       true,
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    2,
		MaxOpenPositions: 3,
		MaxOrdersPerRun:  2,
		OrderType:        "limit",
		OrderDuration:    "gtc",
	})
	if err != nil {
		t.Fatalf("create strategy: %v", err)
	}
	if created.ID == 0 {
		t.Fatalf("expected non-zero strategy ID")
	}
	if len(created.Symbols) != 2 || created.Symbols[0] != "AAPL" || created.Symbols[1] != "MSFT" {
		t.Fatalf("expected normalized symbols [AAPL MSFT], got %v", created.Symbols)
	}
	if !created.FilterByBP || created.AutoCCPositions || created.PricingMode != "natural" ||
		!created.AutoExecute || created.OrderQuantity != 2 || created.MaxOpenPositions != 3 ||
		created.MaxOrdersPerRun != 2 || created.OrderType != "limit" || created.OrderDuration != "gtc" {
		t.Fatalf("unexpected strategy fields: %+v", created)
	}

	got, err := st.GetStrategy(created.ID)
	if err != nil || got == nil || got.Name != "Tech Bull Put" {
		t.Fatalf("get strategy failed: got=%+v err=%v", got, err)
	}

	created.Name = "Updated Bull Put"
	created.WingMode = "delta"
	created.Enabled = false
	created.AutoExecute = false
	updated, err := st.UpdateStrategy(created)
	if err != nil {
		t.Fatalf("update strategy: %v", err)
	}
	if updated.Name != "Updated Bull Put" || updated.WingMode != "delta" || updated.Enabled || updated.AutoExecute {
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
		Name:     "Condor Strategy",
		Strategy: "iron_condor",
		Symbols:  []string{"SPY", "AAPL"},
		Enabled:  true,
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
			Strategy:        "bull_put_spread",
			Expiration:      "2026-01-16",
			DTE:             30,
			PricingMode:     "mid",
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
			Strategy:        "iron_condor",
			Expiration:      "2026-01-16",
			DTE:             30,
			PricingMode:     "mid",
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

	// Query all for run1 -> sorted by annual_return DESC (SPY 0.35 first, AAPL 0.22 second).
	list, err := st.ListSignals(SignalFilter{RunID: &run1.ID})
	if err != nil {
		t.Fatalf("list signals: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 signals, got %d", len(list))
	}
	if list[0].Symbol != "SPY" || len(list[0].Legs) != 4 || len(list[0].Breakevens) != 2 {
		t.Fatalf("unexpected first signal (SPY condor): %+v", list[0])
	}
	if list[1].Symbol != "AAPL" || len(list[1].Legs) != 2 || list[1].ContractSymbol != "AAPL260116P00185000" || list[1].Premium != 1.25 {
		t.Fatalf("unexpected second signal (AAPL spread): %+v", list[1])
	}

	// Filter OnlyAffordable -> only AAPL
	affordable, err := st.ListSignals(SignalFilter{RunID: &run1.ID, OnlyAffordable: true})
	if err != nil || len(affordable) != 1 || affordable[0].Symbol != "AAPL" {
		t.Fatalf("expected only AAPL affordable, got %+v err=%v", affordable, err)
	}

	// Filter Strategy + Symbol
	byStrat, err := st.ListSignals(SignalFilter{RunID: &run1.ID, Strategy: "iron_condor", Symbol: "spy"})
	if err != nil || len(byStrat) != 1 || byStrat[0].Symbol != "SPY" {
		t.Fatalf("expected 1 SPY iron_condor, got %+v err=%v", byStrat, err)
	}

	aaplID := list[1].ID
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
		Name:             "Auto CSP",
		Strategy:         "csp",
		Symbols:          []string{"AAPL"},
		Enabled:          true,
		AutoExecute:      true,
		OrderQuantity:    2,
		MaxOpenPositions: 3,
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

	if err := st.UpdateTradeOrderStatus(o1.ID, "filled", 2.55, ""); err != nil {
		t.Fatalf("update trade order status: %v", err)
	}

	perfs, err := st.GetStrategyPerformance()
	if err != nil || len(perfs) != 1 {
		t.Fatalf("get strategy performance: %+v err=%v", perfs, err)
	}
	if perfs[0].FilledOrders != 1 || math.Abs(perfs[0].CreditCollected-510) > 1e-6 || perfs[0].CollateralDeployed != 37000 {
		t.Fatalf("unexpected performance: %+v", perfs[0])
	}
}
