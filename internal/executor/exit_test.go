package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestSuperviseExitRules_TakeProfitStopLossAndDTE(t *testing.T) {
	ctx := context.Background()

	runCase := func(t *testing.T, name string, stratCfg store.StrategyRecord, chain []broker.OptionContract, exp string, nowTime time.Time, wantTrigger, wantCloseReason string, fillPx float64) {
		t.Helper()
		st, exec, mock, nowPtr := setupSupervisorTest(t, false)
		*nowPtr = nowTime

		accs, err := st.ListBrokerAccounts()
		if err != nil || len(accs) == 0 {
			t.Fatalf("%s: ListBrokerAccounts: %v", name, err)
		}
		accID := accs[0].ID

		stratCfg.Name = name
		stratCfg.Structure = "csp"
		stratCfg.Spec.Symbols = []string{"SPY"}
		strat, err := st.CreateStrategy(stratCfg)
		if err != nil {
			t.Fatalf("%s: CreateStrategy: %v", name, err)
		}

		mock.chains["SPY|"+exp] = chain

		tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
			BrokerAccountID:   &accID,
			BrokerAccountName: accs[0].Name,
			StrategyID:        &strat.ID,
			StrategyName:      strat.Name,
			Symbol:            "SPY",
			Structure:         "csp",
			Expiration:        exp,
			Legs: []store.SignalLegRecord{
				{
					LegIndex:       0,
					Action:         "sell",
					OptionType:     "put",
					ContractSymbol: "SPY   260619P00500000",
					Strike:         500,
					Expiration:     exp,
					Quantity:       1,
				},
			},
			ContractKey:       "sell:SPY   260619P00500000",
			OpenQuantity:      1,
			RemainingQuantity: 1,
			EntryCredit:       2.00,
			Collateral:        50000,
			Status:            "open",
			Source:            "order",
		})
		if err != nil {
			t.Fatalf("%s: CreateTradeGroup: %v", name, err)
		}

		res, err := exec.SuperviseExitRules(ctx)
		if err != nil {
			t.Fatalf("%s: SuperviseExitRules: %v", name, err)
		}
		if res.ExitsTriggered != 1 {
			t.Fatalf("%s: ExitsTriggered = %d, want 1", name, res.ExitsTriggered)
		}

		// Duplicate prevention: second pass while close order is open must not place another order.
		res2, err := exec.SuperviseExitRules(ctx)
		if err != nil {
			t.Fatalf("%s: second SuperviseExitRules: %v", name, err)
		}
		if res2.ExitsTriggered != 0 {
			t.Fatalf("%s: duplicate ExitsTriggered = %d, want 0", name, res2.ExitsTriggered)
		}

		orders, err := st.ListTradeOrders(store.TradeOrderFilter{StrategyID: &strat.ID})
		if err != nil || len(orders) != 1 {
			t.Fatalf("%s: ListTradeOrders = %+v (err=%v), want 1 order", name, orders, err)
		}
		ord := orders[0]
		if ord.OrderIntent != "close" || ord.TriggerSource != wantTrigger {
			t.Fatalf("%s: order intent=%q trigger=%q, want close/%q", name, ord.OrderIntent, ord.TriggerSource, wantTrigger)
		}

		// Mark broker order filled and sync -> TradeGroup should close with expected reason.
		mock.mu.Lock()
		bo := mock.orders[ord.BrokerOrderID]
		bo.Status = "filled"
		bo.AvgFillPrice = fillPx
		bo.ExecQuantity = 1
		mock.orders[ord.BrokerOrderID] = bo
		mock.mu.Unlock()

		if _, err := exec.SyncOrders(ctx); err != nil {
			t.Fatalf("%s: SyncOrders: %v", name, err)
		}

		gotTG, err := st.GetTradeGroup(tg.ID)
		if err != nil || gotTG == nil {
			t.Fatalf("%s: GetTradeGroup: %v", name, err)
		}
		if gotTG.Status != "closed" || gotTG.CloseReason != wantCloseReason {
			t.Fatalf("%s: TradeGroup status=%q reason=%q, want closed/%q", name, gotTG.Status, gotTG.CloseReason, wantCloseReason)
		}
	}

	nowMarket := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	putSym := "SPY   260619P00500000"

	t.Run("TakeProfit", func(t *testing.T) {
		runCase(t, "TP Strat", store.StrategyRecord{
			Spec: engine.StrategySpec{
				Exits: []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"}},
			},
		}, []broker.OptionContract{
			{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-06-19", Bid: 0.90, Ask: 1.00},
		}, "2026-06-19", nowMarket, "auto_tp", "take_profit", 0.95)
	})

	t.Run("StopLoss", func(t *testing.T) {
		runCase(t, "SL Strat", store.StrategyRecord{
			Spec: engine.StrategySpec{
				Exits: []engine.ExitRuleSpec{
					{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
					{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.00}, OrderType: "limit"},
				},
			},
		}, []broker.OptionContract{
			{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-06-19", Bid: 4.10, Ask: 4.30},
		}, "2026-06-19", nowMarket, "auto_sl", "stop_loss", 4.20)
	})

	t.Run("DTEExit", func(t *testing.T) {
		runCase(t, "DTE Strat", store.StrategyRecord{
			Spec: engine.StrategySpec{
				Exits: []engine.ExitRuleSpec{{Name: "DTE", Trigger: engine.ExitTrigger{Type: "dte_lte", Value: 21}, OrderType: "market"}},
			},
		}, []broker.OptionContract{
			{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 1.40, Ask: 1.60},
		}, "2026-05-15", nowMarket, "auto_dte", "dte_exit", 1.50)
	})

	t.Run("IntradayExitMinutesBeforeClose", func(t *testing.T) {
		ctx := context.Background()
		st, exec, mock, nowPtr := setupSupervisorTest(t, false)
		loc := nyLocation()
		*nowPtr = time.Date(2026, 5, 1, 15, 44, 0, 0, loc)

		strat, err := st.CreateStrategy(store.StrategyRecord{
			Name:      "0DTE Time Exit",
			Structure: "csp",
			Spec: engine.StrategySpec{
				Symbols: []string{"SPY"},
				Exits:   []engine.ExitRuleSpec{{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"}},
			},
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}

		accs, err := st.ListBrokerAccounts()
		if err != nil || len(accs) == 0 {
			t.Fatalf("ListBrokerAccounts: %v (len=%d)", err, len(accs))
		}
		accID := accs[0].ID

		tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
			BrokerAccountID: &accID,
			StrategyID:      &strat.ID,
			StrategyName:    strat.Name,
			Symbol:          "SPY",
			Structure:       "csp",
			Expiration:      "2026-05-01",
			Legs: []store.SignalLegRecord{
				{
					LegIndex:       0,
					Action:         "sell",
					OptionType:     "put",
					ContractSymbol: "SPY   260501P00500000",
					Strike:         500,
					Expiration:     "2026-05-01",
					Quantity:       1,
				},
			},
			OpenQuantity:      1,
			RemainingQuantity: 1,
			EntryCredit:       1.50,
			Status:            "open",
			Source:            "order",
		})
		if err != nil {
			t.Fatalf("CreateTradeGroup: %v", err)
		}

		// At 15:44 ET: must NOT trigger forced close yet.
		resBefore, err := exec.SuperviseExitRules(ctx)
		if err != nil {
			t.Fatalf("SuperviseExitRules before exit time: %v", err)
		}
		if resBefore.ExitsTriggered != 0 {
			t.Fatalf("expected 0 exits at 15:44 ET, got %d", resBefore.ExitsTriggered)
		}

		// At 15:45 ET: must trigger auto_time close.
		*nowPtr = time.Date(2026, 5, 1, 15, 45, 0, 0, loc)
		resAt, err := exec.SuperviseExitRules(ctx)
		if err != nil {
			t.Fatalf("SuperviseExitRules at exit time: %v", err)
		}
		if resAt.ExitsTriggered != 1 {
			t.Fatalf("expected 1 exit at 15:45 ET, got %d", resAt.ExitsTriggered)
		}

		orders, err := st.ListTradeOrders(store.TradeOrderFilter{})
		if err != nil || len(orders) != 1 {
			t.Fatalf("expected 1 close order, got %d (err=%v)", len(orders), err)
		}
		if orders[0].TriggerSource != "auto_time" || orders[0].OrderIntent != "close" {
			t.Fatalf("close order = %+v, want TriggerSource=auto_time OrderIntent=close", orders[0])
		}
		mock.mu.Lock()
		bo := mock.orders[orders[0].BrokerOrderID]
		bo.Status = "filled"
		bo.AvgFillPrice = 0.25
		bo.ExecQuantity = 1
		mock.orders[orders[0].BrokerOrderID] = bo
		mock.mu.Unlock()
		if _, err := exec.SyncOrders(ctx); err != nil {
			t.Fatalf("SyncOrders: %v", err)
		}
		gotTG, err := st.GetTradeGroup(tg.ID)
		if err != nil || gotTG == nil || gotTG.Status != "closed" || gotTG.CloseReason != "time_exit" {
			t.Fatalf("expected closed TradeGroup with CloseReason=time_exit, got %+v (err=%v)", gotTG, err)
		}
	})
}

func TestSuperviseExitRules_ProductionBlocked(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))

	prodAcc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Prod Account",
		Provider:  "tradier",
		Env:       "production",
		AccountID: "PROD-1",
		Token:     "tok-prod",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	exec.SetTradingBrokerFactory(func(creds broker.Credentials) (broker.TradingBroker, string, error) {
		return mock, creds.Env, nil
	})

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Prod Exit Strat",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "DTE", Trigger: engine.ExitTrigger{Type: "dte_lte", Value: 30}, OrderType: "market"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &prodAcc.ID,
		BrokerAccountName: prodAcc.Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-15",
		Legs: []store.SignalLegRecord{
			{
				LegIndex:       0,
				Action:         "sell",
				OptionType:     "put",
				ContractSymbol: "SPY   260515P00500000",
				Strike:         500,
				Expiration:     "2026-05-15",
				Quantity:       1,
			},
		},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	res, err := exec.SuperviseExitRules(ctx)
	if err != nil {
		t.Fatalf("SuperviseExitRules: %v", err)
	}
	if res.ExitsTriggered != 1 {
		t.Fatalf("expected 1 exit in production mode, got %d", res.ExitsTriggered)
	}
	orders, err := st.ListTradeOrders(store.TradeOrderFilter{})
	if err != nil {
		t.Fatalf("ListTradeOrders: %v", err)
	}
	if len(orders) != 1 {
		t.Fatalf("expected 1 exit order in production mode, got %d", len(orders))
	}
	gotTG, err := st.GetTradeGroup(tg.ID)
	if err != nil || gotTG == nil || gotTG.ExitSnapshotJSON == "" || gotTG.ExitSnapshotJSON == "{}" {
		t.Fatalf("expected exit_snapshot_json to be populated on auto-exit, got %+v (err=%v)", gotTG, err)
	}
}

func TestSuperviseExitRules_SkipsExpiredTradeGroup(t *testing.T) {
	ctx := context.Background()
	st, exec, _, nowPtr := setupSupervisorTest(t, false)
	loc := nyLocation()
	// Day 2 morning — TradeGroup expired on Day 1 (2026-05-04).
	*nowPtr = time.Date(2026, 5, 5, 10, 0, 0, 0, loc)

	accs, err := st.ListBrokerAccounts()
	if err != nil || len(accs) == 0 {
		t.Fatalf("ListBrokerAccounts: %v", err)
	}
	accID := accs[0].ID

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "0DTE Exit Guard",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "DTE", Trigger: engine.ExitTrigger{Type: "dte_lte", Value: 1}, OrderType: "market"},
				{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	_, err = st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-04",
		Legs: []store.SignalLegRecord{
			{
				LegIndex:       0,
				Action:         "sell",
				OptionType:     "put",
				ContractSymbol: "SPY   260504P00500000",
				Strike:         500,
				Expiration:     "2026-05-04",
				Quantity:       1,
			},
		},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.00,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	res, err := exec.SuperviseExitRules(ctx)
	if err != nil {
		t.Fatalf("SuperviseExitRules: %v", err)
	}
	if res.ExitsTriggered != 0 {
		t.Fatalf("expected 0 exits for already-expired TradeGroup, got %d", res.ExitsTriggered)
	}
}

func TestComputeTradeGroupCloseCost_ZeroBidWingConsistency(t *testing.T) {
	shortPut := "SPY   261102P00757000"
	longPut := "SPY   261102P00752000"
	otmPut := "SPY   261102P00745000"

	chain := []broker.OptionContract{
		{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 757, ExpirationDate: "2026-11-02", Bid: 0.20, Ask: 0.22, Last: 0.21},
		{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 752, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.04, Last: 0.12},
		{Symbol: otmPut, Underlying: "SPY", OptionType: "put", Strike: 745, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.02, Last: 0.15},
	}

	// 1. Multi-leg spread with zero-bid long wing (stale Last=0.12, Ask=0.04):
	//    long wing sell value must be $0.00, so closeMid = 0.21, closeNatural = 0.22.
	spreadTG := store.TradeGroupRecord{
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: longPut, Quantity: 1},
		},
	}
	closeMid, closeNat, ok := computeTradeGroupCloseCost(spreadTG, chain)
	if !ok {
		t.Fatalf("expected ok=true for spread close cost")
	}
	if closeMid < 0.2099 || closeMid > 0.2101 || closeNat < 0.2199 || closeNat > 0.2201 {
		t.Fatalf("spread close cost = (mid=%.4f, nat=%.4f), want (0.2100, 0.2200)", closeMid, closeNat)
	}

	// 2. Single-leg short put with Bid=0.00, Ask=0.02, stale Last=0.15:
	//    buy-to-close mid must be Ask/2 = 0.01 (not stale Last 0.15 or full Ask 0.02), natural = 0.02.
	cspTG := store.TradeGroupRecord{
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: otmPut, Quantity: 1},
		},
	}
	closeMid2, closeNat2, ok2 := computeTradeGroupCloseCost(cspTG, chain)
	if !ok2 {
		t.Fatalf("expected ok=true for CSP close cost")
	}
	if closeMid2 < 0.0099 || closeMid2 > 0.0101 || closeNat2 < 0.0199 || closeNat2 > 0.0201 {
		t.Fatalf("CSP close cost = (mid=%.4f, nat=%.4f), want (0.0100, 0.0200)", closeMid2, closeNat2)
	}
}

func TestDebitSpread_Lifecycle_OpenLimit_CloseCost_TPClose_AndExpiration(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	exp := "2026-05-04"
	longCall := "SPY   260504C00500000"
	shortCall := "SPY   260504C00505000"

	// 1. Opening order request for debit bull_call_spread must be order_type="debit" @ abs(NetCredit)=2.00.
	sig := store.SignalRecord{
		Symbol:     "SPY",
		Structure:  "bull_call_spread",
		Expiration: exp,
		NetCredit:  -2.00,
		Legs: []store.SignalLegRecord{
			{Action: "buy", OptionType: "call", Strike: 500, Expiration: exp, ContractSymbol: longCall, Quantity: 1, Mid: 3.00},
			{Action: "sell", OptionType: "call", Strike: 505, Expiration: exp, ContractSymbol: shortCall, Quantity: 1, Mid: 1.00},
		},
	}
	req := buildOrderRequest(sig, 1, "limit", "day", 1)
	if req.OrderType != "debit" || req.Price != 2.00 {
		t.Fatalf("debit buildOrderRequest: got type=%q price=%.2f, want debit / 2.00", req.OrderType, req.Price)
	}

	// 2. computeTradeGroupCloseCost must return negative close cost (-3.00 mid) for profitable debit spread.
	tg := store.TradeGroupRecord{
		Symbol:      "SPY",
		Structure:   "bull_call_spread",
		Expiration:  exp,
		EntryCredit: -2.00,
		Legs:        sig.Legs,
	}
	chain := []broker.OptionContract{
		{Symbol: longCall, OptionType: "call", Strike: 500, Bid: 3.95, Ask: 4.05},
		{Symbol: shortCall, OptionType: "call", Strike: 505, Bid: 0.95, Ask: 1.05},
	}
	closeMid, closeNat, ok := computeTradeGroupCloseCost(tg, chain)
	if !ok {
		t.Fatalf("computeTradeGroupCloseCost ok=false")
	}
	if closeMid > -2.99 || closeMid < -3.01 || closeNat > -2.89 || closeNat < -2.91 {
		t.Fatalf("debit close cost = (mid=%.4f, nat=%.4f), want (-3.0000, -2.9000)", closeMid, closeNat)
	}

	// 3. syncTradeGroupOnFill on open debit fill stores negative EntryCredit = -2.00;
	//    on close credit fill @ 3.00 records RealizedPL = +$100.00 (with 0 comm).
	openOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol:      "SPY",
		Structure:   "bull_call_spread",
		Expiration:  exp,
		Legs:        sig.Legs,
		ContractKey: contractSignature(sig.Legs),
		Quantity:    1,
		OrderType:   "debit",
		Duration:    "day",
		LimitPrice:  2.00,
		Status:      "open",
		OrderIntent: "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(open): %v", err)
	}
	nowTS := "2026-05-04T14:00:00Z"
	if err := syncTradeGroupOnFill(st, openOrd, "open", "filled", 1, 2.00, nowTS, nowTS, 0); err != nil {
		t.Fatalf("syncTradeGroupOnFill(open): %v", err)
	}
	createdTG, err := st.GetTradeGroupByOpenOrderID(openOrd.ID)
	if err != nil || createdTG == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID: %v / %v", createdTG, err)
	}
	if createdTG.EntryCredit != -2.00 {
		t.Fatalf("debit TradeGroup EntryCredit = %.2f, want -2.00", createdTG.EntryCredit)
	}

	closeOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		TradeGroupID:  &createdTG.ID,
		Symbol:        "SPY",
		Structure:     "bull_call_spread",
		Expiration:    exp,
		Legs:          sig.Legs,
		Quantity:      1,
		OrderType:     "credit",
		Duration:      "day",
		LimitPrice:    3.00,
		Status:        "open",
		OrderIntent:   "close",
		TriggerSource: "auto_tp",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(close): %v", err)
	}
	if err := syncTradeGroupOnFill(st, closeOrd, "open", "filled", 1, 3.00, "2026-05-04T15:00:00Z", "2026-05-04T15:00:00Z", 0); err != nil {
		t.Fatalf("syncTradeGroupOnFill(close): %v", err)
	}
	closedTG, err := st.GetTradeGroup(createdTG.ID)
	if err != nil || closedTG == nil {
		t.Fatalf("GetTradeGroup: %v / %v", closedTG, err)
	}
	if closedTG.RealizedPL < 99.99 || closedTG.RealizedPL > 100.01 {
		t.Fatalf("debit close RealizedPL = %.2f, want +100.00", closedTG.RealizedPL)
	}

	// 4. reconcileExpiredTradeGroups on an ITM expired debit spread (spot 510 -> $5.00 intrinsic) must record +$300.00 PnL.
	expTG, err := st.CreateTradeGroup(store.TradeGroupRecord{
		Symbol:            "SPY",
		Structure:         "bull_call_spread",
		Expiration:        exp,
		Legs:              sig.Legs,
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       -2.00,
		Status:            "open",
		Source:            "order",
		OpenedAt:          nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup(exp): %v", err)
	}
	settleTime := time.Date(2026, 5, 4, 20, 0, 0, 0, time.UTC)
	sb := &fakeDebitSettlementBroker{spot: 510.0, settledAt: settleTime}
	updated, err := (&Executor{store: st}).reconcileExpiredTradeGroups(context.Background(), st, sb, "sim", nil, settleTime, "2026-05-04T20:00:00Z", nil, nil)
	if err != nil || updated != 1 {
		t.Fatalf("reconcileExpiredTradeGroups: updated=%d err=%v", updated, err)
	}
	settledTG, err := st.GetTradeGroup(expTG.ID)
	if err != nil || settledTG == nil {
		t.Fatalf("GetTradeGroup(exp): %v / %v", settledTG, err)
	}
	if settledTG.RealizedPL < 299.99 || settledTG.RealizedPL > 300.01 {
		t.Fatalf("debit expired ITM RealizedPL = %.2f, want +300.00", settledTG.RealizedPL)
	}
}

type fakeDebitSettlementBroker struct {
	broker.TradingBroker
	spot      float64
	settledAt time.Time
}

func (f *fakeDebitSettlementBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return nil, nil
}

func (f *fakeDebitSettlementBroker) SettlementInfo(_ string) (float64, bool, time.Time, bool) {
	return f.spot, false, f.settledAt, true
}

func TestSyncTradeGroupOnFill_MapsAllAutoExitReasons(t *testing.T) {
	cases := []struct {
		trigger string
		want    string
	}{
		{"auto_tp", "take_profit"},
		{"auto_sl", "stop_loss"},
		{"auto_dte", "dte_exit"},
		{"auto_time", "time_exit"},
		{"auto_trailing", "trailing_stop"},
		{"auto_breakeven", "breakeven"},
		{"auto_breach", "underlying_breach"},
		{"auto_delta", "delta_exit"},
	}

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	for _, tc := range cases {
		tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
			Symbol:            "SPY",
			Structure:         "bull_put_spread",
			Expiration:        "2026-05-04",
			Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY260504P00500000", Quantity: 1}},
			OpenQuantity:      1,
			RemainingQuantity: 1,
			EntryCredit:       1.00,
			Status:            "open",
			Source:            "order",
			OpenedAt:          "2026-05-04T14:00:00Z",
		})
		if err != nil {
			t.Fatalf("%s: CreateTradeGroup: %v", tc.trigger, err)
		}
		closeOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
			TradeGroupID:  &tg.ID,
			Symbol:        "SPY",
			Structure:     "bull_put_spread",
			Expiration:    "2026-05-04",
			Legs:          tg.Legs,
			Quantity:      1,
			OrderType:     "market",
			Duration:      "day",
			Status:        "open",
			OrderIntent:   "close",
			TriggerSource: tc.trigger,
		})
		if err != nil {
			t.Fatalf("%s: CreateTradeOrder: %v", tc.trigger, err)
		}
		if err := syncTradeGroupOnFill(st, closeOrd, "open", "filled", 1, 0.50, "2026-05-04T15:00:00Z", "2026-05-04T15:00:00Z", 0); err != nil {
			t.Fatalf("%s: syncTradeGroupOnFill: %v", tc.trigger, err)
		}
		got, err := st.GetTradeGroup(tg.ID)
		if err != nil || got == nil {
			t.Fatalf("%s: GetTradeGroup: %v", tc.trigger, err)
		}
		if got.CloseReason != tc.want {
			t.Fatalf("trigger=%q: got CloseReason=%q, want %q", tc.trigger, got.CloseReason, tc.want)
		}
	}
}

func TestSuperviseExitRules_UrgentExitSupersedesRestingLimitClose(t *testing.T) {
	ctx := context.Background()
	nowMarket := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	putSym := "SPY   260501P00500000"

	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = nowMarket

	accs, err := st.ListBrokerAccounts()
	if err != nil || len(accs) == 0 {
		t.Fatalf("ListBrokerAccounts: %v", err)
	}
	accID := accs[0].ID

	// Start with TP triggered (markCost = 0.95 <= 50% of 2.00 entry credit -> +52.5% profit).
	mock.quotes["SPY"] = 505.0
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01", Bid: 0.90, Ask: 1.00},
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "TP+SL Preempt",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
				{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.00}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	_, err = st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-01",
		Legs:              []store.SignalLegRecord{{Action: "sell_to_open", OptionType: "put", Strike: 500, Expiration: "2026-05-01", ContractSymbol: putSym, Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Collateral:        50000,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	// 1. TP limit close order placed and rests unfilled.
	res1, err := exec.SuperviseExitRules(ctx)
	if err != nil || res1.ExitsTriggered != 1 {
		t.Fatalf("step 1 (TP): res=%+v err=%v, want ExitsTriggered=1", res1, err)
	}

	// 2. Market reverses sharply -> SL triggers (markCost = 4.50 -> -125% loss >= 100% SL).
	// Resting TP limit order MUST be canceled and superseded by SL market close!
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01", Bid: 4.40, Ask: 4.60},
	}
	res2, err := exec.SuperviseExitRules(ctx)
	if err != nil {
		t.Fatalf("step 2 (SL preempt): err=%v", err)
	}
	if res2.ExitsTriggered != 1 {
		t.Fatalf("step 2 (SL preempt): ExitsTriggered=%d, want 1 (resting TP limit must not block SL)", res2.ExitsTriggered)
	}

	orders, err := st.ListTradeOrders(store.TradeOrderFilter{StrategyID: &strat.ID})
	if err != nil {
		t.Fatalf("ListTradeOrders: %v", err)
	}
	if len(orders) != 2 {
		t.Fatalf("expected 2 close orders (1 canceled TP, 1 active SL), got %d: %+v", len(orders), orders)
	}
	var sawCanceledTP, sawActiveSL bool
	for _, o := range orders {
		if o.TriggerSource == "auto_tp" && (o.Status == "canceled" || o.Status == "pending_cancel") {
			sawCanceledTP = true
		}
		if o.TriggerSource == "auto_sl" && o.OrderType == "market" && o.Status == "open" {
			sawActiveSL = true
		}
	}
	if !sawCanceledTP || !sawActiveSL {
		t.Fatalf("expected canceled auto_tp + open market auto_sl, got %+v", orders)
	}

	// 3. Subsequent tick with active market SL must NOT submit duplicate SL.
	res3, err := exec.SuperviseExitRules(ctx)
	if err != nil || res3.ExitsTriggered != 0 {
		t.Fatalf("step 3 (no dup SL): res=%+v err=%v, want ExitsTriggered=0", res3, err)
	}
}

func TestSuperviseExitRules_ShortDeltaOverwritesStaleGreeksAndMatchesSellToOpen(t *testing.T) {
	ctx := context.Background()
	nowMarket := time.Date(2026, 5, 1, 13, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	putSym := "SPY   260501P00500000"

	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = nowMarket

	accs, err := st.ListBrokerAccounts()
	if err != nil || len(accs) == 0 {
		t.Fatalf("ListBrokerAccounts: %v", err)
	}
	accID := accs[0].ID

	// Spot at 498 -> 500 put is ITM (~0.70+ abs delta), but pre-populated stale Greeks claim Delta = -0.10.
	mock.quotes["SPY"] = 498.0
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{
			Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01",
			Bid: 2.50, Ask: 2.60,
			Greeks: broker.Greeks{Delta: -0.10, MidIV: 0.20}, // stale Greeks!
		},
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Delta Exit",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "DeltaCap", Trigger: engine.ExitTrigger{Type: "short_delta_gte", Value: 0.50}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	_, err = st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-01",
		Legs:              []store.SignalLegRecord{{Action: "sell_to_open", OptionType: "put", Strike: 500, Expiration: "2026-05-01", ContractSymbol: putSym, Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.00,
		Collateral:        50000,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	res, err := exec.SuperviseExitRules(ctx)
	if err != nil {
		t.Fatalf("SuperviseExitRules: %v", err)
	}
	if res.ExitsTriggered != 1 {
		t.Fatalf("short_delta_gte with stale Greeks + sell_to_open: ExitsTriggered=%d, want 1", res.ExitsTriggered)
	}
}

func TestSuperviseTradeGroup_UrgentExitSupersedesRestingLimitClose(t *testing.T) {
	ctx := context.Background()
	nowMarket := time.Date(2026, 5, 1, 11, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	putSym := "SPY   260501P00500000"

	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = nowMarket

	accs, err := st.ListBrokerAccounts()
	if err != nil || len(accs) == 0 {
		t.Fatalf("ListBrokerAccounts: %v", err)
	}
	accID := accs[0].ID

	// Start with TP triggered (markCost = 0.95 -> +52.5% profit >= 50% TP).
	mock.quotes["SPY"] = 505.0
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01", Bid: 0.90, Ask: 1.00},
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Live TP+SL Preempt",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
				{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.00}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &accID,
		BrokerAccountName: accs[0].Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-01",
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-01", ContractSymbol: putSym, Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Collateral:        50000,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	mock.positions = []broker.Position{{Symbol: putSym, Quantity: -1}}

	// 1. Resting TP limit close order submitted.
	res1, keep1, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep1 || res1.ExitsTriggered != 1 {
		t.Fatalf("step 1 (TP): res=%+v keep=%v err=%v, want ExitsTriggered=1 keep=true", res1, keep1, err)
	}

	// 2. Same TP still triggered -> must NOT duplicate resting TP limit order.
	resDup, keepDup, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keepDup || resDup.ExitsTriggered != 0 {
		t.Fatalf("step 2 (no dup TP): res=%+v keep=%v err=%v, want ExitsTriggered=0 keep=true", resDup, keepDup, err)
	}

	// 3. Market crashes -> SL triggers (markCost = 4.50 -> -125% loss >= 100% SL).
	// SuperviseTradeGroup MUST cancel resting TP limit and submit SL market close.
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01", Bid: 4.40, Ask: 4.60},
	}
	res2, keep2, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep2 || res2.ExitsTriggered != 1 || res2.Canceled != 1 {
		t.Fatalf("step 3 (SL preempt): res=%+v keep=%v err=%v, want ExitsTriggered=1 Canceled=1 keep=true", res2, keep2, err)
	}

	// 4. Subsequent tick with active market SL must NOT duplicate SL.
	res3, keep3, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep3 || res3.ExitsTriggered != 0 {
		t.Fatalf("step 4 (no dup SL): res=%+v keep=%v err=%v, want ExitsTriggered=0 keep=true", res3, keep3, err)
	}
}

func TestNewReplay_ExecutesAndSupervisesWithoutLiveStoreOrSettings(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 5, 1, 13, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	putSym := "SPY   260501P00500000"

	mock := newSupervisorMockBroker(false)
	mock.quotes["SPY"] = 498.0
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-01", Bid: 2.50, Ask: 2.60},
	}

	stratID := int64(-1)
	rs := store.NewReplayStore([]store.StrategyRecord{
		{
			ID:        stratID,
			Name:      "Replay Delta Exit",
			Structure: "csp",
			Spec: engine.StrategySpec{
				Symbols: []string{"SPY"},
				Exits: []engine.ExitRuleSpec{
					{Name: "DeltaCap", Trigger: engine.ExitTrigger{Type: "short_delta_gte", Value: 0.50}, OrderType: "market"},
				},
			},
		},
	}, func() time.Time { return now })

	if _, err := rs.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &stratID,
		StrategyName:      "Replay Delta Exit",
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-01",
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-01", ContractSymbol: putSym, Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.00,
		Collateral:        50000,
		Status:            "open",
		Source:            "order",
	}); err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	exec := NewReplay(rs, ReplayEnv{
		Clock:                 func() time.Time { return now },
		RiskFreeRate:          0.045,
		CommissionPerContract: 0.65,
		MarketData:            mock,
		TradingBroker:         mock,
	})
	if exec.liveStore != nil || exec.settings != nil || !exec.isReplay {
		t.Fatalf("NewReplay must have nil liveStore/settings and isReplay=true")
	}

	// SuperviseExitRules exercises e.riskFreeRate() + e.resolveAccount() without settings or liveStore.
	res, err := exec.SuperviseExitRules(ctx)
	if err != nil {
		t.Fatalf("SuperviseExitRules: %v", err)
	}
	if res.ExitsTriggered != 1 {
		t.Fatalf("NewReplay SuperviseExitRules: ExitsTriggered=%d, want 1", res.ExitsTriggered)
	}
	// SyncOrders works with nil liveStore.
	if orders, err := exec.SyncOrders(ctx); err != nil || len(orders) != 1 {
		t.Fatalf("NewReplay SyncOrders = (%d, %v), want 1 order", len(orders), err)
	}
}

func TestSuperviseOpenOrders_DoesNotTTLCancelCloseOrders(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	loc := nyLocation()
	*nowPtr = time.Date(2026, 5, 1, 15, 55, 0, 0, loc)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "TTL Entry Only",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Entry: engine.EntrySpec{
				CancelAfterMin: 2,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	oldTS := nowPtr.Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	openOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		BrokerOrderID: "B-OPEN-1",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-05-01",
		Quantity:      1,
		OrderType:     "limit",
		LimitPrice:    1.00,
		Status:        "open",
		OrderIntent:   "open",
		CreatedAt:     oldTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(open): %v", err)
	}
	closeOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		BrokerOrderID: "B-CLOSE-1",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-05-01",
		Quantity:      1,
		OrderType:     "limit",
		LimitPrice:    0.50,
		Status:        "open",
		OrderIntent:   "close",
		TriggerSource: "auto_delta",
		CreatedAt:     oldTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(close): %v", err)
	}
	// Backdate created_at directly since CreateTradeOrder sets created_at to wall-clock now.
	*nowPtr = time.Now().UTC().Add(10 * time.Minute)
	mock.orders["B-OPEN-1"] = broker.BrokerOrder{ID: "B-OPEN-1", Status: "open"}
	mock.orders["B-CLOSE-1"] = broker.BrokerOrder{ID: "B-CLOSE-1", Status: "open"}

	res, err := exec.SuperviseOpenOrders(ctx)
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Canceled != 1 {
		t.Fatalf("expected only open order canceled (Canceled=1), got %+v", res)
	}
	gotOpen, _ := st.GetTradeOrder(openOrd.ID)
	gotClose, _ := st.GetTradeOrder(closeOrd.ID)
	if gotOpen == nil || gotOpen.Status != "canceled" {
		t.Fatalf("open order status = %+v, want canceled", gotOpen)
	}
	if gotClose == nil || gotClose.Status != "open" {
		t.Fatalf("close order must NOT be TTL-canceled, got %+v", gotClose)
	}
}

func TestSuperviseTradeGroup_ExitSnapshotStableWhileResting_AndAsyncCancelRetries(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	exec.preemptSyncRetries = 3
	exec.preemptSyncInterval = time.Millisecond

	loc := nyLocation()
	putSym := "SPY   260501P00600000"
	mock.quotes["SPY"] = 598.0
	// Deep ITM put at/below intrinsic (mid=1.995 <= intrinsic ≈ 1.9999) -> exercises ITM Delta fallback (-1.0) too!
	mock.chains["SPY|2026-05-01"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 600, ExpirationDate: "2026-05-01", Bid: 1.98, Ask: 2.01},
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Chained Delta EOD",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "delta_0.25_10L", Trigger: engine.ExitTrigger{Type: "short_delta_gte", Value: 0.25, OnlyWithinMinOfClose: 10}, OrderType: "limit"},
				{Name: "delta_0.25_2M", Trigger: engine.ExitTrigger{Type: "short_delta_gte", Value: 0.25, OnlyWithinMinOfClose: 2}, OrderType: "market"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-01",
		Legs:              []store.SignalLegRecord{{Action: "sell_to_open", OptionType: "put", Strike: 600, Expiration: "2026-05-01", ContractSymbol: putSym, Quantity: 1}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       1.00,
		Status:            "open",
		Source:            "order",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	mock.positions = []broker.Position{{Symbol: putSym, Quantity: -1}}

	// 1. 15:50 ET -> triggers delta_0.25_10L (limit) and records initial ExitSnapshotJSON.
	*nowPtr = time.Date(2026, 5, 1, 15, 50, 0, 0, loc)
	res1, keep1, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep1 || res1.ExitsTriggered != 1 {
		t.Fatalf("step 1 (15:50 limit): res=%+v keep=%v err=%v", res1, keep1, err)
	}
	tgAfter1, _ := st.GetTradeGroup(tg.ID)
	snap1 := tgAfter1.ExitSnapshotJSON
	if snap1 == "" || !strings.Contains(snap1, `"delta_0.25_10L"`) {
		t.Fatalf("step 1 ExitSnapshotJSON = %q, want delta_0.25_10L", snap1)
	}

	// 2. 15:52 ET -> resting limit is not preempted; ExitSnapshotJSON MUST NOT be overwritten.
	*nowPtr = time.Date(2026, 5, 1, 15, 52, 0, 0, loc)
	res2, keep2, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep2 || res2.ExitsTriggered != 0 {
		t.Fatalf("step 2 (15:52 resting): res=%+v keep=%v err=%v", res2, keep2, err)
	}
	tgAfter2, _ := st.GetTradeGroup(tg.ID)
	if tgAfter2.ExitSnapshotJSON != snap1 {
		t.Fatalf("ExitSnapshotJSON overwritten while resting:\ngot:  %s\nwant: %s", tgAfter2.ExitSnapshotJSON, snap1)
	}

	// 3. 15:58:30 ET -> delta_0.25_2M (market) preempts resting limit even when broker confirms cancel asynchronously
	// on the 2nd post-cancel sync poll (pendingCancelMode + pendingCancelPolls = 2).
	*nowPtr = time.Date(2026, 5, 1, 15, 58, 30, 0, loc)
	mock.pendingCancelMode = true
	mock.pendingCancelPolls = 2
	res3, keep3, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !keep3 || res3.ExitsTriggered != 1 || res3.Canceled != 1 {
		t.Fatalf("step 3 (15:58:30 async preempt): res=%+v keep=%v err=%v, want ExitsTriggered=1 Canceled=1", res3, keep3, err)
	}
	tgAfter3, _ := st.GetTradeGroup(tg.ID)
	if !strings.Contains(tgAfter3.ExitSnapshotJSON, `"delta_0.25_2M"`) || !strings.Contains(tgAfter3.ExitSnapshotJSON, `"market"`) {
		t.Fatalf("step 3 ExitSnapshotJSON = %q, want delta_0.25_2M market", tgAfter3.ExitSnapshotJSON)
	}
}
