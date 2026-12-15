package app_test

import (
	"context"
	"errors"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestGuardrails_ProductionAutoExecutionViaDeployment(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("live-broker")
	svc.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		if creds.Env == "production" {
			return fb, "live", nil
		}
		return fb, "sandbox", nil
	})

	prodAcc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Live Prod Account",
		Provider:  "alpaca",
		Env:       "production",
		AccountID: "LIVE-999",
		Token:     "live-tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(prod): %v", err)
	}

	stratRec, err := svc.CreateStrategy(validCSPStrategy("Live CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{stratRec.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &prodAcc.ID,
	}); err != nil {
		t.Fatalf("CreateDeployment(prod auto): %v", err)
	}

	// Auto-execute is enabled in production mode when an explicit auto deployment binds a production account.
	run, err := svc.RunScheduledStrategyForTest(ctx, stratRec.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(prod): %v", err)
	}
	if run.SignalCount == 0 {
		t.Fatalf("expected scan signals to be generated in production mode, got %+v", run)
	}
	if run.OrderCount == 0 {
		t.Fatalf("expected auto order in production mode, got %d (err=%q)", run.OrderCount, run.ErrorMsg)
	}

	_, orderCalls := fb.counts()
	if orderCalls == 0 {
		t.Fatalf("expected broker PlaceOrder calls in production auto-execute, got %d", orderCalls)
	}

	orders, err := svc.ListOrders(store.TradeOrderFilter{})
	if err != nil || len(orders) < 1 {
		t.Fatalf("expected >=1 persisted orders after production auto execution, got %+v err=%v", orders, err)
	}
}

func TestGuardrails_UnconfiguredBrokerScanGraceful(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	stratRec, err := svc.CreateStrategy(validCSPStrategy("Unconfigured CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs: []int64{stratRec.ID},
		Mode:        store.DeploymentModeSignalOnly,
	}); err != nil {
		t.Fatalf("CreateDeployment(signal_only): %v", err)
	}

	// No market_data_account_id and no broker accounts configured -> graceful error, no panic.
	run, err := svc.RunScheduledStrategyForTest(ctx, stratRec.ID)
	if err == nil && run.Status == "completed" && run.SignalCount > 0 {
		t.Fatalf("expected scan without configured broker to fail or produce no signals, got %+v", run)
	}
	if h := svc.Health(); h.BrokerConfigured {
		t.Fatalf("expected BrokerConfigured=false, got %+v", h)
	}
}

func TestGuardrails_ExplicitBrokerAccountRequiredForAutoDeployment(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("default-sandbox")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Paper Account",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-DEFAULT",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	if _, err := svc.UpdateSettings(settings.UpdateInput{MarketDataAccountID: &acc.ID}); err != nil {
		t.Fatalf("UpdateSettings(market_data_account_id): %v", err)
	}

	stratRec, err := svc.CreateStrategy(validCSPStrategy("Guardrail CSP", nil))
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// 1. Creating an "auto" deployment without broker_account_id must be rejected.
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs: []int64{stratRec.ID},
		Mode:        store.DeploymentModeAuto,
	}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateDeployment(auto without account) err=%v, want ErrInvalidInput", err)
	}

	// 2. Creating a "signal_only" deployment with broker_account_id must be rejected.
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{stratRec.ID},
		Mode:            store.DeploymentModeSignalOnly,
		BrokerAccountID: &acc.ID,
	}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateDeployment(signal_only with account) err=%v, want ErrInvalidInput", err)
	}

	// 3. Valid "signal_only" deployment succeeds and emits signals with ZERO orders.
	sigDep, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs: []int64{stratRec.ID},
		Mode:        store.DeploymentModeSignalOnly,
	})
	if err != nil {
		t.Fatalf("CreateDeployment(signal_only): %v", err)
	}
	run, err := svc.RunScheduledStrategyForTest(ctx, stratRec.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest(signal-only): %v", err)
	}
	if run.Mode != "signal_only" || run.SignalCount == 0 || run.OrderCount != 0 {
		t.Fatalf("unexpected signal-only scan run: %+v", run)
	}
	_, orderCalls := fb.counts()
	if orderCalls != 0 {
		t.Fatalf("expected 0 broker orders for signal-only deployment, got %d", orderCalls)
	}

	// 4. Switching signal_only -> auto without broker_account_id must fail.
	autoMode := store.DeploymentModeAuto
	if _, err := svc.UpdateDeployment(sigDep.ID, app.UpdateDeploymentInput{Mode: &autoMode}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("UpdateDeployment(auto without account) err=%v, want ErrInvalidInput", err)
	}

	// 5. Deleting a broker account cascade-deletes bound auto deployments AND clears market_data_account_id.
	if _, err := svc.CreateDeployment(app.CreateDeploymentInput{
		StrategyIDs:     []int64{stratRec.ID},
		Mode:            store.DeploymentModeAuto,
		BrokerAccountID: &acc.ID,
	}); err != nil {
		t.Fatalf("CreateDeployment(auto): %v", err)
	}
	if err := svc.DeleteBrokerAccount(acc.ID); err != nil {
		t.Fatalf("DeleteBrokerAccount: %v", err)
	}
	remainingDeps, err := svc.ListDeployments(store.DeploymentFilter{StrategyID: &stratRec.ID})
	if err != nil {
		t.Fatalf("ListDeployments after account delete: %v", err)
	}
	if len(remainingDeps) != 1 || remainingDeps[0].Mode != store.DeploymentModeSignalOnly {
		t.Fatalf("expected only signal_only deployment remaining after account delete, got %+v", remainingDeps)
	}
	if cfg := svc.GetSettings(); cfg.MarketDataAccountID != nil {
		t.Fatalf("expected market_data_account_id cleared after account delete, got %v", *cfg.MarketDataAccountID)
	}
}

func TestGuardrails_SettingsTreasurySyncAndRuntimeLifecycle(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	// Update settings with manual risk-free rate and Databento market data source.
	pub, err := svc.UpdateSettings(settings.UpdateInput{
		RiskFreeRateMode:   "manual",
		RiskFreeRateManual: floatPtr(0.0425),
		MarketData: &settings.MarketDataSettingsUpdate{
			Sources: []settings.MarketDataSourceUpdate{
				{Provider: "databento", APIKey: "db-secret-key-1234"},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings(manual): %v", err)
	}
	if pub.RiskFreeRateMode != "manual" || len(pub.MarketData.Sources) == 0 || !pub.MarketData.Sources[0].KeySet {
		t.Fatalf("unexpected public config after UpdateSettings: %+v", pub)
	}
	if h := svc.Health(); !h.DatabentoConfigured {
		t.Fatalf("expected Health.DatabentoConfigured=true, got %+v", h)
	}

	// Sync US Treasury yield curves from mock server and switch to treasury mode.
	curve, err := svc.SyncTreasuryRates(ctx)
	if err != nil {
		t.Fatalf("SyncTreasuryRates: %v", err)
	}
	r30, ok := curve.RateForDTE(30)
	if curve.AsOf != "2026-12-07" || !ok || r30 <= 0 {
		t.Fatalf("unexpected synced treasury curve: %+v (r30=%v ok=%v)", curve, r30, ok)
	}

	pub2, err := svc.UpdateSettings(settings.UpdateInput{
		RiskFreeRateMode:   "auto",
		RiskFreeRateManual: floatPtr(0.0425),
	})
	if err != nil {
		t.Fatalf("UpdateSettings(auto): %v", err)
	}
	gotSettings := svc.GetSettings()
	if pub2.RiskFreeRateMode != "auto" || gotSettings.RiskFreeRateMode != "auto" || gotSettings.TreasuryCurve == nil {
		t.Fatalf("expected auto mode with cached curve, got %+v", gotSettings)
	}

	// Start/Reconcile/Stop supervisor and runtime safely.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	svc.StartSupervisor(runCtx)
	svc.ReconcileRuntime()
	svc.StopSupervisor()
}
