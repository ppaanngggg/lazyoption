package executor

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type supervisorMockBroker struct {
	mu                sync.Mutex
	orders            map[string]broker.BrokerOrder
	modifyCalls       []broker.ModifyOrderRequest
	cancelCalls       []string
	nextBrokerID      int
	replaceIDs        bool
	pendingCancelMode bool
	chains            map[string][]broker.OptionContract
}

func newSupervisorMockBroker(replaceIDs bool) *supervisorMockBroker {
	return &supervisorMockBroker{
		orders:     make(map[string]broker.BrokerOrder),
		replaceIDs: replaceIDs,
		chains:     make(map[string][]broker.OptionContract),
	}
}

func (m *supervisorMockBroker) Name() string { return "mock" }

func (m *supervisorMockBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	return broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000}, nil
}

func (m *supervisorMockBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return nil, nil
}

func (m *supervisorMockBroker) PlaceOrder(_ context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextBrokerID++
	id := fmt.Sprintf("ord-%d", m.nextBrokerID)
	m.orders[id] = broker.BrokerOrder{
		ID:       id,
		Class:    req.Class,
		Symbol:   req.Symbol,
		Type:     req.OrderType,
		Duration: req.Duration,
		Price:    req.Price,
		Status:   "open",
	}
	return broker.OrderResponse{ID: id, Status: "open"}, nil
}

func (m *supervisorMockBroker) ModifyOrder(_ context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modifyCalls = append(m.modifyCalls, req)
	ord, ok := m.orders[orderID]
	if !ok {
		return broker.OrderResponse{}, fmt.Errorf("order %s not found", orderID)
	}
	if ord.Status != "open" {
		return broker.OrderResponse{}, fmt.Errorf("order %s is %s", orderID, ord.Status)
	}
	if m.replaceIDs {
		ord.Status = "canceled"
		m.orders[orderID] = ord
		m.nextBrokerID++
		newID := fmt.Sprintf("ord-%d", m.nextBrokerID)
		m.orders[newID] = broker.BrokerOrder{
			ID:       newID,
			Class:    ord.Class,
			Symbol:   ord.Symbol,
			Type:     req.OrderType,
			Duration: req.Duration,
			Price:    req.Price,
			Status:   "open",
		}
		return broker.OrderResponse{ID: newID, Status: "open"}, nil
	}
	ord.Price = req.Price
	m.orders[orderID] = ord
	return broker.OrderResponse{ID: orderID, Status: "open"}, nil
}

func (m *supervisorMockBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]broker.BrokerOrder, 0, len(m.orders))
	for _, o := range m.orders {
		out = append(out, o)
	}
	return out, nil
}

func (m *supervisorMockBroker) CancelOrder(_ context.Context, _ string, orderID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelCalls = append(m.cancelCalls, orderID)
	if ord, ok := m.orders[orderID]; ok {
		if m.pendingCancelMode {
			ord.Status = "pending_cancel"
		} else {
			ord.Status = "canceled"
		}
		m.orders[orderID] = ord
	}
	return nil
}

func (m *supervisorMockBroker) GetQuotes(_ context.Context, _ []string) (map[string]float64, error) {
	return map[string]float64{}, nil
}

func (m *supervisorMockBroker) GetExpirations(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}

func (m *supervisorMockBroker) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chains[symbol+"|"+expiration], nil
}

func setupSupervisorTest(t *testing.T, replaceIDs bool) (store.Store, *Executor, *supervisorMockBroker, *time.Time) {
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

	_, err = st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Paper",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PA-1",
		Token:     "TOK-1",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	exec := New(st, cfgMgr)
	exec.SetClock(func() time.Time { return now })
	exec.SetMarketHoursOnly(false)

	mock := newSupervisorMockBroker(replaceIDs)
	exec.SetTradingBrokerFactory(func(_ broker.Credentials) (broker.TradingBroker, string, error) {
		return mock, "sandbox", nil
	})
	exec.SetMarketDataFactory(func(_ broker.Credentials) (broker.MarketDataProvider, error) {
		return mock, nil
	})
	return st, exec, mock, &now
}

func TestSuperviseOpenOrders_PriceWalkAndFloor(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, true)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:                 "SPY Spread",
		Structure:            "bull_put_spread",
		Symbols:              []string{"SPY"},
		Enabled:              true,
		AutoExecute:          true,
		OrderType:            "limit",
		RepriceEnabled:       true,
		RepriceIntervalSec:   30,
		RepriceStep:          0.03,
		RepriceMaxAttempts:   3,
		RepriceMaxConcession: 0.05,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	_, _ = mock.PlaceOrder(context.Background(), "PA-1", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.50,
	})

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-1",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "bull_put_spread",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "credit",
		Duration:      "day",
		LimitPrice:    1.50,
		Status:        "open",
		OrderIntent:   "open",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY261218P00575000", Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	// Set CreatedAt in the past? SQLite used real time.Now() for CreatedAt, so advance our mock clock!
	parsedCreated, ok := parseOrderTimestamp(ord.CreatedAt)
	if !ok {
		t.Fatalf("failed to parse CreatedAt %q", ord.CreatedAt)
	}
	*now = parsedCreated.Add(10 * time.Second)

	// Too early (<30s)
	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil || res.Repriced != 0 {
		t.Fatalf("expected 0 reprices before interval, got %+v err=%v", res, err)
	}

	// Tick 1: +35s -> 1.50 - 0.03 = 1.47, new broker ID ord-2
	*now = parsedCreated.Add(35 * time.Second)
	res, err = exec.SuperviseOpenOrders(context.Background())
	if err != nil || res.Repriced != 1 {
		t.Fatalf("tick 1 expected Repriced=1, got %+v err=%v", res, err)
	}
	got, _ := st.GetTradeOrder(ord.ID)
	if got.LimitPrice != 1.47 || got.InitialLimitPrice != 1.50 || got.RepriceCount != 1 || got.BrokerOrderID != "ord-2" {
		t.Fatalf("after tick 1 order = %+v", got)
	}

	// Tick 2: +70s -> 1.47 - 0.03 = 1.44, clamped to floor 1.45 (1.50 - 0.05)
	*now = parsedCreated.Add(70 * time.Second)
	res, err = exec.SuperviseOpenOrders(context.Background())
	if err != nil || res.Repriced != 1 {
		t.Fatalf("tick 2 expected Repriced=1, got %+v err=%v", res, err)
	}
	got, _ = st.GetTradeOrder(ord.ID)
	if got.LimitPrice != 1.45 || got.RepriceCount != 2 || got.BrokerOrderID != "ord-3" {
		t.Fatalf("after tick 2 order = %+v", got)
	}

	// Tick 3: +105s -> already at floor 1.45, should not reprice further
	*now = parsedCreated.Add(105 * time.Second)
	res, err = exec.SuperviseOpenOrders(context.Background())
	if err != nil || res.Repriced != 0 {
		t.Fatalf("tick 3 expected Repriced=0 at floor, got %+v err=%v", res, err)
	}
	if len(mock.modifyCalls) != 2 {
		t.Fatalf("expected 2 modify calls total, got %d", len(mock.modifyCalls))
	}
}

func TestSuperviseOpenOrders_DoubleFillGuard(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:               "AAPL CSP",
		Structure:          "csp",
		Symbols:            []string{"AAPL"},
		Enabled:            true,
		RepriceEnabled:     true,
		RepriceIntervalSec: 10,
		RepriceStep:        0.05,
		CancelAfterMin:     1,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	_, _ = mock.PlaceOrder(context.Background(), "PA-1", broker.OrderRequest{
		Symbol:    "AAPL",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.00,
	})
	// Simulate broker filled the order before supervisor tick runs.
	mock.orders["ord-1"] = broker.BrokerOrder{
		ID:           "ord-1",
		Status:       "filled",
		AvgFillPrice: 2.00,
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-1",
		Mode:          "sandbox",
		Symbol:        "AAPL",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.00,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "AAPL261218P00200000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(5 * time.Minute)

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Repriced != 0 || res.Canceled != 0 || len(mock.modifyCalls) != 0 || len(mock.cancelCalls) != 0 {
		t.Fatalf("double-fill guard failed: res=%+v modify=%d cancel=%d", res, len(mock.modifyCalls), len(mock.cancelCalls))
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "filled" {
		t.Fatalf("expected order synced to filled, got %s", got.Status)
	}
}

func TestSuperviseOpenOrders_TTLCancel(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:           "QQQ CSP",
		Structure:      "csp",
		Symbols:        []string{"QQQ"},
		Enabled:        true,
		CancelAfterMin: 15,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	_, _ = mock.PlaceOrder(context.Background(), "PA-1", broker.OrderRequest{
		Symbol:    "QQQ",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     1.80,
	})

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-1",
		Mode:          "sandbox",
		Symbol:        "QQQ",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    1.80,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "QQQ261218P00500000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(16 * time.Minute)

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil || res.Canceled != 1 {
		t.Fatalf("expected Canceled=1, got %+v err=%v", res, err)
	}
	if len(mock.cancelCalls) != 1 || mock.cancelCalls[0] != "ord-1" {
		t.Fatalf("unexpected cancelCalls: %v", mock.cancelCalls)
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "canceled" {
		t.Fatalf("expected order status canceled, got %s", got.Status)
	}
}

func TestSuperviseOpenOrders_ReclaimSubmittingByTag(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY CSP",
		Structure: "csp",
		Symbols:   []string{"SPY"},
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Simulate an order that reached the broker and filled, but crashed before DB was updated with BrokerOrderID.
	mock.orders["ord-orphan-1"] = broker.BrokerOrder{
		ID:           "ord-orphan-1",
		Symbol:       "SPY",
		Tag:          "lo-crash-tag-1",
		Price:        2.50,
		AvgFillPrice: 2.55,
		Status:       "filled",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "",
		ClientTag:     "lo-crash-tag-1",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.50,
		Status:        "submitting",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(15 * time.Second)

	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.BrokerOrderID != "ord-orphan-1" || got.Status != "filled" || got.AvgFillPrice != 2.55 {
		t.Fatalf("expected reclaimed filled order, got %+v", got)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil {
		t.Fatalf("expected TradeGroup created on reclaimed fill, got %+v err=%v", tg, err)
	}
}

func TestSuperviseOpenOrders_StaleSubmittingMarkedRejected(t *testing.T) {
	st, exec, _, now := setupSupervisorTest(t, false)

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerOrderID: "",
		ClientTag:     "lo-lost-tag-1",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.50,
		Status:        "submitting",
		OrderIntent:   "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(3 * time.Minute)

	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "rejected" {
		t.Fatalf("expected stale submitting order rejected, got %+v", got)
	}
}

func TestSuperviseOpenOrders_FollowsReplacedByChain(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "AAPL CSP",
		Structure: "csp",
		Symbols:   []string{"AAPL"},
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// Simulate Alpaca replace chain: ord-1 -> ord-2 (filled)
	mock.orders["ord-1"] = broker.BrokerOrder{
		ID:         "ord-1",
		Status:     "canceled",
		ReplacedBy: "ord-2",
	}
	mock.orders["ord-2"] = broker.BrokerOrder{
		ID:           "ord-2",
		Price:        1.92,
		AvgFillPrice: 1.92,
		Status:       "filled",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-1",
		Mode:          "sandbox",
		Symbol:        "AAPL",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.00,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "AAPL261218P00200000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(10 * time.Second)

	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.BrokerOrderID != "ord-2" || got.Status != "filled" || got.LimitPrice != 1.92 || got.AvgFillPrice != 1.92 {
		t.Fatalf("expected order to follow ReplacedBy chain to ord-2 filled, got %+v", got)
	}
}

func TestSuperviseOpenOrders_TracksPartiallyFilledWithoutRepricing(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:               "NVDA CSP",
		Structure:          "csp",
		Symbols:            []string{"NVDA"},
		Enabled:            true,
		RepriceEnabled:     true,
		RepriceIntervalSec: 10,
		RepriceStep:        0.05,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-pf"] = broker.BrokerOrder{
		ID:     "ord-pf",
		Price:  3.00,
		Status: "partially_filled",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-pf",
		Mode:          "sandbox",
		Symbol:        "NVDA",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      2,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    3.00,
		Status:        "partially_filled",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "NVDA261218P00130000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(30 * time.Second)

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Repriced != 0 || len(mock.modifyCalls) != 0 {
		t.Fatalf("expected no reprice on partially_filled order, got res=%+v modify=%d", res, len(mock.modifyCalls))
	}

	// Now broker completes the fill.
	mock.orders["ord-pf"] = broker.BrokerOrder{
		ID:           "ord-pf",
		Price:        3.00,
		AvgFillPrice: 3.00,
		Status:       "filled",
	}
	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders second pass: %v", err)
	}
	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "filled" {
		t.Fatalf("expected partially_filled order synced to filled, got %+v", got)
	}
}

func TestSuperviseOpenOrders_PartiallyFilledTTLCancelCreatesTradeGroup(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:               "SPY Partial TTL",
		Structure:          "csp",
		Symbols:            []string{"SPY"},
		Enabled:            true,
		RepriceEnabled:     true,
		RepriceIntervalSec: 10,
		RepriceStep:        0.05,
		CancelAfterMin:     15,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-pf-ttl"] = broker.BrokerOrder{
		ID:           "ord-pf-ttl",
		Price:        2.10,
		AvgFillPrice: 2.10,
		ExecQuantity: 2,
		Status:       "partially_filled",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-pf-ttl",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      5,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.10,
		Collateral:    50000,
		Status:        "partially_filled",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(16 * time.Minute)

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Canceled != 1 || res.Repriced != 0 || len(mock.cancelCalls) != 1 || len(mock.modifyCalls) != 0 {
		t.Fatalf("expected TTL cancel without reprice, got res=%+v cancel=%v modify=%d", res, mock.cancelCalls, len(mock.modifyCalls))
	}

	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "canceled" || got.FilledQuantity != 2 {
		t.Fatalf("expected canceled order with FilledQuantity=2, got %+v", got)
	}

	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil {
		t.Fatalf("expected TradeGroup created for partial fill, got %+v err=%v", tg, err)
	}
	if tg.OpenQuantity != 2 || tg.RemainingQuantity != 2 || tg.Collateral != 20000 || tg.EntryCredit != 2.10 {
		t.Fatalf("unexpected TradeGroup fields: %+v", tg)
	}
}

func TestSuperviseOpenOrders_PendingCancelReconcilesLateFill(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)
	mock.pendingCancelMode = true

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:           "SPY Cancel Race",
		Structure:      "csp",
		Symbols:        []string{"SPY"},
		Enabled:        true,
		CancelAfterMin: 10,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-race"] = broker.BrokerOrder{
		ID:     "ord-race",
		Price:  2.20,
		Status: "open",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-race",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.20,
		Collateral:    50000,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(11 * time.Minute)

	// Tick 1: TTL expires, broker responds pending_cancel (still not finalized).
	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders tick 1: %v", err)
	}
	got, _ := st.GetTradeOrder(ord.ID)
	if got.Status != "pending_cancel" {
		t.Fatalf("expected pending_cancel after tick 1, got %s", got.Status)
	}

	// Tick 2: Last-millisecond fill happened before cancel reached exchange!
	mock.orders["ord-race"] = broker.BrokerOrder{
		ID:           "ord-race",
		Price:        2.20,
		AvgFillPrice: 2.25,
		ExecQuantity: 1,
		Status:       "filled",
	}
	if _, err := exec.SuperviseOpenOrders(context.Background()); err != nil {
		t.Fatalf("SuperviseOpenOrders tick 2: %v", err)
	}
	got, _ = st.GetTradeOrder(ord.ID)
	if got.Status != "filled" || got.AvgFillPrice != 2.25 || got.FilledQuantity != 1 {
		t.Fatalf("expected late fill reconciled, got %+v", got)
	}
	tg, err := st.GetTradeGroupByOpenOrderID(ord.ID)
	if err != nil || tg == nil || tg.OpenQuantity != 1 {
		t.Fatalf("expected TradeGroup created on late fill, got %+v err=%v", tg, err)
	}
}

func TestSuperviseOpenOrders_SkipsRepriceOutsideMarketHours(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)
	exec.SetMarketHoursOnly(true)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:               "SPY Hours",
		Structure:          "csp",
		Symbols:            []string{"SPY"},
		Enabled:            true,
		RepriceEnabled:     true,
		RepriceIntervalSec: 10,
		RepriceStep:        0.05,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-hrs"] = broker.BrokerOrder{
		ID:     "ord-hrs",
		Price:  2.00,
		Status: "open",
	}
	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-hrs",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.00,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	// Saturday 12:00 ET (17:00 UTC) — outside US regular market hours
	loc, _ := time.LoadLocation("America/New_York")
	*now = time.Date(2026, 12, 12, 12, 0, 0, 0, loc)
	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	if now.Sub(parsedCreated) < 30*time.Second {
		*now = time.Date(2030, 12, 14, 12, 0, 0, 0, loc) // Saturday in 2030
	}

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Repriced != 0 || len(mock.modifyCalls) != 0 {
		t.Fatalf("expected 0 reprices outside market hours, got res=%+v modify=%d", res, len(mock.modifyCalls))
	}
}

func TestSuperviseOpenOrders_FreshQuoteGuardPreventsWalkingBelowFairValue(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:                 "SPY Quote Guard",
		Structure:            "csp",
		Symbols:              []string{"SPY"},
		Enabled:              true,
		RepriceEnabled:       true,
		RepriceIntervalSec:   10,
		RepriceStep:          0.05,
		RepriceMaxConcession: 0.20,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-qg"] = broker.BrokerOrder{
		ID:     "ord-qg",
		Price:  2.00,
		Status: "open",
	}
	// Live quote shows Mid = 2.10 (Bid 2.00, Ask 2.20), above our 2.00 limit price.
	mock.chains["SPY|2026-12-18"] = []broker.OptionContract{
		{Symbol: "SPY261218P00580000", Bid: 2.00, Ask: 2.20},
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &strat.ID,
		StrategyName:  strat.Name,
		BrokerOrderID: "ord-qg",
		Mode:          "sandbox",
		Symbol:        "SPY",
		Structure:     "csp",
		Expiration:    "2026-12-18",
		Quantity:      1,
		OrderType:     "limit",
		Duration:      "day",
		LimitPrice:    2.00,
		Status:        "open",
		OrderIntent:   "open",
		Legs:          []store.SignalLegRecord{{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	parsedCreated, _ := parseOrderTimestamp(ord.CreatedAt)
	*now = parsedCreated.Add(30 * time.Second)

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Repriced != 0 || len(mock.modifyCalls) != 0 {
		t.Fatalf("expected quote guard to block walking below live Mid, got res=%+v modify=%d", res, len(mock.modifyCalls))
	}
}
