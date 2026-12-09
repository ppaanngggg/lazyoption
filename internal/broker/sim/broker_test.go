package sim

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
)

type mockMarketData struct {
	quotes map[string]float64
	chains map[string][]broker.OptionContract
}

func (m *mockMarketData) Name() string { return "mock" }
func (m *mockMarketData) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	out := make(map[string]float64, len(symbols))
	for _, s := range symbols {
		if p, ok := m.quotes[s]; ok {
			out[s] = p
		}
	}
	return out, nil
}
func (m *mockMarketData) GetExpirations(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}
func (m *mockMarketData) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	return m.chains[symbol+"|"+expiration], nil
}

func TestParseOCC(t *testing.T) {
	c1, err := ParseOCC("SPY   260515P00500000")
	if err != nil {
		t.Fatalf("ParseOCC standard: %v", err)
	}
	if c1.Underlying != "SPY" || c1.Expiration != "2026-05-15" || c1.OptionType != "put" || c1.Strike != 500.0 {
		t.Fatalf("unexpected standard OCC: %+v", c1)
	}

	c2, err := ParseOCC("AAPL260619C00225500")
	if err != nil {
		t.Fatalf("ParseOCC compact: %v", err)
	}
	if c2.Underlying != "AAPL" || c2.Expiration != "2026-06-19" || c2.OptionType != "call" || c2.Strike != 225.5 {
		t.Fatalf("unexpected compact OCC: %+v", c2)
	}
}

func TestSimBroker_CSP_AssignmentAndCC_CalledAway(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260515P00500000"
	callSym := "SPY   260529C00505000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-15": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.90, Ask: 3.10},
			},
			"SPY|2026-05-29": {
				{Symbol: callSym, Underlying: "SPY", OptionType: "call", Strike: 505, ExpirationDate: "2026-05-29", Bid: 2.40, Ask: 2.60},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		SlippagePerShare:      0.01,
		FillModel:             "mid",
	})

	// 1. Place CSP limit order at 2.95 (mid=3.00, minus 0.01 slippage = 2.99 -> fills!).
	resp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.95,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder CSP: %v", err)
	}

	changed, err := b.Step(ctx, t0)
	if err != nil || !changed {
		t.Fatalf("Step CSP fill: changed=%v err=%v", changed, err)
	}

	bal, _ := b.GetBalances(ctx, "sim")
	// Cash: 100000 + 299 - 0.65 = 100298.35; Reserved collateral: 50000 -> OptionBP = 50298.35
	if math.Abs(bal.TotalCash-100298.35) > 0.01 {
		t.Fatalf("expected cash 100298.35, got %.2f", bal.TotalCash)
	}
	if math.Abs(bal.OptionBP-50298.35) > 0.01 {
		t.Fatalf("expected OptionBP 50298.35, got %.2f", bal.OptionBP)
	}

	orders, _ := b.GetOrders(ctx, "sim")
	if len(orders) != 1 || orders[0].ID != resp.ID || orders[0].Status != "filled" {
		t.Fatalf("expected filled order, got %+v", orders)
	}

	// 2. Advance to 2026-05-15 16:00 ET with SPY at 490 -> Put assigned!
	tExp1 := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)
	clock.Set(tExp1)
	md.quotes["SPY"] = 490.0
	changed, err = b.Step(ctx, tExp1)
	if err != nil || !changed {
		t.Fatalf("Step assignment: changed=%v err=%v", changed, err)
	}

	positions, _ := b.GetPositions(ctx, "sim")
	if len(positions) != 1 || positions[0].Symbol != "SPY" || positions[0].Quantity != 100 {
		t.Fatalf("expected 100 SPY shares after assignment, got %+v", positions)
	}

	// 3. Sell Covered Call at 505 strike (mid=2.50 - 0.01 = 2.49).
	tCC := time.Date(2026, 5, 18, 10, 0, 0, 0, loc)
	clock.Set(tCC)
	md.quotes["SPY"] = 495.0
	_, err = b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.40,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: callSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder CC: %v", err)
	}
	if _, err := b.Step(ctx, tCC); err != nil {
		t.Fatalf("Step CC fill: %v", err)
	}

	// Covered call should not reserve extra cash collateral because 100 shares are held.
	balCC, _ := b.GetBalances(ctx, "sim")
	if math.Abs(balCC.OptionBP-balCC.TotalCash) > 0.01 {
		t.Fatalf("expected covered call to require 0 extra cash collateral, cash=%.2f bp=%.2f", balCC.TotalCash, balCC.OptionBP)
	}

	// 4. Advance to 2026-05-29 16:00 ET with SPY at 510 -> Shares called away at 505!
	tExp2 := time.Date(2026, 5, 29, 16, 0, 0, 0, loc)
	clock.Set(tExp2)
	md.quotes["SPY"] = 510.0
	if _, err := b.Step(ctx, tExp2); err != nil {
		t.Fatalf("Step CC settlement: %v", err)
	}

	positions2, _ := b.GetPositions(ctx, "sim")
	if len(positions2) != 0 {
		t.Fatalf("expected 0 positions after CC assignment, got %+v", positions2)
	}

	sum := b.Summary(ctx)
	// Profit = +299 (put) - 0.65 + 500 (505-500*100) + 249 (call) - 0.65 = 1046.70
	expectedPL := 299.0 - 0.65 + 500.0 + 249.0 - 0.65
	if math.Abs(sum.RealizedPL-expectedPL) > 0.02 {
		t.Fatalf("expected realized PL %.2f, got %.2f", expectedPL, sum.RealizedPL)
	}
	if sum.Assignments != 2 || sum.Expirations != 2 {
		t.Fatalf("expected 2 assignments & 2 expirations, got %+v", sum)
	}
}

func TestSimBroker_SpreadCollateralAndDayExpiration(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   260515P00500000"
	longPut := "SPY   260515P00495000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-15": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.00, Ask: 2.20},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-15", Bid: 1.00, Ask: 1.20},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash:           10000,
		CommissionPerContract: 0.65,
		SlippagePerShare:      0.01,
		FillModel:             "natural",
	})

	// Natural credit = sell@2.00 - buy@1.20 = 0.80, minus 2*0.01 slippage = 0.78.
	// Limit price 0.85 should NOT fill immediately.
	_, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.85,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder: %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step: %v", err)
	}
	if !b.HasOpenOrders() {
		t.Fatalf("expected day limit order to remain open")
	}

	// Open order should reserve $500 collateral (5-wide spread).
	bal, _ := b.GetBalances(ctx, "sim")
	if math.Abs(bal.OptionBP-9500.0) > 0.01 {
		t.Fatalf("expected OptionBP 9500.00, got %.2f", bal.OptionBP)
	}

	// At 16:00 ET day order expires.
	tClose := time.Date(2026, 5, 1, 16, 0, 0, 0, loc)
	clock.Set(tClose)
	changed, err := b.Step(ctx, tClose)
	if err != nil || !changed {
		t.Fatalf("expected day order expiration, changed=%v err=%v", changed, err)
	}
	if b.HasOpenOrders() {
		t.Fatalf("expected 0 open orders after close")
	}
	sum := b.Summary(ctx)
	if sum.OrdersExpired != 1 {
		t.Fatalf("expected 1 expired order, got %+v", sum)
	}
}

func TestSimBroker_BuyToCloseAndMultiLegDebitClose(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   260529P00500000"
	longPut := "SPY   260529P00495000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 510.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-29": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-29", Bid: 2.00, Ask: 2.00},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-29", Bid: 1.00, Ask: 1.00},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash:           10000,
		CommissionPerContract: 0,
		SlippagePerShare:      0,
		FillModel:             "mid",
	})

	// 1. Open single-leg short put @ $2.00 credit.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.00,
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1}},
	}); err != nil {
		t.Fatalf("PlaceOrder open single: %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step open single: %v", err)
	}

	// Price drops to $0.80 -> buy_to_close limit $0.85 fills at $0.80.
	md.chains["SPY|2026-05-29"][0].Bid = 0.80
	md.chains["SPY|2026-05-29"][0].Ask = 0.80
	t1 := t0.Add(time.Hour)
	clock.Set(t1)
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     0.85,
		Legs:      []broker.OrderLeg{{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1}},
	}); err != nil {
		t.Fatalf("PlaceOrder close single: %v", err)
	}
	if _, err := b.Step(ctx, t1); err != nil {
		t.Fatalf("Step close single: %v", err)
	}

	pos, _ := b.GetPositions(ctx, "sim")
	if len(pos) != 0 {
		t.Fatalf("expected 0 positions after single close, got %+v", pos)
	}
	sum := b.Summary(ctx)
	if math.Abs(sum.RealizedPL-120.0) > 0.01 {
		t.Fatalf("expected RealizedPL $120.00 after single close, got %.2f", sum.RealizedPL)
	}

	// 2. Open bull put spread @ $1.00 credit (2.00 - 1.00).
	md.chains["SPY|2026-05-29"][0].Bid = 2.00
	md.chains["SPY|2026-05-29"][0].Ask = 2.00
	t2 := t1.Add(time.Hour)
	clock.Set(t2)
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.00,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionSymbol: longPut, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder open spread: %v", err)
	}
	if _, err := b.Step(ctx, t2); err != nil {
		t.Fatalf("Step open spread: %v", err)
	}

	// Spread narrows to $0.40 (0.90 - 0.50) -> debit close limit $0.45 fills at $0.40 (+$60 profit).
	md.chains["SPY|2026-05-29"][0].Bid = 0.90
	md.chains["SPY|2026-05-29"][0].Ask = 0.90
	md.chains["SPY|2026-05-29"][1].Bid = 0.50
	md.chains["SPY|2026-05-29"][1].Ask = 0.50
	t3 := t2.Add(time.Hour)
	clock.Set(t3)
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.45,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder close spread: %v", err)
	}
	if _, err := b.Step(ctx, t3); err != nil {
		t.Fatalf("Step close spread: %v", err)
	}

	pos2, _ := b.GetPositions(ctx, "sim")
	if len(pos2) != 0 {
		t.Fatalf("expected 0 positions after spread close, got %+v", pos2)
	}
	sum2 := b.Summary(ctx)
	if math.Abs(sum2.RealizedPL-180.0) > 0.01 {
		t.Fatalf("expected cumulative RealizedPL $180.00, got %.2f", sum2.RealizedPL)
	}
}
