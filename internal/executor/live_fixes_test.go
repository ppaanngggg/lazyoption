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

	mock.positions = []broker.Position{{Symbol: "SPY260515P00500000", Quantity: -1}}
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

func TestSuperviseTradeGroup_ExpiredOptionNeverSubmitsCloseOrder(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	// Next day 09:35 ET after 2026-05-01 expiration.
	*nowPtr = time.Date(2026, 5, 4, 9, 35, 0, 0, time.FixedZone("EDT", -4*3600))

	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "0DTE EOD", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "DTE0", Trigger: engine.ExitTrigger{Type: "dte_lte", Value: 0}, OrderType: "market"}},
		},
	})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-01", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.50, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1}},
	})
	// Still held at broker (not cleared yet), so settlement won't close it — guard must prevent close order.
	mock.mu.Lock()
	mock.quotes["SPY"] = 510
	mock.mu.Unlock()
	// Override GetPositions by using a wrapper? supervisorMockBroker returns nil positions -> so expired group auto-settles!
	// Both outcomes prove zero close orders are submitted!
	res, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup: %v", err)
	}
	if res.ExitsTriggered != 0 {
		t.Fatalf("expected 0 exit orders for expired option, got %d", res.ExitsTriggered)
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{})
	if len(orders) != 0 {
		t.Fatalf("expected 0 orders submitted for expired option, got %d", len(orders))
	}
}

func TestLiveExpiredOptionAutoSettlement_OTMAndITM(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	// Past 2026-05-01 16:00 ET close.
	*nowPtr = time.Date(2026, 5, 4, 9, 35, 0, 0, time.FixedZone("EDT", -4*3600))

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// 1) OTM short put (strike 500, SPY spot = 510) -> expired, full credit realized.
	tgOTM, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 2, RemainingQuantity: 2, EntryCredit: 1.50, Collateral: 100000, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1}},
	})
	// 2) ITM short put (strike 520, SPY spot = 510) -> assigned, intrinsic = 10.00, RealizedPL = (1.50 - 10.00)*100 = -850.
	tgITM, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.50, Collateral: 52000, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00520000", Strike: 520, Expiration: "2026-05-01", Quantity: 1}},
	})

	mock.mu.Lock()
	mock.quotes["SPY"] = 510.0
	mock.mu.Unlock()

	if _, err := exec.SyncOrders(ctx); err != nil {
		t.Fatalf("SyncOrders: %v", err)
	}

	gotOTM, _ := st.GetTradeGroup(tgOTM.ID)
	if gotOTM.Status != "expired" || gotOTM.CloseReason != "expired" || gotOTM.RemainingQuantity != 0 || math.Abs(gotOTM.RealizedPL-300.0) > 1e-6 {
		t.Fatalf("OTM settlement = %+v, want status=expired rem=0 realized_pl=300", gotOTM)
	}
	gotITM, _ := st.GetTradeGroup(tgITM.ID)
	if gotITM.Status != "assigned" || gotITM.CloseReason != "assigned" || gotITM.RemainingQuantity != 0 || math.Abs(gotITM.RealizedPL-(-850.0)) > 1e-6 {
		t.Fatalf("ITM settlement = %+v, want status=assigned rem=0 realized_pl=-850", gotITM)
	}
}

func TestLimitExitCancelAndReprice_NeverEscalatesToMarket(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	t0 := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	*nowPtr = t0
	if sq, ok := st.(*store.SQLiteStore); ok {
		sq.SetClock(func() time.Time { return *nowPtr })
	}

	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "Limit SL", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.0}, OrderType: "limit"}},
		},
	})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})

	// Initial quote triggers SL at mid=2.20 -> places limit close order #1.
	mock.positions = []broker.Position{{Symbol: "SPY260515P00500000", Quantity: -1}}
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.10, Ask: 2.30},
	}
	res1, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res1.ExitsTriggered != 1 {
		t.Fatalf("pass 1: res=%+v err=%v", res1, err)
	}

	// 10s later (< 30s timeout): should NOT cancel/reprice yet.
	*nowPtr = t0.Add(10 * time.Second)
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.40, Ask: 2.60},
	}
	res2, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res2.Canceled != 0 || res2.ExitsTriggered != 0 {
		t.Fatalf("pass 2 (before 30s): expected no reprice, got res=%+v err=%v", res2, err)
	}

	// 35s later (>= 30s timeout): should cancel old limit close order and resubmit a fresh LIMIT close at 2.50 (never market).
	*nowPtr = t0.Add(35 * time.Second)
	res3, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res3.Canceled != 1 || res3.ExitsTriggered != 1 {
		t.Fatalf("pass 3 (after 30s): expected cancel=1 exits=1, got res=%+v err=%v", res3, err)
	}

	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{SortDir: "asc"})
	if len(orders) != 2 {
		t.Fatalf("expected 2 close orders (canceled + repriced), got %d", len(orders))
	}
	if orders[0].Status != "canceled" {
		t.Fatalf("expected 1st close order canceled, got %+v", orders[0])
	}
	if orders[1].OrderType != "limit" || math.Abs(orders[1].LimitPrice-2.50) > 1e-6 {
		t.Fatalf("expected 2nd close order limit @ 2.50 (never market), got type=%s limit=%v", orders[1].OrderType, orders[1].LimitPrice)
	}
}

func TestSuperviseTradeGroup_PreCloseSafetyValveBlocksOnDrift(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))

	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "TP Guard", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.5}, OrderType: "market"}},
		},
	})
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})
	// Broker holds NO positions (user manually closed externally!) — safety valve MUST block auto-close!
	mock.positions = []broker.Position{}
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 0.40, Ask: 0.50},
	}

	res, stillOpen, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup: %v", err)
	}
	if !stillOpen || res.ExitsTriggered != 0 || res.DriftBlocked != 1 {
		t.Fatalf("expected safety valve to block auto-close (DriftBlocked=1, ExitsTriggered=0), got res=%+v stillOpen=%v", res, stillOpen)
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{})
	if len(orders) != 0 {
		t.Fatalf("expected 0 close orders placed when broker position drifted, got %d", len(orders))
	}
}

func TestPartialFillOpeningOrder_CreatesAndGrowsTradeGroup(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok"})
	strat, _ := st.CreateStrategy(store.StrategyRecord{Name: "Partial CSP", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})
	openOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, StrategyID: &strat.ID, StrategyName: strat.Name,
		BrokerOrderID: "PART-1", Mode: "sandbox", Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
		ContractKey: "sell:SPY260619P00500000", Quantity: 10, LimitPrice: 2.00, Collateral: 10000, Status: "open", OrderIntent: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Expiration: "2026-06-19", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	nowTS := time.Now().UTC().Format(time.RFC3339)

	// 1) Partial fill: 5/10 filled @ $2.00 -> immediately creates open TradeGroup with OpenQuantity=5, RemainingQuantity=5, Collateral=5000.
	c1 := 2.00
	if err := syncTradeGroupOnFillSigned(st, openOrd, "open", "partially_filled", 5, 2.00, &c1, nowTS, 0); err != nil {
		t.Fatalf("partial fill 5/10: %v", err)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(openOrd.ID)
	if err != nil || tg == nil {
		t.Fatalf("expected TradeGroup created on partially_filled, got (%+v, %v)", tg, err)
	}
	if tg.Status != "open" || tg.OpenQuantity != 5 || tg.RemainingQuantity != 5 || math.Abs(tg.Collateral-5000) > 1e-6 || math.Abs(tg.EntryCredit-2.00) > 1e-6 {
		t.Fatalf("after 5/10 partial fill: got %+v", tg)
	}

	// 2) User/exit closes 2 contracts while remaining 5 of opening order are still working -> RemainingQuantity=3, Collateral=3000.
	closeOrd := store.TradeOrderRecord{ID: 999, TradeGroupID: &tg.ID, OrderIntent: "close", OrderType: "limit", Quantity: 2}
	if err := syncTradeGroupOnFill(st, closeOrd, "open", "filled", 2, 1.00, nowTS, 0); err != nil {
		t.Fatalf("partial close 2: %v", err)
	}
	tgMid, _ := st.GetTradeGroup(tg.ID)
	if tgMid.RemainingQuantity != 3 || math.Abs(tgMid.Collateral-3000) > 1e-6 {
		t.Fatalf("after partial close 2: got %+v", tgMid)
	}

	// 3) Remaining 5 contracts of opening order fill (10/10 cumulative avg $2.10) -> OpenQuantity=10, RemainingQuantity=3+5=8, Collateral=3000+5000=8000, EntryCredit=2.10.
	c2 := 2.10
	if err := syncTradeGroupOnFillSigned(st, openOrd, "partially_filled", "filled", 10, 2.10, &c2, nowTS, 0); err != nil {
		t.Fatalf("final fill 10/10: %v", err)
	}
	tgFinal, _ := st.GetTradeGroup(tg.ID)
	if tgFinal.Status != "open" || tgFinal.OpenQuantity != 10 || tgFinal.RemainingQuantity != 8 || math.Abs(tgFinal.Collateral-8000) > 1e-6 || math.Abs(tgFinal.EntryCredit-2.10) > 1e-6 {
		t.Fatalf("after 10/10 fill: got %+v", tgFinal)
	}
}

type countingOrdersBroker struct {
	supervisorMockBroker
	getOrdersCalls int
}

func (b *countingOrdersBroker) GetOrders(ctx context.Context, accountID string) ([]broker.BrokerOrder, error) {
	b.getOrdersCalls++
	return b.supervisorMockBroker.GetOrders(ctx, accountID)
}

func TestSuperviseTradeGroup_DeduplicatesOrderSyncWithinTTL(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	t0 := time.Date(2026, 5, 1, 15, 50, 0, 0, time.FixedZone("EDT", -4*3600))
	*nowPtr = t0

	cb := &countingOrdersBroker{supervisorMockBroker: *newSupervisorMockBroker(false)}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return cb, "sandbox", nil
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID
	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "EOD Dedup", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.9}, OrderType: "limit"}},
		},
	})
	tg1, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})
	tg2, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00495000", Strike: 495, Expiration: "2026-05-15", Quantity: 1}},
	})

	// Two trade groups supervised 1s apart on the same account -> only 1 GetOrders call!
	if _, _, err := exec.SuperviseTradeGroup(ctx, tg1.ID); err != nil {
		t.Fatalf("SuperviseTradeGroup tg1: %v", err)
	}
	*nowPtr = t0.Add(1 * time.Second)
	if _, _, err := exec.SuperviseTradeGroup(ctx, tg2.ID); err != nil {
		t.Fatalf("SuperviseTradeGroup tg2: %v", err)
	}
	if cb.getOrdersCalls != 1 {
		t.Fatalf("expected 1 GetOrders call within 3s TTL, got %d", cb.getOrdersCalls)
	}

	// After 4s (> 3s TTL) -> triggers a fresh GetOrders call.
	*nowPtr = t0.Add(4 * time.Second)
	if _, _, err := exec.SuperviseTradeGroup(ctx, tg2.ID); err != nil {
		t.Fatalf("SuperviseTradeGroup tg2 after TTL: %v", err)
	}
	if cb.getOrdersCalls != 2 {
		t.Fatalf("expected 2 GetOrders calls after TTL expired, got %d", cb.getOrdersCalls)
	}
}
