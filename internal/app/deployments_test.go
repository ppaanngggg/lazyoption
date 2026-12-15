package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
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
		StrategyID: strat.ID,
		Mode:       store.DeploymentModeSignalOnly,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(signal_only): %v", err)
	}
	depA, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyID:      strat.ID,
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &accA.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(auto A): %v", err)
	}
	depB, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyID:      strat.ID,
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &accB.ID,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(auto B): %v", err)
	}

	// Duplicate deployment must return ErrConflict.
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyID:      strat.ID,
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &accA.ID,
	}); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("duplicate CreateDeployment err=%v, want ErrConflict", err)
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
		StrategyID:      strat.ID,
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

	// Deleting the strategy cascade-deletes its deployments.
	if err := svc.DeleteStrategy(strat.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}
	deps, err := svc.ListDeployments(store.DeploymentFilter{})
	if err != nil {
		t.Fatalf("ListDeployments: %v", err)
	}
	if len(deps) != 0 {
		t.Fatalf("expected 0 deployments after DeleteStrategy, got %+v", deps)
	}
}
