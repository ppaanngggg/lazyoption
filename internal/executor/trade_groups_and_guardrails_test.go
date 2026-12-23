package executor

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type tgTestBroker struct {
	balance    broker.Balance
	positions  []broker.Position
	orders     []broker.BrokerOrder
	chain      []broker.OptionContract
	placedReqs []broker.OrderRequest
	canceled   []string
	placeErr   error
	nextID     int
}

func (b *tgTestBroker) Name() string { return "tg-test-broker" }

func (b *tgTestBroker) GetQuotes(_ context.Context, _ []string) (map[string]float64, error) {
	return map[string]float64{"SPY": 500}, nil
}
func (b *tgTestBroker) GetExpirations(_ context.Context, _, _, _ string) ([]string, error) {
	return nil, nil
}
func (b *tgTestBroker) GetOptionChain(_ context.Context, _, _ string) ([]broker.OptionContract, error) {
	return b.chain, nil
}
func (b *tgTestBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	return b.balance, nil
}
func (b *tgTestBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return b.positions, nil
}
func (b *tgTestBroker) PlaceOrder(_ context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	if b.placeErr != nil {
		return broker.OrderResponse{}, b.placeErr
	}
	b.placedReqs = append(b.placedReqs, req)
	b.nextID++
	id := "TG-ORD-" + string(rune('0'+b.nextID))
	b.orders = append(b.orders, broker.BrokerOrder{
		ID:     id,
		Status: "open",
		Type:   req.OrderType,
		Price:  req.Price,
		Tag:    req.Tag,
	})
	return broker.OrderResponse{ID: id, Status: "open"}, nil
}
func (b *tgTestBroker) ModifyOrder(_ context.Context, _, orderID string, _ broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return broker.OrderResponse{ID: orderID, Status: "open"}, nil
}
func (b *tgTestBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	return b.orders, nil
}
func (b *tgTestBroker) GetOrder(_ context.Context, _, orderID string) (*broker.BrokerOrder, error) {
	for i := range b.orders {
		if b.orders[i].ID == orderID {
			cp := b.orders[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (b *tgTestBroker) CancelOrder(_ context.Context, _, orderID string) error {
	b.canceled = append(b.canceled, orderID)
	for i := range b.orders {
		if b.orders[i].ID == orderID {
			b.orders[i].Status = "canceled"
		}
	}
	return nil
}

func setupExecutorUnitTest(t *testing.T) (*Executor, store.Store, *settings.Manager) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	return New(st, cfgMgr), st, cfgMgr
}

func TestClassifyReconciliationStatus_AndReconcileAccount(t *testing.T) {
	cases := []struct {
		local  int
		broker int
		want   string
	}{
		{-2, -2, "matched"},
		{1, 1, "matched"},
		{-2, 0, "local_excess"},
		{-3, -1, "local_excess"},
		{3, 1, "local_excess"},
		{0, -2, "broker_excess"},
		{-1, -3, "broker_excess"},
		{1, 4, "broker_excess"},
		{-1, 1, "mismatch"},
		{2, -2, "mismatch"},
	}
	for _, tc := range cases {
		if got := classifyReconciliationStatus(tc.local, tc.broker); got != tc.want {
			t.Fatalf("classifyReconciliationStatus(%d, %d) = %q, want %q", tc.local, tc.broker, got, tc.want)
		}
	}

	exec, st, _ := setupExecutorUnitTest(t)
	exec.SetClock(func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC) })
	ctx := context.Background()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Recon Sandbox", Provider: "tradier", Env: "sandbox", AccountID: "VA-RECON", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	tb := &tgTestBroker{
		positions: []broker.Position{
			{Symbol: "SPY", Quantity: 100},               // Equity: must be ignored by option reconciliation
			{Symbol: "SPY260619P00500000", Quantity: -3}, // Matches 2 local groups (-1 and -2)
			{Symbol: "SPY260619P00490000", Quantity: -1}, // Untracked on local -> broker_excess
			{Symbol: "AAPL260619C00220000", Quantity: 1}, // Local has -1 -> mismatch (opposite sign)
		},
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return tb, "sandbox", nil
	})

	// Seed 3 local open trade groups: two share SPY 500P (-1 + -2 = -3), one has AAPL 220C (-1).
	for _, tg := range []store.TradeGroupRecord{
		{
			BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
			Legs:         []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY   260619P00500000"}},
			OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
		},
		{
			BrokerAccountID: &acc.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19",
			Legs:         []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY260619P00500000"}},
			OpenQuantity: 2, RemainingQuantity: 2, Status: "open",
		},
		{
			BrokerAccountID: &acc.ID, Symbol: "AAPL", Structure: "cc", Expiration: "2026-06-19",
			Legs:         []store.SignalLegRecord{{Action: "sell", OptionType: "call", Strike: 220, ContractSymbol: "AAPL260619C00220000"}},
			OpenQuantity: 1, RemainingQuantity: 1, Status: "open",
		},
	} {
		if _, err := st.CreateTradeGroup(tg); err != nil {
			t.Fatalf("CreateTradeGroup: %v", err)
		}
	}

	rec, err := exec.ReconcileAccount(ctx, acc.ID)
	if err != nil {
		t.Fatalf("ReconcileAccount: %v", err)
	}
	if rec.Synced || rec.MatchedCount != 1 || rec.DriftCount != 2 || len(rec.Items) != 3 {
		t.Fatalf("unexpected reconciliation summary: %+v", rec)
	}

	bySym := map[string]ReconciliationItem{}
	for _, item := range rec.Items {
		bySym[item.ContractSymbol] = item
	}
	if bySym["SPY260619P00500000"].Status != "matched" || len(bySym["SPY260619P00500000"].TradeGroups) != 2 {
		t.Fatalf("expected SPY 500P matched across 2 groups, got %+v", bySym["SPY260619P00500000"])
	}
	if bySym["SPY260619P00490000"].Status != "broker_excess" || bySym["SPY260619P00490000"].Delta != -1 {
		t.Fatalf("expected SPY 490P broker_excess, got %+v", bySym["SPY260619P00490000"])
	}
	if bySym["AAPL260619C00220000"].Status != "mismatch" {
		t.Fatalf("expected AAPL 220C mismatch, got %+v", bySym["AAPL260619C00220000"])
	}
}

func TestTradeGroups_ClaimMarkClose_AndGuardrails(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	exec.SetClock(func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC) })
	ctx := context.Background()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Sandbox TG", Provider: "tradier", Env: "sandbox", AccountID: "VA-TG", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	tb := &tgTestBroker{}
	exec.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		if creds.Env == "production" {
			return tb, "live", nil
		}
		return tb, "sandbox", nil
	})

	// Claim validation errors.
	if _, err := exec.ClaimBrokerPosition(9999, ClaimPositionInput{Quantity: 1, Legs: []store.SignalLegRecord{{ContractSymbol: "SPY260619P00500000"}}}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ClaimBrokerPosition(missing acc) err=%v, want ErrNotFound", err)
	}
	if _, err := exec.ClaimBrokerPosition(acc.ID, ClaimPositionInput{Quantity: 1}); !errors.Is(err, ErrNoLegs) {
		t.Fatalf("ClaimBrokerPosition(no legs) err=%v, want ErrNoLegs", err)
	}
	if _, err := exec.ClaimBrokerPosition(acc.ID, ClaimPositionInput{Quantity: 0, Legs: []store.SignalLegRecord{{ContractSymbol: "SPY260619P00500000"}}}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("ClaimBrokerPosition(qty=0) err=%v, want ErrInvalidTradeGroupOp", err)
	}

	// Valid claim of 2 contracts at $3.00 credit, $100,000 collateral.
	tg, err := exec.ClaimBrokerPosition(acc.ID, ClaimPositionInput{
		Symbol:      "SPY",
		Structure:   "csp",
		Expiration:  "2026-06-19",
		Quantity:    2,
		EntryCredit: 3.00,
		Collateral:  100000,
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-06-19", ContractSymbol: "SPY260619P00500000"},
		},
	})
	if err != nil {
		t.Fatalf("ClaimBrokerPosition: %v", err)
	}

	// MarkTradeGroup validation errors.
	if _, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{Status: "invalid"}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("MarkTradeGroup(bad status) err=%v, want ErrInvalidTradeGroupOp", err)
	}
	if _, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{Status: "closed", Quantity: 5}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("MarkTradeGroup(excess qty) err=%v, want ErrInvalidTradeGroupOp", err)
	}

	// Partial close 1 of 2 at $1.00 -> RealizedPL = (3.00 - 1.00)*100 = +$200, Remaining=1, Collateral=50000, still open.
	partial, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{
		Status:     "closed",
		Quantity:   1,
		ClosePrice: 1.00,
		Notes:      "partial take profit",
	})
	if err != nil {
		t.Fatalf("MarkTradeGroup(partial): %v", err)
	}
	if partial.Status != "open" || partial.RemainingQuantity != 1 || math.Abs(partial.RealizedPL-200) > 0.01 || math.Abs(partial.Collateral-50000) > 0.01 {
		t.Fatalf("unexpected partial mark state: %+v", partial)
	}

	// Close quantity exceeding remaining is rejected; valid close places closing order once broker holds -1 contract.
	if _, err := exec.CloseTradeGroup(ctx, tg.ID, CloseTradeGroupOptions{Quantity: 5, OrderType: "market"}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("CloseTradeGroup(excess qty) err=%v, want ErrInvalidTradeGroupOp", err)
	}
	if _, err := exec.CloseTradeGroup(ctx, tg.ID, CloseTradeGroupOptions{OrderType: "limit", LimitPrice: 0.80}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("CloseTradeGroup(broker drift 0 contracts) err=%v, want ErrInvalidTradeGroupOp", err)
	}
	tb.positions = []broker.Position{{Symbol: "SPY260619P00500000", Quantity: -1}}
	closeOrd, err := exec.CloseTradeGroup(ctx, tg.ID, CloseTradeGroupOptions{
		OrderType:  "limit",
		LimitPrice: 0.80,
		Duration:   "day",
	})
	if err != nil {
		t.Fatalf("CloseTradeGroup: %v", err)
	}
	if closeOrd.OrderIntent != "close" || closeOrd.TradeGroupID == nil || *closeOrd.TradeGroupID != tg.ID {
		t.Fatalf("unexpected close order: %+v", closeOrd)
	}

	// Expire remaining 1 contract -> RealizedPL += (3.00 - 0)*100 = +500 total, status="expired", ClosedAt != nil.
	expired, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{
		Status:     "expired",
		ClosePrice: 9.99, // ignored for expired
	})
	if err != nil {
		t.Fatalf("MarkTradeGroup(expired): %v", err)
	}
	if expired.Status != "expired" || expired.CloseReason != "expired" || expired.RemainingQuantity != 0 || expired.Collateral != 0 || expired.ClosedAt == nil || math.Abs(expired.RealizedPL-500) > 0.01 {
		t.Fatalf("unexpected expired mark state: %+v", expired)
	}
	if _, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{Status: "closed"}); !errors.Is(err, ErrInvalidTradeGroupOp) {
		t.Fatalf("re-marking closed group err=%v, want ErrInvalidTradeGroupOp", err)
	}
}

func TestSuperviseTradeGroup_TakeProfit_StopLoss_AndTimeExit(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	exec.SetClock(func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC) })
	ctx := context.Background()

	loc := nyLocation()
	// 11:00 ET weekday (inside regular market hours)
	now := time.Date(2026, 5, 4, 11, 0, 0, 0, loc)
	exec.SetClock(func() time.Time { return now })
	exec.SetMarketHoursOnly(true)

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Exit Sandbox", Provider: "alpaca", Env: "sandbox", AccountID: "PK-EXIT", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	tb := &tgTestBroker{
		chain: []broker.OptionContract{
			// Entry credit = 2.00; mid = 0.80 -> 60% profit (>= 50% TakeProfitPct)
			{Symbol: "SPY260522P00500000", Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-22", Bid: 0.75, Ask: 0.85},
		},
	}
	exec.SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return tb, "sandbox", nil
	})

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "TP/SL CSP",
		Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits: []engine.ExitRuleSpec{
				{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "limit"},
				{Name: "SL", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 1.00}, OrderType: "limit"},
				{Name: "EOD", Trigger: engine.ExitTrigger{Type: "time_before_close", Value: 15}, OrderType: "limit"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		BrokerAccountID:   &acc.ID,
		BrokerAccountName: acc.Name,
		StrategyID:        &strat.ID,
		StrategyName:      strat.Name,
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        "2026-05-22",
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-22", ContractSymbol: "SPY260522P00500000"}},
		OpenQuantity:      1,
		RemainingQuantity: 1,
		EntryCredit:       2.00,
		Status:            "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	tb.positions = []broker.Position{{Symbol: "SPY260522P00500000", Quantity: -1}}

	// 1. Triggers Take Profit (auto_tp).
	res, stillOpen, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup(TP): %v", err)
	}
	if !stillOpen || res.ExitsTriggered != 1 || len(tb.placedReqs) != 1 {
		t.Fatalf("expected 1 TP exit triggered, got res=%+v stillOpen=%v placed=%d", res, stillOpen, len(tb.placedReqs))
	}
	orders, _ := st.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &acc.ID})
	if len(orders) != 1 || orders[0].TriggerSource != "auto_tp" {
		t.Fatalf("expected auto_tp close order, got %+v", orders)
	}

	// 2. Second call while close order is active must NOT submit a duplicate close order.
	res2, stillOpen2, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || !stillOpen2 || res2.ExitsTriggered != 0 || len(tb.placedReqs) != 1 {
		t.Fatalf("expected duplicate exit suppressed while close order active, got res=%+v placed=%d err=%v", res2, len(tb.placedReqs), err)
	}

	// 3. Closed group returns stillOpen=false immediately.
	if _, err := exec.MarkTradeGroup(tg.ID, MarkTradeGroupInput{Status: "closed", ClosePrice: 0.80}); err != nil {
		t.Fatalf("MarkTradeGroup: %v", err)
	}
	_, stillOpen3, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil || stillOpen3 {
		t.Fatalf("expected closed group to return stillOpen=false, got stillOpen=%v err=%v", stillOpen3, err)
	}
}

func TestExecuteAutoAndCancelOrder_Guardrails(t *testing.T) {
	exec, st, _ := setupExecutorUnitTest(t)
	exec.SetClock(func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC) })
	ctx := context.Background()

	prodAcc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Prod", Provider: "tradier", Env: "production", AccountID: "LIVE-1", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(prod): %v", err)
	}
	sandboxAcc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Sandbox", Provider: "tradier", Env: "sandbox", AccountID: "VA-1", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount(sandbox): %v", err)
	}

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "Guardrail CSP",
		Structure: "csp",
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

	tb := &tgTestBroker{}
	exec.SetBrokerFactory(func(creds broker.Credentials) (broker.Broker, string, error) {
		if creds.Env == "production" {
			return tb, "live", nil
		}
		return tb, "sandbox", nil
	})

	run, err := st.CreateScanRun("scheduled", &strat.ID, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	if err := st.SaveScanSignals(run.ID, []store.SignalRecord{
		{RunID: run.ID, StrategyID: &strat.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", NetCredit: 2.00, SufficientBP: true, Legs: nil},
		{
			RunID: run.ID, StrategyID: &strat.ID, Symbol: "SPY", Structure: "csp", Expiration: "2026-06-19", NetCredit: 2.50, SufficientBP: true,
			Legs: []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-06-19", ContractSymbol: "SPY260619P00500000", Quantity: 1}},
		},
	}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}

	// Production account execution is allowed (legless signal is skipped, valid signal is placed).
	placedProd, warnings := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "live",
		BrokerAccountID: &prodAcc.ID,
		AccountID:       prodAcc.AccountID,
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if placedProd != 1 || len(warnings) != 0 {
		t.Fatalf("ExecuteAuto(prod) = (placed=%d, warnings=%v), want 1/none", placedProd, warnings)
	}
	prodOrders, _ := st.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &prodAcc.ID})
	if len(prodOrders) != 1 || (prodOrders[0].Mode != "production" && prodOrders[0].Mode != "live") {
		t.Fatalf("expected 1 production/live order, got %+v", prodOrders)
	}

	// Broker rejection persists rejected order in store and records warning.
	tb.placeErr = errors.New("insufficient buying power")
	placedRej, rejWarnings := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: &sandboxAcc.ID,
		AccountID:       sandboxAcc.AccountID,
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if placedRej != 0 || len(rejWarnings) == 0 {
		t.Fatalf("ExecuteAuto(broker reject) = (placed=%d, warnings=%v), want 0 and warning", placedRej, rejWarnings)
	}
	persistedOrders, err := st.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &sandboxAcc.ID})
	if err != nil || len(persistedOrders) != 1 || persistedOrders[0].Status != "rejected" {
		t.Fatalf("expected 1 persisted rejected order, got %+v err=%v", persistedOrders, err)
	}

	// Canceling an order with no BrokerOrderID returns ErrNoBrokerOrderID.
	if _, err := exec.CancelOrder(ctx, persistedOrders[0].ID); !errors.Is(err, ErrNoBrokerOrderID) {
		t.Fatalf("CancelOrder(no broker id) err=%v, want ErrNoBrokerOrderID", err)
	}

	// Successful sandbox execution + cancel.
	tb.placeErr = nil
	placedOK, okWarnings := exec.ExecuteAuto(ctx, AutoExecuteInput{
		RunID:           run.ID,
		Mode:            "sandbox",
		BrokerAccountID: &sandboxAcc.ID,
		AccountID:       sandboxAcc.AccountID,
		Strategies:      []store.StrategyRecord{strat},
		OptionBP:        50000,
	})
	if placedOK != 1 || len(okWarnings) != 0 {
		t.Fatalf("ExecuteAuto(sandbox) = (placed=%d, warnings=%v), want 1/none", placedOK, okWarnings)
	}
	allSandbox, _ := st.ListTradeOrders(store.TradeOrderFilter{BrokerAccountID: &sandboxAcc.ID})
	var openOrdID int64
	for _, o := range allSandbox {
		if o.Status == "open" {
			openOrdID = o.ID
			break
		}
	}
	if openOrdID == 0 {
		t.Fatalf("expected an open sandbox order, got %+v", allSandbox)
	}
	canceled, err := exec.CancelOrder(ctx, openOrdID)
	if err != nil {
		t.Fatalf("CancelOrder(open): %v", err)
	}
	if canceled == nil || canceled.Status != "canceled" || len(tb.canceled) != 1 {
		t.Fatalf("expected canceled order, got %+v canceled=%v", canceled, tb.canceled)
	}
}

func TestIsUSRegularMarketHours_Boundaries(t *testing.T) {
	loc := nyLocation()
	cases := []struct {
		name string
		ts   time.Time
		want bool
	}{
		{"pre-market 09:29", time.Date(2026, 5, 4, 9, 29, 59, 0, loc), false},
		{"open 09:30", time.Date(2026, 5, 4, 9, 30, 0, 0, loc), true},
		{"midday 12:00", time.Date(2026, 5, 4, 12, 0, 0, 0, loc), true},
		{"last minute 15:59", time.Date(2026, 5, 4, 15, 59, 59, 0, loc), true},
		{"close 16:00", time.Date(2026, 5, 4, 16, 0, 0, 0, loc), false},
		{"saturday 11:00", time.Date(2026, 5, 2, 11, 0, 0, 0, loc), false},
		{"sunday 11:00", time.Date(2026, 5, 3, 11, 0, 0, 0, loc), false},
	}
	for _, tc := range cases {
		if got := isUSRegularMarketHours(tc.ts); got != tc.want {
			t.Fatalf("%s: isUSRegularMarketHours = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSyncTradeGroupOnFill_DeductsCommission(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	nowTS := "2026-05-04T14:00:00Z"
	legs := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-04", ContractSymbol: "SPY   260504P00500000", Quantity: 1},
		{LegIndex: 1, Action: "buy", OptionType: "put", Strike: 495, Expiration: "2026-05-04", ContractSymbol: "SPY   260504P00495000", Quantity: 1},
	}

	// Open 2-contract vertical spread (4 option contracts total) @ $1.00 credit, $0.65/contract commission -> openComm = $2.60.
	openOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol:      "SPY",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    2,
		LimitPrice:  1.00,
		Collateral:  800,
		OrderIntent: "open",
		Status:      "open",
		CreatedAt:   nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(open): %v", err)
	}
	if err := syncTradeGroupOnFill(st, openOrd, "open", "filled", 2, 1.00, nowTS, nowTS, 0.65); err != nil {
		t.Fatalf("syncTradeGroupOnFill(open): %v", err)
	}

	tg, err := st.GetTradeGroupByOpenOrderID(openOrd.ID)
	if err != nil || tg == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID: tg=%v err=%v", tg, err)
	}
	if math.Abs(tg.RealizedPL-(-2.60)) > 1e-6 {
		t.Fatalf("after open fill: RealizedPL=%.4f, want -2.6000", tg.RealizedPL)
	}

	// Partial close 1 of 2 spreads (2 option contracts) @ $0.40 debit -> gross +$60.00 - closeComm $1.30 = +$58.70; cumulative = +$56.10.
	closeOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		TradeGroupID:  &tg.ID,
		Symbol:        "SPY",
		Structure:     "bull_put_spread",
		Expiration:    "2026-05-04",
		Legs:          legs,
		Quantity:      1,
		LimitPrice:    0.40,
		OrderIntent:   "close",
		TriggerSource: "auto_tp",
		Status:        "open",
		CreatedAt:     nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(close): %v", err)
	}
	if err := syncTradeGroupOnFill(st, closeOrd, "open", "filled", 1, 0.40, nowTS, nowTS, 0.65); err != nil {
		t.Fatalf("syncTradeGroupOnFill(close): %v", err)
	}

	updated, err := st.GetTradeGroup(tg.ID)
	if err != nil || updated == nil {
		t.Fatalf("GetTradeGroup: %v", err)
	}
	wantNet := -2.60 + (1.00-0.40)*100.0 - 1.30 // +56.10
	if math.Abs(updated.RealizedPL-wantNet) > 1e-6 {
		t.Fatalf("after partial close: RealizedPL=%.4f, want %.4f", updated.RealizedPL, wantNet)
	}
}

func TestMarketOrder_ZeroAndNegativeFill_NoLimitFallback(t *testing.T) {
	// 1. buildOrderRequest for market order must leave Price == 0 (never sig.NetCredit).
	req := buildOrderRequest(store.SignalRecord{
		Symbol:    "SPY",
		NetCredit: 0.55,
		Legs: []store.SignalLegRecord{
			{Action: "sell", ContractSymbol: "SPY260504P00500000", Quantity: 1},
			{Action: "buy", ContractSymbol: "SPY260504P00495000", Quantity: 1},
		},
	}, 1, "market", "day", 1)
	if req.Price != 0 {
		t.Fatalf("market order buildOrderRequest Price=%.2f, want 0.00", req.Price)
	}

	// 2. Market order filling at $0.00 must NOT fall back to LimitPrice even if LimitPrice > 0.
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	nowTS := "2026-05-04T14:30:00Z"
	legs := []store.SignalLegRecord{
		{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY260504P00500000", Quantity: 1, Mid: 0.20},
		{Action: "buy", OptionType: "put", Strike: 495, ContractSymbol: "SPY260504P00495000", Quantity: 1, Mid: 0.05},
	}
	zeroOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol:      "SPY",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    1,
		OrderType:   "market",
		LimitPrice:  0.15, // simulate stale/non-zero limit price
		OrderIntent: "open",
		Status:      "open",
		CreatedAt:   nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}
	if err := syncTradeGroupOnFill(st, zeroOrd, "open", "filled", 1, 0.0, nowTS, nowTS, 0); err != nil {
		t.Fatalf("syncTradeGroupOnFill(zero): %v", err)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(zeroOrd.ID)
	if err != nil || tg == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID: tg=%v err=%v", tg, err)
	}
	if tg.EntryCredit != 0.0 {
		t.Fatalf("market $0.00 fill EntryCredit=%.4f, want 0.0000 (must not fall back to LimitPrice)", tg.EntryCredit)
	}

	// 3. Credit spread market order filling at negative net credit (-0.05) must record EntryCredit = -0.05,
	// and closing at -0.20 net credit (paying 0.20 debit) must compute RealizedPL = (-0.05 - 0.20)*100 = -25.00.
	negOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol:      "SPY",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    1,
		OrderType:   "market",
		OrderIntent: "open",
		Status:      "open",
		CreatedAt:   nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(neg): %v", err)
	}
	negFill := -0.05
	if err := syncTradeGroupOnFillSigned(st, negOrd, "open", "filled", 1, 0.05, &negFill, nowTS, nowTS, 0); err != nil {
		t.Fatalf("syncTradeGroupOnFillSigned(neg open): %v", err)
	}
	negTG, err := st.GetTradeGroupByOpenOrderID(negOrd.ID)
	if err != nil || negTG == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID(neg): tg=%v err=%v", negTG, err)
	}
	if math.Abs(negTG.EntryCredit-(-0.05)) > 1e-6 {
		t.Fatalf("neg market fill EntryCredit=%.4f, want -0.0500", negTG.EntryCredit)
	}

	closeNegOrd, err := st.CreateTradeOrder(store.TradeOrderRecord{
		TradeGroupID:  &negTG.ID,
		Symbol:        "SPY",
		Structure:     "bull_put_spread",
		Expiration:    "2026-05-04",
		Legs:          legs,
		Quantity:      1,
		OrderType:     "market",
		OrderIntent:   "close",
		TriggerSource: "auto_sl",
		Status:        "open",
		CreatedAt:     nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder(closeNeg): %v", err)
	}
	closeFill := -0.20 // paid $0.20 debit to close
	if err := syncTradeGroupOnFillSigned(st, closeNegOrd, "open", "filled", 1, 0.20, &closeFill, nowTS, nowTS, 0); err != nil {
		t.Fatalf("syncTradeGroupOnFillSigned(closeNeg): %v", err)
	}
	closedTG, err := st.GetTradeGroup(negTG.ID)
	if err != nil || closedTG == nil {
		t.Fatalf("GetTradeGroup(neg): %v", err)
	}
	if math.Abs(closedTG.RealizedPL-(-25.0)) > 1e-6 {
		t.Fatalf("neg open + debit close RealizedPL=%.4f, want -25.0000", closedTG.RealizedPL)
	}
}

func TestSyncTradeGroupOnFill_UsesFillTimestampForOpenedAt(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	createdTS := "2026-05-04T15:30:00Z"
	firstFillTS := "2026-05-04T15:32:00Z"
	secondFillTS := "2026-05-04T15:35:00Z"
	legs := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", Strike: 500, Expiration: "2026-05-04", ContractSymbol: "SPXW  260504P00500000", Quantity: 1},
		{LegIndex: 1, Action: "buy", OptionType: "put", Strike: 495, Expiration: "2026-05-04", ContractSymbol: "SPXW  260504P00495000", Quantity: 1},
	}
	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		Symbol:      "SPXW",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    2,
		LimitPrice:  1.00,
		Collateral:  1000,
		OrderIntent: "open",
		Status:      "open",
		CreatedAt:   createdTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}
	// Resting limit order fills partially two minutes later: opened_at must reflect the fill, not order creation.
	if err := syncTradeGroupOnFillSigned(st, ord, "open", "partially_filled", 1, 1.00, nil, firstFillTS, firstFillTS, 0.65); err != nil {
		t.Fatalf("syncTradeGroupOnFillSigned(partial): %v", err)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil {
		t.Fatalf("GetTradeGroupByOpenOrderID: tg=%v err=%v", tg, err)
	}
	if tg.OpenedAt != firstFillTS {
		t.Fatalf("OpenedAt=%q, want first fill timestamp %q (not CreatedAt %q)", tg.OpenedAt, firstFillTS, createdTS)
	}
	// Remaining fill later must preserve the earliest open timestamp.
	if err := syncTradeGroupOnFillSigned(st, ord, "partially_filled", "filled", 2, 1.00, nil, secondFillTS, secondFillTS, 0.65); err != nil {
		t.Fatalf("syncTradeGroupOnFillSigned(final): %v", err)
	}
	tg2, err := st.GetTradeGroup(tg.ID)
	if err != nil || tg2 == nil {
		t.Fatalf("GetTradeGroup: tg=%v err=%v", tg2, err)
	}
	if tg2.OpenedAt != firstFillTS {
		t.Fatalf("OpenedAt after final fill=%q, want first fill timestamp %q", tg2.OpenedAt, firstFillTS)
	}
}

func TestApplyOpenOrderFillRisk_RecomputesFromActualFillCredit(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	nowTS := "2026-05-04T15:30:00Z"
	legs := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", Strike: 5980, Expiration: "2026-05-04", ContractSymbol: "SPXW  260504P05980000", Quantity: 1},
		{LegIndex: 1, Action: "buy", OptionType: "put", Strike: 5975, Expiration: "2026-05-04", ContractSymbol: "SPXW  260504P05975000", Quantity: 1},
	}
	run, err := st.CreateScanRun("replay", nil, "replay")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	if err := st.SaveScanSignals(run.ID, []store.SignalRecord{{
		RunID:           run.ID,
		Symbol:          "SPXW",
		Structure:       "bull_put_spread",
		UnderlyingPrice: 6000,
		Expiration:      "2026-05-04",
		ValuationMode:   "mid",
		NetCredit:       0.43,
		MaxProfit:       42.5,
		MaxLoss:         457.5,
		Collateral:      457.5,
		Legs:            legs,
		CreatedAt:       nowTS,
	}}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}
	sigs, err := st.ListSignals(store.SignalFilter{RunID: &run.ID})
	if err != nil || len(sigs) != 1 {
		t.Fatalf("ListSignals = (%d, %v)", len(sigs), err)
	}
	sigID := sigs[0].ID
	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		SignalID:    &sigID,
		Symbol:      "SPXW",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    1,
		OrderType:   "credit",
		LimitPrice:  0.45,
		Collateral:  457.5,
		MaxProfit:   42.5,
		MaxLoss:     457.5,
		OrderIntent: "open",
		Status:      "open",
		CreatedAt:   nowTS,
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}
	risk := applyOpenOrderFillRisk(st, &ord, 0.45, nil)
	if risk == nil || math.Abs(risk.Collateral-455) > 1e-6 || math.Abs(risk.MaxProfit-45) > 1e-6 || math.Abs(risk.MaxLoss-455) > 1e-6 {
		t.Fatalf("applyOpenOrderFillRisk = %+v, want collateral 455 max_profit 45 max_loss 455", risk)
	}
	if err := st.UpdateTradeOrderStatus(ord.ID, "filled", 1, 0.45, "", nowTS, risk); err != nil {
		t.Fatalf("UpdateTradeOrderStatus: %v", err)
	}
	gotOrd, err := st.GetTradeOrder(ord.ID)
	if err != nil || gotOrd == nil || math.Abs(gotOrd.Collateral-455) > 1e-6 || math.Abs(gotOrd.MaxProfit-45) > 1e-6 || math.Abs(gotOrd.MaxLoss-455) > 1e-6 {
		t.Fatalf("persisted order risk = %+v (err=%v)", gotOrd, err)
	}
	if err := syncTradeGroupOnFill(st, ord, "open", "filled", 1, 0.45, nowTS, nowTS, 0.65); err != nil {
		t.Fatalf("syncTradeGroupOnFill: %v", err)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil || math.Abs(tg.Collateral-455) > 1e-6 || math.Abs(tg.EntryCredit-0.45) > 1e-6 {
		t.Fatalf("trade group = %+v (err=%v), want collateral 455 entry_credit 0.45", tg, err)
	}

	// Market order with no confirmed fill price yet (avgFill=0, netFillCredit=nil) must NOT
	// overwrite order risk using synthetic entryCredit=0 (which would set max_profit=0, max_loss=500).
	mktOrd := store.TradeOrderRecord{
		SignalID:    &sigID,
		Symbol:      "SPXW",
		Structure:   "bull_put_spread",
		Expiration:  "2026-05-04",
		Legs:        legs,
		Quantity:    1,
		OrderType:   "market",
		Collateral:  457.5,
		MaxProfit:   42.5,
		MaxLoss:     457.5,
		OrderIntent: "open",
		Status:      "filled",
	}
	if risk := applyOpenOrderFillRisk(st, &mktOrd, 0, nil); risk != nil {
		t.Fatalf("expected nil risk when market fill price is missing, got %+v", risk)
	}
	if math.Abs(mktOrd.Collateral-457.5) > 1e-6 || math.Abs(mktOrd.MaxProfit-42.5) > 1e-6 || math.Abs(mktOrd.MaxLoss-457.5) > 1e-6 {
		t.Fatalf("market order risk was mutated without fill price: %+v", mktOrd)
	}
}

func TestBrokerOrderFillTimestampPrecedence(t *testing.T) {
	fallback := "2026-05-04T15:40:00Z"
	bo := broker.BrokerOrder{
		FilledAt:        "2026-05-04T15:32:00Z",
		TransactionDate: "2026-05-04T15:35:00Z",
	}
	if got := brokerOrderFillTimestamp(bo, fallback); got != "2026-05-04T15:32:00Z" {
		t.Fatalf("FilledAt preference = %q", got)
	}
	bo.FilledAt = ""
	if got := brokerOrderFillTimestamp(bo, fallback); got != "2026-05-04T15:35:00Z" {
		t.Fatalf("TransactionDate fallback = %q", got)
	}
	bo.TransactionDate = ""
	if got := brokerOrderFillTimestamp(bo, fallback); got != fallback {
		t.Fatalf("sync-time fallback = %q", got)
	}
}
