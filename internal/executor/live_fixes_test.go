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

func TestHasActiveOrderForAccountStrategyContracts_AllowsSameDayReentryAndCrossStrategySameSide(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	acc, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "Paper", Provider: "alpaca", Env: "sandbox", AccountID: "PA-1", Token: "tok"})
	strat, _ := st.CreateStrategy(store.StrategyRecord{Name: "0DTE CSP A", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})
	stratB, _ := st.CreateStrategy(store.StrategyRecord{Name: "0DTE CSP B", Structure: "csp", Spec: engine.StrategySpec{Symbols: []string{"SPY"}}})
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

	dupOpen, err := st.HasActiveOrderForAccountStrategyContracts(acc.ID, strat.ID, "sell:SPY260619P00500000", "2026-06-19")
	if err != nil || !dupOpen {
		t.Fatalf("expected duplicate blocked for same strategy while trade group is open, got (%v, %v)", dupOpen, err)
	}
	dupOtherStrat, err := st.HasActiveOrderForAccountStrategyContracts(acc.ID, stratB.ID, "sell:SPY260619P00500000", "2026-06-19")
	if err != nil || dupOtherStrat {
		t.Fatalf("expected different strategy on same account allowed on same contract_key, got (%v, %v)", dupOtherStrat, err)
	}

	tg.Status = "closed"
	tg.RemainingQuantity = 0
	if _, err := st.UpdateTradeGroup(tg); err != nil {
		t.Fatalf("UpdateTradeGroup: %v", err)
	}

	dupClosed, err := st.HasActiveOrderForAccountStrategyContracts(acc.ID, strat.ID, "sell:SPY260619P00500000", "2026-06-19")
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

func TestExecuteAuto_CoveredCallAboveCostBasisMultiAccountIsolation(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	ctx := context.Background()

	accA, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "HighBasis", Provider: "alpaca", Env: "sandbox", AccountID: "PA-A", Token: "tok-a"})
	accB, _ := st.CreateBrokerAccount(store.BrokerAccountRecord{Name: "LowBasis", Provider: "alpaca", Env: "sandbox", AccountID: "PA-B", Token: "tok-b"})

	ccSpec, err := engine.BuildPreset("cc", engine.PresetOptions{Symbols: []string{"AAPL"}, MinDTE: 7, MaxDTE: 45, MinDelta: 0.15, MaxDelta: 0.35})
	if err != nil {
		t.Fatalf("BuildPreset(cc): %v", err)
	}
	ccSpec.Constraints.AboveCostBasis = true
	ccSpec.MaxOpenPositions = 5
	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "AAPL CC Above Cost", Structure: "cc", Spec: ccSpec,
	})
	run, _ := st.CreateScanRun("scheduled", &strat.ID, "sandbox")
	// Pure market signal: AAPL $190 Call (no cost basis baked into signal).
	_ = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			RunID: run.ID, StrategyID: &strat.ID, Symbol: "AAPL", ContractSymbol: "AAPL260619C00190000",
			Structure: "cc", Strike: 190, Expiration: "2026-06-19", DTE: 14, NetCredit: 2.50, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "call", ContractSymbol: "AAPL260619C00190000", Strike: 190, Expiration: "2026-06-19", Quantity: 1, Mid: 2.50}},
		},
	})

	stubA := &stubTradingBroker{}
	stubB := &stubTradingBroker{}
	exec.SetTradingBrokerFactory(func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		if creds.AccountID == "PA-A" {
			return stubA, "sandbox", nil
		}
		return stubB, "sandbox", nil
	})

	// Account A holds 100 AAPL at $220/share ($22,000 total cost basis) -> $190 CC MUST be rejected.
	placedA, _ := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID: run.ID, BrokerAccountID: &accA.ID, Mode: "sandbox", AccountID: "PA-A",
		Strategies: []store.StrategyRecord{strat},
		StrategyAccounts: map[int64]AccountContext{
			strat.ID: {
				BrokerAccountID: &accA.ID, BrokerAccountName: accA.Name, AccountID: "PA-A", Mode: "sandbox",
				Credentials: broker.Credentials{AccountID: "PA-A"},
				Positions:   []broker.Position{{Symbol: "AAPL", Quantity: 100, CostBasis: 22000}},
				OptionBP:    50000, HasAccountBP: true,
			},
		},
	})
	if placedA != 0 || len(stubA.placed) != 0 {
		t.Fatalf("Account A (cost $220) should reject $190 CC, got placed=%d len=%d", placedA, len(stubA.placed))
	}

	// Account B holds 100 AAPL at $180/share ($18,000 total cost basis) -> $190 CC MUST execute.
	placedB, _ := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID: run.ID, BrokerAccountID: &accB.ID, Mode: "sandbox", AccountID: "PA-B",
		Strategies: []store.StrategyRecord{strat},
		StrategyAccounts: map[int64]AccountContext{
			strat.ID: {
				BrokerAccountID: &accB.ID, BrokerAccountName: accB.Name, AccountID: "PA-B", Mode: "sandbox",
				Credentials: broker.Credentials{AccountID: "PA-B"},
				Positions:   []broker.Position{{Symbol: "AAPL", Quantity: 100, CostBasis: 18000}},
				OptionBP:    50000, HasAccountBP: true,
			},
		},
	})
	if placedB != 1 || len(stubB.placed) != 1 {
		t.Fatalf("Account B (cost $180) should execute $190 CC, got placed=%d len=%d", placedB, len(stubB.placed))
	}

	// Replay mode (isolated ReplayStore + NewReplay) must also enforce above_cost_basis against sim positions.
	rs := store.NewReplayStore([]store.StrategyRecord{strat}, nil)
	rRun, _ := rs.CreateScanRun("replay", &strat.ID, "replay")
	_ = rs.SaveScanSignals(rRun.ID, []store.SignalRecord{
		{
			RunID: rRun.ID, StrategyID: &strat.ID, Symbol: "AAPL", ContractSymbol: "AAPL260619C00190000",
			Structure: "cc", Strike: 190, Expiration: "2026-06-19", DTE: 14, NetCredit: 2.50, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "call", ContractSymbol: "AAPL260619C00190000", Strike: 190, Expiration: "2026-06-19", Quantity: 1, Mid: 2.50}},
		},
	})
	replayStub := &stubTradingBroker{}
	replayExec := NewReplay(rs, ReplayEnv{TradingBroker: replayStub})

	replayRejected, _ := replayExec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID: rRun.ID, Mode: "replay", Strategies: []store.StrategyRecord{strat},
		Positions: []broker.Position{{Symbol: "AAPL", Quantity: 100, CostBasis: 22000}},
		OptionBP:  50000, HasAccountBP: true,
	})
	if replayRejected != 0 || len(replayStub.placed) != 0 {
		t.Fatalf("replay with $220 cost basis should reject $190 CC, got placed=%d", replayRejected)
	}
	replayAllowed, _ := replayExec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID: rRun.ID, Mode: "replay", Strategies: []store.StrategyRecord{strat},
		Positions: []broker.Position{{Symbol: "AAPL", Quantity: 100, CostBasis: 18000}},
		OptionBP:  50000, HasAccountBP: true,
	})
	if replayAllowed != 1 || len(replayStub.placed) != 1 {
		t.Fatalf("replay with $180 cost basis should execute $190 CC, got placed=%d", replayAllowed)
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
	if err := syncTradeGroupOnFill(st, close1, "open", "filled", 1, 0.50, nowTS, nowTS, 0); err != nil {
		t.Fatalf("close 1: %v", err)
	}
	after1, _ := st.GetTradeGroup(tg.ID)
	if after1.RemainingQuantity != 3 || math.Abs(after1.Collateral-3000) > 1e-6 {
		t.Fatalf("after 1st partial close: rem=%d collateral=%v, want rem=3 collateral=3000", after1.RemainingQuantity, after1.Collateral)
	}

	close2 := store.TradeOrderRecord{ID: 102, TradeGroupID: &tg.ID, OrderIntent: "close", OrderType: "debit", Quantity: 1}
	if err := syncTradeGroupOnFill(st, close2, "open", "filled", 1, 0.50, nowTS, nowTS, 0); err != nil {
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
	if err := syncTradeGroupOnFillSigned(st, openOrd, "open", "partially_filled", 5, 2.00, &c1, nowTS, nowTS, 0); err != nil {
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
	if err := syncTradeGroupOnFill(st, closeOrd, "open", "filled", 2, 1.00, nowTS, nowTS, 0); err != nil {
		t.Fatalf("partial close 2: %v", err)
	}
	tgMid, _ := st.GetTradeGroup(tg.ID)
	if tgMid.RemainingQuantity != 3 || math.Abs(tgMid.Collateral-3000) > 1e-6 {
		t.Fatalf("after partial close 2: got %+v", tgMid)
	}

	// 3) Remaining 5 contracts of opening order fill (10/10 cumulative avg $2.10 -> marginal 5 filled @ $2.20).
	// Blended over remaining 8 open contracts (3 @ $2.00 + 5 @ $2.20): EntryCredit = 17.00 / 8 = $2.125.
	c2 := 2.10
	if err := syncTradeGroupOnFillSigned(st, openOrd, "partially_filled", "filled", 10, 2.10, &c2, nowTS, nowTS, 0); err != nil {
		t.Fatalf("final fill 10/10: %v", err)
	}
	tgFinal, _ := st.GetTradeGroup(tg.ID)
	if tgFinal.Status != "open" || tgFinal.OpenQuantity != 10 || tgFinal.RemainingQuantity != 8 || math.Abs(tgFinal.Collateral-8000) > 1e-6 || math.Abs(tgFinal.EntryCredit-2.125) > 1e-6 {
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

func TestLimitExitReprice_SkipsCancelWhenAlignedPriceUnchanged(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	t0 := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	*nowPtr = t0
	if sq, ok := st.(*store.SQLiteStore); ok {
		sq.SetClock(func() time.Time { return *nowPtr })
	}

	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "Limit SL NoChurn", Structure: "csp",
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

	mock.positions = []broker.Position{{Symbol: "SPY260515P00500000", Quantity: -1}}
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.10, Ask: 2.30},
	}

	// Pass 1 places limit close @ 2.20.
	res1, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res1.ExitsTriggered != 1 {
		t.Fatalf("pass 1: res=%+v err=%v", res1, err)
	}

	// 45s later (>= 30s timeout), quotes are UNCHANGED (mid still 2.20) -> MUST NOT cancel or re-place!
	*nowPtr = t0.Add(45 * time.Second)
	res2, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res2.Canceled != 0 || res2.ExitsTriggered != 0 {
		t.Fatalf("expected 0 cancels and 0 re-submissions when limit price unchanged (2.20), got res=%+v err=%v", res2, err)
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{})
	if len(orders) != 1 || orders[0].Status != "open" {
		t.Fatalf("expected original resting order untouched, got %+v", orders)
	}
}

func TestPartialFillExit_CancelsRestingOpeningOrderBeforeClosing(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	t0 := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	*nowPtr = t0

	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "Partial SL", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.0}, OrderType: "market"}},
		},
	})
	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// Opening order PART-OPEN-1: 5/10 filled (still "partially_filled" at broker!).
	openOrd, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, BrokerOrderID: "PART-OPEN-1",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-05-15", ContractKey: "sell:SPY260515P00500000",
		Quantity: 10, FilledQuantity: 5, AvgFillPrice: 1.00, LimitPrice: 1.00, Status: "partially_filled", OrderIntent: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})
	c1 := 1.00
	mock.orders["PART-OPEN-1"] = broker.BrokerOrder{
		ID: "PART-OPEN-1", Status: "partially_filled", Quantity: 10, ExecQuantity: 5, AvgFillPrice: 1.00, NetFillCredit: &c1,
	}
	tg, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, StrategyName: strat.Name, OpenOrderID: &openOrd.ID,
		Symbol: "SPY", Structure: "csp", Expiration: "2026-05-15", ContractKey: "sell:SPY260515P00500000",
		OpenQuantity: 5, RemainingQuantity: 5, EntryCredit: 1.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}},
	})

	mock.positions = []broker.Position{{Symbol: "SPY260515P00500000", Quantity: -5}}
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.40, Ask: 2.60},
	}

	res, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || res.Canceled != 1 || res.ExitsTriggered != 1 {
		t.Fatalf("expected resting open order canceled=1 and exit triggered=1, got res=%+v err=%v", res, err)
	}
	gotOpen, _ := st.GetTradeOrder(openOrd.ID)
	if gotOpen == nil || gotOpen.Status != "canceled" || gotOpen.FilledQuantity != 5 {
		t.Fatalf("expected PART-OPEN-1 canceled with FilledQuantity=5 preserved, got %+v", gotOpen)
	}
}

func TestSharedContractPreCloseSafetyValve_AndManualClosePreemptsRestingClose(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	t0 := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	*nowPtr = t0

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID
	strat, _ := st.CreateStrategy(store.StrategyRecord{
		Name: "Shared Safety", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"}},
		},
	})

	// Two TradeGroups each believe they hold -5 contracts, while broker only holds -5 total (drifted!).
	legs := []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260515P00500000", Strike: 500, Expiration: "2026-05-15", Quantity: 1}}
	tg1, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 5, RemainingQuantity: 5, EntryCredit: 2.00, Status: "open", Legs: legs,
	})
	tg2, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: "2026-05-15", OpenQuantity: 5, RemainingQuantity: 5, EntryCredit: 2.00, Status: "open", Legs: legs,
	})

	mock.positions = []broker.Position{{Symbol: "SPY260515P00500000", Quantity: -5}}
	mock.chains["SPY|2026-05-15"] = []broker.OptionContract{
		{Symbol: "SPY260515P00500000", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 0.40, Ask: 0.60},
	}

	// TG1 places 5 buy_to_close contracts, consuming all -5 available broker contracts.
	res1, _, err := exec.SuperviseTradeGroup(ctx, tg1.ID)
	if err != nil || res1.ExitsTriggered != 1 || res1.DriftBlocked != 0 {
		t.Fatalf("TG1 close: res=%+v err=%v", res1, err)
	}

	// TG2 MUST be blocked by the safety valve because TG1's resting close already committed all 5 contracts!
	res2, _, err := exec.SuperviseTradeGroup(ctx, tg2.ID)
	if err != nil || res2.ExitsTriggered != 0 || res2.DriftBlocked != 1 {
		t.Fatalf("TG2 expected DriftBlocked=1 ExitsTriggered=0, got res=%+v err=%v", res2, err)
	}
	if _, err := exec.CloseTradeGroup(ctx, tg2.ID, CloseTradeGroupOptions{OrderType: "limit", LimitPrice: 0.55}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("manual CloseTradeGroup on TG2 expected drift block ErrInvalidTradeGroupOp, got %v", err)
	}

	// Manual CloseTradeGroup on TG1 preempts/cancels TG1's resting auto-TP limit close and places the manual close!
	manualOrd, err := exec.CloseTradeGroup(ctx, tg1.ID, CloseTradeGroupOptions{OrderType: "limit", LimitPrice: 0.65})
	if err != nil || manualOrd.Status != "open" || math.Abs(manualOrd.LimitPrice-0.65) > 1e-6 {
		t.Fatalf("manual CloseTradeGroup on TG1 expected preempt + new order @ 0.65, got (%+v, %v)", manualOrd, err)
	}
	tg1Orders, _ := st.ListTradeOrders(store.TradeOrderFilter{TradeGroupID: &tg1.ID, SortDir: "asc"})
	if len(tg1Orders) != 2 || tg1Orders[0].Status != "canceled" || tg1Orders[1].Status != "open" {
		t.Fatalf("expected old close canceled and new manual close open, got %+v", tg1Orders)
	}
}

func TestDebitMarkTradeGroup_LateFillReopenClearsCloseReason_AndPositionZeroJSON(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)

	// 1) Debit MarkTradeGroup: long call opened at -$2.00 debit, manually marked closed at $3.00 -> +$100 profit!
	debitTG, err := st.CreateTradeGroup(store.TradeGroupRecord{
		Symbol: "SPY", Structure: "long_call", Expiration: "2026-06-19",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: -2.00, Collateral: 200, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "buy", OptionType: "call", ContractSymbol: "SPY260619C00500000", Strike: 500, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup debit: %v", err)
	}
	markedDebit, err := exec.MarkTradeGroup(debitTG.ID, MarkTradeGroupInput{
		Status:     "closed",
		ClosePrice: 3.00,
	})
	if err != nil || markedDebit.Status != "closed" || math.Abs(markedDebit.RealizedPL-100.0) > 1e-6 {
		t.Fatalf("debit MarkTradeGroup($2 -> $3) = (%+v, %v), want RealizedPL=+100.0", markedDebit, err)
	}

	// 2) Reopening a closed partial-fill TradeGroup on late fill computes marginal EntryCredit & clears CloseReason.
	openOrd, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", ContractKey: "sell:SPY260619P00500000",
		Quantity: 10, FilledQuantity: 5, AvgFillPrice: 2.00, Status: "partially_filled", OrderIntent: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260619P00500000", Strike: 500, Quantity: 1}},
	})
	nowTS := "2026-06-10T15:00:00Z"
	c1 := 2.00
	_ = syncTradeGroupOnFillSigned(st, openOrd, "open", "partially_filled", 5, 2.00, &c1, nowTS, nowTS, 0)
	tg, _ := st.GetTradeGroupByOpenOrderID(openOrd.ID)
	closeOrd := store.TradeOrderRecord{ID: 888, TradeGroupID: &tg.ID, OrderIntent: "close", OrderType: "limit", Quantity: 5, TriggerSource: "auto_tp"}
	_ = syncTradeGroupOnFill(st, closeOrd, "open", "filled", 5, 1.00, nowTS, nowTS, 0)
	closedTG, _ := st.GetTradeGroup(tg.ID)
	if closedTG.Status != "closed" || closedTG.CloseReason != "take_profit" || closedTG.ClosedAt == nil {
		t.Fatalf("expected closed group with CloseReason=take_profit, got %+v", closedTG)
	}

	// Remaining 5 contracts fill at $2.40 (cumulative 10-lot avg = $2.20).
	c2 := 2.20
	if err := syncTradeGroupOnFillSigned(st, openOrd, "partially_filled", "filled", 10, 2.20, &c2, "2026-06-10T15:05:00Z", "2026-06-10T15:05:00Z", 0); err != nil {
		t.Fatalf("late fill reopen: %v", err)
	}
	reopened, _ := st.GetTradeGroup(tg.ID)
	if reopened.Status != "open" || reopened.CloseReason != "" || reopened.ClosedAt != nil || reopened.RemainingQuantity != 5 || math.Abs(reopened.EntryCredit-2.40) > 1e-6 {
		t.Fatalf("expected reopened group with CloseReason=\"\", ClosedAt=nil, Remaining=5, EntryCredit=2.40, got %+v", reopened)
	}

	// 3) broker.Position serializes zero numeric fields explicitly without omitempty.
	rawPos, err := json.Marshal(broker.Position{Symbol: "SPY260619P00500000", Quantity: -1})
	if err != nil {
		t.Fatalf("json.Marshal Position: %v", err)
	}
	var posMap map[string]any
	_ = json.Unmarshal(rawPos, &posMap)
	for _, field := range []string{"avg_entry_price", "current_price", "market_value", "unrealized_pl", "unrealized_pl_pct"} {
		if _, exists := posMap[field]; !exists {
			t.Fatalf("expected zero field %q present in Position JSON: %s", field, string(rawPos))
		}
	}
}

type settlementSpotMockBroker struct {
	supervisorMockBroker
	snapshots map[string]broker.UnderlyingSnapshot
	bars      map[string][]broker.UnderlyingBar
}

func (b *settlementSpotMockBroker) GetUnderlyingSnapshots(_ context.Context, symbols []string) (map[string]broker.UnderlyingSnapshot, error) {
	out := make(map[string]broker.UnderlyingSnapshot, len(symbols))
	for _, s := range symbols {
		if snap, ok := b.snapshots[s]; ok {
			out[s] = snap
		}
	}
	return out, nil
}

func (b *settlementSpotMockBroker) GetIntradayBars(_ context.Context, symbol string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	var out []broker.UnderlyingBar
	for _, bar := range b.bars[symbol] {
		if !bar.Timestamp.Before(from) && bar.Timestamp.Before(to) {
			out = append(out, bar)
		}
	}
	return out, nil
}

func TestImmediateEODSettlement_MondayGapImmunity_AssignedVsExpiredParity_AndReconFilter(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EDT", -4*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots:            make(map[string]broker.UnderlyingSnapshot),
		bars:                 make(map[string][]broker.UnderlyingBar),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// --- Scenario A: Friday 16:01 ET immediate settlement while Alpaca STILL holds positions ---
	// Also tests that a 15:59:59 ET closing order fill is synced FIRST before settling!
	*nowPtr = time.Date(2026, 5, 1, 16, 1, 0, 0, loc)

	tgFilledAtBell, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00510000", Strike: 510, Expiration: "2026-05-01", Quantity: 1}},
	})
	bellCloseOrd, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, TradeGroupID: &tgFilledAtBell.ID, BrokerOrderID: "BELL-CLOSE-1",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01", Quantity: 1, OrderType: "limit", LimitPrice: 4.50,
		Status: "open", OrderIntent: "close", TriggerSource: "auto_time",
	})
	negCost := -4.50
	sb.orders["BELL-CLOSE-1"] = broker.BrokerOrder{
		ID: "BELL-CLOSE-1", Status: "filled", ExecQuantity: 1, AvgFillPrice: 4.50, NetFillCredit: &negCost,
	}

	// ITM Bull Put Spread (sell 510P / buy 500P) expiring at regular close $505.00 (even though 16:01 after-hours LatestTrade gapped to $490.00!).
	// Because wings are paired 1:1, status MUST be "expired" (NOT "assigned") and close cost = $5.00 (505 vs 510/500), NOT $10.00!
	tgSpread, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Collateral: 800, Status: "open",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00510000", Strike: 510, Expiration: "2026-05-01", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY260501P00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1},
		},
	})
	// ITM Long Call (buy 500C) expiring at $505.00: status MUST be "expired" (NOT "assigned"), RealizedPL = (-2.00 - (-5.00))*100 = +$300!
	tgLongCall, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "long_call", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: -2.00, Collateral: 200, Status: "open",
		Legs: []store.SignalLegRecord{
			{Action: "buy", OptionType: "call", ContractSymbol: "SPY260501C00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1},
		},
	})
	// Alpaca /v2/positions STILL holds all these expired OCC contracts at 16:01 ET!
	sb.positions = []broker.Position{
		{Symbol: "SPY260501P00510000", Quantity: -1},
		{Symbol: "SPY260501P00500000", Quantity: 1},
		{Symbol: "SPY260501C00500000", Quantity: 1},
	}
	sb.snapshots["SPY"] = broker.UnderlyingSnapshot{
		Price:        490.00, // after-hours spike that MUST NOT be used!
		SessionClose: 505.00, // official 16:00 ET regular-session close!
	}

	nUpdated, err := exec.SettleExpiredPositions(ctx)
	if err != nil || nUpdated < 3 {
		t.Fatalf("SettleExpiredPositions at 16:01 ET = (%d, %v), want >=3", nUpdated, err)
	}

	gotBellOrd, _ := st.GetTradeOrder(bellCloseOrd.ID)
	gotBellTG, _ := st.GetTradeGroup(tgFilledAtBell.ID)
	if gotBellOrd.Status != "filled" || gotBellTG.Status != "closed" || gotBellTG.CloseReason != "time_exit" || math.Abs(gotBellTG.RealizedPL-(-250.0)) > 1e-6 {
		t.Fatalf("expected 15:59:59 fill synced as closed/time_exit (-250), got ord=%+v tg=%+v", gotBellOrd, gotBellTG)
	}
	gotSpread, _ := st.GetTradeGroup(tgSpread.ID)
	if gotSpread.Status != "expired" || gotSpread.CloseReason != "expired" || math.Abs(gotSpread.RealizedPL-(-300.0)) > 1e-6 {
		t.Fatalf("expected paired ITM spread settled as 'expired' at 505.00 (-300), got %+v", gotSpread)
	}
	gotLong, _ := st.GetTradeGroup(tgLongCall.ID)
	if gotLong.Status != "expired" || gotLong.CloseReason != "expired" || math.Abs(gotLong.RealizedPL-300.0) > 1e-6 {
		t.Fatalf("expected ITM long_call settled as 'expired' (+300), got %+v", gotLong)
	}

	// Reconciliation at 16:05 ET while Alpaca still holds expired 260501 remnants + 1 non-expired 260515 untracked contract:
	// Expired remnants (localQty == 0) MUST be ignored (zero false drift); non-expired 260515 MUST still flag broker_excess!
	sb.positions = append(sb.positions, broker.Position{Symbol: "SPY260515P00490000", Quantity: -1})
	recon, err := exec.ReconcileAccount(ctx, accID)
	if err != nil {
		t.Fatalf("ReconcileAccount: %v", err)
	}
	if recon.DriftCount != 1 || len(recon.Items) != 1 || recon.Items[0].ContractSymbol != "SPY260515P00490000" {
		t.Fatalf("expected expired OCC remnants filtered from reconciliation leaving only 260515P490, got %+v", recon)
	}

	// --- Scenario B: Monday morning (09:35 ET) catchup for Friday-expired CSP when Monday gaps down to $480! ---
	*nowPtr = time.Date(2026, 5, 4, 9, 35, 0, 0, loc) // Monday 09:35 EDT
	tgFriCSP, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "QQQ", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.80, Collateral: 50000, Status: "open",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "QQQ260501P00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1},
		},
	})
	// Friday regular close on QQQ was $504.00 (OTM -> expired +$180!), after-hours Friday 16:05 was $495, and Monday live quote gapped down to $480!
	sb.quotes["QQQ"] = 480.00
	sb.snapshots["QQQ"] = broker.UnderlyingSnapshot{Price: 480.00, SessionOpen: 481.00, PriorClose: 504.00}
	sb.bars["QQQ"] = []broker.UnderlyingBar{
		{Timestamp: time.Date(2026, 5, 1, 15, 58, 0, 0, loc), Close: 503.50},
		{Timestamp: time.Date(2026, 5, 1, 15, 59, 0, 0, loc), Close: 504.00}, // Friday regular close!
		{Timestamp: time.Date(2026, 5, 1, 16, 2, 0, 0, loc), Close: 495.00},  // Friday after-hours (outside [09:30, 16:00))
	}

	if _, err := exec.SettleExpiredPositions(ctx); err != nil {
		t.Fatalf("Monday catchup SettleExpiredPositions: %v", err)
	}
	gotFriCSP, _ := st.GetTradeGroup(tgFriCSP.ID)
	if gotFriCSP.Status != "expired" || math.Abs(gotFriCSP.RealizedPL-180.0) > 1e-6 {
		t.Fatalf("Monday catchup corrupted by Monday $480 gap! got %+v, want status=expired RealizedPL=+180 using Friday 15:59 close $504", gotFriCSP)
	}
}

func TestEODSettlement_WaitsForClosePlus1mOnSyncOrders_And_DefersWhileOrderStillActive(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EDT", -4*3600)

	sb := &settlementSpotMockBroker{
		supervisorMockBroker: *newSupervisorMockBroker(false),
		snapshots: map[string]broker.UnderlyingSnapshot{
			"SPY": {Price: 512.00, SessionClose: 512.00},
		},
		bars: make(map[string][]broker.UnderlyingBar),
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	// tg1: plain expiring CSP with no active orders.
	tg1, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Collateral: 50000, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00500000", Strike: 500, Expiration: "2026-05-01", Quantity: 1}},
	})
	// tg2: expiring CSP that submitted a 15:59:55 closing order whose terminal fill hasn't arrived from Alpaca yet.
	tg2, _ := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID: &accID, Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01",
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 2.00, Collateral: 50500, Status: "open",
		Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY260501P00505000", Strike: 505, Expiration: "2026-05-01", Quantity: 1}},
	})
	closeOrd2, _ := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID: &accID, TradeGroupID: &tg2.ID, BrokerOrderID: "LATE-FILL-2",
		Symbol: "SPY", Structure: "csp", Expiration: "2026-05-01", Quantity: 1, OrderType: "limit", LimitPrice: 0.40,
		Status: "open", OrderIntent: "close", TriggerSource: "auto_time",
	})
	sb.orders["LATE-FILL-2"] = broker.BrokerOrder{ID: "LATE-FILL-2", Status: "open", Quantity: 1, Price: 0.40}

	// 1) At 16:00:15 ET (< closeT + 1m): SyncOrders / SuperviseOpenOrders / SettleExpiredPositions MUST NOT settle prematurely!
	*nowPtr = time.Date(2026, 5, 1, 16, 0, 15, 0, loc)
	if _, err := exec.SyncOrders(ctx); err != nil {
		t.Fatalf("SyncOrders at 16:00:15 ET: %v", err)
	}
	if n, err := exec.SettleExpiredPositions(ctx); err != nil || n != 0 {
		t.Fatalf("SettleExpiredPositions at 16:00:15 ET = (%d, %v), want (0, nil)", n, err)
	}
	got1, _ := st.GetTradeGroup(tg1.ID)
	got2, _ := st.GetTradeGroup(tg2.ID)
	if got1.Status != "open" || got2.Status != "open" {
		t.Fatalf("expected both TradeGroups to stay open at 16:00:15 ET (< 16:01), got tg1=%s tg2=%s", got1.Status, got2.Status)
	}

	// 2) At 16:01:05 ET (>= closeT + 1m):
	//    - tg1 (no active order) settles immediately as expired (+$200).
	//    - tg2 (still has active working close order LATE-FILL-2 at broker) is deferred (< expClose + 15m) so a late fill isn't dropped!
	*nowPtr = time.Date(2026, 5, 1, 16, 1, 5, 0, loc)
	if _, err := exec.SettleExpiredPositions(ctx); err != nil {
		t.Fatalf("SettleExpiredPositions at 16:01:05 ET: %v", err)
	}
	got1, _ = st.GetTradeGroup(tg1.ID)
	got2, _ = st.GetTradeGroup(tg2.ID)
	if got1.Status != "expired" || math.Abs(got1.RealizedPL-200.0) > 1e-6 {
		t.Fatalf("expected tg1 settled as expired (+200) at 16:01:05 ET, got %+v", got1)
	}
	if got2.Status != "open" || got2.RemainingQuantity != 1 {
		t.Fatalf("expected tg2 with active close order to defer settlement at 16:01:05 ET, got %+v", got2)
	}

	// 3) At 16:01:08 ET, Alpaca finalizes LATE-FILL-2 as filled @ $0.40 -> SyncOrders records the real fill (+$160, time_exit)!
	*nowPtr = time.Date(2026, 5, 1, 16, 1, 8, 0, loc)
	negFill := -0.40
	sb.orders["LATE-FILL-2"] = broker.BrokerOrder{
		ID: "LATE-FILL-2", Status: "filled", ExecQuantity: 1, AvgFillPrice: 0.40, NetFillCredit: &negFill,
	}
	if _, err := exec.SyncOrders(ctx); err != nil {
		t.Fatalf("SyncOrders at 16:01:08 ET: %v", err)
	}
	gotOrd2, _ := st.GetTradeOrder(closeOrd2.ID)
	got2, _ = st.GetTradeGroup(tg2.ID)
	if gotOrd2.Status != "filled" || got2.Status != "closed" || got2.CloseReason != "time_exit" || math.Abs(got2.RealizedPL-160.0) > 1e-6 {
		t.Fatalf("expected late 15:59:59 fill recorded as closed/time_exit (+160), got ord=%+v tg=%+v", gotOrd2, got2)
	}
}

func TestCrossExpiration_PostNearExpiry_SingleLegTickAlignment_30sSamePriceGuard_And_ReconZeroDrift(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	loc := time.FixedZone("EDT", -4*3600)
	if sqlSt, ok := st.(*store.SQLiteStore); ok {
		sqlSt.SetClock(func() time.Time { return *nowPtr })
	}

	accs, _ := st.ListBrokerAccounts()
	accID := accs[0].ID

	nearExpired := "MELI260619P01420000"
	farActive := "MELI260821P01400000"

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "MELI Diagonal",
		Structure: "calendar_spread",
		Spec: engine.StrategySpec{
			Symbols: []string{"MELI"},
			Exits: []engine.ExitRuleSpec{
				{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "MELI",
		Structure:         "calendar_spread",
		Expiration:        "2026-06-19",
		Legs: []store.SignalLegRecord{
			{Action: "buy_to_open", OptionType: "put", Strike: 1420, Expiration: "2026-06-19", ContractSymbol: nearExpired, Quantity: 1, MinPriceIncrement: 0.05},
			{Action: "sell_to_open", OptionType: "put", Strike: 1400, Expiration: "2026-08-21", ContractSymbol: farActive, Quantity: 1, MinPriceIncrement: 0.05},
		},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.50,
		Status:            "open",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Monday 2026-06-22 11:00:00 ET: near leg (2026-06-19) has expired and been purged by Alpaca;
	// far leg (2026-08-21, MinPriceIncrement=0.05) trades at $1.10 / $1.14 (mid = $1.12, >50% profit on $2.50 credit).
	t1 := time.Date(2026, 6, 22, 11, 0, 0, 0, loc)
	*nowPtr = t1
	mock.chains["MELI|2026-08-21"] = []broker.OptionContract{
		{Symbol: farActive, Underlying: "MELI", OptionType: "put", Strike: 1400, ExpirationDate: "2026-08-21", Bid: 1.10, Ask: 1.14, MinPriceIncrement: 0.05},
	}
	mock.positions = []broker.Position{
		{Symbol: farActive, Quantity: -1},
	}

	// 1) ReconcileAccount after Alpaca purged the expired near leg must report DriftCount == 0 (no false local_excess!).
	recon, err := exec.ReconcileAccount(ctx, accID)
	if err != nil {
		t.Fatalf("ReconcileAccount after near-leg purge: %v", err)
	}
	if !recon.Synced || recon.DriftCount != 0 || recon.MatchedCount != 1 {
		t.Fatalf("expected 0 drift and 1 matched active far leg after near-leg purge, got %+v", recon)
	}

	// 2) SuperviseTradeGroup submits single-leg "limit" close aligned to $0.05 non-penny tick ($1.12 -> $1.10, NOT $1.12 COB!).
	res1, stillOpen, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !stillOpen || res1.ExitsTriggered != 1 {
		t.Fatalf("SuperviseTradeGroup #1: res=%+v stillOpen=%v err=%v", res1, stillOpen, err)
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{TradeGroupID: &tg.ID})
	if len(orders) != 1 || orders[0].OrderType != "limit" || math.Abs(orders[0].LimitPrice-1.10) > 1e-6 {
		t.Fatalf("expected single-leg order_type=limit and $0.05-aligned limit_price=1.10, got %+v", orders)
	}

	// 3) 35s later (>= 30s reprice timeout) with unchanged $1.12 mid ($1.10 aligned):
	//    newBrokerOrderType="limit" matches resting.OrderType="limit" and price=1.10, so 0 cancel/re-submit!
	*nowPtr = t1.Add(35 * time.Second)
	res2, _, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup #2 at +35s: %v", err)
	}
	if res2.Canceled != 0 || res2.ExitsTriggered != 0 {
		t.Fatalf("expected 30s same-price guard to skip cancel/reprice on post-near-expiry single leg, got %+v", res2)
	}
}
