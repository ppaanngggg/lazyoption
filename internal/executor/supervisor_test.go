package executor

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

type supervisorMockBroker struct {
	mu                 sync.Mutex
	orders             map[string]broker.BrokerOrder
	modifyCalls        []broker.ModifyOrderRequest
	cancelCalls        []string
	nextBrokerID       int
	replaceIDs         bool
	pendingCancelMode  bool
	pendingCancelPolls int
	quotes             map[string]float64
	chains             map[string][]broker.OptionContract
	positions          []broker.Position
}

func newSupervisorMockBroker(replaceIDs bool) *supervisorMockBroker {
	return &supervisorMockBroker{
		orders:     make(map[string]broker.BrokerOrder),
		replaceIDs: replaceIDs,
		quotes:     make(map[string]float64),
		chains:     make(map[string][]broker.OptionContract),
	}
}

func (m *supervisorMockBroker) Name() string { return "mock" }

func (m *supervisorMockBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	return broker.Balance{TotalEquity: 100000, TotalCash: 100000, OptionBP: 100000}, nil
}

func (m *supervisorMockBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]broker.Position, len(m.positions))
	copy(out, m.positions)
	return out, nil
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
	if m.pendingCancelPolls > 0 {
		m.pendingCancelPolls--
		if m.pendingCancelPolls == 0 {
			for id, o := range m.orders {
				if o.Status == "pending_cancel" {
					o.Status = "canceled"
					m.orders[id] = o
				}
			}
		}
	}
	out := make([]broker.BrokerOrder, 0, len(m.orders))
	for _, o := range m.orders {
		out = append(out, o)
	}
	return out, nil
}

func (m *supervisorMockBroker) GetOrder(_ context.Context, _, orderID string) (*broker.BrokerOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o, ok := m.orders[orderID]; ok {
		cp := o
		return &cp, nil
	}
	return nil, nil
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
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]float64, len(m.quotes))
	for k, v := range m.quotes {
		out[k] = v
	}
	return out, nil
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

func TestSuperviseOpenOrders_DoubleFillGuard(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "AAPL CSP",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"AAPL"}, Entry: engine.EntrySpec{OrderType: "limit", PricingMode: engine.PricingMid, CancelAfterMin: 1}},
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
	if res.Canceled != 0 || len(mock.modifyCalls) != 0 || len(mock.cancelCalls) != 0 {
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
		Name:      "QQQ CSP",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"QQQ"}, Entry: engine.EntrySpec{OrderType: "limit", PricingMode: engine.PricingMid, CancelAfterMin: 15}},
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
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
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
		Spec:      engine.StrategySpec{Symbols: []string{"AAPL"}},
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

func TestSuperviseOpenOrders_TracksPartiallyFilled(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "NVDA CSP",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"NVDA"}},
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
	if len(mock.modifyCalls) != 0 {
		t.Fatalf("expected no modify on partially_filled order, got res=%+v modify=%d", res, len(mock.modifyCalls))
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
		Name:      "SPY Partial TTL",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}, Entry: engine.EntrySpec{OrderType: "limit", PricingMode: engine.PricingMid, CancelAfterMin: 15}},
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
	if res.Canceled != 1 || len(mock.cancelCalls) != 1 || len(mock.modifyCalls) != 0 {
		t.Fatalf("expected TTL cancel, got res=%+v cancel=%v modify=%d", res, mock.cancelCalls, len(mock.modifyCalls))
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
		Name:      "SPY Cancel Race",
		Structure: "csp",
		Spec:      engine.StrategySpec{Symbols: []string{"SPY"}, Entry: engine.EntrySpec{OrderType: "limit", PricingMode: engine.PricingMid, CancelAfterMin: 10}},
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

func TestSuperviseOpenOrders_TTLFallbackToMarket(t *testing.T) {
	st, exec, mock, now := setupSupervisorTest(t, false)

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY TTL Fallback",
		Structure: "bull_put_spread",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Entry: engine.EntrySpec{
				OrderType:        "limit",
				PricingMode:      engine.PricingMid,
				CancelAfterMin:   5,
				FallbackToMarket: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	mock.orders["ord-ttl-fb"] = broker.BrokerOrder{
		ID:           "ord-ttl-fb",
		Price:        1.20,
		ExecQuantity: 1, // partially filled 1 of 3
		Status:       "partially_filled",
	}

	ord, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:     &strat.ID,
		StrategyName:   strat.Name,
		BrokerOrderID:  "ord-ttl-fb",
		Mode:           "sandbox",
		Symbol:         "SPY",
		Structure:      "bull_put_spread",
		Expiration:     "2026-12-18",
		Quantity:       3,
		FilledQuantity: 1,
		OrderType:      "credit",
		Duration:       "day",
		LimitPrice:     1.20,
		Collateral:     1500,
		Status:         "partially_filled",
		OrderIntent:    "open",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY261218P00580000", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY261218P00575000", Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder: %v", err)
	}

	// Set current time to regular US market hours, 6 min after order creation.
	loc, _ := time.LoadLocation("America/New_York")
	createdAt, _ := parseOrderTimestamp(ord.CreatedAt)
	inMarket := time.Date(createdAt.Year(), createdAt.Month(), createdAt.Day(), 14, 0, 0, 0, loc)
	if inMarket.Sub(createdAt) < 6*time.Minute {
		inMarket = createdAt.Add(6 * time.Minute)
		// Ensure it's inside regular US market hours (10:30 ET next weekday if needed).
		if !isUSRegularMarketHours(inMarket) {
			inMarket = time.Date(createdAt.Year(), createdAt.Month(), createdAt.Day()+1, 10, 30, 0, 0, loc)
			for inMarket.Weekday() == time.Saturday || inMarket.Weekday() == time.Sunday {
				inMarket = inMarket.AddDate(0, 0, 1)
			}
		}
	}
	*now = inMarket

	res, err := exec.SuperviseOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("SuperviseOpenOrders: %v", err)
	}
	if res.Canceled != 1 || res.FallbackSubmitted != 1 {
		t.Fatalf("expected Canceled=1 FallbackSubmitted=1, got %+v", res)
	}

	allOrders, err := st.ListTradeOrders(store.TradeOrderFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListTradeOrders: %v", err)
	}
	if len(allOrders) != 2 {
		t.Fatalf("expected 2 orders (original + fallback), got %d", len(allOrders))
	}
	var fb *store.TradeOrderRecord
	for i := range allOrders {
		if allOrders[i].TriggerSource == "ttl_fallback" {
			fb = &allOrders[i]
			break
		}
	}
	if fb == nil {
		t.Fatalf("expected ttl_fallback order, got %+v", allOrders)
	}
	if fb.OrderType != "market" || fb.Quantity != 2 || fb.LimitPrice != 0 {
		t.Fatalf("unexpected fallback order: type=%s qty=%d limit=%.2f", fb.OrderType, fb.Quantity, fb.LimitPrice)
	}
}
