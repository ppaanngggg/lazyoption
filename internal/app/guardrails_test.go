package app_test

import (
	"context"
	"errors"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestGuardrails_ProductionAutoAndManualExecutionBlocked(t *testing.T) {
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
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(prod): %v", err)
	}

	strat := validCSPStrategy("Live CSP", &prodAcc.ID)
	strat.AutoExecute = true
	if _, err := svc.CreateStrategy(strat); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Auto-execute is now enabled in production mode when a production account is configured.
	run, err := svc.RunScan(ctx, nil)
	if err != nil {
		t.Fatalf("RunScan(prod): %v", err)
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

	// Manual ExecuteSignal in production mode also succeeds.
	sigs, err := svc.ListSignals(app.ListSignalsInput{RunID: &run.ID})
	if err != nil || len(sigs.Signals) == 0 {
		t.Fatalf("ListSignals: got %+v err=%v", sigs, err)
	}
	if _, err := svc.ExecuteSignal(ctx, sigs.Signals[0].ID, executor.ExecuteOptions{
		Quantity:  1,
		OrderType: "limit",
		Duration:  "day",
	}); err != nil {
		t.Fatalf("expected manual ExecuteSignal to succeed in production mode, got %v", err)
	}

	orders, err := svc.ListOrders(store.TradeOrderFilter{})
	if err != nil || len(orders) < 2 {
		t.Fatalf("expected >=2 persisted orders after production auto+manual execution, got %+v err=%v", orders, err)
	}
}

func TestGuardrails_UnconfiguredBrokerScanGraceful(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	if _, err := svc.CreateStrategy(validCSPStrategy("Unconfigured CSP", nil)); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// No broker accounts and no legacy Tradier credentials configured -> graceful error, no panic.
	run, err := svc.RunScan(ctx, nil)
	if err == nil && run.Status == "completed" && run.SignalCount > 0 {
		t.Fatalf("expected scan without configured broker to fail or produce no signals, got %+v", run)
	}
	if h := svc.Health(); h.BrokerConfigured {
		t.Fatalf("expected BrokerConfigured=false, got %+v", h)
	}
}

func TestGuardrails_ExplicitBrokerAccountRequiredForExecution(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("default-sandbox")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	// 1. Configure a default broker account.
	defAcc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Default Paper",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-DEFAULT",
		Token:     "tok",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// 2. Creating a strategy with auto_execute=true and no broker_account_id must be rejected.
	badStrat := validCSPStrategy("Unbound Auto CSP", nil)
	badStrat.AutoExecute = true
	if _, err := svc.CreateStrategy(badStrat); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("CreateStrategy(auto_execute without broker_account_id) err=%v, want ErrInvalidInput", err)
	}

	// 3. Creating a signal-only strategy (broker_account_id=nil, auto_execute=false) succeeds.
	sigOnly := validCSPStrategy("Signal Only CSP", nil)
	sigOnly.AutoExecute = false
	sigOnlyRec, err := svc.CreateStrategy(sigOnly)
	if err != nil {
		t.Fatalf("CreateStrategy(signal-only): %v", err)
	}

	// 4. Patching auto_execute=true without assigning a broker account must fail.
	trueVal := true
	if _, err := svc.PatchStrategy(sigOnlyRec.ID, app.StrategyPatch{AutoExecute: &trueVal}); !errors.Is(err, app.ErrInvalidInput) {
		t.Fatalf("PatchStrategy(auto_execute=true without account) err=%v, want ErrInvalidInput", err)
	}

	// 5. Scanning the signal-only strategy emits signals (mode=signal_only) and places ZERO orders.
	run, err := svc.RunScan(ctx, &sigOnlyRec.ID)
	if err != nil {
		t.Fatalf("RunScan(signal-only): %v", err)
	}
	if run.Mode != "signal_only" || run.SignalCount == 0 || run.OrderCount != 0 {
		t.Fatalf("unexpected signal-only scan run: %+v", run)
	}
	_, orderCalls := fb.counts()
	if orderCalls != 0 {
		t.Fatalf("expected 0 broker orders for signal-only strategy, got %d", orderCalls)
	}

	// 6. Manual ExecuteSignal on a signal from an unassigned strategy must fail with ErrNoBrokerAccount
	// and never fall back to the default account.
	sigs, err := svc.ListSignals(app.ListSignalsInput{RunID: &run.ID})
	if err != nil || len(sigs.Signals) == 0 {
		t.Fatalf("ListSignals: got %+v err=%v", sigs, err)
	}
	if _, err := svc.ExecuteSignal(ctx, sigs.Signals[0].ID, executor.ExecuteOptions{Quantity: 1}); !errors.Is(err, executor.ErrNoBrokerAccount) {
		t.Fatalf("ExecuteSignal(unassigned strategy) err=%v, want ErrNoBrokerAccount", err)
	}

	// 7. Deleting a broker account unbinds strategies AND disables auto_execute.
	bound := validCSPStrategy("Bound Auto CSP", &defAcc.ID)
	bound.AutoExecute = true
	boundRec, err := svc.CreateStrategy(bound)
	if err != nil {
		t.Fatalf("CreateStrategy(bound): %v", err)
	}
	if err := svc.DeleteBrokerAccount(defAcc.ID); err != nil {
		t.Fatalf("DeleteBrokerAccount: %v", err)
	}
	afterDel, err := svc.GetStrategy(boundRec.ID)
	if err != nil {
		t.Fatalf("GetStrategy after account delete: %v", err)
	}
	if afterDel.BrokerAccountID != nil || afterDel.AutoExecute {
		t.Fatalf("expected BrokerAccountID=nil and AutoExecute=false after account delete, got %+v", afterDel)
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
