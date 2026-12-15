package app_test

import (
	"context"
	"errors"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

func TestIsolation_BrokerAccountDefaultsAndHealth(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc

	h0 := svc.Health()
	if h0.Status != "ok" || h0.BrokerConfigured || h0.BrokerAccountsCount != 0 || h0.DefaultBrokerAccount != nil {
		t.Fatalf("unexpected initial health: %+v", h0)
	}

	acc1, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Tradier Sandbox",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "VA-SANDBOX-1",
		Token:     "tok-sandbox-1",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	acc2, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Alpaca Live",
		Provider:  "alpaca",
		Env:       "production",
		AccountID: "AP-LIVE-2",
		Token:     "key:secret",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}

	h1 := svc.Health()
	if !h1.BrokerConfigured || h1.BrokerAccountsCount != 2 || h1.Mode != "sandbox" {
		t.Fatalf("unexpected health with sandbox default: %+v", h1)
	}
	if h1.DefaultBrokerAccount == nil || h1.DefaultBrokerAccount.ID != acc1.ID {
		t.Fatalf("expected acc1 as default, got %+v", h1.DefaultBrokerAccount)
	}

	// Promote acc2 (production) to default -> Health mode switches to "live".
	accounts, err := svc.SetDefaultBrokerAccount(acc2.ID)
	if err != nil {
		t.Fatalf("SetDefaultBrokerAccount: %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(accounts))
	}
	h2 := svc.Health()
	if h2.Mode != "live" || h2.DefaultBrokerAccount == nil || h2.DefaultBrokerAccount.ID != acc2.ID {
		t.Fatalf("expected live mode with acc2 default, got %+v", h2)
	}

	// Delete default acc2 -> acc1 is promoted back to default and mode returns to sandbox.
	if err := svc.DeleteBrokerAccount(acc2.ID); err != nil {
		t.Fatalf("DeleteBrokerAccount(acc2): %v", err)
	}
	h3 := svc.Health()
	if h3.BrokerAccountsCount != 1 || h3.Mode != "sandbox" || h3.DefaultBrokerAccount == nil || h3.DefaultBrokerAccount.ID != acc1.ID {
		t.Fatalf("expected fallback to acc1 sandbox default, got %+v", h3)
	}
}

func TestIsolation_SplitMarketDataAndTradingBroker(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	mdBroker := newFakeBroker("market-data-only")
	tradeBroker := newFakeBroker("trading-only")
	tradeBroker.balances = broker.Balance{
		TotalEquity: 250000,
		TotalCash:   200000,
		OptionBP:    180000,
	}

	svc.SetMarketDataFactory(func(_ broker.Credentials) (broker.MarketDataProvider, error) {
		return mdBroker, nil
	})
	svc.SetTradingBrokerFactory(func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		if creds.Env == "production" {
			return tradeBroker, "live", nil
		}
		return tradeBroker, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Split Paper",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "VA-SPLIT",
		Token:     "tok-split",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	strat := validCSPStrategy("Split CSP", &acc.ID)
	strat.AutoExecute = true
	if _, err := svc.CreateStrategy(strat); err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	run, err := svc.RunScan(ctx, nil)
	if err != nil {
		t.Fatalf("RunScan: %v", err)
	}
	if run.SignalCount == 0 || run.OrderCount == 0 {
		t.Fatalf("expected signals and auto-executed order, got %+v", run)
	}

	mdQuotes, mdOrders := mdBroker.counts()
	trQuotes, trOrders := tradeBroker.counts()
	if mdQuotes == 0 || mdOrders != 0 {
		t.Fatalf("expected market data provider to serve quotes only (quotes=%d, orders=%d)", mdQuotes, mdOrders)
	}
	if trQuotes != 0 || trOrders == 0 {
		t.Fatalf("expected trading broker to serve orders only (quotes=%d, orders=%d)", trQuotes, trOrders)
	}

	portfolio, err := svc.GetBrokerAccountPortfolio(ctx, acc.ID)
	if err != nil {
		t.Fatalf("GetBrokerAccountPortfolio: %v", err)
	}
	if portfolio.Balance.OptionBP != 180000 {
		t.Fatalf("expected portfolio from trading broker (BP=180000), got %+v", portfolio.Balance)
	}
}

func TestIsolation_MultiAccountScopedPortfolioOrdersAndSync(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	b1 := newFakeBroker("acc-1")
	b1.balances = broker.Balance{TotalEquity: 100000, TotalCash: 90000, OptionBP: 80000}
	b1.setPositions([]broker.Position{{Symbol: "SPY", Quantity: 100, CostBasis: 50000}})

	b2 := newFakeBroker("acc-2")
	b2.balances = broker.Balance{TotalEquity: 50000, TotalCash: 45000, OptionBP: 40000}
	b2.setPositions([]broker.Position{{Symbol: "AAPL", Quantity: 200, CostBasis: 38000}})

	svc.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		mode := "sandbox"
		if creds.Env == "production" {
			mode = "live"
		}
		switch creds.AccountID {
		case "ACC-1":
			return b1, mode, nil
		case "ACC-2":
			return b2, mode, nil
		default:
			return b1, mode, nil
		}
	})

	acc1, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Account One", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-1", Token: "tok-1", IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	acc2, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Account Two", Provider: "alpaca", Env: "sandbox", AccountID: "ACC-2", Token: "tok-2",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}

	// Verify account-scoped portfolios are isolated.
	p1, err := svc.GetBrokerAccountPortfolio(ctx, acc1.ID)
	if err != nil {
		t.Fatalf("GetBrokerAccountPortfolio(acc1): %v", err)
	}
	p2, err := svc.GetBrokerAccountPortfolio(ctx, acc2.ID)
	if err != nil {
		t.Fatalf("GetBrokerAccountPortfolio(acc2): %v", err)
	}
	if p1.Balance.TotalEquity != 100000 || len(p1.Positions) != 1 || p1.Positions[0].Symbol != "SPY" {
		t.Fatalf("unexpected acc1 portfolio: %+v", p1)
	}
	if p2.Balance.TotalEquity != 50000 || len(p2.Positions) != 1 || p2.Positions[0].Symbol != "AAPL" {
		t.Fatalf("unexpected acc2 portfolio: %+v", p2)
	}

	// Create one strategy bound to acc1 (SPY) and one bound to acc2 (AAPL).
	s1 := validCSPStrategy("Acc1 SPY CSP", &acc1.ID)
	s1.Spec.Symbols = []string{"SPY"}
	s1.AutoExecute = true
	s1Rec, err := svc.CreateStrategy(s1)
	if err != nil {
		t.Fatalf("CreateStrategy s1: %v", err)
	}

	s2 := validCSPStrategy("Acc2 AAPL CSP", &acc2.ID)
	s2.Spec.Symbols = []string{"AAPL"}
	s2.AutoExecute = true
	s2Rec, err := svc.CreateStrategy(s2)
	if err != nil {
		t.Fatalf("CreateStrategy s2: %v", err)
	}

	run, err := svc.RunScan(ctx, nil)
	if err != nil {
		t.Fatalf("RunScan: %v", err)
	}
	if run.OrderCount != 2 {
		t.Fatalf("expected 2 auto orders (one per account), got %+v", run)
	}

	ordersAcc1, err := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: &acc1.ID})
	if err != nil {
		t.Fatalf("ListOrders(acc1): %v", err)
	}
	ordersAcc2, err := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: &acc2.ID})
	if err != nil {
		t.Fatalf("ListOrders(acc2): %v", err)
	}
	if len(ordersAcc1) != 1 || ordersAcc1[0].StrategyID == nil || *ordersAcc1[0].StrategyID != s1Rec.ID || ordersAcc1[0].Symbol != "SPY" {
		t.Fatalf("unexpected acc1 orders: %+v", ordersAcc1)
	}
	if len(ordersAcc2) != 1 || ordersAcc2[0].StrategyID == nil || *ordersAcc2[0].StrategyID != s2Rec.ID || ordersAcc2[0].Symbol != "AAPL" {
		t.Fatalf("unexpected acc2 orders: %+v", ordersAcc2)
	}

	// Mark both broker orders as filled, then sync ONLY acc1 first.
	b1.markOrderFilled(ordersAcc1[0].BrokerOrderID, 3.30)
	b2.markOrderFilled(ordersAcc2[0].BrokerOrderID, 3.15)

	if _, err := svc.SyncOrders(ctx, &acc1.ID); err != nil {
		t.Fatalf("SyncOrders(acc1): %v", err)
	}
	afterAcc1Sync1, _ := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: &acc1.ID})
	afterAcc1Sync2, _ := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: &acc2.ID})
	if afterAcc1Sync1[0].Status != "filled" {
		t.Fatalf("expected acc1 order filled after scoped sync, got %s", afterAcc1Sync1[0].Status)
	}
	if afterAcc1Sync2[0].Status == "filled" {
		t.Fatalf("expected acc2 order still open after acc1-only sync, got %s", afterAcc1Sync2[0].Status)
	}

	// Sync all accounts -> acc2 order now becomes filled too.
	if _, err := svc.SyncOrders(ctx, nil); err != nil {
		t.Fatalf("SyncOrders(all): %v", err)
	}
	afterAllSync2, _ := svc.ListOrders(store.TradeOrderFilter{BrokerAccountID: &acc2.ID})
	if afterAllSync2[0].Status != "filled" {
		t.Fatalf("expected acc2 order filled after all-accounts sync, got %s", afterAllSync2[0].Status)
	}
}

func TestIsolation_ExperimentDoesNotPolluteLiveData(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	seedMarketLake(t, env.dataDir)

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name:      "Replay Isolated Account",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-ISO",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	strat := validCSPStrategy("Replay CSP", &acc.ID)
	strat.AutoExecute = true
	strat.Spec.Entry.OrderType = "market"
	stratRec, err := svc.CreateStrategy(strat)
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	created, err := svc.CreateExperiment(app.CreateExperimentInput{
		Name:        "Isolated Replay",
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-15",
		InitialCash: 100000,
		StrategyIDs: []int64{stratRec.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	done := waitForExperimentTerminal(t, svc, created.ID)
	if done.Status != "completed" {
		t.Fatalf("expected completed experiment, got status=%s err=%s", done.Status, done.ErrorMsg)
	}

	// Experiment has its own orders, signals, and ledger.
	expOrders, err := svc.ListExperimentOrders(done.ID, app.ExperimentOrdersQuery{Limit: 100})
	if err != nil || len(expOrders.Items) == 0 {
		t.Fatalf("expected experiment orders, got len=%d err=%v", len(expOrders.Items), err)
	}
	expSignals, err := svc.ListExperimentSignals(done.ID, app.ExperimentSignalsQuery{})
	if err != nil || len(expSignals.Items) == 0 {
		t.Fatalf("expected experiment signals, got signals=%d err=%v", len(expSignals.Items), err)
	}
	expLedger, err := svc.ListExperimentLedger(done.ID, app.ExperimentLedgerQuery{})
	if err != nil || len(expLedger.Items) == 0 {
		t.Fatalf("expected experiment ledger events, got len=%d err=%v", len(expLedger.Items), err)
	}

	// Live tables must remain completely untouched.
	liveOrders, err := svc.ListOrders(store.TradeOrderFilter{})
	if err != nil || len(liveOrders) != 0 {
		t.Fatalf("expected 0 live orders, got %d err=%v", len(liveOrders), err)
	}
	liveRuns, err := svc.ListScanRuns(20)
	if err != nil || len(liveRuns) != 0 {
		t.Fatalf("expected 0 live scan runs, got %d err=%v", len(liveRuns), err)
	}
	liveSignals, err := svc.ListSignals(app.ListSignalsInput{})
	if err != nil || liveSignals.Run != nil || len(liveSignals.Signals) != 0 {
		t.Fatalf("expected 0 live signals, got %+v err=%v", liveSignals, err)
	}
	liveGroups, err := svc.ListTradeGroups(store.TradeGroupFilter{})
	if err != nil || len(liveGroups) != 0 {
		t.Fatalf("expected 0 live trade groups, got %d err=%v", len(liveGroups), err)
	}

	// Deleting the experiment cleans it up and returns ErrNotFound afterward.
	if err := svc.DeleteExperiment(done.ID); err != nil {
		t.Fatalf("DeleteExperiment: %v", err)
	}
	if _, err := svc.GetExperiment(done.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	// Sanity check unused import guard.
	_ = executor.ExecuteOptions{}
}
