package app_test

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

func TestFlow_TradingLifecycle_ScanExecuteSyncReconcileCloseMark(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("sandbox-e2e")
	svc.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		if creds.Env == "production" {
			return fb, "live", nil
		}
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "E2E Sandbox",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA-E2E",
		Token:     "tok-e2e",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// Create two strategies: a CSP (manual initially) and a Bull Put Spread.
	cspStrat, err := svc.CreateStrategy(validCSPStrategy("SPY CSP E2E", &acc.ID))
	if err != nil {
		t.Fatalf("CreateStrategy(csp): %v", err)
	}
	bpsInput := validCSPStrategy("SPY BPS E2E", &acc.ID)
	bpsInput.Structure = "bull_put_spread"
	bpsInput.WingMode = "width"
	bpsInput.WingWidth = 10
	bpsStrat, err := svc.CreateStrategy(bpsInput)
	if err != nil {
		t.Fatalf("CreateStrategy(bps): %v", err)
	}

	// 1. Run manual scan across all enabled strategies.
	run, err := svc.RunScan(ctx, nil)
	if err != nil {
		t.Fatalf("RunScan: %v", err)
	}
	if run.Status != "completed" || run.SignalCount < 2 {
		t.Fatalf("expected completed scan with >=2 signals, got %+v", run)
	}

	runs, err := svc.ListScanRuns(10)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("ListScanRuns: got %+v err=%v", runs, err)
	}

	// 2. Query signals with filters and compute payoff curves.
	allSigs, err := svc.ListSignals(app.ListSignalsInput{})
	if err != nil || allSigs.Run == nil || len(allSigs.Signals) < 2 {
		t.Fatalf("ListSignals(all): got %+v err=%v", allSigs, err)
	}
	cspSigs, err := svc.ListSignals(app.ListSignalsInput{
		RunID:          &run.ID,
		Structure:      "csp",
		Symbol:         "SPY",
		OnlyAffordable: true,
	})
	if err != nil || len(cspSigs.Signals) == 0 {
		t.Fatalf("ListSignals(csp filtered): got %+v err=%v", cspSigs, err)
	}
	bpsSigs, err := svc.ListSignals(app.ListSignalsInput{
		RunID:     &run.ID,
		Structure: "bull_put_spread",
	})
	if err != nil || len(bpsSigs.Signals) == 0 {
		t.Fatalf("ListSignals(bps filtered): got %+v err=%v", bpsSigs, err)
	}
	byStrategyAllRuns, err := svc.ListSignals(app.ListSignalsInput{
		StrategyID: &cspStrat.ID,
		AllRuns:    true,
	})
	if err != nil || byStrategyAllRuns.Run != nil || len(byStrategyAllRuns.Signals) == 0 {
		t.Fatalf("ListSignals(strategy + all_runs): got %+v err=%v", byStrategyAllRuns, err)
	}
	for _, sig := range byStrategyAllRuns.Signals {
		if sig.StrategyID == nil || *sig.StrategyID != cspStrat.ID {
			t.Fatalf("unexpected strategy_id in filtered signals: %+v", sig)
		}
	}

	cspPayoff, err := svc.GetSignalPayoff(cspSigs.Signals[0].ID)
	if err != nil || len(cspPayoff.Series) == 0 || cspPayoff.MaxProfit <= 0 {
		t.Fatalf("GetSignalPayoff(csp): got %+v err=%v", cspPayoff, err)
	}
	bpsPayoff, err := svc.GetSignalPayoff(bpsSigs.Signals[0].ID)
	if err != nil || len(bpsPayoff.Series) == 0 || bpsPayoff.MaxProfit <= 0 || bpsPayoff.MaxLoss <= 0 {
		t.Fatalf("GetSignalPayoff(bps): got %+v err=%v", bpsPayoff, err)
	}

	// 3. Manual execution -> cancel order.
	manualOrd, err := svc.ExecuteSignal(ctx, bpsSigs.Signals[0].ID, executor.ExecuteOptions{
		Quantity:  1,
		OrderType: "limit",
		Duration:  "day",
	})
	if err != nil {
		t.Fatalf("ExecuteSignal(manual): %v", err)
	}
	if manualOrd.Status != "open" || manualOrd.StrategyID == nil || *manualOrd.StrategyID != bpsStrat.ID {
		t.Fatalf("unexpected manual order: %+v", manualOrd)
	}

	canceledOrd, err := svc.CancelOrder(ctx, manualOrd.ID)
	if err != nil {
		t.Fatalf("CancelOrder: %v", err)
	}
	if canceledOrd == nil || canceledOrd.Status != "canceled" {
		t.Fatalf("expected canceled order, got %+v", canceledOrd)
	}

	// 4. Enable AutoExecute on CSP strategy and run strategy-scoped scan.
	if _, err := svc.PatchStrategy(cspStrat.ID, app.StrategyPatch{
		AutoExecute: boolPtr(true),
	}); err != nil {
		t.Fatalf("PatchStrategy(auto_execute): %v", err)
	}
	autoRun, err := svc.RunScan(ctx, &cspStrat.ID)
	if err != nil {
		t.Fatalf("RunScan(strategy-scoped): %v", err)
	}
	if autoRun.OrderCount != 1 {
		t.Fatalf("expected 1 auto order from scoped scan, got %+v", autoRun)
	}

	openOrders, err := svc.ListOrders(store.TradeOrderFilter{
		StrategyID: &cspStrat.ID,
		Status:     "open",
	})
	if err != nil || len(openOrders) != 1 {
		t.Fatalf("expected 1 open CSP order, got %+v err=%v", openOrders, err)
	}
	cspOrder := openOrders[0]
	if len(cspOrder.Legs) != 1 {
		t.Fatalf("expected 1 leg on CSP order, got %+v", cspOrder.Legs)
	}
	shortLegSym := cspOrder.Legs[0].ContractSymbol

	// 5. Simulate broker fill + short option position -> SyncOrders creates TradeGroup.
	fb.markOrderFilled(cspOrder.BrokerOrderID, 3.30)
	fb.setPositions([]broker.Position{
		{Symbol: shortLegSym, Quantity: -1, CostBasis: -330},
	})

	if _, err := svc.SyncOrders(ctx, &acc.ID); err != nil {
		t.Fatalf("SyncOrders: %v", err)
	}

	openGroups, err := svc.ListTradeGroups(store.TradeGroupFilter{
		BrokerAccountID: &acc.ID,
		Status:          "open",
	})
	if err != nil || len(openGroups) != 1 {
		t.Fatalf("expected 1 open trade group after fill sync, got %+v err=%v", openGroups, err)
	}
	group := openGroups[0]
	if group.StrategyID == nil || *group.StrategyID != cspStrat.ID || group.EntryCredit <= 0 {
		t.Fatalf("unexpected created trade group: %+v", group)
	}

	perf, err := svc.GetStrategyPerformance()
	if err != nil {
		t.Fatalf("GetStrategyPerformance: %v", err)
	}
	foundFilled := false
	for _, p := range perf {
		if p.StrategyID == cspStrat.ID && p.FilledOrders == 1 {
			foundFilled = true
		}
	}
	if !foundFilled {
		t.Fatalf("expected CSP strategy performance with 1 filled order, got %+v", perf)
	}

	// 6. Reconcile account: matched first, then inject untracked broker position and claim it.
	recClean, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil {
		t.Fatalf("ReconcileBrokerAccount(clean): %v", err)
	}
	if !recClean.Synced || recClean.DriftCount != 0 || recClean.MatchedCount != 1 {
		t.Fatalf("expected clean reconciliation, got %+v", recClean)
	}

	untrackedSym := "AAPL260619P00190000"
	fb.setPositions([]broker.Position{
		{Symbol: shortLegSym, Quantity: -1, CostBasis: -330},
		{Symbol: untrackedSym, Quantity: -2, CostBasis: -400},
	})
	recDrift, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil {
		t.Fatalf("ReconcileBrokerAccount(drift): %v", err)
	}
	if recDrift.Synced || recDrift.DriftCount != 1 {
		t.Fatalf("expected 1 drifted position (%s), got %+v", untrackedSym, recDrift)
	}

	claimed, err := svc.ClaimBrokerPosition(acc.ID, executor.ClaimPositionInput{
		Symbol:      "AAPL",
		Structure:   "csp",
		Expiration:  "2026-06-19",
		Quantity:    2,
		EntryCredit: 2.00,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 190, Expiration: "2026-06-19", ContractSymbol: untrackedSym},
		},
		Notes: "claimed in app flow test",
	})
	if err != nil {
		t.Fatalf("ClaimBrokerPosition: %v", err)
	}
	if claimed.Status != "open" || claimed.OpenQuantity != 2 || claimed.RemainingQuantity != 2 {
		t.Fatalf("unexpected claimed trade group: %+v", claimed)
	}

	recAfterClaim, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil {
		t.Fatalf("ReconcileBrokerAccount(after claim): %v", err)
	}
	if !recAfterClaim.Synced || recAfterClaim.DriftCount != 0 || recAfterClaim.MatchedCount != 2 {
		t.Fatalf("expected synced reconciliation after claim, got %+v", recAfterClaim)
	}

	// 7. Close the auto-created trade group via closing order -> fill -> SyncOrders -> closed with PnL.
	closeOrd, err := svc.CloseTradeGroup(ctx, group.ID, executor.CloseTradeGroupOptions{
		OrderType:  "limit",
		LimitPrice: 1.10,
		Duration:   "day",
	})
	if err != nil {
		t.Fatalf("CloseTradeGroup: %v", err)
	}
	fb.markOrderFilled(closeOrd.BrokerOrderID, 1.10)
	fb.setPositions([]broker.Position{
		{Symbol: untrackedSym, Quantity: -2, CostBasis: -400},
	})
	if _, err := svc.SyncOrders(ctx, &acc.ID); err != nil {
		t.Fatalf("SyncOrders(after close): %v", err)
	}

	closedGroups, err := svc.ListTradeGroups(store.TradeGroupFilter{
		BrokerAccountID: &acc.ID,
		Status:          "closed",
	})
	if err != nil || len(closedGroups) != 1 || closedGroups[0].ID != group.ID {
		t.Fatalf("expected closed trade group #%d, got %+v err=%v", group.ID, closedGroups, err)
	}
	if closedGroups[0].RealizedPL <= 0 {
		t.Fatalf("expected positive realized PnL on profitable close, got %.2f", closedGroups[0].RealizedPL)
	}

	// 8. Manually mark the claimed group as expired and then delete it.
	marked, err := svc.MarkTradeGroup(claimed.ID, executor.MarkTradeGroupInput{
		Status: "expired",
		Notes:  "expired OTM",
	})
	if err != nil {
		t.Fatalf("MarkTradeGroup: %v", err)
	}
	if marked.Status != "expired" {
		t.Fatalf("expected status 'expired', got %q", marked.Status)
	}
	if err := svc.DeleteTradeGroup(claimed.ID); err != nil {
		t.Fatalf("DeleteTradeGroup: %v", err)
	}
	remaining, err := svc.ListTradeGroups(store.TradeGroupFilter{BrokerAccountID: &acc.ID})
	if err != nil || len(remaining) != 1 {
		t.Fatalf("expected 1 remaining trade group after delete, got %+v err=%v", remaining, err)
	}
}

func TestFlow_BacktestExperimentLifecycle_AndMarketData(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	// 1. Empty market lake initially.
	st0, err := svc.GetMarketDataStatus()
	if err != nil {
		t.Fatalf("GetMarketDataStatus(empty): %v", err)
	}
	if st0.Exists {
		t.Fatalf("expected empty market lake initially, got %+v", st0)
	}

	// 2. Seed Parquet lake and verify status.
	seedMarketLake(t, env.dataDir)
	st1, err := svc.GetMarketDataStatus()
	if err != nil {
		t.Fatalf("GetMarketDataStatus(seeded): %v", err)
	}
	if !st1.Exists || st1.MinDate != "2026-05-04" || st1.MaxDate != "2026-05-15" {
		t.Fatalf("unexpected seeded market lake stats: %+v", st1)
	}

	// 3. Create a disabled strategy and run an experiment explicitly selecting it via StrategyIDs.
	strat := validCSPStrategy("Disabled CSP For Replay", nil)
	strat.Enabled = false
	strat.AutoExecute = true
	strat.OrderType = "market"
	stratRec, err := svc.CreateStrategy(strat)
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Leave Name/CronSpec/InitialCash/FillModel/StepMode blank to also verify default normalization.
	created, err := svc.CreateExperiment(app.CreateExperimentInput{
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-15",
		Commission:  -1, // normalized to 0.65
		Slippage:    -1, // normalized to 0.01
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	if created.InitialCash != 100000 || created.FillModel != "mid" || created.StepMode != "auto" || created.CronSpec != "" {
		t.Fatalf("unexpected normalized experiment defaults: %+v", created)
	}

	done := waitForExperimentTerminal(t, svc, created.ID)
	if done.Status != "completed" {
		t.Fatalf("expected completed experiment, got status=%s err=%s", done.Status, done.ErrorMsg)
	}
	if done.ScanRuns != 2 || done.OrdersPlaced != 1 || done.OrdersFilled != 1 || done.Expirations != 1 {
		t.Fatalf("unexpected replay summary metrics: %+v", done)
	}
	if len(done.EquityCurve) == 0 || len(done.Performance) != 1 {
		t.Fatalf("expected hydrated equity curve & performance, got eq=%d perf=%d", len(done.EquityCurve), len(done.Performance))
	}
	// Sold 500P at mid 2.50 - 0.01 slippage = 2.49 ($249) - $0.65 commission = +$248.35; expired OTM at SPY=505.
	expectedEquity := 100000.0 + 249.0 - 0.65
	if math.Abs(done.FinalEquity-expectedEquity) > 0.10 {
		t.Fatalf("expected final equity ~%.2f, got %.2f", expectedEquity, done.FinalEquity)
	}

	// Verify ListExperiments and all sub-resource accessors.
	list, err := svc.ListExperiments(10)
	if err != nil || len(list) != 1 || list[0].ID != done.ID {
		t.Fatalf("ListExperiments: got %+v err=%v", list, err)
	}
	orders, err := svc.ListExperimentOrders(done.ID, 50)
	if err != nil || len(orders) != 1 || orders[0].Status != "filled" {
		t.Fatalf("ListExperimentOrders: got %+v err=%v", orders, err)
	}
	sigs, err := svc.ListExperimentSignals(done.ID)
	if err != nil || len(sigs.Runs) != 2 || len(sigs.Signals) == 0 {
		t.Fatalf("ListExperimentSignals: runs=%d signals=%d err=%v", len(sigs.Runs), len(sigs.Signals), err)
	}
	ledger, err := svc.ListExperimentLedger(done.ID)
	if err != nil || len(ledger) == 0 {
		t.Fatalf("ListExperimentLedger: len=%d err=%v", len(ledger), err)
	}

	// 4. Async failure path: invalid cron expression marks experiment "failed" with error message.
	badExp, err := svc.CreateExperiment(app.CreateExperimentInput{
		Name:        "Bad Cron Replay",
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-15",
		CronSpec:    "not a cron",
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment(bad cron): %v", err)
	}
	failedExp := waitForExperimentTerminal(t, svc, badExp.ID)
	if failedExp.Status != "failed" || failedExp.ErrorMsg == "" {
		t.Fatalf("expected failed experiment with error message, got status=%s err=%q", failedExp.Status, failedExp.ErrorMsg)
	}

	// 5. DownloadMarketData against an erroring Databento endpoint returns ErrInvalidInput.
	mockDatabento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"invalid api key"}`))
	}))
	defer mockDatabento.Close()
	svc.SetDatabentoBaseURL(mockDatabento.URL)

	if _, err := svc.DownloadMarketData(ctx, app.DownloadMarketDataInput{
		APIKey:   "bad-key",
		Symbols:  []string{"QQQ"},
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
		Force:    true,
	}); err == nil {
		t.Fatalf("expected error from DownloadMarketData on HTTP 401")
	}

	// 6. ClearMarketData wipes the lake cleanly.
	if err := svc.ClearMarketData(); err != nil {
		t.Fatalf("ClearMarketData: %v", err)
	}
	stCleared, err := svc.GetMarketDataStatus()
	if err != nil {
		t.Fatalf("GetMarketDataStatus(after clear): %v", err)
	}
	if stCleared.Exists {
		t.Fatalf("expected empty market lake after ClearMarketData, got %+v", stCleared)
	}
}
