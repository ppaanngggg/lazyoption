package store

import (
	"math"
	"testing"
	"time"

	"lazyoption/internal/engine"
)

func TestReplayStore_ExecutionStoreParityWithSQLite(t *testing.T) {
	now := time.Date(2026, 5, 4, 14, 30, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	strats := []StrategyRecord{
		{
			ID:        1,
			Name:      "0DTE IC",
			Structure: "iron_condor",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
		},
	}

	rs := NewReplayStore(strats, clock)

	// 1. Frozen strategies
	gotStrats, err := rs.ListStrategies()
	if err != nil || len(gotStrats) != 1 {
		t.Fatalf("ListStrategies = (%+v, %v)", gotStrats, err)
	}
	if got, err := rs.GetStrategy(1); err != nil || got == nil || got.Name != "0DTE IC" {
		t.Fatalf("GetStrategy(1) = (%+v, %v)", got, err)
	}
	if got, err := rs.GetStrategy(999); err != nil || got != nil {
		t.Fatalf("GetStrategy(999) = (%+v, %v), want (nil, nil)", got, err)
	}

	// 2. ScanRuns & Signals
	sid := int64(1)
	run, err := rs.CreateScanRun("replay", &sid, "replay")
	if err != nil || run.ID != 1 || run.Status != "running" {
		t.Fatalf("CreateScanRun = (%+v, %v)", run, err)
	}
	if err := rs.SaveScanRunDiagnostics(run.ID, `{"candidates":2}`); err != nil {
		t.Fatalf("SaveScanRunDiagnostics: %v", err)
	}
	if err := rs.SaveScanSignals(run.ID, []SignalRecord{
		{StrategyID: &sid, Symbol: "spy", Structure: "iron_condor", Expiration: "2026-05-04", AnnualReturn: 0.40, NetCredit: 0.80, SufficientBP: true, Legs: []SignalLegRecord{{Action: "sell", Strike: 500, ContractSymbol: "SPY260504P00500000"}}},
		{StrategyID: &sid, Symbol: "spy", Structure: "iron_condor", Expiration: "2026-05-04", AnnualReturn: 0.65, NetCredit: 1.10, SufficientBP: true, Legs: []SignalLegRecord{{Action: "sell", Strike: 501, ContractSymbol: "SPY260504P00501000"}}},
	}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}
	if err := rs.FinishScanRun(run.ID, "completed", 2, 1, ""); err != nil {
		t.Fatalf("FinishScanRun: %v", err)
	}
	gotRun, err := rs.GetScanRun(run.ID)
	if err != nil || gotRun == nil || gotRun.Status != "completed" || gotRun.DiagnosticsJSON != `{"candidates":2}` || gotRun.FinishedAt == nil {
		t.Fatalf("GetScanRun = (%+v, %v)", gotRun, err)
	}

	sigs, err := rs.ListSignals(SignalFilter{RunID: &run.ID, SortBy: "annual_return", SortDir: "desc"})
	if err != nil || len(sigs) != 2 || sigs[0].AnnualReturn != 0.65 {
		t.Fatalf("ListSignals sorted desc by AnnualReturn: got %+v err=%v", sigs, err)
	}
	if gotSig, err := rs.GetSignalByID(sigs[0].ID); err != nil || gotSig == nil || gotSig.Symbol != "SPY" {
		t.Fatalf("GetSignalByID = (%+v, %v)", gotSig, err)
	}

	// 3. TradeOrders, active counts, contract dedupe, TradeGroups, peak profit, close order, performance.
	openOrd, err := rs.CreateTradeOrder(TradeOrderRecord{
		StrategyID:   &sid,
		StrategyName: "0DTE IC",
		SignalID:     &sigs[0].ID,
		RunID:        &run.ID,
		Symbol:       "SPY",
		Structure:    "iron_condor",
		Expiration:   "2026-05-04",
		ContractKey:  "sell:SPY260504P00501000",
		Quantity:     1,
		OrderType:    "limit",
		LimitPrice:   1.10,
		Collateral:   390,
		Status:       "submitting",
		OrderIntent:  "open",
	})
	if err != nil || openOrd.ID != 1 {
		t.Fatalf("CreateTradeOrder(open) = (%+v, %v)", openOrd, err)
	}
	if err := rs.UpdateTradeOrderSubmission(openOrd.ID, "sim-1", "open", ""); err != nil {
		t.Fatalf("UpdateTradeOrderSubmission: %v", err)
	}
	if err := rs.UpdateTradeOrderReplacement(openOrd.ID, "sim-1b", 1.05); err != nil {
		t.Fatalf("UpdateTradeOrderReplacement: %v", err)
	}
	if gotOrd, _ := rs.GetTradeOrder(openOrd.ID); gotOrd == nil || gotOrd.ChaseCount != 1 || gotOrd.LimitPrice != 1.05 {
		t.Fatalf("GetTradeOrder after replacement = %+v", gotOrd)
	}

	if active, err := rs.ListTradeOrders(TradeOrderFilter{Status: "active"}); err != nil || len(active) != 1 {
		t.Fatalf("ListTradeOrders(active) = (%d, %v), want 1", len(active), err)
	}
	if cnt, err := rs.CountActiveOrdersForStrategy(sid, "2026-05-04"); err != nil || cnt != 1 {
		t.Fatalf("CountActiveOrdersForStrategy = (%d, %v), want 1", cnt, err)
	}
	if cnt, err := rs.CountActiveOrdersForAccount(nil, "2026-05-04"); err != nil || cnt != 1 {
		t.Fatalf("CountActiveOrdersForAccount = (%d, %v), want 1", cnt, err)
	}
	if cnt, err := rs.CountOpeningOrdersBetween(nil, "2026-05-04 00:00:00", "2026-05-05 00:00:00"); err != nil || cnt != 1 {
		t.Fatalf("CountOpeningOrdersBetween = (%d, %v), want 1", cnt, err)
	}
	if has, err := rs.HasActiveOrderForContracts(sid, "sell:SPY260504P00501000", "2026-05-04"); err != nil || !has {
		t.Fatalf("HasActiveOrderForContracts = (%v, %v), want true", has, err)
	}

	// Fill open order & create TradeGroup
	now = now.Add(5 * time.Minute)
	if err := rs.UpdateTradeOrderStatus(openOrd.ID, "filled", 1, 1.05, "", "", nil); err != nil {
		t.Fatalf("UpdateTradeOrderStatus(filled): %v", err)
	}
	if active, _ := rs.ListTradeOrders(TradeOrderFilter{Status: "active"}); len(active) != 0 {
		t.Fatalf("expected 0 active orders after fill, got %d", len(active))
	}

	tg, err := rs.CreateTradeGroup(TradeGroupRecord{
		StrategyID:        &sid,
		StrategyName:      "0DTE IC",
		OpenOrderID:       &openOrd.ID,
		Symbol:            "SPY",
		Structure:         "iron_condor",
		Expiration:        "2026-05-04",
		ContractKey:       "sell:SPY260504P00501000",
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.05,
		Collateral:        390,
		Status:            "open",
	})
	if err != nil || tg.ID != 1 {
		t.Fatalf("CreateTradeGroup = (%+v, %v)", tg, err)
	}
	if byOpen, err := rs.GetTradeGroupByOpenOrderID(openOrd.ID); err != nil || byOpen == nil || byOpen.ID != tg.ID {
		t.Fatalf("GetTradeGroupByOpenOrderID = (%+v, %v)", byOpen, err)
	}
	if err := rs.UpdateTradeGroupPeakProfit(tg.ID, 0.45); err != nil {
		t.Fatalf("UpdateTradeGroupPeakProfit(0.45): %v", err)
	}
	if err := rs.UpdateTradeGroupPeakProfit(tg.ID, 0.20); err != nil { // must not lower peak
		t.Fatalf("UpdateTradeGroupPeakProfit(0.20): %v", err)
	}
	if gotTG, _ := rs.GetTradeGroup(tg.ID); gotTG == nil || math.Abs(gotTG.PeakProfitFrac-0.45) > 1e-9 {
		t.Fatalf("PeakProfitFrac = %+v, want 0.45", gotTG)
	}

	// Close order + close TradeGroup -> CountActiveOrdersForStrategy drops to 0.
	closeOrd, err := rs.CreateTradeOrder(TradeOrderRecord{
		StrategyID:     &sid,
		TradeGroupID:   &tg.ID,
		Symbol:         "SPY",
		Structure:      "iron_condor",
		Expiration:     "2026-05-04",
		Quantity:       1,
		FilledQuantity: 1,
		OrderType:      "market",
		AvgFillPrice:   0.50,
		Status:         "filled",
		OrderIntent:    "close",
		TriggerSource:  "auto_tp",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(close): %v", err)
	}
	closedTS := now.Add(30 * time.Minute).Format(time.RFC3339)
	tg.Status = "closed"
	tg.RemainingQuantity = 0
	tg.RealizedPL = 55.0
	tg.CloseReason = "take_profit"
	tg.ClosedAt = &closedTS
	if _, err := rs.UpdateTradeGroup(tg); err != nil {
		t.Fatalf("UpdateTradeGroup(closed): %v", err)
	}
	if openGrps, _ := rs.ListTradeGroups(TradeGroupFilter{Status: "open"}); len(openGrps) != 0 {
		t.Fatalf("expected 0 open trade groups after close, got %d", len(openGrps))
	}
	if cnt, _ := rs.CountActiveOrdersForStrategy(sid, "2026-05-04"); cnt != 0 {
		t.Fatalf("expected 0 active orders after TradeGroup closed, got %d", cnt)
	}

	// Strategy performance aggregation
	perfs, err := rs.GetStrategyPerformance(nil)
	if err != nil || len(perfs) != 1 {
		t.Fatalf("GetStrategyPerformance = (%+v, %v)", perfs, err)
	}
	if perfs[0].TotalOrders != 2 || perfs[0].FilledOrders != 2 || math.Abs(perfs[0].CreditCollected-105.0) > 1e-6 {
		t.Fatalf("unexpected performance: %+v", perfs[0])
	}

	// 4. Snapshot + PersistExperimentRun round-trip into SQLiteStore with FK ID remapping.
	sqlSt, err := OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer sqlSt.Close()

	// Seed a prior experiment with a dummy order so experiment_trade_orders IDs != ReplayStore IDs (forces real remapping!).
	seedExp, err := sqlSt.CreateExperiment(ExperimentRecord{Name: "Seed", Status: "completed", FromDate: "2026-05-04", ToDate: "2026-05-04"})
	if err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	if err := sqlSt.PersistExperimentRun(seedExp.ID, ExperimentRunData{
		Experiment:  ExperimentRecord{ID: seedExp.ID, Status: "completed"},
		TradeOrders: []TradeOrderRecord{{ID: 1, Symbol: "AAPL", Structure: "csp", Status: "open"}},
	}); err != nil {
		t.Fatalf("seed experiment order: %v", err)
	}
	exp, err := sqlSt.CreateExperiment(ExperimentRecord{Name: "RoundTrip", Status: "running", FromDate: "2026-05-04", ToDate: "2026-05-04"})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	snap := rs.Snapshot()
	snap.Experiment = ExperimentRecord{ID: exp.ID, Status: "completed", FinalEquity: 100055, RealizedPL: 55}
	if err := sqlSt.PersistExperimentRun(exp.ID, snap); err != nil {
		t.Fatalf("PersistExperimentRun: %v", err)
	}

	sqlOrders, totalOrders, err := sqlSt.QueryExperimentOrders(exp.ID, TradeOrderFilter{Limit: 10})
	if err != nil || len(sqlOrders) != 2 || totalOrders != 2 {
		t.Fatalf("persisted orders = (%d, total=%d, %v), want 2", len(sqlOrders), totalOrders, err)
	}
	sqlGroups, err := sqlSt.ListExperimentTradeGroups(exp.ID, TradeGroupFilter{Limit: 10})
	if err != nil || len(sqlGroups) != 1 {
		t.Fatalf("persisted groups = (%d, %v), want 1", len(sqlGroups), err)
	}
	// Verify foreign-key remapping: group.OpenOrderID points to the remapped open order,
	// and close order.TradeGroupID points to the remapped group!
	var remappedOpenID int64
	var remappedCloseGroupID *int64
	for _, o := range sqlOrders {
		if o.OrderIntent == "open" {
			remappedOpenID = o.ID
		} else if o.OrderIntent == "close" {
			remappedCloseGroupID = o.TradeGroupID
		}
	}
	if sqlGroups[0].OpenOrderID == nil || *sqlGroups[0].OpenOrderID != remappedOpenID || remappedOpenID == openOrd.ID {
		t.Fatalf("expected remapped OpenOrderID=%d (diff from mem %d), got %v", remappedOpenID, openOrd.ID, sqlGroups[0].OpenOrderID)
	}
	if remappedCloseGroupID == nil || *remappedCloseGroupID != sqlGroups[0].ID {
		t.Fatalf("expected remapped close order TradeGroupID=%d, got %v (closeOrd=%d)", sqlGroups[0].ID, remappedCloseGroupID, closeOrd.ID)
	}
}

func TestActiveCountsAndDedupe_PartialFillCanceledAndClaimedParity(t *testing.T) {
	sqlSt, err := OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer sqlSt.Close()

	now := time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	sqlSt.SetClock(func() time.Time { return now })

	acc, _ := sqlSt.CreateBrokerAccount(BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok"})
	s1, _ := sqlSt.CreateStrategy(StrategyRecord{Name: "S1", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})
	s2, _ := sqlSt.CreateStrategy(StrategyRecord{Name: "S2", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})

	rs := NewReplayStore([]StrategyRecord{s1, s2}, func() time.Time { return now })

	for _, tc := range []struct {
		name string
		st   ExecutionStore
		acc  *int64
	}{
		{"SQLiteStore", sqlSt, &acc.ID},
		{"ReplayStore", rs, &acc.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Unfilled canceled order (filled_quantity=0) -> 0 active, 0 daily trades.
			unfilled, _ := tc.st.CreateTradeOrder(TradeOrderRecord{
				BrokerAccountID: tc.acc, StrategyID: &s1.ID, Symbol: "SPY", Structure: "csp",
				Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00490000", Quantity: 5, Status: "open", OrderIntent: "open",
			})
			_ = tc.st.UpdateTradeOrderStatus(unfilled.ID, "canceled", 0, 0, "cancel_after_min", "", nil)

			if cnt, _ := tc.st.CountOpeningOrdersBetween(tc.acc, "2026-06-10 00:00:00", "2026-06-11 00:00:00"); cnt != 0 {
				t.Fatalf("unfilled canceled order counted in CountOpeningOrdersBetween: %d, want 0", cnt)
			}

			// 2. Partial-fill opening order (5/10 filled) then canceled by CancelAfterMin, with open TradeGroup (5 remaining).
			partOrd, _ := tc.st.CreateTradeOrder(TradeOrderRecord{
				BrokerAccountID: tc.acc, StrategyID: &s1.ID, Symbol: "SPY", Structure: "csp",
				Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000", Quantity: 10, Status: "partially_filled", FilledQuantity: 5, AvgFillPrice: 2.0, OrderIntent: "open",
			})
			partTG, _ := tc.st.CreateTradeGroup(TradeGroupRecord{
				BrokerAccountID: tc.acc, StrategyID: &s1.ID, OpenOrderID: &partOrd.ID, Symbol: "SPY", Structure: "csp",
				Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000", OpenQuantity: 5, RemainingQuantity: 5, EntryCredit: 2.0, Status: "open",
			})

			// While still partially_filled, MUST NOT double-count order + TradeGroup!
			if cnt, _ := tc.st.CountActiveOrdersForStrategy(s1.ID, "2026-06-10"); cnt != 1 {
				t.Fatalf("while partially_filled CountActiveOrdersForStrategy = %d, want 1", cnt)
			}

			// Now CancelAfterMin cancels the remaining 5 contracts -> order status becomes "canceled", TradeGroup remains "open"!
			_ = tc.st.UpdateTradeOrderStatus(partOrd.ID, "canceled", 5, 2.0, "cancel_after_min", "", nil)

			if cnt, _ := tc.st.CountActiveOrdersForStrategy(s1.ID, "2026-06-10"); cnt != 1 {
				t.Fatalf("after partial-fill cancel CountActiveOrdersForStrategy = %d, want 1", cnt)
			}
			if cnt, _ := tc.st.CountActiveOrdersForAccountStrategy(*tc.acc, s1.ID, "2026-06-10"); cnt != 1 {
				t.Fatalf("after partial-fill cancel CountActiveOrdersForAccountStrategy = %d, want 1", cnt)
			}
			if cnt, _ := tc.st.CountActiveOrdersForAccount(tc.acc, "2026-06-10"); cnt != 1 {
				t.Fatalf("after partial-fill cancel CountActiveOrdersForAccount = %d, want 1", cnt)
			}
			if cnt, _ := tc.st.CountOpeningOrdersBetween(tc.acc, "2026-06-10 00:00:00", "2026-06-11 00:00:00"); cnt != 1 {
				t.Fatalf("partial-fill canceled order CountOpeningOrdersBetween = %d, want 1", cnt)
			}
			if has, _ := tc.st.HasActiveOrderForContracts(s1.ID, "sell:SPY260619P00500000", "2026-06-10"); !has {
				t.Fatalf("HasActiveOrderForContracts after partial-fill cancel = false, want true")
			}
			if has, _ := tc.st.HasActiveOrderForAccountStrategyContracts(*tc.acc, s1.ID, "sell:SPY260619P00500000", "2026-06-10"); !has {
				t.Fatalf("HasActiveOrderForAccountStrategyContracts(s1) = false, want true")
			}
			// Cross-strategy rule: s2 on the same account is NOT deduped by s1's contract_key.
			if has2, _ := tc.st.HasActiveOrderForAccountStrategyContracts(*tc.acc, s2.ID, "sell:SPY260619P00500000", "2026-06-10"); has2 {
				t.Fatalf("HasActiveOrderForAccountStrategyContracts(s2) = true, want false")
			}

			// 3. Manually claimed TradeGroup (no OpenOrderID) counts toward MaxOpenPositions!
			_, _ = tc.st.CreateTradeGroup(TradeGroupRecord{
				BrokerAccountID: tc.acc, StrategyID: &s2.ID, Symbol: "QQQ", Structure: "csp",
				Expiration: "2026-06-19", ContractKey: "sell:QQQ260619P00480000", OpenQuantity: 2, RemainingQuantity: 2, EntryCredit: 1.5, Status: "open", Source: "claimed",
			})
			if cnt, _ := tc.st.CountActiveOrdersForAccountStrategy(*tc.acc, s2.ID, "2026-06-10"); cnt != 1 {
				t.Fatalf("claimed group CountActiveOrdersForAccountStrategy(s2) = %d, want 1", cnt)
			}
			if cnt, _ := tc.st.CountActiveOrdersForAccount(tc.acc, "2026-06-10"); cnt != 2 {
				t.Fatalf("total CountActiveOrdersForAccount = %d, want 2", cnt)
			}

			// Once partTG closes, s1's active count drops to 0.
			partTG.Status = "closed"
			partTG.RemainingQuantity = 0
			_, _ = tc.st.UpdateTradeGroup(partTG)
			if cnt, _ := tc.st.CountActiveOrdersForAccountStrategy(*tc.acc, s1.ID, "2026-06-10"); cnt != 0 {
				t.Fatalf("after closing partTG CountActiveOrdersForAccountStrategy(s1) = %d, want 0", cnt)
			}
		})
	}
}
