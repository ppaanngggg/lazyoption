package app_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/settings"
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
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "VA-E2E",
		Token:     "tok-e2e",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	if _, err := svc.UpdateSettings(settings.UpdateInput{MarketDataAccountID: &acc.ID}); err != nil {
		t.Fatalf("UpdateSettings(market_data_account_id): %v", err)
	}

	// Create two pure static strategies: a CSP and a Bull Put Spread.
	cspStrat, err := svc.CreateStrategy(validCSPStrategy("SPY CSP E2E", nil))
	if err != nil {
		t.Fatalf("CreateStrategy(csp): %v", err)
	}
	bpsSpec, err := engine.BuildPreset("bull_put_spread", engine.PresetOptions{
		Symbols:   []string{"SPY"},
		MinDTE:    1,
		MaxDTE:    45,
		MinDelta:  0.05,
		MaxDelta:  0.45,
		WingWidth: 10,
	})
	if err != nil {
		t.Fatalf("BuildPreset(bps): %v", err)
	}
	bpsSpec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	bpsSpec.Legs[1].Liquidity.MaxSpreadPct = 0.30
	bpsSpec.Constraints.MinAnnualReturn = 0.01
	bpsSpec.Entry.ValuationMode = engine.ValuationMid
	bpsInput := store.StrategyRecord{
		Name:      "SPY BPS E2E",
		Structure: "bull_put_spread",
		Spec:      bpsSpec,
	}
	bpsStrat, err := svc.CreateStrategy(bpsInput)
	if err != nil {
		t.Fatalf("CreateStrategy(bps): %v", err)
	}

	// 1. Bind BPS as signal_only and CSP as auto on acc, then run scheduled ticks.
	if _, err := svc.UpsertAccountStrategy(acc.ID, bpsStrat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeSignalOnly,
	}); err != nil {
		t.Fatalf("UpsertAccountStrategy(bps signal_only): %v", err)
	}
	if _, err := svc.UpsertAccountStrategy(acc.ID, cspStrat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeAuto,
	}); err != nil {
		t.Fatalf("UpsertAccountStrategy(csp auto): %v", err)
	}

	bpsRun, err := svc.RunScheduledStrategyForTest(ctx, bpsStrat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(bps): %v", err)
	}
	if bpsRun.Status != "completed" || bpsRun.SignalCount == 0 || bpsRun.OrderCount != 0 {
		t.Fatalf("expected completed signal_only BPS scan with signals and 0 orders, got %+v", bpsRun)
	}
	run, err := svc.RunScheduledStrategyForTest(ctx, cspStrat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(csp): %v", err)
	}
	if run.Status != "completed" || run.SignalCount == 0 || run.OrderCount != 1 {
		t.Fatalf("expected completed auto CSP scan with signals and 1 order, got %+v", run)
	}

	runs, err := svc.ListScanRuns(10)
	if err != nil || len(runs) != 2 {
		t.Fatalf("ListScanRuns: got %+v err=%v", runs, err)
	}

	// 2. Query signals with filters and compute payoff curves.
	allSigs, err := svc.ListSignals(app.ListSignalsInput{})
	if err != nil || allSigs.Run == nil || len(allSigs.Signals) == 0 {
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
		RunID:     &bpsRun.ID,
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

	// 3. Verify open CSP order is stamped with acc.ID.
	openOrders, err := svc.ListOrders(store.TradeOrderFilter{
		BrokerAccountID: &acc.ID,
		Status:          "open",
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

	perf, err := svc.GetStrategyPerformance(nil)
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

	expFuture := time.Now().AddDate(0, 0, 21).Format("2006-01-02")
	expShortFuture := time.Now().AddDate(0, 0, 21).Format("060102")
	untrackedSym := fmt.Sprintf("AAPL%sP00190000", expShortFuture)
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
		Expiration:  expFuture,
		Quantity:    2,
		EntryCredit: 2.00,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 190, Expiration: expFuture, ContractSymbol: untrackedSym},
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

	// 3. Create a static strategy (no account bindings needed) and run an experiment explicitly selecting it via StrategyIDs.
	strat := validCSPStrategy("Static CSP For Replay", nil)
	strat.Spec.Entry.OrderType = "market"
	stratRec, err := svc.CreateStrategy(strat)
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Leave Name/InitialCash/Commission blank to verify default normalization.
	created, err := svc.CreateExperiment(app.CreateExperimentInput{
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-15",
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	if created.InitialCash != 100000 || created.Commission != 0.65 {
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
	// Sold 500P via market order at natural bid 2.40 ($240) - $0.65 commission = +$239.35; expired OTM at SPY=505.
	expectedEquity := 100000.0 + 240.0 - 0.65
	if math.Abs(done.FinalEquity-expectedEquity) > 0.10 {
		t.Fatalf("expected final equity ~%.2f, got %.2f", expectedEquity, done.FinalEquity)
	}

	// Verify ListExperiments and all sub-resource accessors.
	list, err := svc.ListExperiments(10)
	if err != nil || len(list) != 1 || list[0].ID != done.ID {
		t.Fatalf("ListExperiments: got %+v err=%v", list, err)
	}
	orders, err := svc.ListExperimentOrders(done.ID, app.ExperimentOrdersQuery{Limit: 50})
	if err != nil || len(orders.Items) != 1 || orders.Total != 1 || orders.Items[0].Status != "filled" {
		t.Fatalf("ListExperimentOrders: got %+v err=%v", orders, err)
	}
	sigs, err := svc.ListExperimentSignals(done.ID, app.ExperimentSignalsQuery{})
	if err != nil || len(sigs.Items) == 0 || sigs.Total != len(sigs.Items) {
		t.Fatalf("ListExperimentSignals: items=%d total=%d err=%v", len(sigs.Items), sigs.Total, err)
	}
	ledger, err := svc.ListExperimentLedger(done.ID, app.ExperimentLedgerQuery{})
	if err != nil || len(ledger.Items) == 0 || ledger.Total != len(ledger.Items) {
		t.Fatalf("ListExperimentLedger: len=%d total=%d err=%v", len(ledger.Items), ledger.Total, err)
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
