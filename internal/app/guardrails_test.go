package app_test

import (
	"context"
	"strings"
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
		Provider:  "tradier",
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

	// Auto-execute must be blocked in production mode even though signals are generated.
	run, err := svc.RunScan(ctx, nil)
	if err != nil {
		t.Fatalf("RunScan(prod): %v", err)
	}
	if run.SignalCount == 0 {
		t.Fatalf("expected scan signals to still be generated in production mode, got %+v", run)
	}
	if run.OrderCount != 0 {
		t.Fatalf("expected 0 auto orders in production mode, got %d", run.OrderCount)
	}
	if !strings.Contains(strings.ToLower(run.ErrorMsg), "sandbox") && !strings.Contains(strings.ToLower(run.ErrorMsg), "live") && !strings.Contains(strings.ToLower(run.ErrorMsg), "production") {
		t.Fatalf("expected production auto-execute warning in ErrorMsg, got %q", run.ErrorMsg)
	}

	_, orderCalls := fb.counts()
	if orderCalls != 0 {
		t.Fatalf("expected 0 broker PlaceOrder calls in production auto-execute, got %d", orderCalls)
	}

	// Manual ExecuteSignal in production mode without explicit confirmation is also blocked.
	sigs, err := svc.ListSignals(app.ListSignalsInput{RunID: &run.ID})
	if err != nil || len(sigs.Signals) == 0 {
		t.Fatalf("ListSignals: got %+v err=%v", sigs, err)
	}
	if _, err := svc.ExecuteSignal(ctx, sigs.Signals[0].ID, executor.ExecuteOptions{
		Quantity:  1,
		OrderType: "limit",
		Duration:  "day",
	}); err == nil {
		t.Fatalf("expected manual ExecuteSignal without live confirmation to be blocked in production mode")
	}

	orders, err := svc.ListOrders(store.TradeOrderFilter{})
	if err != nil || len(orders) != 0 {
		t.Fatalf("expected 0 persisted orders after blocked production attempts, got %+v err=%v", orders, err)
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
	if h := svc.Health(); h.TradierConfigured {
		t.Fatalf("expected TradierConfigured=false, got %+v", h)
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
