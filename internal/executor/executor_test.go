package executor

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type stubTradingBroker struct {
	placed []broker.OrderRequest
}

func (s *stubTradingBroker) Name() string { return "stub" }
func (s *stubTradingBroker) GetBalances(context.Context, string) (broker.Balance, error) {
	return broker.Balance{OptionBP: 100000, TotalCash: 100000}, nil
}
func (s *stubTradingBroker) GetPositions(context.Context, string) ([]broker.Position, error) {
	return nil, nil
}
func (s *stubTradingBroker) PlaceOrder(_ context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	s.placed = append(s.placed, req)
	return broker.OrderResponse{ID: fmt.Sprintf("ORD-%d", len(s.placed)), Status: "open"}, nil
}
func (s *stubTradingBroker) ModifyOrder(context.Context, string, string, broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{}, nil
}
func (s *stubTradingBroker) GetOrders(context.Context, string) ([]broker.BrokerOrder, error) {
	return nil, nil
}
func (s *stubTradingBroker) GetOrder(context.Context, string, string) (*broker.BrokerOrder, error) {
	return nil, nil
}
func (s *stubTradingBroker) CancelOrder(context.Context, string, string) error {
	return nil
}

func TestExecuteAuto_MaxPositionsPerSymbolAndRankOrder(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("new settings manager: %v", err)
	}

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Test Sandbox",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "VA-TEST",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Multi-Symbol CSP",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY", "QQQ"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	run, err := st.CreateScanRun("manual", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}

	// Persist signals in strategy rank order (SPY #1, SPY #2, QQQ #1)
	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.0, Collateral: 5000, AnnualReturn: 0.15, POP: 0.80, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY270115P00500000", Quantity: 1}},
		},
		{
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.5, Collateral: 5100, AnnualReturn: 0.18, POP: 0.65, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 510, ContractSymbol: "SPY270115P00510000", Quantity: 1}},
		},
		{
			StrategyID: &strat.ID, Symbol: "QQQ", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.8, Collateral: 4000, AnnualReturn: 0.16, POP: 0.78, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 400, ContractSymbol: "QQQ270115P00400000", Quantity: 1}},
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	stub := &stubTradingBroker{}
	exec := New(st, cfgMgr)
	clk := func() time.Time { return time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC) }
	exec.SetClock(clk)
	if sq, ok := st.(*store.SQLiteStore); ok {
		sq.SetClock(clk)
	}
	exec.SetTradingBrokerFactory(func(broker.Credentials) (broker.TradingBroker, string, error) {
		return stub, "sandbox", nil
	})

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: &acc.ID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 {
		t.Fatalf("placed = %d, want 1 (top ranked signal per scan run)", placed)
	}
	if len(stub.placed) != 1 {
		t.Fatalf("stub.placed = %d, want 1", len(stub.placed))
	}
	if stub.placed[0].Legs[0].OptionSymbol != "SPY270115P00500000" {
		t.Fatalf("first placed order = %s, want first ranked SPY signal SPY270115P00500000", stub.placed[0].Legs[0].OptionSymbol)
	}
}

func setupExecutorTestEnv(t *testing.T) (store.Store, *Executor, *stubTradingBroker) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("new settings manager: %v", err)
	}

	stub := &stubTradingBroker{}
	exec := New(st, cfgMgr)
	clk := func() time.Time { return time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC) }
	exec.SetClock(clk)
	if sq, ok := st.(*store.SQLiteStore); ok {
		sq.SetClock(clk)
	}
	exec.SetTradingBrokerFactory(func(broker.Credentials) (broker.TradingBroker, string, error) {
		return stub, "sandbox", nil
	})
	return st, exec, stub
}

func mustCreateSandboxAccount(t *testing.T, st store.Store) *int64 {
	t.Helper()
	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Test Sandbox",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "VA-TEST",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	id := acc.ID
	return &id
}

func TestExecuteAuto_SameDirectionSharedLegAllowed(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Bull Put Spread",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	run, err := st.CreateScanRun("manual", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}

	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.5, Collateral: 500, AnnualReturn: 0.25, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 495, ContractSymbol: "SPY270115P00495000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 490, ContractSymbol: "SPY270115P00490000", Quantity: 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
		Positions: []broker.Position{
			{Symbol: "SPY270115P00490000", Quantity: 1},  // same-direction long wing
			{Symbol: "SPY270115P00500000", Quantity: -1}, // unrelated short leg
		},
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("placed = %d (stub %d), want 1", placed, len(stub.placed))
	}
}

func TestExecuteAuto_OppositeDirectionBlockedAndZeroQtyIgnored(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Bull Put Spread",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	run, err := st.CreateScanRun("manual", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}

	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			// Blocked: wants to BUY SPY270115P00500000 while account is SHORT (-1)
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.0, Collateral: 500, AnnualReturn: 0.30, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 505, ContractSymbol: "SPY270115P00505000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 500, ContractSymbol: "SPY270115P00500000", Quantity: 1},
			},
		},
		{
			// Allowed: SPY270115P00480000 has Quantity: 0 in positions (flat/closed)
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.2, Collateral: 500, AnnualReturn: 0.20, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 485, ContractSymbol: "SPY270115P00485000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 480, ContractSymbol: "SPY270115P00480000", Quantity: 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
		Positions: []broker.Position{
			{Symbol: "SPY270115P00500000", Quantity: -1},
			{Symbol: "SPY270115P00480000", Quantity: 0},
		},
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("placed = %d (stub %d), want 1", placed, len(stub.placed))
	}
	if stub.placed[0].Legs[0].OptionSymbol != "SPY270115P00485000" {
		t.Fatalf("placed order leg0 = %s, want SPY270115P00485000", stub.placed[0].Legs[0].OptionSymbol)
	}
}

func TestExecuteAuto_CrossStrategySameDirectionAndOpenTradeGroupDedupe(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	stratA, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "CSP Strategy A",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy A: %v", err)
	}
	stratB, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "CSP Strategy B",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy B: %v", err)
	}

	// Strategy A has an open claimed TradeGroup for sell:SPY270115P00500000 on accID
	legs := []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY270115P00500000", Quantity: 1}}
	_, err = st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   accID,
		StrategyID:        &stratA.ID,
		StrategyName:      stratA.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2027-01-15",
		Legs:              legs,
		ContractKey:       contractSignature(legs),
		OpenQuantity:      1,
		RemainingQuantity: 1,
		Status:            "open",
		Source:            "claimed",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	run, err := st.CreateScanRun("manual", nil, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}

	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &stratA.ID, Symbol: "SPY", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.0, Collateral: 5000, AnnualReturn: 0.15, SufficientBP: true,
			Legs: legs,
		},
		{
			StrategyID: &stratB.ID, Symbol: "SPY", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.0, Collateral: 5000, AnnualReturn: 0.15, SufficientBP: true,
			Legs: legs,
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{stratA, stratB},
		OptionBP:        50000,
		Positions: []broker.Position{
			{Symbol: "SPY270115P00500000", Quantity: -1},
		},
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("placed = %d (stub %d), want 1 (Strategy A deduped, Strategy B allowed)", placed, len(stub.placed))
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{})
	if len(orders) != 1 || orders[0].StrategyID == nil || *orders[0].StrategyID != stratB.ID {
		t.Fatalf("expected Strategy B order placed (Strategy A deduped), got %+v", orders)
	}
	if stub.placed[0].Tag == "" || stub.placed[0].Legs[0].OptionSymbol != "SPY270115P00500000" {
		t.Fatalf("unexpected placed order: %+v", stub.placed[0])
	}
}

func TestExecuteAuto_IntraRunOppositeDirectionConflictBlocked(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	stratA, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Short Put",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy A: %v", err)
	}
	stratB, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Bull Put Spread",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy B: %v", err)
	}

	run, err := st.CreateScanRun("manual", nil, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}

	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			// Strategy A sells SPY270115P00500000
			StrategyID: &stratA.ID, Symbol: "SPY", Structure: "csp", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 2.0, Collateral: 5000, AnnualReturn: 0.15, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY270115P00500000", Quantity: 1},
			},
		},
		{
			// Strategy B tries to buy SPY270115P00500000 as a long wing in the same run
			StrategyID: &stratB.ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.5, Collateral: 500, AnnualReturn: 0.20, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 505, ContractSymbol: "SPY270115P00505000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 500, ContractSymbol: "SPY270115P00500000", Quantity: 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{stratA, stratB},
		OptionBP:        50000,
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("placed = %d (stub %d), want 1 (Strategy A placed, Strategy B blocked)", placed, len(stub.placed))
	}
	if stub.placed[0].Legs[0].OptionSymbol != "SPY270115P00500000" {
		t.Fatalf("placed order = %+v, want SPY270115P00500000", stub.placed[0])
	}
}

func TestBuildOrderRequest_ConsistentHalfCentRounding(t *testing.T) {
	// 0.565 - 0.12 = 0.44499999999999995 in IEEE 754; must round consistently to 0.45 like 0.505 -> 0.51.
	cases := []struct {
		netCredit float64
		wantPrice float64
	}{
		{0.565 - 0.12, 0.45},
		{0.640 - 0.135, 0.51},
		{0.715 - 0.14, 0.58},
	}
	for _, tc := range cases {
		req := buildOrderRequest(store.SignalRecord{
			Symbol:    "SPY",
			NetCredit: tc.netCredit,
			Legs: []store.SignalLegRecord{
				{Action: "sell", ContractSymbol: "SPY261103P00749000", Quantity: 1},
				{Action: "buy", ContractSymbol: "SPY261103P00744000", Quantity: 1},
			},
		}, 1, "limit", "day", 1)
		if req.Price != tc.wantPrice {
			t.Fatalf("netCredit=%.17f: got price %.4f, want %.2f", tc.netCredit, req.Price, tc.wantPrice)
		}
	}
}

func TestExecuteAuto_MaxPositionsPerSymbol_AllowsReEntryAfterIntradayClose(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY 0DTE Re-entry",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 2,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	today := exec.now().Format("2006-01-02")
	// Prior trade on SPY was filled and ALREADY closed intraday (TradeGroup status="closed").
	oldOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:     &strat.ID,
		StrategyName:   strat.Name,
		Symbol:         "SPY",
		Structure:      "csp",
		Expiration:     today,
		ContractKey:    "sell:SPY260504P00495000",
		Quantity:       1,
		FilledQuantity: 1,
		Status:         "filled",
		OrderIntent:    "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}
	closedAt := time.Now().UTC().Format(time.RFC3339)
	if _, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		OpenOrderID:       &oldOrd.ID,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        today,
		ContractKey:       "sell:SPY260504P00495000",
		OpenQuantity:      1,
		RemainingQuantity: 0,
		Status:            "closed",
		CloseReason:       "take_profit",
		ClosedAt:          &closedAt,
	}); err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	run, err := st.CreateScanRun("manual", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	if err := st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &strat.ID, Symbol: "SPY", Structure: "csp", Expiration: today,
			DTE: 0, NetCredit: 1.0, Collateral: 5000, AnnualReturn: 0.50, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY260504P00500000", Quantity: 1},
			},
		},
	}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("expected intraday-closed TradeGroup not to block re-entry; placed=%d", placed)
	}
}

func TestExecuteAuto_PortfolioRiskAndRiskPctSizing(t *testing.T) {
	st, exec, stub := setupExecutorTestEnv(t)
	accID := mustCreateSandboxAccount(t, st)

	stratA, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "RiskPct BPS A",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "risk_pct", RiskPct: 0.02, MinQty: 1, MaxQty: 10},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy A: %v", err)
	}
	stratB, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "RiskPct BCS B",
		Structure: "bear_call_spread",
		Spec: engine.StrategySpec{
			Symbols:          []string{"SPY"},
			Sizing:           engine.SizingSpec{Mode: "fixed", Quantity: 1},
			Entry:            engine.EntrySpec{OrderType: "limit", ValuationMode: engine.ValuationMid},
			MaxOpenPositions: 5,
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy B: %v", err)
	}

	run, err := st.CreateScanRun("manual", nil, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	err = st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			StrategyID: &stratA.ID, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.0, Collateral: 400, MaxLoss: 400, AnnualReturn: 0.25, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 495, ContractSymbol: "SPY270115P00495000", Quantity: 1},
				{Action: "buy", OptionType: "put", Strike: 490, ContractSymbol: "SPY270115P00490000", Quantity: 1},
			},
		},
		{
			StrategyID: &stratB.ID, Symbol: "SPY", Structure: "bear_call_spread", Expiration: "2027-01-15",
			DTE: 30, NetCredit: 1.0, Collateral: 400, MaxLoss: 400, AnnualReturn: 0.25, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "call", Strike: 515, ContractSymbol: "SPY270115C00515000", Quantity: 1},
				{Action: "buy", OptionType: "call", Strike: 520, ContractSymbol: "SPY270115C00520000", Quantity: 1},
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	// Equity $100k * 2% = $2,000 / $400 max loss -> 5 contracts for stratA.
	// PortfolioRisk.MaxTradesPerDay = 1 -> stratB must be blocked after stratA places!
	placed, warnings := exec.ExecuteAuto(context.Background(), AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: accID,
		AccountID:       "VA-TEST",
		Strategies:      []store.StrategyRecord{stratA, stratB},
		OptionBP:        50000,
		HasAccountBP:    true,
		AccountEquity:   100000,
		PortfolioRisk:   engine.PortfolioRiskSpec{MaxOpenPositions: 5, MaxTradesPerDay: 1},
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if placed != 1 || len(stub.placed) != 1 {
		t.Fatalf("expected PortfolioRisk.MaxTradesPerDay=1 to cap total placed orders to 1, got placed=%d", placed)
	}
	if stub.placed[0].Legs[0].Quantity != 5 {
		t.Fatalf("expected risk_pct sizing = 5 contracts ($100k*2%%/$400), got %d", stub.placed[0].Legs[0].Quantity)
	}
}

func TestExecutor_NilFactoryReturnsErrNotConfigured(t *testing.T) {
	exec := New(nil, nil)
	creds := broker.Credentials{Provider: "alpaca", AccountID: "PK1", Token: "SK1"}

	if _, _, err := exec.ResolveTradingBroker(creds); !errors.Is(err, broker.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured from ResolveTradingBroker without factory, got %v", err)
	}
	if _, err := exec.ResolveMarketData(creds); !errors.Is(err, broker.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured from ResolveMarketData without factory, got %v", err)
	}
}
