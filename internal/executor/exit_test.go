package executor

import (
	"context"
	"testing"
	"time"

	"lazyoption/internal/broker"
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
		stratCfg.BrokerAccountID = &accID
		stratCfg.Structure = "csp"
		stratCfg.Symbols = []string{"SPY"}
		stratCfg.Enabled = true
		stratCfg.ExitEnabled = true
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
			TakeProfitPct: 0.50,
			ExitOrderType: "limit",
		}, []broker.OptionContract{
			{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-06-19", Bid: 0.90, Ask: 1.00},
		}, "2026-06-19", nowMarket, "auto_tp", "take_profit", 0.95)
	})

	t.Run("StopLoss", func(t *testing.T) {
		runCase(t, "SL Strat", store.StrategyRecord{
			TakeProfitPct: 0.50,
			StopLossPct:   1.00,
			ExitOrderType: "limit",
		}, []broker.OptionContract{
			{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-06-19", Bid: 4.10, Ask: 4.30},
		}, "2026-06-19", nowMarket, "auto_sl", "stop_loss", 4.20)
	})

	t.Run("DTEExit", func(t *testing.T) {
		runCase(t, "DTE Strat", store.StrategyRecord{
			ExitDTE:       21,
			ExitOrderType: "market",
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
			Name:                   "0DTE Time Exit",
			Structure:              "csp",
			Symbols:                []string{"SPY"},
			Enabled:                true,
			ExitEnabled:            true,
			ExitMinutesBeforeClose: 15,
			ExitOrderType:          "market",
		})
		if err != nil {
			t.Fatalf("CreateStrategy: %v", err)
		}

		tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
			StrategyID:   &strat.ID,
			StrategyName: strat.Name,
			Symbol:       "SPY",
			Structure:    "csp",
			Expiration:   "2026-05-01",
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
		Name:            "Prod Exit Strat",
		BrokerAccountID: &prodAcc.ID,
		Structure:       "csp",
		Symbols:         []string{"SPY"},
		Enabled:         true,
		ExitEnabled:     true,
		ExitDTE:         30,
		ExitOrderType:   "market",
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	_, err = st.CreateTradeGroup(store.TradeGroupRecord{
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
	if res.ExitsTriggered != 0 {
		t.Fatalf("expected 0 exits in production mode, got %d", res.ExitsTriggered)
	}
	orders, err := st.ListTradeOrders(store.TradeOrderFilter{})
	if err != nil {
		t.Fatalf("ListTradeOrders: %v", err)
	}
	if len(orders) != 0 {
		t.Fatalf("expected 0 orders in production mode, got %d", len(orders))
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
		Name:                   "0DTE Exit Guard",
		BrokerAccountID:        &accID,
		Structure:              "csp",
		Symbols:                []string{"SPY"},
		Enabled:                true,
		ExitEnabled:            true,
		ExitDTE:                1,
		ExitMinutesBeforeClose: 15,
		ExitOrderType:          "market",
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

func TestEvaluateTimeExitTrigger_Matrix(t *testing.T) {
	loc := nyLocation()

	cases := []struct {
		name       string
		exitDTE    int
		exitMin    int
		expiration string
		now        time.Time
		want       string
	}{
		{
			name:       "ExitMinOnly_MultiDTE_DoesNotCloseBeforeExpiryDay",
			exitDTE:    0,
			exitMin:    15,
			expiration: "2026-05-08",
			now:        time.Date(2026, 5, 1, 15, 50, 0, 0, loc), // DTE=7, 15:50 ET
			want:       "",
		},
		{
			name:       "ExitMinOnly_ExpiryDay_BeforeCutoff",
			exitDTE:    0,
			exitMin:    15,
			expiration: "2026-05-01",
			now:        time.Date(2026, 5, 1, 15, 44, 0, 0, loc), // DTE=0, 15:44 ET
			want:       "",
		},
		{
			name:       "ExitMinOnly_ExpiryDay_AtCutoff",
			exitDTE:    0,
			exitMin:    15,
			expiration: "2026-05-01",
			now:        time.Date(2026, 5, 1, 15, 45, 0, 0, loc), // DTE=0, 15:45 ET
			want:       "auto_time",
		},
		{
			name:       "ExitMinOnly_EarlyCloseDay_BlackFriday",
			exitDTE:    0,
			exitMin:    15,
			expiration: "2025-11-28",
			now:        time.Date(2025, 11, 28, 12, 45, 0, 0, loc), // DTE=0, 12:45 ET (13:00 close)
			want:       "auto_time",
		},
		{
			name:       "ExitDTEOnly_ClosesImmediatelyAtOpen",
			exitDTE:    7,
			exitMin:    0,
			expiration: "2026-05-08",
			now:        time.Date(2026, 5, 1, 9, 35, 0, 0, loc), // DTE=7, 09:35 ET
			want:       "auto_dte",
		},
		{
			name:       "BothSet_OnExitDTEDay_WaitsUntilBeforeClose",
			exitDTE:    7,
			exitMin:    15,
			expiration: "2026-05-08",
			now:        time.Date(2026, 5, 1, 15, 0, 0, 0, loc), // DTE=7, 15:00 ET
			want:       "",
		},
		{
			name:       "BothSet_OnExitDTEDay_TriggersAtCutoff",
			exitDTE:    7,
			exitMin:    15,
			expiration: "2026-05-08",
			now:        time.Date(2026, 5, 1, 15, 45, 0, 0, loc), // DTE=7, 15:45 ET
			want:       "auto_time",
		},
		{
			name:       "BothSet_PastExitDTE_FallbackImmediate",
			exitDTE:    7,
			exitMin:    15,
			expiration: "2026-05-08",
			now:        time.Date(2026, 5, 2, 10, 0, 0, 0, loc), // DTE=6 < 7
			want:       "auto_dte",
		},
		{
			name:       "BothDisabled_HoldToExpiration",
			exitDTE:    0,
			exitMin:    0,
			expiration: "2026-05-01",
			now:        time.Date(2026, 5, 1, 15, 59, 0, 0, loc),
			want:       "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			strat := &store.StrategyRecord{
				ExitEnabled:            true,
				ExitDTE:                tc.exitDTE,
				ExitMinutesBeforeClose: tc.exitMin,
			}
			got := evaluateTimeExitTrigger(strat, tc.expiration, tc.now)
			if got != tc.want {
				t.Fatalf("evaluateTimeExitTrigger() = %q, want %q", got, tc.want)
			}
		})
	}
}
