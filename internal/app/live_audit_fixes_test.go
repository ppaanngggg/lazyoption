package app_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
)

func drainReconciliationEvents(ch <-chan app.Event) []app.Event {
	var out []app.Event
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			if ev.Topic == app.TopicReconciliation {
				out = append(out, ev)
			}
		default:
			return out
		}
	}
}

func TestReconcileDrift_SSEDedupAndCacheRefreshOnMarkClaimDeleteAndActiveAccounts(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("alpaca")
	fb.mu.Lock()
	fb.balances = broker.Balance{TotalEquity: 100000, TotalCash: 95000, OptionBP: 95000, UnrealizedPL: 250}
	fb.mu.Unlock()
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Drift Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-DRIFT", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	ch, unsub := svc.SubscribeEvents()
	defer unsub()

	// 1. Seed 1 untracked non-expired broker position -> first reconcile emits exactly 1 "drift" SSE event.
	expFuture := time.Now().AddDate(0, 0, 21).Format("2006-01-02")
	expShortFuture := time.Now().AddDate(0, 0, 21).Format("060102")
	occ1 := fmt.Sprintf("SPY%sP00500000", expShortFuture)
	occ2 := fmt.Sprintf("QQQ%sP00480000", expShortFuture)
	fb.setPositions([]broker.Position{{Symbol: occ1, Quantity: -1}})

	rep1, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil || rep1.DriftCount != 1 {
		t.Fatalf("ReconcileBrokerAccount #1 = (%+v, %v), want DriftCount=1", rep1, err)
	}
	evs := drainReconciliationEvents(ch)
	if len(evs) != 1 || evs[0].Action != "drift" {
		t.Fatalf("expected 1 drift SSE event on 0->1 transition, got %+v", evs)
	}

	// 2. Repeated ReconcileBrokerAccount with unchanged DriftCount == 1 MUST NOT emit SSE (breaks infinite loop).
	rep2, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil || rep2.DriftCount != 1 {
		t.Fatalf("ReconcileBrokerAccount #2 = (%+v, %v), want DriftCount=1", rep2, err)
	}
	if evs = drainReconciliationEvents(ch); len(evs) != 0 {
		t.Fatalf("expected 0 SSE events when DriftCount unchanged (1->1), got %+v", evs)
	}

	// 3. DriftCount changing 1 -> 2 DOES emit a fresh "drift" SSE event.
	fb.setPositions([]broker.Position{{Symbol: occ1, Quantity: -1}, {Symbol: occ2, Quantity: -2}})
	rep3, err := svc.ReconcileBrokerAccount(ctx, acc.ID)
	if err != nil || rep3.DriftCount != 2 {
		t.Fatalf("ReconcileBrokerAccount #3 = (%+v, %v), want DriftCount=2", rep3, err)
	}
	if evs = drainReconciliationEvents(ch); len(evs) != 1 || evs[0].Action != "drift" {
		t.Fatalf("expected 1 drift SSE event on 1->2 transition, got %+v", evs)
	}

	// 4. Claiming both untracked positions refreshes cached drift summary -> 0 and emits "synced".
	fb.setPositions([]broker.Position{{Symbol: occ1, Quantity: -1}})
	claimed, err := svc.ClaimBrokerPosition(acc.ID, executor.ClaimPositionInput{
		Symbol:      "SPY",
		Structure:   "csp",
		Expiration:  expFuture,
		Quantity:    1,
		EntryCredit: 2.00,
		Legs:        []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: expFuture, ContractSymbol: occ1, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("ClaimBrokerPosition: %v", err)
	}
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 0 {
		t.Fatalf("expected ClaimBrokerPosition to refresh cached drift to 0, got %+v", sum)
	}
	if evs = drainReconciliationEvents(ch); len(evs) != 1 || evs[0].Action != "synced" {
		t.Fatalf("expected 1 synced SSE event after ClaimBrokerPosition, got %+v", evs)
	}

	// 5. Broker closes position externally -> drift=1; then MarkTradeGroup marks local group closed -> auto-refreshes drift=0!
	fb.setPositions([]broker.Position{})
	if _, err := svc.ReconcileBrokerAccount(ctx, acc.ID); err != nil {
		t.Fatalf("ReconcileBrokerAccount(external close): %v", err)
	}
	_ = drainReconciliationEvents(ch)
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 1 {
		t.Fatalf("expected TotalDriftCount=1 before MarkTradeGroup, got %+v", sum)
	}

	marked, err := svc.MarkTradeGroup(claimed.ID, executor.MarkTradeGroupInput{
		Status:     "closed",
		ClosePrice: 0.50,
	})
	if err != nil || marked.Status != "closed" {
		t.Fatalf("MarkTradeGroup: (%+v, %v)", marked, err)
	}
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 0 {
		t.Fatalf("expected MarkTradeGroup to refresh cached drift to 0, got %+v", sum)
	}
	if evs = drainReconciliationEvents(ch); len(evs) != 1 || evs[0].Action != "synced" {
		t.Fatalf("expected synced SSE event after MarkTradeGroup, got %+v", evs)
	}

	// 6. AccountEquitySnapshot records cumulative RealizedPL (+150 from marked group).
	if _, err := svc.GetBrokerAccountPortfolio(ctx, acc.ID); err != nil {
		t.Fatalf("GetBrokerAccountPortfolio: %v", err)
	}
	snaps, err := svc.ListBrokerAccountEquitySnapshots(acc.ID, "", "", 10)
	if err != nil || len(snaps) != 1 || math.Abs(snaps[0].RealizedPL-150.0) > 1e-6 {
		t.Fatalf("expected snapshot RealizedPL=150.0, got %+v (err=%v)", snaps, err)
	}

	// 7. DeleteTradeGroup on an open group refreshes drift cache immediately.
	orphan, err := env.store.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, Symbol: "QQQ", Structure: "csp",
		Expiration: "2026-06-19", OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 480, ContractSymbol: occ2, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup orphan: %v", err)
	}
	if _, err := svc.ReconcileBrokerAccount(ctx, acc.ID); err != nil {
		t.Fatalf("ReconcileBrokerAccount(orphan): %v", err)
	}
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 1 {
		t.Fatalf("expected TotalDriftCount=1 with orphan group, got %+v", sum)
	}
	if err := svc.DeleteTradeGroup(orphan.ID); err != nil {
		t.Fatalf("DeleteTradeGroup: %v", err)
	}
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 0 {
		t.Fatalf("expected DeleteTradeGroup to refresh cached drift to 0, got %+v", sum)
	}

	// 8. ReconcileActiveAccounts re-checks accounts with cached positive drift even after last open TradeGroup closes.
	ghost, _ := env.store.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, Symbol: "QQQ", Structure: "csp",
		Expiration: "2026-06-19", OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 480, ContractSymbol: occ2, Quantity: 1}},
	})
	_, _ = svc.ReconcileBrokerAccount(ctx, acc.ID)
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 1 {
		t.Fatalf("expected TotalDriftCount=1, got %+v", sum)
	}
	ghost.Status = "closed"
	ghost.RemainingQuantity = 0
	_, _ = env.store.UpdateTradeGroup(ghost)
	svc.ReconcileActiveAccounts(ctx)
	if sum := svc.GetReconciliationSummary(); sum.TotalDriftCount != 0 {
		t.Fatalf("expected ReconcileActiveAccounts to clear drift on account whose last group closed, got %+v", sum)
	}
}

func TestCancelBrokerAccountOrder_SyncsOnCancelFailure(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("alpaca")
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})
	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Cancel Race", Provider: "alpaca", Env: "sandbox", AccountID: "PA-RACE", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	// Seed a local open order that actually filled at the broker right before CancelOrder (so CancelOrder returns 422).
	ord, err := env.store.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, BrokerOrderID: "BRK-422",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000",
		Quantity: 1, LimitPrice: 2.00, Status: "open", OrderIntent: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-06-19", ContractSymbol: "SPY260619P00500000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}
	fb.mu.Lock()
	fb.orders["BRK-422"] = broker.BrokerOrder{ID: "BRK-422", Status: "filled", ExecQuantity: 1, AvgFillPrice: 2.05}
	fb.cancelErr = errors.New("422 order is already filled")
	fb.mu.Unlock()

	if err := svc.CancelBrokerAccountOrder(ctx, acc.ID, "BRK-422"); err == nil {
		t.Fatalf("expected error from failed CancelOrder")
	}
	gotOrd, err := env.store.GetTradeOrder(ord.ID)
	if err != nil || gotOrd == nil || gotOrd.Status != "filled" || gotOrd.FilledQuantity != 1 {
		t.Fatalf("expected forced SyncOrders on CancelBrokerAccountOrder error to absorb fill, got %+v (err=%v)", gotOrd, err)
	}
}

func TestRuntime_EODSettlementAtClosePlus1m_AndStartupCatchup(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	fb := newFakeBroker("alpaca")
	fb.mu.Lock()
	fb.balances = broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000}
	// Alpaca still holds the expired option in /v2/positions overnight!
	fb.positions = []broker.Position{{Symbol: "SPY260501P00500000", Quantity: -2}}
	fb.quotes["SPY"] = 512.0
	fb.mu.Unlock()
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "EOD Settle", Provider: "alpaca", Env: "sandbox", AccountID: "PA-EOD", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	tg, err := env.store.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-01", OpenQuantity: 2, RemainingQuantity: 2, EntryCredit: 1.50, Collateral: 100000, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-01", ContractSymbol: "SPY260501P00500000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	// Verify scheduler Runtime gates OnEODSettlement strictly to >= closeT + 1m (16:01 ET).
	loc := marketclock.NYLocation()
	var clockMu sync.Mutex
	now := time.Date(2026, 5, 1, 16, 0, 30, 0, loc) // 16:00:30 ET (< 16:01 ET)
	settledCh := make(chan struct{}, 2)

	rt := scheduler.NewRuntime(scheduler.RuntimeConfig{
		Store:             env.store,
		Clock:             func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return now },
		ReconcileInterval: 10 * time.Millisecond,
		OnEODSettlement: func(sCtx context.Context) {
			svc.SettleExpiredPositions(sCtx)
			select {
			case settledCh <- struct{}{}:
			default:
			}
		},
	})
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	rt.Start(runCtx)
	defer rt.Stop()

	// At 16:00:30 ET (< closeT + 1m), settlement must NOT have fired yet.
	time.Sleep(40 * time.Millisecond)
	select {
	case <-settledCh:
		t.Fatalf("expected EOD settlement to wait until closeT + 1m (16:01 ET), fired prematurely at 16:00:30 ET")
	default:
	}

	// Advance clock to 16:01:05 ET (>= closeT + 1m) -> fires and settles even though fb.positions still holds SPY260501P00500000!
	clockMu.Lock()
	now = time.Date(2026, 5, 1, 16, 1, 5, 0, loc)
	clockMu.Unlock()
	select {
	case <-settledCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected EOD settlement to fire at 16:01:05 ET")
	}

	gotTG, err := env.store.GetTradeGroup(tg.ID)
	if err != nil || gotTG == nil || gotTG.Status != "expired" || gotTG.RemainingQuantity != 0 || math.Abs(gotTG.RealizedPL-300.0) > 1e-6 {
		t.Fatalf("expected TradeGroup settled as expired (+300) at 16:01 ET without waiting for Alpaca purge, got %+v (err=%v)", gotTG, err)
	}
}

func TestRuntime_RunsInitialDriftCheckOutsideMarketHours(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	// Saturday 18:00 ET (outside regular market hours, DisableMarketHoursCheck=false).
	satEvening := time.Date(2026, 6, 13, 18, 0, 0, 0, marketclock.NYLocation())
	driftDone := make(chan struct{}, 1)

	rt := scheduler.NewRuntime(scheduler.RuntimeConfig{
		Store:                  st,
		Clock:                  func() time.Time { return satEvening },
		ReconcileInterval:      time.Hour,
		ReconcileDriftInterval: time.Hour,
		OnReconcileDrift: func(_ context.Context) {
			select {
			case driftDone <- struct{}{}:
			default:
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.Start(ctx)
	defer rt.Stop()

	select {
	case <-driftDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected initial background drift check on startup outside market hours")
	}
}

func TestScheduledStrategy_ExhaustedOptionBPBlocksAutoExecution(t *testing.T) {
	env := setupTestService(t)
	svc := env.svc
	ctx := context.Background()

	expDate := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	expOCC := time.Now().AddDate(0, 0, 14).Format("060102")
	putOCC := fmt.Sprintf("SPY%sP00490000", expOCC)

	fb := newFakeBroker("alpaca")
	fb.mu.Lock()
	// Account has $100,000 equity & cash, but $0 OptionBP (all BP reserved in existing positions).
	// Must NOT fall back to TotalCash ($100,000) and place over-leveraged auto orders!
	fb.balances = broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 0}
	fb.quotes["SPY"] = 505.0
	fb.expirations["SPY"] = []string{expDate}
	fb.chains["SPY"] = map[string][]broker.OptionContract{
		expDate: {
			{Symbol: putOCC, Underlying: "SPY", OptionType: "put", Strike: 490, ExpirationDate: expDate, Bid: 2.20, Ask: 2.40, OpenInterest: 500},
		},
	}
	fb.mu.Unlock()
	svc.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return fb, "sandbox", nil
	})

	acc, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
		Name: "Exhausted BP Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-ZERO-BP", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	spec, _ := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols: []string{"SPY"}, MinDTE: 5, MaxDTE: 30, MinDelta: 0.05, MaxDelta: 0.49,
	})
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	strat, err := svc.CreateStrategy(store.StrategyRecord{
		Name: "Auto CSP Zero BP", Structure: "csp", Spec: spec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	enabledTrue := true
	if _, err := svc.UpsertAccountStrategy(acc.ID, strat.ID, app.UpsertAccountStrategyInput{
		Mode: store.AccountStrategyModeAuto, Enabled: &enabledTrue,
	}); err != nil {
		t.Fatalf("UpsertAccountStrategy: %v", err)
	}

	run, err := svc.RunScheduledStrategyForTest(ctx, strat.ID)
	if err != nil {
		t.Fatalf("RunScheduledStrategyForTest: %v", err)
	}
	if run.SignalCount < 1 {
		t.Fatalf("expected >= 1 signal generated even when OptionBP=0, got %d", run.SignalCount)
	}
	if run.OrderCount != 0 {
		t.Fatalf("expected 0 auto orders placed when OptionBP is exhausted (0), got %d", run.OrderCount)
	}
}
