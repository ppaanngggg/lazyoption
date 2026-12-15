package executor

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type pointLookupBroker struct {
	tgTestBroker
	listOrders    []broker.BrokerOrder
	pointOrders   map[string]broker.BrokerOrder
	getOrderCalls int
}

func (b *pointLookupBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	return b.listOrders, nil
}

func (b *pointLookupBroker) GetOrder(_ context.Context, _, orderID string) (*broker.BrokerOrder, error) {
	b.getOrderCalls++
	if o, ok := b.pointOrders[orderID]; ok {
		cp := o
		return &cp, nil
	}
	return nil, nil
}

func TestSyncOrders_PointLookupFallbackWhenMissingFromListWindow(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	ctx := context.Background()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name: "CSP", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, StrategyID: &strat.ID, StrategyName: strat.Name,
		BrokerOrderID: "OLD-ORD-1", Mode: "sandbox", Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
		ContractKey: "sell:SPY260619P00500000", Quantity: 1, LimitPrice: 2.00, Status: "open", OrderIntent: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Expiration: "2026-06-19", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	netCredit := 2.05
	plb := &pointLookupBroker{
		listOrders: []broker.BrokerOrder{}, // empty window — OLD-ORD-1 dropped out
		pointOrders: map[string]broker.BrokerOrder{
			"OLD-ORD-1": {ID: "OLD-ORD-1", Status: "filled", ExecQuantity: 1, AvgFillPrice: 2.05, NetFillCredit: &netCredit},
		},
	}
	exec.SetTradingBrokerFactory(func(_ broker.Credentials) (broker.TradingBroker, string, error) {
		return plb, "sandbox", nil
	})

	if _, err := exec.SyncOrders(ctx); err != nil {
		t.Fatalf("SyncOrders: %v", err)
	}
	if plb.getOrderCalls != 1 {
		t.Fatalf("expected 1 GetOrder point-lookup fallback call, got %d", plb.getOrderCalls)
	}
	gotOrd, err := st.GetTradeOrder(ord.ID)
	if err != nil || gotOrd == nil || gotOrd.Status != "filled" {
		t.Fatalf("expected order filled via GetOrder fallback, got %+v err=%v", gotOrd, err)
	}
}

func TestHasActiveOrderForAccountContracts_AllowsSameDayReentryAfterCleanClose(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok"})
	strat, _ := st.CreateStrategy(store.StrategyRecord{Name: "0DTE CSP", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})
	ord, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, StrategyID: &strat.ID, BrokerOrderID: "B-1",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000",
		Quantity: 1, Status: "filled", OrderIntent: "open",
	})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, StrategyID: &strat.ID, OpenOrderID: &ord.ID,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000",
		OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
	})

	dupOpen, err := st.HasActiveOrderForAccountContracts(acc.ID, "sell:SPY260619P00500000", "2026-06-19")
	if err != nil || !dupOpen {
		t.Fatalf("expected duplicate blocked while trade group is open, got (%v, %v)", dupOpen, err)
	}

	tg.Status = "closed"
	tg.RemainingQuantity = 0
	if _, err := st.UpdateTradeGroup(tg); err != nil {
		t.Fatalf("UpdateTradeGroup: %v", err)
	}

	dupClosed, err := st.HasActiveOrderForAccountContracts(acc.ID, "sell:SPY260619P00500000", "2026-06-19")
	if err != nil || dupClosed {
		t.Fatalf("expected same-day re-entry allowed after clean close, got (%v, %v)", dupClosed, err)
	}
}

func TestExecuteAuto_CoveredCallRejectsAccountWithoutUnderlyingShares(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	ctx := context.Background()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "NoShares", Provider: "alpaca", Env: "sandbox", AccountID: "PA-NO", Token: "tok"})
	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "SPY CC", Structure: "cc", Spec: engine.StrategySpec{Symbols: []string{"SPY"}, MaxOpenPositions: 5},
	})
	run, _ := st.CreateScanRun("scheduled", &strat.ID, "sandbox")
	_ = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			RunID: run.ID, StrategyID: &strat.ID, Symbol: "SPY", ContractSymbol: "SPY260619C00550000",
			Structure: "cc", Strike: 550, Expiration: "2026-06-19", DTE: 14, NetCredit: 2.00, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "call", ContractSymbol: "SPY260619C00550000", Strike: 550, Expiration: "2026-06-19", Quantity: 1, Mid: 2.00}},
		},
	})

	stub := &stubTradingBroker{}
	exec.SetTradingBrokerFactory(func(_ broker.Credentials) (broker.TradingBroker, string, error) {
		return stub, "sandbox", nil
	})

	placed, _ := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID: run.ID, BrokerAccountID: &acc.ID, Mode: "sandbox", AccountID: "PA-NO",
		Strategies: []store.StrategyRecord{strat},
		StrategyAccounts: map[int64]AccountContext{
			strat.ID: {
				BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, AccountID: "PA-NO", Mode: "sandbox",
				Positions: []broker.Position{}, // 0 shares of SPY!
				OptionBP:  50000, HasAccountBP: true,
			},
		},
	})
	if placed != 0 || len(stub.placed) != 0 {
		t.Fatalf("expected 0 CC orders when target account holds 0 shares, got placed=%d len=%d", placed, len(stub.placed))
	}
}

func TestPartialCloseCollateralLinearReduction(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-06-19",
		OpenQuantity: 4, RemainingQuantity: 4, EntryCredit: 1.00, Collateral: 4000, Status: "open",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY260619P00490000", Strike: 490, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	nowTS := time.Now().UTC().Format(time.RFC3339)
	close1 := store.TradeOrderRecord{ID: 101, TradeGroupID: &tg.ID, OrderIntent: "close", OrderType: "debit", Quantity: 1}
	if err := syncTradeGroupOnFill(st, close1, "open", "filled", 1, 0.50, nowTS, 0); err != nil {
		t.Fatalf("close 1: %v", err)
	}
	after1, _ := st.GetTradeGroup(tg.ID)
	if after1.RemainingQuantity != 3 || math.Abs(after1.Collateral-3000) > 1e-6 {
		t.Fatalf("after 1st partial close: rem=%d collateral=%v, want rem=3 collateral=3000", after1.RemainingQuantity, after1.Collateral)
	}

	close2 := store.TradeOrderRecord{ID: 102, TradeGroupID: &tg.ID, OrderIntent: "close", OrderType: "debit", Quantity: 1}
	if err := syncTradeGroupOnFill(st, close2, "open", "filled", 1, 0.50, nowTS, 0); err != nil {
		t.Fatalf("close 2: %v", err)
	}
	after2, _ := st.GetTradeGroup(tg.ID)
	if after2.RemainingQuantity != 2 || math.Abs(after2.Collateral-2000) > 1e-6 {
		t.Fatalf("after 2nd partial close: rem=%d collateral=%v, want rem=2 collateral=2000", after2.RemainingQuantity, after2.Collateral)
	}
}

func TestCloseTradeGroup_RejectsZeroLimitPrice(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	ctx := context.Background()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok"})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Quantity: 1}},
	})
	tb := &tgTestBroker{}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return tb, "sandbox", nil
	})

	if _, err := exec.CloseTradeGroup(ctx, tg.ID, CloseTradeGroupOptions{OrderType: "limit", LimitPrice: 0}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("CloseTradeGroup(limit=0) err=%v, want ErrInvalidTradeGroupOp", err)
	}
}

func TestSuperviseTradeGroup_FallsBackToStrategySpecJSONAfterStrategyDelete(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))

	spec := engine.StrategySpec{
		Symbols: []string{"SPY"},
		Exits: []engine.ExitRuleSpec{
			{Name: "TP 50%", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "market"},
		},
	}
	specBytes, _ := json.Marshal(spec)
	strat, _ := st.CreateStrategy(store.StrategyRecord{Name: "Deleted Strat", Structure: "csp", Spec: spec})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		StrategySpecJSON: string(specBytes),
		Legs:             []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})
	// Delete the strategy while TradeGroup is still open!
	if err := st.DeleteStrategy(strat.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}

	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 0.50, Ask: 0.60},
	}

	res, stillOpen, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup: %v", err)
	}
	if !stillOpen || res.ExitsTriggered != 1 {
		t.Fatalf("expected exit triggered via StrategySpecJSON fallback after strategy delete, got res=%+v stillOpen=%v", res, stillOpen)
	}
}
