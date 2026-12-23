package store

import (
	"errors"
	"math"
	"testing"
	"time"

	"lazyoption/internal/engine"
)

func TestSQLiteStore_ContractSuite(t *testing.T) {
	runStoreContractSuite(t, func(t *testing.T) Store {
		t.Helper()
		st, err := Open(t.TempDir())
		if err != nil {
			t.Fatalf("Open store: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	})
}

// runStoreContractSuite verifies every method of the Store interface against any Store implementation.
func runStoreContractSuite(t *testing.T, newStore func(t *testing.T) Store) {
	t.Run("Settings", func(t *testing.T) {
		st := newStore(t)

		if v, err := st.GetSetting("missing_key"); err != nil || v != "" {
			t.Fatalf("GetSetting missing = (%q, %v), want (\"\", nil)", v, err)
		}
		if err := st.SetSetting(KeyRiskFreeRateMode, "auto"); err != nil {
			t.Fatalf("SetSetting insert: %v", err)
		}
		if err := st.SetSetting(KeyRiskFreeRateMode, "manual"); err != nil {
			t.Fatalf("SetSetting upsert: %v", err)
		}
		if err := st.SetSetting(KeyRiskFreeRateManual, "0.042"); err != nil {
			t.Fatalf("SetSetting second key: %v", err)
		}

		got, err := st.GetSetting(KeyRiskFreeRateMode)
		if err != nil || got != "manual" {
			t.Fatalf("GetSetting = (%q, %v), want (\"manual\", nil)", got, err)
		}

		all, err := st.GetAllSettings()
		if err != nil || all[KeyRiskFreeRateMode] != "manual" || all[KeyRiskFreeRateManual] != "0.042" {
			t.Fatalf("GetAllSettings = %+v (err=%v)", all, err)
		}
	})

	t.Run("BrokerAccountsAndAccountStrategies", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetBrokerAccount(999); err != nil || got != nil {
			t.Fatalf("missing GetBrokerAccount = (%+v, %v), want (nil, nil)", got, err)
		}

		acc1, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Alpaca Paper 1",
			Provider:  "alpaca",
			Env:       "sandbox",
			AccountID: "PK100",
			Token:     "tok-1",
		})
		if err != nil || !acc1.TokenSet {
			t.Fatalf("CreateBrokerAccount acc1 = %+v (err=%v)", acc1, err)
		}

		acc2, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Alpaca Paper 2",
			Provider:  "alpaca",
			Env:       "sandbox",
			AccountID: "PK200",
			Token:     "sec-2",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount acc2 = %+v (err=%v)", acc2, err)
		}

		list, err := st.ListBrokerAccounts()
		if err != nil || len(list) != 2 || list[0].ID != acc1.ID {
			t.Fatalf("ListBrokerAccounts = %+v (err=%v)", list, err)
		}

		// Update acc2 with blank token preserves existing token.
		upd2, err := st.UpdateBrokerAccount(BrokerAccountRecord{
			ID:        acc2.ID,
			Name:      "Alpaca Updated",
			Provider:  "alpaca",
			Env:       "sandbox",
			AccountID: "PK200-NEW",
			Token:     "",
		})
		if err != nil || upd2.Token != "sec-2" || upd2.Name != "Alpaca Updated" {
			t.Fatalf("UpdateBrokerAccount = %+v (err=%v)", upd2, err)
		}
		if _, err := st.UpdateBrokerAccount(BrokerAccountRecord{ID: 9999, Name: "X", AccountID: "X"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateBrokerAccount missing err = %v, want ErrNotFound", err)
		}

		// AccountStrategies CRUD + cascade deletes.
		strat, err := st.CreateStrategy(StrategyRecord{
			Name:      "Pure CSP",
			Structure: "csp",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}
		strat2, err := st.CreateStrategy(StrategyRecord{
			Name:      "Pure BCS",
			Structure: "bear_call_spread",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
		})
		if err != nil {
			t.Fatalf("CreateStrategy strat2: %v", err)
		}
		sigBind, err := st.UpsertAccountStrategy(AccountStrategyRecord{
			BrokerAccountID: acc1.ID,
			StrategyID:      strat.ID,
			Mode:            AccountStrategyModeSignalOnly,
			Enabled:         true,
			Position:        0,
		})
		if err != nil || sigBind.Mode != AccountStrategyModeSignalOnly || !sigBind.Enabled || sigBind.StrategyName != "Pure CSP" || sigBind.BrokerAccountName != acc1.Name {
			t.Fatalf("UpsertAccountStrategy(signal_only) = (%+v, %v)", sigBind, err)
		}

		autoBind, err := st.UpsertAccountStrategy(AccountStrategyRecord{
			BrokerAccountID: acc2.ID,
			StrategyID:      strat.ID,
			Mode:            AccountStrategyModeAuto,
			Enabled:         true,
			Position:        1,
		})
		if err != nil || autoBind.Mode != AccountStrategyModeAuto || autoBind.BrokerAccountName != "Alpaca Updated" || autoBind.StrategyStructure != "csp" {
			t.Fatalf("UpsertAccountStrategy(auto) = (%+v, %v)", autoBind, err)
		}
		if _, err := st.UpsertAccountStrategy(AccountStrategyRecord{
			BrokerAccountID: acc1.ID,
			StrategyID:      strat2.ID,
			Mode:            AccountStrategyModeSignalOnly,
			Enabled:         true,
			Position:        1,
		}); err != nil {
			t.Fatalf("UpsertAccountStrategy(acc1, strat2): %v", err)
		}

		enabledTrue := true
		binds, err := st.ListAccountStrategies(AccountStrategyFilter{StrategyID: &strat.ID, Enabled: &enabledTrue})
		if err != nil || len(binds) != 2 {
			t.Fatalf("ListAccountStrategies = (%+v, %v), want 2", binds, err)
		}
		autoBinds, err := st.ListAccountStrategies(AccountStrategyFilter{Mode: AccountStrategyModeAuto})
		if err != nil || len(autoBinds) != 1 || autoBinds[0].BrokerAccountID != acc2.ID {
			t.Fatalf("ListAccountStrategies(Mode=auto) = (%+v, %v), want 1", autoBinds, err)
		}

		autoBind.Enabled = false
		autoBind.Mode = AccountStrategyModeSignalOnly
		updBind, err := st.UpsertAccountStrategy(autoBind)
		if err != nil || updBind.Enabled || updBind.Mode != AccountStrategyModeSignalOnly {
			t.Fatalf("UpsertAccountStrategy(update) = (%+v, %v)", updBind, err)
		}

		// Seed an equity snapshot on acc2 so we verify DeleteBrokerAccount cleans it up.
		if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
			BrokerAccountID: acc2.ID,
			TradingDate:     "2026-11-10",
			Timestamp:       "2026-11-10T21:00:00Z",
			TotalEquity:     50000,
		}); err != nil {
			t.Fatalf("UpsertAccountEquitySnapshot(acc2): %v", err)
		}

		// Delete acc2 -> cleans up acc2's bindings and equity snapshots, keeps acc1's bindings.
		if err := st.DeleteBrokerAccount(acc2.ID); err != nil {
			t.Fatalf("DeleteBrokerAccount: %v", err)
		}
		if snaps, err := st.ListAccountEquitySnapshots(acc2.ID, "", "", 10); err != nil || len(snaps) != 0 {
			t.Fatalf("expected acc2 equity snapshots deleted with acc2, got (%+v, %v)", snaps, err)
		}
		if err := st.DeleteBrokerAccount(9999); !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteBrokerAccount missing err = %v, want ErrNotFound", err)
		}
		if got, err := st.GetAccountStrategy(acc2.ID, strat.ID); err != nil || got != nil {
			t.Fatalf("expected acc2 binding cascade-deleted with acc2, got (%+v, %v)", got, err)
		}
		if err := st.DeleteAccountStrategy(acc1.ID, strat2.ID); err != nil {
			t.Fatalf("DeleteAccountStrategy: %v", err)
		}
		if err := st.DeleteAccountStrategy(acc1.ID, 9999); !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteAccountStrategy missing err = %v, want ErrNotFound", err)
		}

		// Record account scan runs and verify DeleteStrategy unlinks account_strategies
		// while preserving account_scan_runs and signal history.
		if _, err := st.UpsertAccountStrategy(AccountStrategyRecord{
			BrokerAccountID: acc1.ID,
			StrategyID:      strat2.ID,
			Mode:            AccountStrategyModeSignalOnly,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("UpsertAccountStrategy(acc1, strat2): %v", err)
		}
		runDelivered, err := st.CreateScanRun("scheduled", &strat.ID, "signal_only")
		if err != nil {
			t.Fatalf("CreateScanRun: %v", err)
		}
		if err := st.SaveScanSignals(runDelivered.ID, []SignalRecord{
			{
				RunID:          runDelivered.ID,
				StrategyID:     &strat.ID,
				Symbol:         "SPY",
				ContractSymbol: "SPY260619P00450000",
				Structure:      "csp",
				Strike:         450,
				Expiration:     "2026-06-19",
				DTE:            14,
				Delta:          -0.25,
				Premium:        2.5,
				NetCredit:      2.5,
				AnnualReturn:   0.25,
				SufficientBP:   true,
			},
		}); err != nil {
			t.Fatalf("SaveScanSignals: %v", err)
		}
		if err := st.FinishScanRun(runDelivered.ID, "completed", 1, 0, ""); err != nil {
			t.Fatalf("FinishScanRun: %v", err)
		}
		if err := st.RecordAccountScanRuns(runDelivered.ID, strat.Name, []int64{acc1.ID, acc2.ID}); err != nil {
			t.Fatalf("RecordAccountScanRuns: %v", err)
		}
		if err := st.UpdateAccountScanRunOutcome(acc1.ID, runDelivered.ID, 2, "acc1-warning"); err != nil {
			t.Fatalf("UpdateAccountScanRunOutcome(acc1): %v", err)
		}
		if err := st.UpdateAccountScanRunOutcome(acc2.ID, runDelivered.ID, 0, ""); err != nil {
			t.Fatalf("UpdateAccountScanRunOutcome(acc2): %v", err)
		}
		if err := st.DeleteStrategy(strat.ID); err != nil {
			t.Fatalf("DeleteStrategy(strat): %v", err)
		}
		if got, err := st.GetAccountStrategy(acc1.ID, strat.ID); err != nil || got != nil {
			t.Fatalf("expected strat binding removed after DeleteStrategy, got (%+v, %v)", got, err)
		}
		if got2, err := st.GetAccountStrategy(acc1.ID, strat2.ID); err != nil || got2 == nil {
			t.Fatalf("expected strat2 binding preserved after deleting strat, got (%+v, %v)", got2, err)
		}
		accRuns, err := st.ListScanRunsForAccount(acc1.ID, 10)
		if err != nil || len(accRuns) != 1 || accRuns[0].ID != runDelivered.ID || accRuns[0].StrategyName != strat.Name || accRuns[0].OrderCount != 2 || accRuns[0].ErrorMsg != "acc1-warning" {
			t.Fatalf("ListScanRunsForAccount(acc1) = (%+v, %v), want 1 run with StrategyName=%q OrderCount=2 ErrorMsg=acc1-warning", accRuns, err, strat.Name)
		}
		acc2Runs, err := st.ListScanRunsForAccount(acc2.ID, 10)
		if err != nil || len(acc2Runs) != 1 || acc2Runs[0].OrderCount != 0 || acc2Runs[0].ErrorMsg != "" {
			t.Fatalf("ListScanRunsForAccount(acc2) = (%+v, %v), want isolated OrderCount=0 ErrorMsg=''", acc2Runs, err)
		}
		// ListScanRunsFiltered covers strategy_id filtering alone and combined with broker_account_id.
		runStrat2, err := st.CreateScanRun("scheduled", &strat2.ID, "sandbox")
		if err != nil {
			t.Fatalf("CreateScanRun(strat2): %v", err)
		}
		if err := st.FinishScanRun(runStrat2.ID, "completed", 0, 0, ""); err != nil {
			t.Fatalf("FinishScanRun(strat2): %v", err)
		}
		if err := st.RecordAccountScanRuns(runStrat2.ID, strat2.Name, []int64{acc1.ID}); err != nil {
			t.Fatalf("RecordAccountScanRuns(strat2): %v", err)
		}
		onlyStrat2, err := st.ListScanRunsFiltered(ScanRunFilter{StrategyID: &strat2.ID, Limit: 10})
		if err != nil || len(onlyStrat2) != 1 || onlyStrat2[0].ID != runStrat2.ID {
			t.Fatalf("ListScanRunsFiltered(strat2) = (%+v, %v), want only run %d", onlyStrat2, err, runStrat2.ID)
		}
		acc1Strat2, err := st.ListScanRunsFiltered(ScanRunFilter{BrokerAccountID: &acc1.ID, StrategyID: &strat2.ID, Limit: 10})
		if err != nil || len(acc1Strat2) != 1 || acc1Strat2[0].ID != runStrat2.ID {
			t.Fatalf("ListScanRunsFiltered(acc1, strat2) = (%+v, %v), want only run %d", acc1Strat2, err, runStrat2.ID)
		}
		acc2Strat2, err := st.ListScanRunsFiltered(ScanRunFilter{BrokerAccountID: &acc2.ID, StrategyID: &strat2.ID, Limit: 10})
		if err != nil || len(acc2Strat2) != 0 {
			t.Fatalf("ListScanRunsFiltered(acc2, strat2) = (%+v, %v), want empty", acc2Strat2, err)
		}
		accSigs, err := st.ListSignals(SignalFilter{BrokerAccountID: &acc1.ID})
		if err != nil || len(accSigs) != 1 || accSigs[0].StrategyName != strat.Name {
			t.Fatalf("ListSignals(BrokerAccountID) after strategy delete = (%+v, %v), want 1 signal with StrategyName=%q", accSigs, err, strat.Name)
		}
		accSigCount, err := st.CountSignals(SignalFilter{BrokerAccountID: &acc1.ID})
		if err != nil || accSigCount != 1 {
			t.Fatalf("CountSignals(BrokerAccountID) = (%d, %v), want 1", accSigCount, err)
		}
	})

	t.Run("Strategies", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetStrategy(999); err != nil || got != nil {
			t.Fatalf("missing GetStrategy = (%+v, %v), want (nil, nil)", got, err)
		}

		cspSpec, err := engine.BuildPreset("csp", engine.PresetOptions{Symbols: []string{"spy", "AAPL", "SPY"}, MinDTE: 7, MaxDTE: 30, MinDelta: 0.15, MaxDelta: 0.30})
		if err != nil {
			t.Fatalf("BuildPreset csp: %v", err)
		}
		cspSpec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"14:30", "9:45", "14:30", "bad"}}
		cspSpec.MaxOpenPositions = 2
		s1, err := st.CreateStrategy(StrategyRecord{
			Name: "SPY Wheel",
			Spec: cspSpec,
		})
		if err != nil || s1.ID == 0 || len(s1.Spec.Symbols) != 2 || s1.Structure != "csp" || s1.Spec.MaxOpenPositions != 2 ||
			len(s1.Spec.Schedule.FixedTimes) != 2 || s1.Spec.Schedule.FixedTimes[0] != "09:45" || s1.Spec.Schedule.FixedTimes[1] != "14:30" {
			t.Fatalf("CreateStrategy = %+v (err=%v)", s1, err)
		}

		ccSpec, _ := engine.BuildPreset("cc", engine.PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 7, MaxDTE: 30})
		sCC, err := st.CreateStrategy(StrategyRecord{
			Name: "AAPL CC",
			Spec: ccSpec,
		})
		if err != nil || sCC.Spec.Constraints.RankBy != engine.RankTargetFit {
			t.Fatalf("CreateStrategy CC default RankBy = %q (err=%v)", sCC.Spec.Constraints.RankBy, err)
		}
		_ = st.DeleteStrategy(sCC.ID)

		s1.Name = "SPY Wheel v2"
		s1.Spec.Legs[0].DTE.Max = 40
		s1.Spec.Exits = []engine.ExitRuleSpec{
			{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
			{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"},
		}
		s1.Spec.Schedule = engine.ScheduleSpec{Mode: "interval", IntervalMin: 5}
		upd, err := st.UpdateStrategy(s1)
		if err != nil || upd.Name != "SPY Wheel v2" || upd.Spec.Legs[0].DTE.Max != 40 ||
			len(upd.Spec.Exits) != 2 || upd.Spec.Exits[0].OrderType != "limit" || upd.Spec.Exits[1].OrderType != "market" ||
			upd.Spec.Schedule.Mode != "interval" || upd.Spec.Schedule.IntervalMin != 5 {
			t.Fatalf("UpdateStrategy = %+v (err=%v)", upd, err)
		}
		if _, err := st.UpdateStrategy(StrategyRecord{ID: 9999, Name: "Ghost", Structure: "csp"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateStrategy missing err = %v, want ErrNotFound", err)
		}

		list, err := st.ListStrategies()
		if err != nil || len(list) != 1 {
			t.Fatalf("ListStrategies = %+v (err=%v)", list, err)
		}

		if err := st.DeleteStrategy(s1.ID); err != nil {
			t.Fatalf("DeleteStrategy: %v", err)
		}
		if got, err := st.GetStrategy(s1.ID); err != nil || got != nil {
			t.Fatalf("expected nil after DeleteStrategy, got %+v (err=%v)", got, err)
		}
	})

	t.Run("ScanRunsAndSignals", func(t *testing.T) {
		st := newStore(t)

		if latest, err := st.GetLatestCompletedScanRun(); err != nil || latest != nil {
			t.Fatalf("empty GetLatestCompletedScanRun = (%+v, %v)", latest, err)
		}
		if got, err := st.GetScanRun(999); err != nil || got != nil {
			t.Fatalf("missing GetScanRun = (%+v, %v)", got, err)
		}
		if got, err := st.GetSignalByID(999); err != nil || got != nil {
			t.Fatalf("missing GetSignalByID = (%+v, %v)", got, err)
		}

		strat, err := st.CreateStrategy(StrategyRecord{
			Name:      "QQQ Iron Condor",
			Structure: "iron_condor",
			Spec:      engine.StrategySpec{Symbols: []string{"QQQ"}},
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}

		r1, err := st.CreateScanRun("manual", &strat.ID, "sandbox")
		if err != nil {
			t.Fatalf("CreateScanRun r1: %v", err)
		}
		if err := st.FinishScanRun(r1.ID, "completed", 2, 0, ""); err != nil {
			t.Fatalf("FinishScanRun r1: %v", err)
		}

		r2, err := st.CreateScanRun("schedule", nil, "sandbox")
		if err != nil {
			t.Fatalf("CreateScanRun r2: %v", err)
		}
		if err := st.FinishScanRun(r2.ID, "failed", 0, 0, "upstream timeout"); err != nil {
			t.Fatalf("FinishScanRun r2: %v", err)
		}

		gotR2, err := st.GetScanRun(r2.ID)
		if err != nil || gotR2 == nil || gotR2.Status != "failed" || gotR2.ErrorMsg != "upstream timeout" {
			t.Fatalf("GetScanRun r2 = %+v (err=%v)", gotR2, err)
		}
		latest, err := st.GetLatestCompletedScanRun()
		if err != nil || latest == nil || latest.ID != r1.ID {
			t.Fatalf("GetLatestCompletedScanRun = %+v (err=%v), want ID=%d", latest, err, r1.ID)
		}
		runs, err := st.ListScanRuns(1)
		if err != nil || len(runs) != 1 || runs[0].ID != r2.ID {
			t.Fatalf("ListScanRuns(1) = %+v (err=%v)", runs, err)
		}

		err = st.SaveScanSignals(r1.ID, []SignalRecord{
			{
				StrategyID:   &strat.ID,
				Symbol:       "QQQ",
				Structure:    "put_credit_spread",
				Expiration:   "2026-12-18",
				DTE:          30,
				Strike:       490,
				Premium:      1.20,
				NetCredit:    1.20,
				AnnualReturn: 0.25,
				POP:          0.74,
				SufficientBP: true,
				Legs: []SignalLegRecord{
					{Action: "sell", OptionType: "put", Strike: 490, ContractSymbol: "QQQ261218P00490000", Quantity: 1},
					{Action: "buy", OptionType: "put", Strike: 485, ContractSymbol: "QQQ261218P00485000", Quantity: 1},
				},
			},
			{
				StrategyID:   &strat.ID,
				Symbol:       "SPY",
				Structure:    "csp",
				Expiration:   "2026-12-18",
				DTE:          30,
				Strike:       580,
				Premium:      3.50,
				NetCredit:    3.50,
				AnnualReturn: 0.18,
				SufficientBP: false,
				Legs:         []SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 580, ContractSymbol: "SPY261218P00580000", Quantity: 1}},
			},
		})
		if err != nil {
			t.Fatalf("SaveScanSignals: %v", err)
		}

		affordable, err := st.ListSignals(SignalFilter{
			RunID:          &r1.ID,
			Structure:      "put_credit_spread",
			Symbol:         "qqq",
			OnlyAffordable: true,
		})
		if err != nil || len(affordable) != 1 || len(affordable[0].Legs) != 2 || affordable[0].POP != 0.74 {
			t.Fatalf("ListSignals filtered = %+v (err=%v)", affordable, err)
		}

		byID, err := st.GetSignalByID(affordable[0].ID)
		if err != nil || byID == nil || byID.Symbol != "QQQ" {
			t.Fatalf("GetSignalByID = %+v (err=%v)", byID, err)
		}

		// Cross-run and strategy_id filtering + limit.
		if err := st.SaveScanSignals(r2.ID, []SignalRecord{
			{
				StrategyID:   &strat.ID,
				Symbol:       "IWM",
				Structure:    "csp",
				Expiration:   "2026-12-18",
				DTE:          30,
				Strike:       220,
				Premium:      2.00,
				NetCredit:    2.00,
				AnnualReturn: 0.22,
				SufficientBP: true,
				Legs:         []SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 220, ContractSymbol: "IWM261218P00220000", Quantity: 1}},
			},
		}); err != nil {
			t.Fatalf("SaveScanSignals(r2): %v", err)
		}
		stratSigs, err := st.ListSignals(SignalFilter{StrategyID: &strat.ID})
		if err != nil || len(stratSigs) != 3 || stratSigs[0].RunID != r2.ID || stratSigs[0].Symbol != "IWM" {
			t.Fatalf("ListSignals(StrategyID across runs) = %+v (err=%v)", stratSigs, err)
		}
		limited, err := st.ListSignals(SignalFilter{StrategyID: &strat.ID, Limit: 2})
		if err != nil || len(limited) != 2 {
			t.Fatalf("ListSignals(Limit=2) = %+v (err=%v)", limited, err)
		}
		sigCount, err := st.CountSignals(SignalFilter{StrategyID: &strat.ID})
		if err != nil || sigCount != 3 {
			t.Fatalf("CountSignals(StrategyID) = %d (err=%v)", sigCount, err)
		}
		pagedSigs, err := st.ListSignals(SignalFilter{StrategyID: &strat.ID, SortBy: "net_credit", SortDir: "desc", Limit: 1, Offset: 1})
		if err != nil || len(pagedSigs) != 1 {
			t.Fatalf("ListSignals(SortBy=net_credit, Offset=1) = %+v (err=%v)", pagedSigs, err)
		}
	})

	t.Run("TradeOrdersAndPerformance", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetTradeOrder(999); err != nil || got != nil {
			t.Fatalf("missing GetTradeOrder = (%+v, %v)", got, err)
		}

		acc, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Alpaca Paper",
			Provider:  "alpaca",
			Env:       "sandbox",
			AccountID: "PK100",
			Token:     "SEC100",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount: %v", err)
		}
		strat, err := st.CreateStrategy(StrategyRecord{
			Name:      "AAPL CSP",
			Structure: "csp",
			Spec:      engine.StrategySpec{Symbols: []string{"AAPL"}},
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}
		ord, err := st.CreateTradeOrder(TradeOrderRecord{
			StrategyID:        &strat.ID,
			StrategyName:      strat.Name,
			BrokerAccountID:   &acc.ID,
			BrokerAccountName: acc.Name,
			BrokerOrderID:     "",
			ClientTag:         "lo-test-1",
			Mode:              "sandbox",
			Symbol:            "AAPL",
			Structure:         "csp",
			Expiration:        "2026-12-18",
			ContractKey:       "sell:AAPL261218P00220000",
			Quantity:          2,
			LimitPrice:        2.40,
			Collateral:        44000,
			MaxProfit:         480,
			MaxLoss:           43520,
			Status:            "submitting",
			TriggerSource:     "auto",
			Legs:              []SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 220, ContractSymbol: "AAPL261218P00220000", Quantity: 1}},
		})
		if err != nil || ord.BrokerAccountID == nil || *ord.BrokerAccountID != acc.ID || ord.BrokerAccountName != acc.Name {
			t.Fatalf("CreateTradeOrder = %+v (err=%v)", ord, err)
		}
		if ord.InitialLimitPrice != 2.40 || ord.ClientTag != "lo-test-1" || ord.Status != "submitting" {
			t.Fatalf("unexpected order defaults: initial_limit=%v tag=%s status=%s", ord.InitialLimitPrice, ord.ClientTag, ord.Status)
		}

		activeBefore, err := st.ListTradeOrders(TradeOrderFilter{Status: "active"})
		if err != nil || len(activeBefore) != 1 || activeBefore[0].ID != ord.ID {
			t.Fatalf("ListTradeOrders(active) = %+v (err=%v)", activeBefore, err)
		}

		if err := st.UpdateTradeOrderSubmission(ord.ID, "alp-1", "open", ""); err != nil {
			t.Fatalf("UpdateTradeOrderSubmission: %v", err)
		}

		if err := st.UpdateTradeOrderReplacement(ord.ID, "alp-2", 2.35); err != nil {
			t.Fatalf("UpdateTradeOrderReplacement: %v", err)
		}

		gotOrd, err := st.GetTradeOrder(ord.ID)
		if err != nil || gotOrd == nil || gotOrd.BrokerOrderID != "alp-2" || gotOrd.LimitPrice != 2.35 || gotOrd.InitialLimitPrice != 2.40 {
			t.Fatalf("GetTradeOrder after replacement = %+v (err=%v)", gotOrd, err)
		}

		cnt, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-12-09")
		if err != nil || cnt != 1 {
			t.Fatalf("CountActiveOrdersForStrategy = (%d, %v)", cnt, err)
		}
		accCnt, err := st.CountActiveOrdersForAccount(&acc.ID, "2026-12-09")
		if err != nil || accCnt != 1 {
			t.Fatalf("CountActiveOrdersForAccount = (%d, %v)", accCnt, err)
		}
		dayCnt, err := st.CountOpeningOrdersBetween(&acc.ID, "2000-01-01 00:00:00", "2099-01-01 00:00:00")
		if err != nil || dayCnt != 1 {
			t.Fatalf("CountOpeningOrdersBetween = (%d, %v)", dayCnt, err)
		}
		dup, err := st.HasActiveOrderForContracts(strat.ID, "sell:AAPL261218P00220000", "2026-12-09")
		if err != nil || !dup {
			t.Fatalf("HasActiveOrderForContracts = (%v, %v)", dup, err)
		}

		if err := st.UpdateTradeOrderStatus(ord.ID, "filled", 2, 2.50, "", "", nil); err != nil {
			t.Fatalf("UpdateTradeOrderStatus: %v", err)
		}
		filledOrders, err := st.ListTradeOrders(TradeOrderFilter{StrategyID: &strat.ID, Status: "filled", Limit: 10})
		if err != nil || len(filledOrders) != 1 || filledOrders[0].AvgFillPrice != 2.50 || filledOrders[0].FilledQuantity != 2 {
			t.Fatalf("ListTradeOrders = %+v (err=%v)", filledOrders, err)
		}
		ordCount, err := st.CountTradeOrders(TradeOrderFilter{StrategyID: &strat.ID, Status: "filled", Symbol: "AAPL"})
		if err != nil || ordCount != 1 {
			t.Fatalf("CountTradeOrders = %d (err=%v)", ordCount, err)
		}

		// Create a second account and order to verify BrokerAccountID filtering.
		acc2, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Tradier Paper",
			Provider:  "tradier",
			Env:       "sandbox",
			AccountID: "VA200",
			Token:     "TOK200",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount acc2: %v", err)
		}
		_, err = st.CreateTradeOrder(TradeOrderRecord{
			BrokerAccountID:   &acc2.ID,
			BrokerAccountName: acc2.Name,
			BrokerOrderID:     "trd-1",
			Mode:              "sandbox",
			Symbol:            "SPY",
			Structure:         "csp",
			Expiration:        "2026-12-18",
			ContractKey:       "sell:SPY261218P00550000",
			Quantity:          1,
			LimitPrice:        1.50,
			Status:            "open",
			TriggerSource:     "manual",
		})
		if err != nil {
			t.Fatalf("CreateTradeOrder acc2: %v", err)
		}
		acc1Orders, err := st.ListTradeOrders(TradeOrderFilter{BrokerAccountID: &acc.ID})
		if err != nil || len(acc1Orders) != 1 || acc1Orders[0].BrokerOrderID != "alp-2" {
			t.Fatalf("ListTradeOrders(BrokerAccountID=acc1) = %+v (err=%v)", acc1Orders, err)
		}
		acc2Orders, err := st.ListTradeOrders(TradeOrderFilter{BrokerAccountID: &acc2.ID})
		if err != nil || len(acc2Orders) != 1 || acc2Orders[0].BrokerOrderID != "trd-1" {
			t.Fatalf("ListTradeOrders(BrokerAccountID=acc2) = %+v (err=%v)", acc2Orders, err)
		}
		byBrokerIDs, err := st.ListTradeOrders(TradeOrderFilter{BrokerAccountID: &acc.ID, BrokerOrderIDs: []string{"  alp-2 ", "", "trd-1", "alp-2"}})
		if err != nil || len(byBrokerIDs) != 1 || byBrokerIDs[0].BrokerOrderID != "alp-2" {
			t.Fatalf("ListTradeOrders(BrokerOrderIDs) = %+v (err=%v)", byBrokerIDs, err)
		}
		if taggedOrd, err := st.CreateTradeOrder(TradeOrderRecord{
			BrokerAccountID: &acc.ID,
			BrokerOrderID:   "alp-tag-1",
			ClientTag:       "lo-tag-1",
			Mode:            "sandbox",
			Symbol:          "SPY",
			Structure:       "csp",
			Expiration:      "2026-12-18",
			ContractKey:     "sell:SPY261218P00540000",
			Quantity:        1,
			LimitPrice:      1.20,
			Status:          "filled",
			TriggerSource:   "manual",
		}); err != nil {
			t.Fatalf("CreateTradeOrder taggedOrd: %v", err)
		} else {
			byTags, err := st.ListTradeOrders(TradeOrderFilter{BrokerAccountID: &acc.ID, ClientTags: []string{" lo-tag-1 ", ""}})
			if err != nil || len(byTags) != 1 || byTags[0].ID != taggedOrd.ID {
				t.Fatalf("ListTradeOrders(ClientTags) = %+v (err=%v)", byTags, err)
			}
			byTagsOtherAcc, err := st.ListTradeOrders(TradeOrderFilter{BrokerAccountID: &acc2.ID, ClientTags: []string{"lo-tag-1"}})
			if err != nil || len(byTagsOtherAcc) != 0 {
				t.Fatalf("ListTradeOrders(ClientTags other acc) = %+v (err=%v)", byTagsOtherAcc, err)
			}
		}

		if cnt, err := st.CountActiveOrdersForAccountStrategy(acc.ID, strat.ID, "2026-12-08"); err != nil || cnt != 1 {
			t.Fatalf("CountActiveOrdersForAccountStrategy = (%d, %v), want (1, nil)", cnt, err)
		}
		if cnt, err := st.CountActiveOrdersForAccountStrategy(acc.ID, strat.ID+999, "2026-12-08"); err != nil || cnt != 0 {
			t.Fatalf("CountActiveOrdersForAccountStrategy(other) = (%d, %v), want (0, nil)", cnt, err)
		}
		if dup, err := st.HasActiveOrderForAccountStrategyContracts(acc.ID, strat.ID, "sell:AAPL261218P00220000", "2026-12-08"); err != nil || !dup {
			t.Fatalf("HasActiveOrderForAccountStrategyContracts(same strat) = (%v, %v), want (true, nil)", dup, err)
		}
		if dupOther, err := st.HasActiveOrderForAccountStrategyContracts(acc.ID, strat.ID+999, "sell:AAPL261218P00220000", "2026-12-08"); err != nil || dupOther {
			t.Fatalf("HasActiveOrderForAccountStrategyContracts(other strat) = (%v, %v), want (false, nil)", dupOther, err)
		}

		perfs, err := st.GetStrategyPerformance(nil)
		if err != nil || len(perfs) != 1 || perfs[0].FilledOrders != 1 || math.Abs(perfs[0].CreditCollected-500) > 1e-6 {
			t.Fatalf("GetStrategyPerformance(nil) = %+v (err=%v)", perfs, err)
		}
		perfsAcc, err := st.GetStrategyPerformance(&acc.ID)
		if err != nil || len(perfsAcc) != 1 || perfsAcc[0].FilledOrders != 1 || math.Abs(perfsAcc[0].CreditCollected-500) > 1e-6 {
			t.Fatalf("GetStrategyPerformance(&acc.ID) = %+v (err=%v)", perfsAcc, err)
		}
		otherAccID := acc.ID + 999
		perfsOther, err := st.GetStrategyPerformance(&otherAccID)
		if err != nil || len(perfsOther) != 0 {
			t.Fatalf("GetStrategyPerformance(other) = %+v (err=%v), want empty", perfsOther, err)
		}
	})

	t.Run("TradeGroups", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetTradeGroup(999); err != nil || got != nil {
			t.Fatalf("missing GetTradeGroup = (%+v, %v)", got, err)
		}
		if got, err := st.GetTradeGroupByOpenOrderID(999); err != nil || got != nil {
			t.Fatalf("missing GetTradeGroupByOpenOrderID = (%+v, %v)", got, err)
		}

		acc1, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Tradier #1",
			Provider:  "tradier",
			Env:       "sandbox",
			AccountID: "VA1",
			Token:     "T1",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount acc1: %v", err)
		}
		acc2, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name:      "Alpaca #2",
			Provider:  "alpaca",
			Env:       "sandbox",
			AccountID: "PK2",
			Token:     "T2",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount acc2: %v", err)
		}
		strat, err := st.CreateStrategy(StrategyRecord{
			Name:      "SPY Put Spread",
			Structure: "bull_put_spread",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}
		ord, err := st.CreateTradeOrder(TradeOrderRecord{
			StrategyID:        &strat.ID,
			StrategyName:      strat.Name,
			BrokerAccountID:   &acc1.ID,
			BrokerAccountName: acc1.Name,
			BrokerOrderID:     "ord-10",
			Mode:              "sandbox",
			Symbol:            "SPY",
			Structure:         "bull_put_spread",
			Expiration:        "2026-12-18",
			ContractKey:       "sell:SPY261218P00550000|buy:SPY261218P00545000",
			Quantity:          2,
			LimitPrice:        1.20,
			AvgFillPrice:      1.25,
			Status:            "filled",
			OrderIntent:       "open",
		})
		if err != nil {
			t.Fatalf("CreateTradeOrder: %v", err)
		}

		tg1, err := st.CreateTradeGroup(TradeGroupRecord{
			BrokerAccountID:   &acc1.ID,
			BrokerAccountName: acc1.Name,
			StrategyID:        &strat.ID,
			StrategyName:      strat.Name,
			OpenOrderID:       &ord.ID,
			Symbol:            "SPY",
			Structure:         "bull_put_spread",
			Expiration:        "2026-12-18",
			Legs: []SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 550, ContractSymbol: "SPY261218P00550000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 545, ContractSymbol: "SPY261218P00545000", Quantity: 1},
			},
			ContractKey:       ord.ContractKey,
			OpenQuantity:      2,
			RemainingQuantity: 2,
			EntryCredit:       1.25,
			Collateral:        1000,
			Status:            "open",
			Source:            "order",
		})
		if err != nil || tg1.ID == 0 || len(tg1.Legs) != 2 {
			t.Fatalf("CreateTradeGroup tg1 = %+v (err=%v)", tg1, err)
		}

		byOrder, err := st.GetTradeGroupByOpenOrderID(ord.ID)
		if err != nil || byOrder == nil || byOrder.ID != tg1.ID {
			t.Fatalf("GetTradeGroupByOpenOrderID = %+v (err=%v)", byOrder, err)
		}

		tg2, err := st.CreateTradeGroup(TradeGroupRecord{
			BrokerAccountID:   &acc2.ID,
			BrokerAccountName: acc2.Name,
			StrategyName:      "Manual",
			Symbol:            "QQQ",
			Structure:         "csp",
			Expiration:        "2026-12-18",
			Legs:              []SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 480, ContractSymbol: "QQQ261218P00480000", Quantity: 1}},
			ContractKey:       "sell:QQQ261218P00480000",
			OpenQuantity:      1,
			RemainingQuantity: 1,
			EntryCredit:       2.00,
			Collateral:        48000,
			Status:            "open",
			Source:            "claimed",
		})
		if err != nil {
			t.Fatalf("CreateTradeGroup tg2: %v", err)
		}

		byAcc1, err := st.ListTradeGroups(TradeGroupFilter{BrokerAccountID: &acc1.ID})
		if err != nil || len(byAcc1) != 1 || byAcc1[0].ID != tg1.ID {
			t.Fatalf("ListTradeGroups(acc1) = %+v (err=%v)", byAcc1, err)
		}
		byStrat, err := st.ListTradeGroups(TradeGroupFilter{StrategyID: &strat.ID, Status: "open"})
		if err != nil || len(byStrat) != 1 || byStrat[0].ID != tg1.ID {
			t.Fatalf("ListTradeGroups(strat, open) = %+v (err=%v)", byStrat, err)
		}

		activeBeforeClose, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-12-09")
		if err != nil || activeBeforeClose != 1 {
			t.Fatalf("CountActiveOrdersForStrategy before close = (%d, %v), want 1", activeBeforeClose, err)
		}

		closedAt := "2026-12-09T20:00:00Z"
		tg1.RemainingQuantity = 0
		tg1.Collateral = 0
		tg1.RealizedPL = 250
		tg1.Status = "closed"
		tg1.CloseReason = "expired"
		tg1.ClosedAt = &closedAt
		updated, err := st.UpdateTradeGroup(tg1)
		if err != nil || updated.Status != "closed" || updated.RemainingQuantity != 0 || updated.RealizedPL != 250 || updated.ClosedAt == nil {
			t.Fatalf("UpdateTradeGroup = %+v (err=%v)", updated, err)
		}

		activeAfterClose, err := st.CountActiveOrdersForStrategy(strat.ID, "2026-12-09")
		if err != nil || activeAfterClose != 0 {
			t.Fatalf("CountActiveOrdersForStrategy after close = (%d, %v), want 0", activeAfterClose, err)
		}

		openOnly, err := st.ListTradeGroups(TradeGroupFilter{Status: "open"})
		if err != nil || len(openOnly) != 1 || openOnly[0].ID != tg2.ID {
			t.Fatalf("ListTradeGroups(open) = %+v (err=%v)", openOnly, err)
		}
		tgCount, err := st.CountTradeGroups(TradeGroupFilter{Status: "open"})
		if err != nil || tgCount != 1 {
			t.Fatalf("CountTradeGroups(open) = (%d, %v), want 1", tgCount, err)
		}

		if err := st.DeleteTradeGroup(tg2.ID); err != nil {
			t.Fatalf("DeleteTradeGroup: %v", err)
		}
		if err := st.DeleteTradeGroup(tg2.ID); err != ErrNotFound {
			t.Fatalf("expected ErrNotFound on second delete, got %v", err)
		}
	})

	t.Run("ExperimentsLedgerAndEquity", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetExperiment(999); err != nil || got != nil {
			t.Fatalf("missing GetExperiment = (%+v, %v)", got, err)
		}

		exp1, err := st.CreateExperiment(ExperimentRecord{
			Name:         "Run 1",
			Status:       "running",
			FromDate:     "2026-11-01",
			ToDate:       "2026-11-30",
			InitialCash:  100000,
			Commission:   0.65,
			Slippage:     0.5,
			RiskFreeRate: 0.045,
			StrategiesSnapshot: []StrategyRecord{
				{ID: 1, Name: "SPY CSP", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}},
			},
			RiskPolicy: engine.PortfolioRiskSpec{MaxOpenPositions: 2, MaxTradesPerDay: 4},
		})
		if err != nil || exp1.ID == 0 || exp1.Slippage != 0.5 {
			t.Fatalf("CreateExperiment exp1 = %+v (err=%v)", exp1, err)
		}

		exp1.Status = "completed"
		exp1.ScanRuns = 20
		exp1.OrdersFilled = 4
		exp1.InitialEquity = 100000
		exp1.FinalEquity = 101250
		exp1.TotalReturnPct = 1.25
		if err := st.UpdateExperiment(exp1); err != nil {
			t.Fatalf("UpdateExperiment: %v", err)
		}

		gotExp, err := st.GetExperiment(exp1.ID)
		if err != nil || gotExp == nil || gotExp.Status != "completed" || gotExp.FinishedAt == nil || gotExp.FinalEquity != 101250 {
			t.Fatalf("GetExperiment after update = %+v (err=%v)", gotExp, err)
		}

		exp2, err := st.CreateExperiment(ExperimentRecord{
			Name:     "Run 2",
			Status:   "running",
			FromDate: "2026-12-01",
			ToDate:   "2026-12-08",
		})
		if err != nil {
			t.Fatalf("CreateExperiment exp2: %v", err)
		}
		exps, err := st.ListExperiments(1)
		if err != nil || len(exps) != 1 || exps[0].ID != exp2.ID {
			t.Fatalf("ListExperiments(1) = %+v (err=%v)", exps, err)
		}
		expTotal, err := st.CountExperiments()
		if err != nil || expTotal != 2 {
			t.Fatalf("CountExperiments() = (%d, %v), want 2", expTotal, err)
		}
		expsPage2, err := st.ListExperimentsPage(1, 1)
		if err != nil || len(expsPage2) != 1 || expsPage2[0].ID != exp1.ID {
			t.Fatalf("ListExperimentsPage(1, 1) = %+v (err=%v)", expsPage2, err)
		}
		qExps, qExpTotal, err := st.QueryExperiments(ExperimentListQuery{Search: "run 2", Status: "running", Limit: 10})
		if err != nil || qExpTotal != 1 || len(qExps) != 1 || qExps[0].ID != exp2.ID {
			t.Fatalf("QueryExperiments(Search=run 2, Status=running) = (%+v, total=%d, err=%v)", qExps, qExpTotal, err)
		}

		// Save and overwrite ledger events
		if err := st.SaveExperimentLedger(exp1.ID, []LedgerEventRecord{
			{Timestamp: "2026-11-02T15:00:00Z", EventType: "fill", Symbol: "SPY", CashDelta: 250, CashAfter: 100250},
		}); err != nil {
			t.Fatalf("SaveExperimentLedger first: %v", err)
		}
		if err := st.SaveExperimentLedger(exp1.ID, []LedgerEventRecord{
			{Timestamp: "2026-11-02T15:00:00Z", EventType: "fill", Symbol: "SPY", CashDelta: 250, CashAfter: 100250},
			{Timestamp: "2026-11-20T21:00:00Z", EventType: "expiration", Symbol: "SPY", RealizedPLDelta: 250, CashAfter: 100250},
		}); err != nil {
			t.Fatalf("SaveExperimentLedger replace: %v", err)
		}
		ledger, err := st.ListExperimentLedger(exp1.ID)
		if err != nil || len(ledger) != 2 || ledger[1].EventType != "expiration" {
			t.Fatalf("ListExperimentLedger = %+v (err=%v)", ledger, err)
		}
		qLedger, qTotal, err := st.QueryExperimentLedger(exp1.ID, LedgerEventFilter{EventType: "expiration", Symbol: "SPY", SortDir: "desc", Limit: 10, Offset: 0})
		if err != nil || qTotal != 1 || len(qLedger) != 1 || qLedger[0].EventType != "expiration" {
			t.Fatalf("QueryExperimentLedger = (%+v, total=%d, err=%v)", qLedger, qTotal, err)
		}
		qLedgerWin, qWinTotal, err := st.QueryExperimentLedger(exp1.ID, LedgerEventFilter{FromTS: "2026-11-10T00:00:00Z", ToTS: "2026-11-21T00:00:00Z", Limit: 10})
		if err != nil || qWinTotal != 1 || len(qLedgerWin) != 1 || qLedgerWin[0].EventType != "expiration" {
			t.Fatalf("QueryExperimentLedger time window = (%+v, total=%d, err=%v)", qLedgerWin, qWinTotal, err)
		}

		// Save and overwrite equity curve points
		if err := st.SaveExperimentEquityPoints(exp1.ID, []EquityPointRecord{
			{Timestamp: "2026-11-01", TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
		}); err != nil {
			t.Fatalf("SaveExperimentEquityPoints first: %v", err)
		}
		if err := st.SaveExperimentEquityPoints(exp1.ID, []EquityPointRecord{
			{Timestamp: "2026-11-01", TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000},
			{Timestamp: "2026-11-30", TotalEquity: 101250, TotalCash: 101250, OptionBP: 101250, RealizedPL: 1250},
		}); err != nil {
			t.Fatalf("SaveExperimentEquityPoints replace: %v", err)
		}
		pts, err := st.ListExperimentEquityPoints(exp1.ID)
		if err != nil || len(pts) != 2 || pts[1].TotalEquity != 101250 {
			t.Fatalf("ListExperimentEquityPoints = %+v (err=%v)", pts, err)
		}
		eqCounts, err := st.CountExperimentEquityPoints([]int64{exp1.ID, 999999})
		if err != nil || eqCounts[exp1.ID] != 2 || eqCounts[999999] != 0 {
			t.Fatalf("CountExperimentEquityPoints = %+v (err=%v)", eqCounts, err)
		}

		// QueryExperimentTimelineRuns on persisted experiment run
		expTL, err := st.CreateExperiment(ExperimentRecord{
			Name:     "Timeline Pushdown Test",
			Status:   "completed",
			FromDate: "2026-11-01",
			ToDate:   "2026-11-03",
		})
		if err != nil {
			t.Fatalf("CreateExperiment expTL: %v", err)
		}
		run1ID, run2ID := int64(1), int64(2)
		ord1ID, ord2ID := int64(1), int64(2)
		tlClosedTS := "2026-11-01T20:00:00Z"
		if err := st.PersistExperimentRun(expTL.ID, ExperimentRunData{
			Experiment: expTL,
			ScanRuns: []ScanRunRecord{
				{ID: run1ID, TriggerType: "schedule", Status: "completed", StartedAt: "2026-11-01T15:00:00Z"},
				{ID: run2ID, TriggerType: "schedule", Status: "completed", StartedAt: "2026-11-02T15:00:00Z"},
			},
			Signals: []SignalRecord{
				{ID: 1, RunID: run1ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-11-01"},
				{ID: 2, RunID: run2ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-11-02"},
			},
			TradeOrders: []TradeOrderRecord{
				{ID: ord1ID, RunID: &run1ID, Symbol: "SPY", Structure: "bull_put_spread", OrderIntent: "open", Status: "filled"},
				{ID: ord2ID, RunID: &run2ID, Symbol: "SPY", Structure: "bull_put_spread", OrderIntent: "open", Status: "filled"},
			},
			TradeGroups: []TradeGroupRecord{
				{ID: 1, OpenOrderID: &ord1ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-11-01", OpenQuantity: 1, EntryCredit: 1.0, RealizedPL: 100, Status: "expired", CloseReason: "expired", OpenedAt: "2026-11-01T15:00:00Z", ClosedAt: &tlClosedTS},
				{ID: 2, OpenOrderID: &ord2ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-11-02", OpenQuantity: 1, EntryCredit: 1.0, RealizedPL: -200, Status: "closed", CloseReason: "delta_exit", OpenedAt: "2026-11-02T15:00:00Z", ClosedAt: &tlClosedTS},
			},
		}); err != nil {
			t.Fatalf("PersistExperimentRun expTL: %v", err)
		}
		tlRuns, tlTotal, tlTotalAll, err := st.QueryExperimentTimelineRuns(expTL.ID, ExperimentTimelineRunQuery{
			Filter:  "losers",
			SortBy:  "realized_pl",
			SortDir: "asc",
			Limit:   10,
		})
		if err != nil || tlTotal != 1 || tlTotalAll != 2 || len(tlRuns) != 1 {
			t.Fatalf("QueryExperimentTimelineRuns losers = (len=%d, total=%d, totalAll=%d, err=%v)", len(tlRuns), tlTotal, tlTotalAll, err)
		}
		tlPage, tlPageTotal, _, err := st.QueryExperimentTimelineRuns(expTL.ID, ExperimentTimelineRunQuery{
			SortBy:  "realized_pl",
			SortDir: "desc",
			Limit:   1,
			Offset:  0,
		})
		if err != nil || tlPageTotal != 2 || len(tlPage) != 1 {
			t.Fatalf("QueryExperimentTimelineRuns page = (len=%d, total=%d, err=%v)", len(tlPage), tlPageTotal, err)
		}
		if err := st.DeleteExperiment(expTL.ID); err != nil {
			t.Fatalf("DeleteExperiment expTL: %v", err)
		}

		// DeleteExperiment cascades to ledger and equity points
		if err := st.DeleteExperiment(exp1.ID); err != nil {
			t.Fatalf("DeleteExperiment: %v", err)
		}
		if got, err := st.GetExperiment(exp1.ID); err != nil || got != nil {
			t.Fatalf("GetExperiment after delete = (%+v, %v)", got, err)
		}
		if ledgerAfter, err := st.ListExperimentLedger(exp1.ID); err != nil || len(ledgerAfter) != 0 {
			t.Fatalf("expected empty ledger after DeleteExperiment, got %+v (err=%v)", ledgerAfter, err)
		}
		if ptsAfter, err := st.ListExperimentEquityPoints(exp1.ID); err != nil || len(ptsAfter) != 0 {
			t.Fatalf("expected empty equity points after DeleteExperiment, got %+v (err=%v)", ptsAfter, err)
		}

		// FailInterruptedExperiments marks leftover running/queued experiments as failed while keeping completed ones.
		expQueued, err := st.CreateExperiment(ExperimentRecord{
			Name:     "Queued Leftover",
			Status:   "queued",
			FromDate: "2026-11-01",
			ToDate:   "2026-11-30",
		})
		if err != nil {
			t.Fatalf("CreateExperiment expQueued: %v", err)
		}
		expDone, err := st.CreateExperiment(ExperimentRecord{
			Name:     "Completed Kept",
			Status:   "completed",
			FromDate: "2026-11-01",
			ToDate:   "2026-11-30",
		})
		if err != nil {
			t.Fatalf("CreateExperiment expDone: %v", err)
		}
		nFailed, err := st.FailInterruptedExperiments()
		if err != nil || nFailed != 2 { // exp2 (running) + expQueued (queued)
			t.Fatalf("FailInterruptedExperiments = (%d, %v), want (2, nil)", nFailed, err)
		}
		if got2, err := st.GetExperiment(exp2.ID); err != nil || got2 == nil || got2.Status != "failed" || got2.FinishedAt == nil || got2.ErrorMsg == "" {
			t.Fatalf("expected exp2 marked failed with finished_at and error_msg, got %+v (err=%v)", got2, err)
		}
		if gotQ, err := st.GetExperiment(expQueued.ID); err != nil || gotQ == nil || gotQ.Status != "failed" || gotQ.FinishedAt == nil {
			t.Fatalf("expected expQueued marked failed, got %+v (err=%v)", gotQ, err)
		}
		if gotD, err := st.GetExperiment(expDone.ID); err != nil || gotD == nil || gotD.Status != "completed" {
			t.Fatalf("expected expDone untouched as completed, got %+v (err=%v)", gotD, err)
		}

		// PersistExperimentRun atomically persists in-memory replay artifacts with FK ID remapping.
		expBatch, err := st.CreateExperiment(ExperimentRecord{
			Name:               "Atomic Persist",
			Status:             "running",
			FromDate:           "2026-11-01",
			ToDate:             "2026-11-02",
			StrategiesSnapshot: []StrategyRecord{{ID: 1, Name: "Ad-hoc BPS"}},
		})
		if err != nil {
			t.Fatalf("CreateExperiment expBatch: %v", err)
		}
		stratID := int64(1)
		memRunID := int64(10)
		memSigID := int64(20)
		memOpenOrdID := int64(30)
		memGroupID := int64(40)
		finTS := "2026-11-01T14:35:00Z"
		closedTS := "2026-11-01T19:00:00Z"
		if err := st.PersistExperimentRun(expBatch.ID, ExperimentRunData{
			Experiment: ExperimentRecord{
				ID:            expBatch.ID,
				Status:        "completed",
				ScanRuns:      1,
				TotalSignals:  1,
				OrdersPlaced:  2,
				OrdersFilled:  2,
				InitialEquity: 100000,
				FinalEquity:   100050,
				RealizedPL:    50,
			},
			ScanRuns: []ScanRunRecord{
				{ID: memRunID, TriggerType: "replay", StrategyID: &stratID, Mode: "replay", Status: "completed", SignalCount: 1, OrderCount: 1, DiagnosticsJSON: `{"ok":true}`, StartedAt: "2026-11-01 14:30:00", FinishedAt: &finTS},
			},
			Signals: []SignalRecord{
				{ID: memSigID, StrategyID: &stratID, RunID: memRunID, Symbol: "SPY", Structure: "csp", Expiration: "2026-11-01", Strike: 500, NetCredit: 1.0, SufficientBP: true},
			},
			TradeOrders: []TradeOrderRecord{
				{ID: memOpenOrdID, StrategyID: &stratID, SignalID: &memSigID, RunID: &memRunID, Symbol: "SPY", Structure: "csp", Expiration: "2026-11-01", Quantity: 1, FilledQuantity: 1, OrderType: "market", AvgFillPrice: 1.0, Status: "filled", OrderIntent: "open", FilledAt: &finTS},
				{ID: 31, StrategyID: &stratID, TradeGroupID: &memGroupID, Symbol: "SPY", Structure: "csp", Expiration: "2026-11-01", Quantity: 1, FilledQuantity: 1, OrderType: "market", AvgFillPrice: 0.5, Status: "filled", OrderIntent: "close", TriggerSource: "auto_tp", FilledAt: &closedTS},
			},
			TradeGroups: []TradeGroupRecord{
				{ID: memGroupID, StrategyID: &stratID, OpenOrderID: &memOpenOrdID, Symbol: "SPY", Structure: "csp", Expiration: "2026-11-01", OpenQuantity: 1, RemainingQuantity: 0, EntryCredit: 1.0, RealizedPL: 50, PeakProfitFrac: 0.5, Status: "closed", CloseReason: "take_profit", OpenedAt: "2026-11-01 14:30:00", ClosedAt: &closedTS},
			},
			Ledger: []LedgerEventRecord{
				{Timestamp: "2026-11-01T14:30:00Z", EventType: "fill", Symbol: "SPY", Quantity: 1, CashDelta: 100, CashAfter: 100100},
			},
			EquityPoints: []EquityPointRecord{
				{Timestamp: "2026-11-01T20:00:00Z", TotalEquity: 100050, TotalCash: 100050, RealizedPL: 50},
			},
		}); err != nil {
			t.Fatalf("PersistExperimentRun: %v", err)
		}
		gotBatch, err := st.GetExperiment(expBatch.ID)
		if err != nil || gotBatch == nil || gotBatch.Status != "completed" || gotBatch.FinalEquity != 100050 {
			t.Fatalf("GetExperiment after PersistExperimentRun = %+v (err=%v)", gotBatch, err)
		}
		if ledger, err := st.ListExperimentLedger(expBatch.ID); err != nil || len(ledger) != 1 {
			t.Fatalf("ListExperimentLedger = (%d, %v), want 1", len(ledger), err)
		}
		if pts, err := st.ListExperimentEquityPoints(expBatch.ID); err != nil || len(pts) != 1 {
			t.Fatalf("ListExperimentEquityPoints = (%d, %v), want 1", len(pts), err)
		}

		// Verify all explicit experiment artifact query methods directly on Store.
		expRuns, err := st.ListExperimentScanRuns(expBatch.ID, 10)
		if err != nil || len(expRuns) != 1 || expRuns[0].StrategyName != "Ad-hoc BPS" {
			t.Fatalf("ListExperimentScanRuns = (%+v, %v), want 1 with StrategyName=Ad-hoc BPS", expRuns, err)
		}
		expSigs, expSigTotal, err := st.QueryExperimentSignals(expBatch.ID, SignalFilter{Symbol: "SPY"})
		if err != nil || len(expSigs) != 1 || expSigTotal != 1 || expSigs[0].StrategyName != "Ad-hoc BPS" {
			t.Fatalf("QueryExperimentSignals = (%+v, total=%d, %v), want 1 with StrategyName=Ad-hoc BPS", expSigs, expSigTotal, err)
		}
		gotExpSig, err := st.GetExperimentSignal(expBatch.ID, expSigs[0].ID)
		if err != nil || gotExpSig == nil || gotExpSig.ID != expSigs[0].ID {
			t.Fatalf("GetExperimentSignal = (%+v, %v)", gotExpSig, err)
		}
		if wrongExpSig, err := st.GetExperimentSignal(expBatch.ID+999, expSigs[0].ID); err != nil || wrongExpSig != nil {
			t.Fatalf("GetExperimentSignal cross-exp = (%+v, %v), want (nil, nil)", wrongExpSig, err)
		}
		expOrders, expOrdTotal, err := st.QueryExperimentOrders(expBatch.ID, TradeOrderFilter{Limit: 10})
		if err != nil || len(expOrders) != 2 || expOrdTotal != 2 {
			t.Fatalf("QueryExperimentOrders = (%d, total=%d, %v), want 2", len(expOrders), expOrdTotal, err)
		}
		gotExpOrd, err := st.GetExperimentOrder(expBatch.ID, expOrders[0].ID)
		if err != nil || gotExpOrd == nil || gotExpOrd.ID != expOrders[0].ID {
			t.Fatalf("GetExperimentOrder = (%+v, %v)", gotExpOrd, err)
		}
		if wrongExpOrd, err := st.GetExperimentOrder(expBatch.ID+999, expOrders[0].ID); err != nil || wrongExpOrd != nil {
			t.Fatalf("GetExperimentOrder cross-exp = (%+v, %v), want (nil, nil)", wrongExpOrd, err)
		}
		expGroups, err := st.ListExperimentTradeGroups(expBatch.ID, TradeGroupFilter{Limit: 10})
		if err != nil || len(expGroups) != 1 {
			t.Fatalf("ListExperimentTradeGroups = (%d, %v), want 1", len(expGroups), err)
		}
		gotExpGrp, err := st.GetExperimentTradeGroup(expBatch.ID, expGroups[0].ID)
		if err != nil || gotExpGrp == nil || gotExpGrp.ID != expGroups[0].ID {
			t.Fatalf("GetExperimentTradeGroup = (%+v, %v)", gotExpGrp, err)
		}
		if wrongExpGrp, err := st.GetExperimentTradeGroup(expBatch.ID+999, expGroups[0].ID); err != nil || wrongExpGrp != nil {
			t.Fatalf("GetExperimentTradeGroup cross-exp = (%+v, %v), want (nil, nil)", wrongExpGrp, err)
		}
	})

	t.Run("TreasuryYieldCurves", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetLatestTreasuryCurve(); err != nil || got != nil {
			t.Fatalf("empty GetLatestTreasuryCurve = (%+v, %v)", got, err)
		}
		if err := st.SaveTreasuryCurves([]TreasuryCurveRecord{
			{AsOf: "2026-12-04", Source: "us_treasury", PointsJSON: `[{"days":30,"rate":0.043}]`, FetchedAt: "2026-12-08T12:00:00Z"},
			{AsOf: "2026-12-07", Source: "us_treasury", PointsJSON: `[{"days":30,"rate":0.042}]`, FetchedAt: "2026-12-08T12:00:00Z"},
		}); err != nil {
			t.Fatalf("SaveTreasuryCurves: %v", err)
		}
		if got, err := st.GetTreasuryCurveOnOrBefore("2026-12-06"); err != nil || got == nil || got.AsOf != "2026-12-04" {
			t.Fatalf("GetTreasuryCurveOnOrBefore weekend = %+v (err=%v)", got, err)
		}
		if list, err := st.ListTreasuryCurves("2026-12-05", "", 1); err != nil || len(list) != 1 || list[0].AsOf != "2026-12-07" {
			t.Fatalf("ListTreasuryCurves = %+v (err=%v)", list, err)
		}
	})

	t.Run("AccountEquitySnapshotsAndRealizedPL", func(t *testing.T) {
		st := newStore(t)
		acc, err := st.CreateBrokerAccount(BrokerAccountRecord{
			Name: "Snap Account", Provider: "alpaca", Env: "sandbox", AccountID: "PA-SNAP", Token: "tok",
		})
		if err != nil {
			t.Fatalf("CreateBrokerAccount: %v", err)
		}
		if _, err := st.CreateTradeGroup(TradeGroupRecord{
			BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "csp", OpenQuantity: 1, RemainingQuantity: 0, RealizedPL: 120.5, Status: "closed",
		}); err != nil {
			t.Fatalf("CreateTradeGroup 1: %v", err)
		}
		if _, err := st.CreateTradeGroup(TradeGroupRecord{
			BrokerAccountID: &acc.ID, Symbol: "QQQ", Structure: "csp", OpenQuantity: 1, RemainingQuantity: 1, RealizedPL: -20.5, Status: "open",
		}); err != nil {
			t.Fatalf("CreateTradeGroup 2: %v", err)
		}
		rpl, err := st.GetAccountRealizedPL(acc.ID)
		if err != nil || math.Abs(rpl-100.0) > 1e-6 {
			t.Fatalf("GetAccountRealizedPL = (%v, %v), want 100.0", rpl, err)
		}
		for _, d := range []string{"2026-06-08", "2026-06-09", "2026-06-10"} {
			if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
				BrokerAccountID: acc.ID, TradingDate: d, TotalEquity: 100000, RealizedPL: rpl,
			}); err != nil {
				t.Fatalf("UpsertAccountEquitySnapshot(%s): %v", d, err)
			}
		}
		snaps, err := st.ListAccountEquitySnapshots(acc.ID, "", "", 2)
		if err != nil || len(snaps) != 2 || snaps[0].TradingDate != "2026-06-09" || snaps[1].TradingDate != "2026-06-10" || math.Abs(snaps[1].RealizedPL-100.0) > 1e-6 {
			t.Fatalf("ListAccountEquitySnapshots(limit=2) = %+v (err=%v)", snaps, err)
		}
	})

	t.Run("Portfolios", func(t *testing.T) {
		st := newStore(t)

		if got, err := st.GetPortfolio(999); err != nil || got != nil {
			t.Fatalf("missing GetPortfolio = (%+v, %v), want (nil, nil)", got, err)
		}
		if emptyCounts, err := st.CountPortfolioEquityPoints(nil); err != nil || len(emptyCounts) != 0 {
			t.Fatalf("CountPortfolioEquityPoints(nil) = (%+v, %v)", emptyCounts, err)
		}

		bench1 := 0.5
		bench2 := -0.25
		p1, err := st.CreatePortfolio(PortfolioRecord{
			Name:            "Core Income Blend",
			Notes:           "60/40 IC + Strangle",
			BenchmarkSymbol: "SPY",
			DateAlignment:   "overlap",
			WeightingMode:   "manual",
			FromDate:        "2026-01-02",
			ToDate:          "2026-01-03",
			InitialCapital:  100000,
			ConfigJSON:      `{"weighting_mode":"manual"}`,
			SummaryJSON:     `{"total_return_pct":1.5}`,
		}, []PortfolioEquityPointRecord{
			{TradingDate: "2026-01-02", TotalEquity: 100500, DailyReturn: 0.005, CumReturnPct: 0.5, DrawdownPct: 0, BenchmarkCumReturnPct: &bench1},
			{TradingDate: "2026-01-03", TotalEquity: 101500, DailyReturn: 0.00995, CumReturnPct: 1.5, DrawdownPct: 0, BenchmarkCumReturnPct: &bench2},
		})
		if err != nil || p1.ID <= 0 || p1.CreatedAt == "" {
			t.Fatalf("CreatePortfolio p1 = %+v (err=%v)", p1, err)
		}

		p2, err := st.CreatePortfolio(PortfolioRecord{
			Name:            "Equal Weight",
			BenchmarkSymbol: "QQQ",
			DateAlignment:   "union",
			WeightingMode:   "equal",
			FromDate:        "2026-01-02",
			ToDate:          "2026-01-02",
			InitialCapital:  50000,
		}, []PortfolioEquityPointRecord{
			{TradingDate: "2026-01-02", TotalEquity: 50250, DailyReturn: 0.005, CumReturnPct: 0.5, DrawdownPct: 0},
		})
		if err != nil || p2.ID <= p1.ID {
			t.Fatalf("CreatePortfolio p2 = %+v (err=%v)", p2, err)
		}

		got, err := st.GetPortfolio(p1.ID)
		if err != nil || got == nil || got.Name != "Core Income Blend" || got.Notes != "60/40 IC + Strangle" || got.BenchmarkSymbol != "SPY" {
			t.Fatalf("GetPortfolio = %+v (err=%v)", got, err)
		}

		list, err := st.ListPortfolios(10)
		if err != nil || len(list) != 2 || list[0].ID != p2.ID || list[1].ID != p1.ID {
			t.Fatalf("ListPortfolios = %+v (err=%v)", list, err)
		}

		qPortAsc, err := st.QueryPortfolios(PortfolioListQuery{SortBy: "created_at", SortDir: "asc", Limit: 10})
		if err != nil || len(qPortAsc) != 2 || qPortAsc[0].ID != p1.ID {
			t.Fatalf("QueryPortfolios(created_at asc) = %+v (err=%v)", qPortAsc, err)
		}
		qPortSharpe, err := st.QueryPortfolios(PortfolioListQuery{SortBy: "sharpe_ratio", SortDir: "desc", Limit: 10})
		if err != nil || len(qPortSharpe) != 2 {
			t.Fatalf("QueryPortfolios(sharpe_ratio desc) = %+v (err=%v)", qPortSharpe, err)
		}

		// QueryExperiments contract: SQL-pushed sorting, min_trades, status, and sinking incomplete/zero-trade rows.
		pfLow := 1.5
		eLow, err := st.CreateExperiment(ExperimentRecord{
			Name: "ExpLowSharpe", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
			ClosedTrades: 20, Wins: 12, Losses: 8, WinRate: 0.6, ProfitFactor: &pfLow, SharpeRatio: 1.2, CalmarRatio: 5.0, RoMCPct: 80, MaxDrawdownUSD: 300,
		})
		if err != nil {
			t.Fatalf("CreateExperiment eLow: %v", err)
		}
		eHigh, err := st.CreateExperiment(ExperimentRecord{
			Name: "ExpHighSharpeInfPF", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
			ClosedTrades: 10, Wins: 10, Losses: 0, WinRate: 1.0, ProfitFactor: nil, ProfitFactorInfinite: true, SharpeRatio: 3.1, CalmarRatio: 2.0, RoMCPct: 210, MaxDrawdownUSD: 120,
		})
		if err != nil {
			t.Fatalf("CreateExperiment eHigh: %v", err)
		}
		eZeroTrades, err := st.CreateExperiment(ExperimentRecord{
			Name: "ExpZeroTrades", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
			ClosedTrades: 0, TotalReturnPct: 50,
		})
		if err != nil {
			t.Fatalf("CreateExperiment eZeroTrades: %v", err)
		}
		qExps, qTotal, err := st.QueryExperiments(ExperimentListQuery{Status: "completed", MinTrades: 15, SortBy: "sharpe_ratio", SortDir: "desc", Limit: 10})
		if err != nil || qTotal != 1 || len(qExps) != 1 || qExps[0].ID != eLow.ID {
			t.Fatalf("QueryExperiments(min_trades=15) = (%+v, total=%d, err=%v)", qExps, qTotal, err)
		}
		qExpsPF, _, err := st.QueryExperiments(ExperimentListQuery{Status: "completed", SortBy: "profit_factor", SortDir: "desc", Limit: 10})
		if err != nil || len(qExpsPF) < 3 || qExpsPF[0].ID != eHigh.ID {
			t.Fatalf("QueryExperiments(profit_factor desc) expected inf-PF eHigh first, got %+v (err=%v)", qExpsPF, err)
		}
		// Zero-trade row must sink behind rows with trades even on asc max_drawdown_usd.
		qExpsDD, _, err := st.QueryExperiments(ExperimentListQuery{Status: "completed", SortBy: "max_drawdown_usd", SortDir: "asc", Limit: 10})
		if err != nil || len(qExpsDD) < 3 || qExpsDD[0].ID != eHigh.ID || qExpsDD[len(qExpsDD)-1].ID != eZeroTrades.ID {
			t.Fatalf("QueryExperiments(max_drawdown_usd asc) expected eHigh first and eZeroTrades sunk, got %+v (err=%v)", qExpsDD, err)
		}
		qExpsCalmar, _, err := st.QueryExperiments(ExperimentListQuery{Status: "completed", SortBy: "calmar_ratio", SortDir: "desc", Limit: 10})
		if err != nil || len(qExpsCalmar) < 3 || qExpsCalmar[0].ID != eLow.ID || qExpsCalmar[len(qExpsCalmar)-1].ID != eZeroTrades.ID {
			t.Fatalf("QueryExperiments(calmar_ratio desc) expected eLow first and eZeroTrades sunk, got %+v (err=%v)", qExpsCalmar, err)
		}
		_ = st.DeleteExperiment(eLow.ID)
		_ = st.DeleteExperiment(eHigh.ID)
		_ = st.DeleteExperiment(eZeroTrades.ID)

		// Experiment tags, metadata immutability, AND filtering, batch tags & batch delete contract.
		tExp1, err := st.CreateExperiment(ExperimentRecord{
			Name: "Tag Exp 1", Tags: []string{" SPY ", "0DTE", "spy"}, Status: "running",
			FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
		})
		if err != nil {
			t.Fatalf("CreateExperiment tExp1: %v", err)
		}
		if len(tExp1.Tags) != 2 || tExp1.Tags[0] != "0dte" || tExp1.Tags[1] != "spy" {
			t.Fatalf("tExp1 normalized tags = %v, want [0dte spy]", tExp1.Tags)
		}
		tExp2, err := st.CreateExperiment(ExperimentRecord{
			Name: "Tag Exp 2", Tags: []string{"spy", "baseline"}, Status: "completed",
			FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
		})
		if err != nil {
			t.Fatalf("CreateExperiment tExp2: %v", err)
		}
		// Rename & retag while running; subsequent UpdateExperiment & PersistExperimentRun must NOT overwrite name or tags.
		newName := "Renamed While Running"
		newTags := []string{"0dte", "spy", "v2"}
		updatedMeta, err := st.UpdateExperimentMetadata(tExp1.ID, &newName, &newTags)
		if err != nil || updatedMeta == nil || updatedMeta.Name != newName || len(updatedMeta.Tags) != 3 {
			t.Fatalf("UpdateExperimentMetadata = (%+v, %v)", updatedMeta, err)
		}
		if _, err := st.UpdateExperimentMetadata(999999, &newName, nil); err != ErrNotFound {
			t.Fatalf("UpdateExperimentMetadata missing id = %v, want ErrNotFound", err)
		}
		tExp1.Status = "completed"
		tExp1.RealizedPL = 420
		if err := st.UpdateExperiment(tExp1); err != nil {
			t.Fatalf("UpdateExperiment after rename: %v", err)
		}
		afterFinish, err := st.GetExperiment(tExp1.ID)
		if err != nil || afterFinish == nil || afterFinish.Name != newName || len(afterFinish.Tags) != 3 || afterFinish.RealizedPL != 420 {
			t.Fatalf("GetExperiment after UpdateExperiment = (%+v, %v), expected preserved name/tags", afterFinish, err)
		}
		if err := st.PersistExperimentRun(tExp1.ID, ExperimentRunData{Experiment: tExp1}); err != nil {
			t.Fatalf("PersistExperimentRun after rename: %v", err)
		}
		afterPersist, err := st.GetExperiment(tExp1.ID)
		if err != nil || afterPersist == nil || afterPersist.Name != newName || len(afterPersist.Tags) != 3 {
			t.Fatalf("GetExperiment after PersistExperimentRun = (%+v, %v), expected preserved name/tags", afterPersist, err)
		}

		// ListExperimentTags counts & ordering.
		tagCounts, err := st.ListExperimentTags()
		if err != nil || len(tagCounts) != 4 || tagCounts[0].Tag != "spy" || tagCounts[0].Count != 2 {
			t.Fatalf("ListExperimentTags = (%+v, %v), want spy=2 first", tagCounts, err)
		}

		// QueryExperiments AND tag filter semantics.
		bySpy, spyTotal, err := st.QueryExperiments(ExperimentListQuery{Tags: []string{"SPY"}, Limit: 10})
		if err != nil || spyTotal != 2 || len(bySpy) != 2 {
			t.Fatalf("QueryExperiments(tags=[SPY]) = (%d, total=%d, err=%v), want 2", len(bySpy), spyTotal, err)
		}
		byBoth, bothTotal, err := st.QueryExperiments(ExperimentListQuery{Tags: []string{"spy", "v2"}, Limit: 10})
		if err != nil || bothTotal != 1 || len(byBoth) != 1 || byBoth[0].ID != tExp1.ID || len(byBoth[0].Tags) != 3 {
			t.Fatalf("QueryExperiments(tags=[spy,v2]) = (%+v, total=%d, err=%v)", byBoth, bothTotal, err)
		}
		byDisjoint, disjointTotal, err := st.QueryExperiments(ExperimentListQuery{Tags: []string{"baseline", "v2"}, Limit: 10})
		if err != nil || disjointTotal != 0 || len(byDisjoint) != 0 {
			t.Fatalf("QueryExperiments(tags=[baseline,v2]) = (%+v, total=%d, err=%v), want 0", byDisjoint, disjointTotal, err)
		}

		// BatchUpdateExperimentTags: add + remove atomically, ignoring missing IDs.
		batchUpdated, err := st.BatchUpdateExperimentTags([]int64{tExp1.ID, tExp2.ID, 999999}, []string{"reviewed"}, []string{"v2"})
		if err != nil || len(batchUpdated) != 2 {
			t.Fatalf("BatchUpdateExperimentTags = (%v, %v), want 2 ids", batchUpdated, err)
		}
		got1, _ := st.GetExperiment(tExp1.ID)
		got2, _ := st.GetExperiment(tExp2.ID)
		if got1 == nil || got2 == nil {
			t.Fatalf("GetExperiment after batch tags returned nil")
		}
		if len(got1.Tags) != 3 || got1.Tags[0] != "0dte" || got1.Tags[1] != "reviewed" || got1.Tags[2] != "spy" {
			t.Fatalf("got1.Tags = %v, want [0dte reviewed spy]", got1.Tags)
		}
		if len(got2.Tags) != 3 || got2.Tags[0] != "baseline" || got2.Tags[1] != "reviewed" || got2.Tags[2] != "spy" {
			t.Fatalf("got2.Tags = %v, want [baseline reviewed spy]", got2.Tags)
		}

		// BatchDeleteExperiments: deletes both and cleans up experiment_tags.
		batchDeleted, err := st.BatchDeleteExperiments([]int64{tExp1.ID, tExp2.ID, 999999})
		if err != nil || len(batchDeleted) != 2 {
			t.Fatalf("BatchDeleteExperiments = (%v, %v), want 2 ids", batchDeleted, err)
		}
		if got, err := st.GetExperiment(tExp1.ID); err != nil || got != nil {
			t.Fatalf("tExp1 should be deleted, got (%+v, %v)", got, err)
		}
		if tagsAfterDel, err := st.ListExperimentTags(); err != nil || len(tagsAfterDel) != 0 {
			t.Fatalf("ListExperimentTags after batch delete = (%+v, %v), want empty", tagsAfterDel, err)
		}

		// ListExperimentSymbols & QueryExperiments(Symbol) pushdown.
		sExp1, err := st.CreateExperiment(ExperimentRecord{
			Name: "Sym SPY", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-03",
			StrategiesSnapshot: []StrategyRecord{{ID: 1, Name: "S1", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}}},
		})
		if err != nil {
			t.Fatalf("CreateExperiment sExp1: %v", err)
		}
		sExp2, err := st.CreateExperiment(ExperimentRecord{
			Name: "Sym XSP", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-03",
			StrategiesSnapshot: []StrategyRecord{{ID: 1, Name: "S2", Spec: engine.StrategySpec{Symbols: []string{"xsp"}}}},
		})
		if err != nil {
			t.Fatalf("CreateExperiment sExp2: %v", err)
		}
		sExp3, err := st.CreateExperiment(ExperimentRecord{
			Name: "Sym SPY 2", Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-03",
			StrategiesSnapshot: []StrategyRecord{{ID: 1, Name: "S3", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}}},
		})
		if err != nil {
			t.Fatalf("CreateExperiment sExp3: %v", err)
		}
		symCounts, err := st.ListExperimentSymbols()
		if err != nil || len(symCounts) < 2 || symCounts[0].Symbol != "SPY" || symCounts[0].Count < 2 {
			t.Fatalf("ListExperimentSymbols = (%+v, %v), want SPY first with count >= 2", symCounts, err)
		}
		xspList, xspTotal, err := st.QueryExperiments(ExperimentListQuery{Symbol: "xsp", Limit: 10})
		if err != nil || xspTotal != 1 || len(xspList) != 1 || xspList[0].ID != sExp2.ID {
			t.Fatalf("QueryExperiments(Symbol=xsp) = (%+v, total=%d, err=%v), want sExp2", xspList, xspTotal, err)
		}
		noneList, noneTotal, err := st.QueryExperiments(ExperimentListQuery{Symbol: "QQQ", Limit: 10})
		if err != nil || noneTotal != 0 || len(noneList) != 0 {
			t.Fatalf("QueryExperiments(Symbol=QQQ) = (%+v, total=%d, err=%v), want 0", noneList, noneTotal, err)
		}
		if _, err := st.BatchDeleteExperiments([]int64{sExp1.ID, sExp2.ID, sExp3.ID}); err != nil {
			t.Fatalf("BatchDeleteExperiments symbol test cleanup: %v", err)
		}

		pts, err := st.ListPortfolioEquityPoints(p1.ID)
		if err != nil || len(pts) != 2 || pts[0].TradingDate != "2026-01-02" || pts[1].BenchmarkCumReturnPct == nil || *pts[1].BenchmarkCumReturnPct != -0.25 {
			t.Fatalf("ListPortfolioEquityPoints = %+v (err=%v)", pts, err)
		}

		counts, err := st.CountPortfolioEquityPoints([]int64{p1.ID, p2.ID})
		if err != nil || counts[p1.ID] != 2 || counts[p2.ID] != 1 {
			t.Fatalf("CountPortfolioEquityPoints = %+v (err=%v)", counts, err)
		}

		if err := st.DeletePortfolio(p1.ID); err != nil {
			t.Fatalf("DeletePortfolio: %v", err)
		}
		if got, err := st.GetPortfolio(p1.ID); err != nil || got != nil {
			t.Fatalf("GetPortfolio after delete = (%+v, %v), want (nil, nil)", got, err)
		}
		if ptsAfter, err := st.ListPortfolioEquityPoints(p1.ID); err != nil || len(ptsAfter) != 0 {
			t.Fatalf("ListPortfolioEquityPoints after delete = %+v (err=%v)", ptsAfter, err)
		}
	})
}

func TestSQLiteStore_ExtensionsAndExperimentIsolation(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenSQLite(dir)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	if st.DataDir() != dir {
		t.Fatalf("DataDir() = %q, want %q", st.DataDir(), dir)
	}

	// SetClock overrides timestamps; SetClock(nil) restores wall clock.
	fixedNow := time.Date(2026, 11, 15, 14, 30, 0, 0, time.UTC)
	st.SetClock(func() time.Time { return fixedNow })
	liveRun, err := st.CreateScanRun("manual", nil, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun live: %v", err)
	}
	if liveRun.StartedAt != "2026-11-15T14:30:00Z" {
		t.Fatalf("SetClock StartedAt = %q, want 2026-11-15T14:30:00Z", liveRun.StartedAt)
	}
	st.SetClock(nil)

	// Seed live setting, live treasury curve, and live trade order.
	if err := st.SetSetting(KeyRiskFreeRateMode, "auto"); err != nil {
		t.Fatalf("SetSetting live: %v", err)
	}
	if err := st.SaveTreasuryCurves([]TreasuryCurveRecord{
		{AsOf: "2026-11-14", Source: "us_treasury", PointsJSON: `[{"days":30,"rate":0.044}]`, FetchedAt: "2026-11-15T00:00:00Z"},
	}); err != nil {
		t.Fatalf("SaveTreasuryCurves live: %v", err)
	}
	liveStrat, err := st.CreateStrategy(StrategyRecord{
		Name:      "Live Strategy",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("CreateStrategy live: %v", err)
	}

	exp, err := st.CreateExperiment(ExperimentRecord{
		Name:     "Isolated Replay",
		Status:   "running",
		FromDate: "2026-11-01",
		ToDate:   "2026-11-15",
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	snap := []StrategyRecord{
		{ID: 77, Name: "Frozen Strategy", Structure: "cc", Spec: engine.StrategySpec{Symbols: []string{"AAPL"}}},
	}
	_ = liveStrat

	// Persist experiment artifacts into dedicated experiment_* tables and verify physical isolation from live tables.
	if err := st.PersistExperimentRun(exp.ID, ExperimentRunData{
		Experiment: ExperimentRecord{
			ID:                 exp.ID,
			Status:             "completed",
			StrategiesSnapshot: snap,
		},
		ScanRuns: []ScanRunRecord{
			{ID: 1, TriggerType: "replay", StrategyID: &snap[0].ID, Mode: "sim", Status: "completed", SignalCount: 1, StartedAt: fixedNow.Format(time.RFC3339)},
		},
		Signals: []SignalRecord{
			{ID: 1, StrategyID: &snap[0].ID, RunID: 1, Symbol: "AAPL", Structure: "cc", Expiration: "2026-12-18", DTE: 33, Strike: 230, Premium: 2.0, NetCredit: 2.0, AnnualReturn: 0.2, SufficientBP: true},
		},
		TradeOrders: []TradeOrderRecord{
			{ID: 1, StrategyID: &snap[0].ID, StrategyName: "Frozen Strategy", Symbol: "AAPL", Structure: "cc", Expiration: "2026-12-18", ContractKey: "sell:AAPL261218C00230000", Status: "open"},
		},
	}); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	// Live tables must not see experiment runs/signals/orders.
	if liveRuns, err := st.ListScanRuns(10); err != nil || len(liveRuns) != 1 || liveRuns[0].ID != liveRun.ID {
		t.Fatalf("live ListScanRuns leaked experiment run: %+v (err=%v)", liveRuns, err)
	}
	if liveSigs, err := st.ListSignals(SignalFilter{}); err != nil || len(liveSigs) != 0 {
		t.Fatalf("live ListSignals leaked experiment signal: %+v (err=%v)", liveSigs, err)
	}
	if liveOrds, err := st.ListTradeOrders(TradeOrderFilter{Limit: 10}); err != nil || len(liveOrds) != 0 {
		t.Fatalf("live ListTradeOrders leaked experiment order: %+v (err=%v)", liveOrds, err)
	}

	// Experiment query methods return persisted artifacts with strategy_name from snapshot.
	if expRuns, err := st.ListExperimentScanRuns(exp.ID, 10); err != nil || len(expRuns) != 1 || expRuns[0].StrategyName != "Frozen Strategy" {
		t.Fatalf("ListExperimentScanRuns = (%+v, %v), want 1 with Frozen Strategy", expRuns, err)
	}
	if expSigs, total, err := st.QueryExperimentSignals(exp.ID, SignalFilter{}); err != nil || len(expSigs) != 1 || total != 1 || expSigs[0].StrategyName != "Frozen Strategy" {
		t.Fatalf("QueryExperimentSignals = (%+v, total=%d, %v), want 1 with Frozen Strategy", expSigs, total, err)
	}

	// DeleteExperiment removes experiment_* rows while keeping live rows intact.
	if err := st.DeleteExperiment(exp.ID); err != nil {
		t.Fatalf("DeleteExperiment: %v", err)
	}
	if expRuns, err := st.ListExperimentScanRuns(exp.ID, 10); err != nil || len(expRuns) != 0 {
		t.Fatalf("expected 0 exp runs after DeleteExperiment, got %+v (err=%v)", expRuns, err)
	}
	if expSigs, total, err := st.QueryExperimentSignals(exp.ID, SignalFilter{}); err != nil || len(expSigs) != 0 || total != 0 {
		t.Fatalf("expected 0 exp signals after DeleteExperiment, got (%d, total=%d, err=%v)", len(expSigs), total, err)
	}
	if liveRuns, err := st.ListScanRuns(10); err != nil || len(liveRuns) != 1 {
		t.Fatalf("expected live run intact after DeleteExperiment, got %+v (err=%v)", liveRuns, err)
	}

	// Market data download jobs contract
	t.Run("MarketDataJobs", func(t *testing.T) {
		job, err := st.CreateMarketDataJob(MarketDataJobRecord{
			Source:      "manual",
			Symbols:     []string{"spy", "SPY"},
			FromDate:    "2026-11-01",
			ToDate:      "2026-11-30",
			MinDTE:      0,
			MaxDTE:      0,
			Concurrency: 4,
		})
		if err != nil || job.ID == 0 || job.Status != "queued" || len(job.Symbols) != 1 || job.Symbols[0] != "SPY" {
			t.Fatalf("CreateMarketDataJob = %+v (err=%v)", job, err)
		}

		started := "2026-11-01T10:00:00Z"
		job.Status = "running"
		job.StartedAt = &started
		job.TotalUnits = 20
		job.CompletedUnits = 5
		job.BytesWritten = 123456
		job.CostUSD = 0.0312
		job.CurrentItem = "SPY · 2026-11-06 · exp=2026-11-06"
		if err := st.UpdateMarketDataJob(job); err != nil {
			t.Fatalf("UpdateMarketDataJob: %v", err)
		}

		got, err := st.GetMarketDataJob(job.ID)
		if err != nil || got == nil || got.Status != "running" || got.CompletedUnits != 5 || got.BytesWritten != 123456 || got.CostUSD != 0.0312 {
			t.Fatalf("GetMarketDataJob = %+v (err=%v)", got, err)
		}

		list, err := st.ListMarketDataJobs(10)
		if err != nil || len(list) != 1 {
			t.Fatalf("ListMarketDataJobs = %+v (err=%v)", list, err)
		}

		nCanceled, err := st.CancelInterruptedMarketDataJobs()
		if err != nil || nCanceled != 1 {
			t.Fatalf("CancelInterruptedMarketDataJobs = (%d, %v), want (1, nil)", nCanceled, err)
		}
		gotAfter, _ := st.GetMarketDataJob(job.ID)
		if gotAfter == nil || gotAfter.Status != "canceled" || gotAfter.FinishedAt == nil {
			t.Fatalf("expected canceled job after restart recovery, got %+v", gotAfter)
		}

		if err := st.DeleteMarketDataJob(job.ID); err != nil {
			t.Fatalf("DeleteMarketDataJob: %v", err)
		}
		if missing, err := st.GetMarketDataJob(job.ID); err != nil || missing != nil {
			t.Fatalf("expected nil after delete, got (%+v, %v)", missing, err)
		}
	})

	t.Run("AuditDiagnosticsPeakProfitAndEquitySnapshots", func(t *testing.T) {
		st, err := Open(t.TempDir())
		if err != nil {
			t.Fatalf("Open store: %v", err)
		}
		defer st.Close()

		// SaveScanRunDiagnostics
		run, err := st.CreateScanRun("manual", nil, "sandbox")
		if err != nil {
			t.Fatalf("CreateScanRun: %v", err)
		}
		diag := `{"SPY":{"spot":600.5,"skip_reason":"orb not ready"}}`
		if err := st.SaveScanRunDiagnostics(run.ID, diag); err != nil {
			t.Fatalf("SaveScanRunDiagnostics: %v", err)
		}
		gotRun, err := st.GetScanRun(run.ID)
		if err != nil || gotRun == nil || gotRun.DiagnosticsJSON != diag {
			t.Fatalf("GetScanRun diagnostics = %+v (err=%v)", gotRun, err)
		}

		// TradeOrder ChaseCount & FilledAt
		ord, err := st.CreateTradeOrder(TradeOrderRecord{
			Symbol:     "SPY",
			Structure:  "csp",
			LimitPrice: 1.50,
		})
		if err != nil {
			t.Fatalf("CreateTradeOrder: %v", err)
		}
		if err := st.UpdateTradeOrderReplacement(ord.ID, "ord-rep-1", 1.45); err != nil {
			t.Fatalf("UpdateTradeOrderReplacement: %v", err)
		}
		if err := st.UpdateTradeOrderStatus(ord.ID, "filled", 1, 1.46, "", "", nil); err != nil {
			t.Fatalf("UpdateTradeOrderStatus: %v", err)
		}
		gotOrd, err := st.GetTradeOrder(ord.ID)
		if err != nil || gotOrd == nil || gotOrd.ChaseCount != 1 || gotOrd.FilledAt == nil || *gotOrd.FilledAt == "" {
			t.Fatalf("GetTradeOrder chase/filled_at = %+v (err=%v)", gotOrd, err)
		}

		// UpdateTradeOrderStatus stores the broker fill timestamp and fill risk in one write, preserving filled_at.
		ordAt, err := st.CreateTradeOrder(TradeOrderRecord{
			Symbol:     "SPY",
			Structure:  "bull_put_spread",
			LimitPrice: 1.00,
		})
		if err != nil {
			t.Fatalf("CreateTradeOrder(fill ts): %v", err)
		}
		wantFillTS := "2026-06-10T15:32:00Z"
		if err := st.UpdateTradeOrderStatus(ordAt.ID, "filled", 1, 1.00, "", wantFillTS, &TradeOrderRisk{Collateral: 455, MaxProfit: 45, MaxLoss: 455}); err != nil {
			t.Fatalf("UpdateTradeOrderStatus: %v", err)
		}
		gotAt, err := st.GetTradeOrder(ordAt.ID)
		if err != nil || gotAt == nil || gotAt.FilledAt == nil || *gotAt.FilledAt != wantFillTS || gotAt.Collateral != 455 || gotAt.MaxProfit != 45 || gotAt.MaxLoss != 455 {
			t.Fatalf("GetTradeOrder after UpdateTradeOrderStatus = %+v (err=%v)", gotAt, err)
		}
		if err := st.UpdateTradeOrderStatus(ordAt.ID, "filled", 1, 1.05, "", "2026-06-10T15:35:00Z", nil); err != nil {
			t.Fatalf("UpdateTradeOrderStatus(second): %v", err)
		}
		gotAt2, err := st.GetTradeOrder(ordAt.ID)
		if err != nil || gotAt2 == nil || gotAt2.FilledAt == nil || *gotAt2.FilledAt != wantFillTS || gotAt2.AvgFillPrice != 1.05 || gotAt2.Collateral != 455 || gotAt2.MaxProfit != 45 || gotAt2.MaxLoss != 455 {
			t.Fatalf("GetTradeOrder filled_at/risk must be preserved: %+v (err=%v)", gotAt2, err)
		}

		// TradeGroup PeakProfitFrac, StrategySpecJSON, ExitSnapshotJSON, GetAccountRealizedPL
		accID := int64(1)
		tg, err := st.CreateTradeGroup(TradeGroupRecord{
			BrokerAccountID:   &accID,
			Symbol:            "SPY",
			Structure:         "csp",
			OpenQuantity:      1,
			RemainingQuantity: 0,
			EntryCredit:       1.46,
			RealizedPL:        146.0,
			Status:            "closed",
			StrategySpecJSON:  `{"symbols":["SPY"]}`,
		})
		if err != nil {
			t.Fatalf("CreateTradeGroup: %v", err)
		}
		if err := st.UpdateTradeGroupPeakProfit(tg.ID, 0.42); err != nil {
			t.Fatalf("UpdateTradeGroupPeakProfit: %v", err)
		}
		if err := st.UpdateTradeGroupPeakProfit(999999, 0.50); !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateTradeGroupPeakProfit missing err = %v, want ErrNotFound", err)
		}
		gotTG, err := st.GetTradeGroup(tg.ID)
		if err != nil || gotTG == nil || gotTG.PeakProfitFrac != 0.42 || gotTG.StrategySpecJSON != `{"symbols":["SPY"]}` {
			t.Fatalf("GetTradeGroup peak/spec = %+v (err=%v)", gotTG, err)
		}
		if sumRPL, err := st.GetAccountRealizedPL(accID); err != nil || math.Abs(sumRPL-146.0) > 1e-6 {
			t.Fatalf("GetAccountRealizedPL = (%v, %v), want 146.0", sumRPL, err)
		}

		// AccountEquitySnapshots upsert & newest-limit ascending range list
		if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
			BrokerAccountID: 1,
			TradingDate:     "2026-06-08",
			TotalEquity:     100100,
			TotalCash:       95000,
			OptionBP:        95000,
			UnrealizedPL:    100,
			RealizedPL:      0,
		}); err != nil {
			t.Fatalf("UpsertAccountEquitySnapshot d1: %v", err)
		}
		if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
			BrokerAccountID: 1,
			TradingDate:     "2026-06-09",
			TotalEquity:     100300,
			TotalCash:       95000,
			OptionBP:        95000,
			UnrealizedPL:    300,
			RealizedPL:      0,
		}); err != nil {
			t.Fatalf("UpsertAccountEquitySnapshot d2: %v", err)
		}
		if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
			BrokerAccountID: 1,
			TradingDate:     "2026-06-10",
			TotalEquity:     100500,
			TotalCash:       95000,
			OptionBP:        95000,
			UnrealizedPL:    200,
			RealizedPL:      300,
		}); err != nil {
			t.Fatalf("UpsertAccountEquitySnapshot 1: %v", err)
		}
		// Upsert same (account, date) updates in place.
		if err := st.UpsertAccountEquitySnapshot(AccountEquitySnapshotRecord{
			BrokerAccountID: 1,
			TradingDate:     "2026-06-10",
			TotalEquity:     100800,
			TotalCash:       95300,
			OptionBP:        95300,
			UnrealizedPL:    500,
			RealizedPL:      300,
		}); err != nil {
			t.Fatalf("UpsertAccountEquitySnapshot 2: %v", err)
		}
		snaps, err := st.ListAccountEquitySnapshots(1, "2026-06-01", "2026-06-30", 2)
		if err != nil || len(snaps) != 2 || snaps[0].TradingDate != "2026-06-09" || snaps[1].TradingDate != "2026-06-10" || snaps[1].TotalEquity != 100800 {
			t.Fatalf("ListAccountEquitySnapshots(limit=2 newest asc) = %+v (err=%v)", snaps, err)
		}
	})
}
