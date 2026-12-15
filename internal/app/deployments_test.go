package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestDeployments_SingleScanFanOutMultiAccountIsolation(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	mdBroker := newFakeBroker("md-shared")
	brokerA := newFakeBroker("trade-A")
	brokerB := newFakeBroker("trade-B")

	svc.SetMarketDataFactory(func(_ broker.Credentials) (broker.MarketDataProvider, error) {
		return mdBroker, nil
	})
	svc.SetTradingBrokerFactory(func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		switch creds.AccountID {
		case "ACC-A":
			return brokerA, "sandbox", nil
		case "ACC-B":
			return brokerB, "sandbox", nil
		default:
			return brokerA, "sandbox", nil
		}
	})

	accMD, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "MD ReadOnly", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-MD", Token: "tok-md",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(md): %v", err)
	}
	accA, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Account A", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-A", Token: "tok-a",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(A): %v", err)
	}
	accB, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Account B", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-B", Token: "tok-b",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(B): %v", err)
	}
	if _, err := svc.UpdateSettings(settings.UpdateInput{MarketDataAccountID: &accMD.ID}); err != nil {
		t.Fatalf("UpdateSettings(market_data_account_id): %v", err)
	}

	stratCfg := validCSPStrategy("Shared SPY CSP", nil)
	stratCfg.Spec.MaxOpenPositions = 1
	strat, err := svc.CreateStrategy(stratCfg)
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Attach 1 signal_only + 2 auto deployments to the same Strategy.
	depSig, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs: []int64{strat.ID},
		Mode:        store.DeploymentModeSignalOnly,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(signal_only): %v", err)
	}
	depA, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{strat.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &accA.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(auto A): %v", err)
	}
	depB, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{strat.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &accB.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(auto B): %v", err)
	}

	// 1. Run scheduled tick -> scans market data ONCE, persists 1 ScanRun + signals, places 1 order on A and 1 order on B.
	run1, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(1): %v", err)
	}
	if run1.Status != "completed" || run1.SignalCount == 0 || run1.OrderCount != 2 {
		t.Fatalf("expected 1 scan run with 2 orders across A+B, got %+v", run1)
	}
	mdQuotes, mdOrders := mdBroker.counts()
	if mdQuotes != 1 || mdOrders != 0 {
		t.Fatalf("expected exactly 1 quote fetch on shared MD broker and 0 orders, got quotes=%d orders=%d", mdQuotes, mdOrders)
	}

	ordersA, err := svc.ListOrders(store.TradeOrderFilter{DeploymentID: &depA.ID})
	if err != nil || len(ordersA) != 1 || ordersA[0].BrokerAccountID == nil || *ordersA[0].BrokerAccountID != accA.ID {
		t.Fatalf("expected 1 order stamped with depA=%d / accA=%d, got %+v err=%v", depA.ID, accA.ID, ordersA, err)
	}
	ordersB, err := svc.ListOrders(store.TradeOrderFilter{DeploymentID: &depB.ID})
	if err != nil || len(ordersB) != 1 || ordersB[0].BrokerAccountID == nil || *ordersB[0].BrokerAccountID != accB.ID {
		t.Fatalf("expected 1 order stamped with depB=%d / accB=%d, got %+v err=%v", depB.ID, accB.ID, ordersB, err)
	}
	ordersSig, err := svc.ListOrders(store.TradeOrderFilter{DeploymentID: &depSig.ID})
	if err != nil || len(ordersSig) != 0 {
		t.Fatalf("expected 0 orders for signal_only deployment, got %+v err=%v", ordersSig, err)
	}

	// 2. Cancel B's order while A's order remains open -> next tick must NOT be blocked on B by A's active order!
	if _, err := svc.CancelOrder(ctx, ordersB[0].ID); err != nil {
		t.Fatalf("CancelOrder(B): %v", err)
	}
	run2, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(2): %v", err)
	}
	if run2.OrderCount != 1 {
		t.Fatalf("expected 1 new order on B (A deduped, B unblocked), got %+v", run2)
	}
	ordersB2, _ := svc.ListOrders(store.TradeOrderFilter{DeploymentID: &depB.ID, Status: "open"})
	if len(ordersB2) != 1 {
		t.Fatalf("expected 1 open order on B after re-entry, got %+v", ordersB2)
	}

	// 3. Pause depA and depB, leaving only depSig enabled -> next tick emits signals with 0 orders.
	disabled := false
	if _, err := svc.UpdateDeployment(depA.ID, app.UpdateDeploymentInput{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateDeployment(pause A): %v", err)
	}
	if _, err := svc.UpdateDeployment(depB.ID, app.UpdateDeploymentInput{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateDeployment(pause B): %v", err)
	}
	run3, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(3): %v", err)
	}
	if run3.Mode != "signal_only" || run3.SignalCount == 0 || run3.OrderCount != 0 {
		t.Fatalf("expected signal_only run with 0 orders after pausing auto deployments, got %+v", run3)
	}

	// 4. Pause depSig too -> all deployments disabled -> tick is a clean no-op (no ScanRun created).
	if _, err := svc.UpdateDeployment(depSig.ID, app.UpdateDeploymentInput{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateDeployment(pause sig): %v", err)
	}
	run4, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil || run4.ID != 0 {
		t.Fatalf("expected no-op scan run when all deployments disabled, got %+v err=%v", run4, err)
	}
}

func TestDeployments_CascadeDeleteAndEvents(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	ch, unsub := svc.SubscribeEvents()
	defer unsub()

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Cascade Paper", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-CASC", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	strat, err := svc.CreateStrategy(validCSPStrategy("Cascade CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	dep, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{strat.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &acc.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	// Drain until we see TopicDeployments created.
	sawCreated := false
	deadline := time.After(time.Second)
	for !sawCreated {
		select {
		case evt := <-ch:
			if evt.Topic == app.TopicDeployments && evt.Action == "created" && evt.ResourceID == dep.ID {
				sawCreated = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for TopicDeployments created event")
		}
	}

	// Deleting the strategy unlinks it and auto-pauses the now-empty deployment instead of deleting it.
	if err := svc.DeleteStrategy(strat.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}
	deps, err := svc.ListDeployments(store.DeploymentFilter{})
	if err != nil {
		t.Fatalf("ListDeployments: %v", err)
	}
	if len(deps) != 1 || deps[0].ID != dep.ID || len(deps[0].StrategyIDs) != 0 || deps[0].Enabled {
		t.Fatalf("expected 1 auto-paused empty deployment after DeleteStrategy, got %+v", deps)
	}
	// Re-enabling an empty deployment must be rejected until a strategy is attached.
	enableTrue := true
	if _, err := svc.UpdateDeployment(dep.ID, app.UpdateDeploymentInput{Enabled: &enableTrue}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when enabling empty deployment, got %v", err)
	}
}

func TestDeployments_SignalDeliverySurvivesStrategyDeleteAndIsolatesHistory(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("sig-history")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Sig Paper", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-SIG", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	if _, err := svc.UpdateSettings(settings.UpdateInput{MarketDataAccountID: &acc.ID}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	strat, err := svc.CreateStrategy(validCSPStrategy("History CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	depA, err := svc.CreateDeployment(app.CreateDeploymentInput{
		Name:        "Dep A Signal",
		StrategyIDs: []int64{strat.ID},
		Mode:        store.DeploymentModeSignalOnly,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(depA): %v", err)
	}

	// Run #1: only depA exists & is enabled.
	run1, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(run1): %v", err)
	}

	// Create depB AFTER run #1.
	depB, err := svc.CreateDeployment(app.CreateDeploymentInput{
		Name:            "Dep B Auto",
		StrategyIDs:     []int64{strat.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &acc.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(depB): %v", err)
	}

	// Run #2: both depA and depB receive signals.
	run2, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(run2): %v", err)
	}

	// Delete the strategy: both deployments survive (auto-paused) and keep their exact delivered signals.
	if err := svc.DeleteStrategy(strat.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}

	runsA, err := svc.ListScanRunsForDeployment(depA.ID, 20)
	if err != nil || len(runsA) != 2 || runsA[0].ID != run2.ID || runsA[1].ID != run1.ID {
		t.Fatalf("ListScanRunsForDeployment(depA) = (%+v, %v), want [run2, run1]", runsA, err)
	}
	runsB, err := svc.ListScanRunsForDeployment(depB.ID, 20)
	if err != nil || len(runsB) != 1 || runsB[0].ID != run2.ID {
		t.Fatalf("ListScanRunsForDeployment(depB) = (%+v, %v), want [run2] only", runsB, err)
	}

	sigsA, err := svc.ListSignals(app.ListSignalsInput{DeploymentID: &depA.ID, AllRuns: true})
	wantA := run1.SignalCount + run2.SignalCount
	if err != nil || sigsA.Total != wantA || len(sigsA.Signals) != wantA || sigsA.Signals[0].StrategyName != "History CSP" {
		t.Fatalf("ListSignals(depA) = (%+v, %v), want %d signals with preserved strategy_name", sigsA, err, wantA)
	}
	sigsB, err := svc.ListSignals(app.ListSignalsInput{DeploymentID: &depB.ID, AllRuns: true})
	if err != nil || sigsB.Total != run2.SignalCount || len(sigsB.Signals) != run2.SignalCount {
		t.Fatalf("ListSignals(depB) = (%+v, %v), want %d signals from run2 only", sigsB, err, run2.SignalCount)
	}
	for _, sig := range sigsB.Signals {
		if sig.RunID != run2.ID || sig.StrategyName != "History CSP" {
			t.Fatalf("unexpected signal in depB: %+v", sig)
		}
	}
}

func TestDeployments_MultiStrategyBundleRiskPolicy(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("bundle-trade")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Bundle Paper", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-BND", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	s1Cfg := validCSPStrategy("SPY CSP Leg1", nil)
	s1Cfg.Spec.Symbols = []string{"SPY"}
	s1Cfg.Spec.MaxOpenPositions = 2
	s1, err := svc.CreateStrategy(s1Cfg)
	if err != nil {
		t.Fatalf("CreateStrategy(s1): %v", err)
	}

	s2Cfg := validCSPStrategy("AAPL CSP Leg2", nil)
	s2Cfg.Spec.Symbols = []string{"AAPL"}
	s2Cfg.Spec.MaxOpenPositions = 2
	s2, err := svc.CreateStrategy(s2Cfg)
	if err != nil {
		t.Fatalf("CreateStrategy(s2): %v", err)
	}

	// Single multi-strategy deployment with bundle-level cap: MaxOpenPositions=1 across BOTH strategies.
	dep, err := svc.CreateDeployment(app.CreateDeploymentInput{
		Name:            "Dual Bundle",
		StrategyIDs:     []int64{s1.ID, s2.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &acc.ID,
		RiskPolicy:      &engine.PortfolioRiskSpec{MaxOpenPositions: 1},
	})
	if err != nil {
		t.Fatalf("CreateDeployment(bundle): %v", err)
	}
	if len(dep.StrategyIDs) != 2 || dep.Name != "Dual Bundle" {
		t.Fatalf("unexpected bundle deployment: %+v", dep)
	}

	// Strategy 1 places 1 order -> succeeds.
	run1, err := svc.RunScheduledStrategyForTest(ctx, s1.ID)
	if err != nil || run1.OrderCount != 1 {
		t.Fatalf("expected s1 to place 1 order, got run=%+v err=%v", run1, err)
	}

	// Strategy 2 runs in the same bundle -> blocked by bundle MaxOpenPositions=1 even though s2 itself has 0 open orders.
	run2, err := svc.RunScheduledStrategyForTest(ctx, s2.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(s2): %v", err)
	}
	if run2.OrderCount != 0 {
		t.Fatalf("expected s2 blocked by deployment RiskPolicy.MaxOpenPositions=1, got %d orders", run2.OrderCount)
	}

	// Raise bundle cap to 2 -> s2 can now place its order.
	if _, err := svc.UpdateDeployment(dep.ID, app.UpdateDeploymentInput{
		RiskPolicy: &engine.PortfolioRiskSpec{MaxOpenPositions: 2},
	}); err != nil {
		t.Fatalf("UpdateDeployment(raise cap): %v", err)
	}
	run3, err := svc.RunScheduledStrategyForTest(ctx, s2.ID)
	if err != nil || run3.OrderCount != 1 {
		t.Fatalf("expected s2 to place 1 order after raising bundle cap, got run=%+v err=%v", run3, err)
	}
}

func TestDeployments_DeployFromExperiment(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Exp Paper", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-EXP", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// Strategy 1 already exists in strategies table.
	existingStrat, err := svc.CreateStrategy(validCSPStrategy("Saved SPY CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Strategy 2 is Backtest-only (ID == 0 in experiment snapshot).
	ephemeralSnap := validCSPStrategy("ORB45 BCS 2x", nil)
	ephemeralSnap.ID = 0

	exp, err := env.store.CreateExperiment(store.ExperimentRecord{
		Name:        "CE-13 ORB45 Dual",
		Status:      "completed",
		FromDate:    "2025-01-01",
		ToDate:      "2025-11-30",
		InitialCash: 100000,
		StrategyIDs: []int64{existingStrat.ID},
		StrategiesSnapshot: []store.StrategyRecord{
			existingStrat,
			ephemeralSnap,
		},
		RiskPolicy: engine.PortfolioRiskSpec{MaxOpenPositions: 2, MaxTradesPerDay: 2},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	res, err := svc.DeployExperiment(exp.ID, app.DeployExperimentInput{
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &acc.ID,
	})
	if err != nil {
		t.Fatalf("DeployExperiment: %v", err)
	}
	if len(res.ReusedStrategyIDs) != 1 || res.ReusedStrategyIDs[0] != existingStrat.ID {
		t.Fatalf("expected existing strategy %d reused, got %+v", existingStrat.ID, res.ReusedStrategyIDs)
	}
	if len(res.CreatedStrategies) != 1 || res.CreatedStrategies[0].Name != "ORB45 BCS 2x" {
		t.Fatalf("expected 1 newly saved strategy 'ORB45 BCS 2x', got %+v", res.CreatedStrategies)
	}
	if res.Deployment.Name != "CE-13 ORB45 Dual" || len(res.Deployment.StrategyIDs) != 2 {
		t.Fatalf("unexpected deployment from experiment: %+v", res.Deployment)
	}
	if res.Deployment.SourceExperimentID == nil || *res.Deployment.SourceExperimentID != exp.ID {
		t.Fatalf("expected SourceExperimentID=%d, got %v", exp.ID, res.Deployment.SourceExperimentID)
	}
	if res.Deployment.RiskPolicy.MaxOpenPositions != 2 || res.Deployment.RiskPolicy.MaxTradesPerDay != 2 {
		t.Fatalf("expected inherited RiskPolicy {2,2}, got %+v", res.Deployment.RiskPolicy)
	}
}
