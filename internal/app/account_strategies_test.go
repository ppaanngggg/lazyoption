package app_test

import (
	"context"
	"errors"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestAccountStrategies_ScanOnceFanOutAndAccountIsolation(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb1 := newFakeBroker("acc1")
	fb2 := newFakeBroker("acc2")
	fb3 := newFakeBroker("acc3")
	svc.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		switch creds.AccountID {
		case "ACC-1":
			return fb1, "sandbox", nil
		case "ACC-2":
			return fb2, "sandbox", nil
		default:
			return fb3, "sandbox", nil
		}
	})

	acc1, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Auto Account 1",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "ACC-1",
		Token:     "tok-1",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	acc2, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Auto Account 2",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "ACC-2",
		Token:     "tok-2",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}
	acc3, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Signal Only Account",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "ACC-3",
		Token:     "tok-3",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc3: %v", err)
	}

	strat, err := svc.CreateStrategy(validCSPStrategy("Shared CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	if _, err := svc.UpsertAccountStrategy(acc1.ID, strat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeAuto,
	}); err != nil {
		t.Fatalf("bind acc1: %v", err)
	}
	if _, err := svc.UpsertAccountStrategy(acc2.ID, strat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeAuto,
	}); err != nil {
		t.Fatalf("bind acc2: %v", err)
	}
	if _, err := svc.UpsertAccountStrategy(acc3.ID, strat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeSignalOnly,
	}); err != nil {
		t.Fatalf("bind acc3: %v", err)
	}

	run, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest: %v", err)
	}
	if run.SignalCount == 0 || run.OrderCount != 2 {
		t.Fatalf("expected signals>0 and 2 orders (acc1+acc2), got %+v", run)
	}

	_, ord1 := fb1.counts()
	_, ord2 := fb2.counts()
	_, ord3 := fb3.counts()
	if ord1 != 1 || ord2 != 1 || ord3 != 0 {
		t.Fatalf("order counts = (acc1=%d, acc2=%d, acc3=%d), want (1, 1, 0)", ord1, ord2, ord3)
	}

	// All three accounts (auto + signal_only) should see the scan run and signals via account_scan_runs,
	// with per-account isolated order_count (acc1=1, acc2=1, acc3=0).
	wantOrderCount := map[int64]int{acc1.ID: 1, acc2.ID: 1, acc3.ID: 0}
	for _, accID := range []int64{acc1.ID, acc2.ID, acc3.ID} {
		runs, rErr := svc.ListScanRunsForAccount(accID, 10)
		if rErr != nil || len(runs) != 1 || runs[0].ID != run.ID {
			t.Fatalf("ListScanRunsForAccount(%d) = (%+v, %v), want 1 run", accID, runs, rErr)
		}
		if runs[0].OrderCount != wantOrderCount[accID] {
			t.Fatalf("ListScanRunsForAccount(%d).OrderCount = %d, want %d", accID, runs[0].OrderCount, wantOrderCount[accID])
		}
		sigs, sErr := svc.ListSignals(app.ListSignalsInput{BrokerAccountID: &accID})
		if sErr != nil || sigs.Run == nil || len(sigs.Signals) == 0 {
			t.Fatalf("ListSignals(account %d) = (%+v, %v), want signals", accID, sigs, sErr)
		}
	}

	// Deleting the strategy removes account_strategies bindings but preserves account_scan_runs & signal history.
	if err := svc.DeleteStrategy(strat.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}
	binds, err := svc.ListAccountStrategies(store.AccountStrategyFilter{StrategyID: &strat.ID})
	if err != nil || len(binds) != 0 {
		t.Fatalf("expected 0 bindings after DeleteStrategy, got %+v err=%v", binds, err)
	}
	runsAfter, err := svc.ListScanRunsForAccount(acc3.ID, 10)
	if err != nil || len(runsAfter) != 1 || runsAfter[0].StrategyName != "Shared CSP" {
		t.Fatalf("expected historical scan run preserved after DeleteStrategy, got %+v err=%v", runsAfter, err)
	}
}

func TestAccountStrategies_DeployExperimentToAccount(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Deploy Target",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "DEP-1",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	existingStrat, err := svc.CreateStrategy(validCSPStrategy("Existing CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	inlineStrat := validCSPStrategy("Inline Only CSP", nil)
	inlineStrat.Spec.MaxOpenPositions = 3

	exp, err := env.store.CreateExperiment(store.ExperimentRecord{
		Name:     "Dual Exp",
		Status:   "completed",
		FromDate: "2026-01-02",
		ToDate:   "2026-01-31",
		StrategiesSnapshot: []store.StrategyRecord{
			existingStrat,
			inlineStrat,
		},
		RiskPolicy: engine.PortfolioRiskSpec{
			MaxOpenPositions: 4,
			MaxTradesPerDay:  2,
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	// Missing broker_account_id must fail.
	if _, err := svc.DeployExperimentToAccount(exp.ID, app.DeployExperimentInput{}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("DeployExperimentToAccount(no account) err=%v, want ErrInvalidInput", err)
	}

	res, err := svc.DeployExperimentToAccount(exp.ID, app.DeployExperimentInput{
		BrokerAccountID: acc.ID,
		Mode:            store.AccountStrategyModeAuto,
		ApplyRiskPolicy: true,
	})
	if err != nil {
		t.Fatalf("DeployExperimentToAccount: %v", err)
	}
	if res.BrokerAccountID != acc.ID || len(res.AccountStrategies) != 2 || len(res.CreatedStrategies) != 2 || !res.RiskPolicyApplied {
		t.Fatalf("unexpected DeployExperimentResult: %+v", res)
	}
	for _, cs := range res.CreatedStrategies {
		if cs.ID == existingStrat.ID {
			t.Fatalf("expected deploy to copy snapshot as a new strategy rather than reusing global strategy #%d", existingStrat.ID)
		}
	}

	gotAcc, err := svc.GetBrokerAccount(acc.ID)
	if err != nil || gotAcc.RiskPolicy.MaxOpenPositions != 4 || gotAcc.RiskPolicy.MaxTradesPerDay != 2 {
		t.Fatalf("expected account risk policy updated from experiment, got %+v err=%v", gotAcc, err)
	}
}

func TestBrokerAccountLiveOrdersAndReconciliationDriftSummary(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("live-orders")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Live Orders Acc",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "LO-1",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// Seed 1 local order linked to BRK-LOCAL + 1 external/manual order BRK-EXT at broker.
	strat, _ := svc.CreateStrategy(validCSPStrategy("Linked CSP", nil))
	localOrd, _ := env.store.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, StrategyID: &strat.ID, StrategyName: strat.Name,
		BrokerOrderID: "BRK-LOCAL", Mode: "sandbox", Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
		Quantity: 1, LimitPrice: 2.00, Status: "open", OrderIntent: "open",
	})
	fb.mu.Lock()
	fb.orders["BRK-LOCAL"] = broker.BrokerOrder{ID: "BRK-LOCAL", Symbol: "SPY", Status: "open", Price: 2.00, Quantity: 1}
	fb.orders["BRK-EXT"] = broker.BrokerOrder{ID: "BRK-EXT", Symbol: "QQQ", Status: "open", Price: 1.50, Quantity: 1}
	fb.mu.Unlock()

	liveOrders, err := svc.ListBrokerAccountOrders(ctx, acc.ID)
	if err != nil || len(liveOrders) != 2 {
		t.Fatalf("ListBrokerAccountOrders = (%+v, %v), want 2", liveOrders, err)
	}
	foundLinked, foundExt := false, false
	for _, o := range liveOrders {
		if o.ID == "BRK-LOCAL" && o.LocalOrderID != nil && *o.LocalOrderID == localOrd.ID && o.LocalStrategyName == strat.Name {
			foundLinked = true
		}
		if o.ID == "BRK-EXT" && o.LocalOrderID == nil {
			foundExt = true
		}
	}
	if !foundLinked || !foundExt {
		t.Fatalf("expected 1 linked + 1 external broker order, got %+v", liveOrders)
	}

	// Cancel external broker order directly.
	if err := svc.CancelBrokerAccountOrder(ctx, acc.ID, "BRK-EXT"); err != nil {
		t.Fatalf("CancelBrokerAccountOrder: %v", err)
	}
	fb.mu.Lock()
	extStatus := fb.orders["BRK-EXT"].Status
	fb.mu.Unlock()
	if extStatus != "canceled" {
		t.Fatalf("expected BRK-EXT canceled at broker, got %q", extStatus)
	}

	// Subscribe to SSE and verify reconciliation drift -> synced events + cached summary.
	ch, unsub := svc.SubscribeEvents()
	defer unsub()

	// Seed an open local TradeGroup with NO matching broker position -> drift_count == 1.
	tg, _ := env.store.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-06-19", OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Quantity: 1}},
	})
	fb.setPositions([]broker.Position{})

	rep, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil || rep.DriftCount != 1 {
		t.Fatalf("ReconcileBrokerAccount(drift) = (%+v, %v), want DriftCount=1", rep, err)
	}
	sum := svc.GetReconciliationSummary()
	if sum.TotalDriftCount != 1 || len(sum.Accounts) != 1 || sum.Accounts[0].BrokerAccountID != acc.ID {
		t.Fatalf("GetReconciliationSummary(drift) = %+v, want TotalDriftCount=1", sum)
	}
	select {
	case ev := <-ch:
		if ev.Topic != app.TopicReconciliation || ev.Action != "drift" || ev.ResourceID != acc.ID {
			t.Fatalf("unexpected drift SSE event: %+v", ev)
		}
	default:
		t.Fatalf("expected TopicReconciliation drift SSE event")
	}

	// Resolve drift by matching broker position -> drift_count == 0 and SSE "synced".
	fb.setPositions([]broker.Position{{Symbol: "SPY260619P00500000", Quantity: -1}})
	_ = tg
	rep2, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil || rep2.DriftCount != 0 {
		t.Fatalf("ReconcileBrokerAccount(synced) = (%+v, %v), want DriftCount=0", rep2, err)
	}
	sum2 := svc.GetReconciliationSummary()
	if sum2.TotalDriftCount != 0 {
		t.Fatalf("GetReconciliationSummary(synced) = %+v, want TotalDriftCount=0", sum2)
	}
	select {
	case ev := <-ch:
		if ev.Topic != app.TopicReconciliation || ev.Action != "synced" || ev.ResourceID != acc.ID {
			t.Fatalf("unexpected synced SSE event: %+v", ev)
		}
	default:
		t.Fatalf("expected TopicReconciliation synced SSE event")
	}
}

func TestGetStrategyPerformance_PerAccountIsolation(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	accA, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Perf Account A", Provider: "alpaca", Env: "sandbox", AccountID: "PA-PERF-A", Token: "tok-a",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(A): %v", err)
	}
	accB, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Perf Account B", Provider: "alpaca", Env: "sandbox", AccountID: "PA-PERF-B", Token: "tok-b",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(B): %v", err)
	}

	s1, err := svc.CreateStrategy(validCSPStrategy("Shared Strategy", nil))
	if err != nil {
		t.Fatalf("CreateStrategy(s1): %v", err)
	}
	s2, err := svc.CreateStrategy(validCSPStrategy("Account B Only", nil))
	if err != nil {
		t.Fatalf("CreateStrategy(s2): %v", err)
	}

	_, _ = svc.UpsertAccountStrategy(accA.ID, s1.ID, app.UpsertAccountStrategyInput{Mode: store.AccountStrategyModeAuto, Enabled: boolPtr(true)})
	_, _ = svc.UpsertAccountStrategy(accB.ID, s1.ID, app.UpsertAccountStrategyInput{Mode: store.AccountStrategyModeAuto, Enabled: boolPtr(true)})
	_, _ = svc.UpsertAccountStrategy(accB.ID, s2.ID, app.UpsertAccountStrategyInput{Mode: store.AccountStrategyModeAuto, Enabled: boolPtr(true)})

	// Account A: 1 filled order on s1 ($250 credit, $5000 collateral).
	_, _ = env.store.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accA.ID, StrategyID: &s1.ID, StrategyName: s1.Name,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", Quantity: 1,
		OrderType: "credit", LimitPrice: 2.50, AvgFillPrice: 2.50, Collateral: 5000, Status: "filled",
	})
	// Account B: 2 filled orders on s1 ($600 credit, $10000 collateral) and 1 filled order on s2 ($400 credit, $8000 collateral).
	_, _ = env.store.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accB.ID, StrategyID: &s1.ID, StrategyName: s1.Name,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", Quantity: 2,
		OrderType: "credit", LimitPrice: 3.00, AvgFillPrice: 3.00, Collateral: 10000, Status: "filled",
	})
	_, _ = env.store.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accB.ID, StrategyID: &s2.ID, StrategyName: s2.Name,
		Symbol: "AAPL", Structure: "csp", Expiration: "2026-06-19", Quantity: 1,
		OrderType: "credit", LimitPrice: 4.00, AvgFillPrice: 4.00, Collateral: 8000, Status: "filled",
	})

	perfA, err := svc.GetStrategyPerformance(&accA.ID)
	if err != nil {
		t.Fatalf("GetStrategyPerformance(accA): %v", err)
	}
	if len(perfA) != 1 || perfA[0].StrategyID != s1.ID || perfA[0].FilledOrders != 1 || perfA[0].CreditCollected != 250 {
		t.Fatalf("Account A performance = %+v, want only s1 with 1 filled / $250 credit", perfA)
	}

	perfB, err := svc.GetStrategyPerformance(&accB.ID)
	if err != nil {
		t.Fatalf("GetStrategyPerformance(accB): %v", err)
	}
	if len(perfB) != 2 {
		t.Fatalf("Account B performance = %+v, want 2 strategies (s1 + s2)", perfB)
	}
	byStratB := map[int64]store.StrategyPerformance{}
	for _, p := range perfB {
		byStratB[p.StrategyID] = p
	}
	if byStratB[s1.ID].FilledOrders != 1 || byStratB[s1.ID].CreditCollected != 600 {
		t.Fatalf("Account B s1 performance = %+v, want 1 filled / $600 credit", byStratB[s1.ID])
	}
	if byStratB[s2.ID].FilledOrders != 1 || byStratB[s2.ID].CreditCollected != 400 {
		t.Fatalf("Account B s2 performance = %+v, want 1 filled / $400 credit", byStratB[s2.ID])
	}

	// Global aggregation (nil) sums both accounts.
	perfAll, err := svc.GetStrategyPerformance(nil)
	if err != nil || len(perfAll) != 2 {
		t.Fatalf("GetStrategyPerformance(nil) = (%+v, %v), want 2 strategies", perfAll, err)
	}
	for _, p := range perfAll {
		if p.StrategyID == s1.ID && (p.FilledOrders != 2 || p.CreditCollected != 850) {
			t.Fatalf("global s1 performance = %+v, want 2 filled / $850 credit", p)
		}
	}
}

func TestListSignals_DynamicOnlyAffordablePerAccount(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	accSmall, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Small BP", Provider: "alpaca", Env: "sandbox", AccountID: "PA-SMALL", Token: "tok-s",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(small): %v", err)
	}
	accLarge, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Large BP", Provider: "alpaca", Env: "sandbox", AccountID: "PA-LARGE", Token: "tok-l",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(large): %v", err)
	}

	fbSmall := newFakeBroker("small")
	fbSmall.balances = broker.Balance{TotalEquity: 25000, TotalCash: 25000, OptionBP: 25000}
	fbLarge := newFakeBroker("large")
	fbLarge.balances = broker.Balance{TotalEquity: 60000, TotalCash: 60000, OptionBP: 60000}

	svc.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		if creds.AccountID == "PA-SMALL" {
			return fbSmall, "sandbox", nil
		}
		return fbLarge, "sandbox", nil
	})

	strat, err := svc.CreateStrategy(validCSPStrategy("Dynamic BP CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	run, err := env.store.CreateScanRun("scheduled", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	// Pure market signals both stored with SufficientBP=true (no account BP baked at scan time).
	if err := env.store.SaveScanSignals(run.ID, []store.SignalRecord{
		{RunID: run.ID, StrategyID: &strat.ID, Symbol: "AAPL", ContractSymbol: "AAPL260619P00190000", Structure: "csp", Strike: 190, Expiration: "2026-06-19", DTE: 14, NetCredit: 2.0, Collateral: 19000, SufficientBP: true},
		{RunID: run.ID, StrategyID: &strat.ID, Symbol: "SPY", ContractSymbol: "SPY260619P00500000", Structure: "csp", Strike: 500, Expiration: "2026-06-19", DTE: 14, NetCredit: 3.0, Collateral: 50000, SufficientBP: true},
	}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}
	_ = env.store.FinishScanRun(run.ID, "completed", 2, 0, "")
	_ = env.store.RecordAccountScanRuns(run.ID, strat.Name, []int64{accSmall.ID, accLarge.ID})

	// Small account ($25k BP) with only_affordable=true sees only AAPL ($19k).
	smallRes, err := svc.ListSignals(app.ListSignalsInput{BrokerAccountID: &accSmall.ID, OnlyAffordable: true})
	if err != nil {
		t.Fatalf("ListSignals(small, only_affordable): %v", err)
	}
	if smallRes.Total != 1 || len(smallRes.Signals) != 1 || smallRes.Signals[0].Symbol != "AAPL" {
		t.Fatalf("Small account affordable signals = %+v (total=%d), want only AAPL", smallRes.Signals, smallRes.Total)
	}

	// Large account ($60k BP) with only_affordable=true sees both AAPL ($19k) and SPY ($50k).
	largeRes, err := svc.ListSignals(app.ListSignalsInput{BrokerAccountID: &accLarge.ID, OnlyAffordable: true})
	if err != nil {
		t.Fatalf("ListSignals(large, only_affordable): %v", err)
	}
	if largeRes.Total != 2 || len(largeRes.Signals) != 2 {
		t.Fatalf("Large account affordable signals = %+v (total=%d), want 2 signals", largeRes.Signals, largeRes.Total)
	}
}
