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
func (m *mockMarketData) GetExpirations(_ context.Context, _, _, _ string) ([]string, error) {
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
	})

	// 1. Place CSP limit order at 2.95 (bid=2.90, ask=3.10, mid=3.00 -> inside spread, fills at exact limit 2.95).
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
	// Cash: 100000 + 295 - 0.65 = 100294.35; Reserved collateral: 50000 -> OptionBP = 50294.35
	if math.Abs(bal.TotalCash-100294.35) > 0.01 {
		t.Fatalf("expected cash 100294.35, got %.2f", bal.TotalCash)
	}
	if math.Abs(bal.OptionBP-50294.35) > 0.01 {
		t.Fatalf("expected OptionBP 50294.35, got %.2f", bal.OptionBP)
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
	// Profit = +295 (put) - 0.65 + 500 (505-500*100) + 240 (call) - 0.65 = 1033.70
	expectedPL := 295.0 - 0.65 + 500.0 + 240.0 - 0.65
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
	})

	// Mid credit = sell@2.10 - buy@1.10 = 1.00.
	// Limit price 1.15 should NOT fill immediately.
	_, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.15,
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
		InitialCash:           100000,
		CommissionPerContract: 0,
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

func TestSimBroker_CancelAndModifyOrder(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260515P00500000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-15": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 2.00, Ask: 2.20},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000})
	if b.Name() != "sim" {
		t.Fatalf("expected Name() == 'sim', got %q", b.Name())
	}

	// Empty legs rejected.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{Symbol: "SPY"}); err == nil {
		t.Fatalf("expected error for order with no legs")
	}

	// 1. Limit order above mid (2.50 > 2.10) stays open -> ModifyOrder lowers to 2.05 -> fills on Step.
	resp1, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.50,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder 1: %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step 1: %v", err)
	}
	if !b.HasOpenOrders() {
		t.Fatalf("expected order 1 to remain open")
	}

	modResp, err := b.ModifyOrder(ctx, "sim", resp1.ID, broker.ModifyOrderRequest{
		OrderType: "LIMIT",
		Duration:  "GTC",
		Price:     2.05,
	})
	if err != nil || modResp.Status != "open" {
		t.Fatalf("ModifyOrder 1: resp=%+v err=%v", modResp, err)
	}

	t1 := t0.Add(5 * time.Minute)
	clock.Set(t1)
	changed, err := b.Step(ctx, t1)
	if err != nil || !changed {
		t.Fatalf("Step after modify: changed=%v err=%v", changed, err)
	}
	if b.HasOpenOrders() {
		t.Fatalf("expected order 1 filled after repricing")
	}

	// Modifying or canceling a filled order must fail.
	if _, err := b.ModifyOrder(ctx, "sim", resp1.ID, broker.ModifyOrderRequest{Price: 1.90}); err == nil {
		t.Fatalf("expected ModifyOrder on filled order to fail")
	}
	if err := b.CancelOrder(ctx, "sim", resp1.ID); err == nil {
		t.Fatalf("expected CancelOrder on filled order to fail")
	}

	// 2. Place a second open order and cancel it.
	resp2, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     3.00,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder 2: %v", err)
	}
	if err := b.CancelOrder(ctx, "sim", resp2.ID); err != nil {
		t.Fatalf("CancelOrder 2: %v", err)
	}
	if b.HasOpenOrders() {
		t.Fatalf("expected no open orders after cancel")
	}
	if err := b.CancelOrder(ctx, "sim", "sim-999"); err == nil {
		t.Fatalf("expected CancelOrder on unknown ID to fail")
	}
	if _, err := b.ModifyOrder(ctx, "sim", "sim-999", broker.ModifyOrderRequest{Price: 1.0}); err == nil {
		t.Fatalf("expected ModifyOrder on unknown ID to fail")
	}

	sum := b.Summary(ctx)
	if sum.OrdersPlaced != 2 || sum.OrdersFilled != 1 || sum.OrdersCanceled != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestSimBroker_InitialPositions_EquityCurve_And_Ledger(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260515P00500000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-15": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Last: 1.50},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash: 50000,
		InitialPositions: []broker.Position{
			{Symbol: "SPY", Quantity: 100, CostBasis: 49500, DateAcquired: "2026-04-01"},
			{Symbol: putSym, Quantity: -1, CostBasis: -200, DateAcquired: "2026-04-20"},
			{Symbol: "", Quantity: 10}, // ignored
		},
	})

	positions, err := b.GetPositions(ctx, "sim")
	if err != nil || len(positions) != 2 {
		t.Fatalf("expected 2 initial positions, got %+v err=%v", positions, err)
	}

	// Verify contractMidPrice fallback to Last when Bid/Ask are 0.
	if mid := contractMidPrice(broker.OptionContract{Last: 1.50}); math.Abs(mid-1.50) > 1e-6 {
		t.Fatalf("expected Last fallback 1.50, got %.4f", mid)
	}
	if mid := contractMidPrice(broker.OptionContract{Bid: 1.20}); math.Abs(mid-1.20) > 1e-6 {
		t.Fatalf("expected Bid fallback 1.20, got %.4f", mid)
	}
	if mid := contractMidPrice(broker.OptionContract{Ask: 1.40}); math.Abs(mid-1.40) > 1e-6 {
		t.Fatalf("expected Ask fallback 1.40, got %.4f", mid)
	}

	pt0 := b.RecordEquityPoint(ctx, t0)
	// Equity = 50000 cash + 50500 SPY - 150 short put mark = 100350
	if math.Abs(pt0.TotalEquity-100350.0) > 0.01 {
		t.Fatalf("expected initial mark equity 100350.00, got %.2f", pt0.TotalEquity)
	}

	// Expire the short put OTM at 2026-05-15 16:00 ET.
	tExp := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)
	clock.Set(tExp)
	if _, err := b.Step(ctx, tExp); err != nil {
		t.Fatalf("Step expiration: %v", err)
	}
	b.RecordEquityPoint(ctx, tExp)

	curve := b.EquityCurve()
	if len(curve) != 2 {
		t.Fatalf("expected 2 equity points, got %d", len(curve))
	}
	if math.Abs(curve[1].RealizedPL-200.0) > 0.01 {
		t.Fatalf("expected RealizedPL 200 after OTM expiry, got %.2f", curve[1].RealizedPL)
	}

	ledger := b.Ledger()
	if len(ledger) != 1 || ledger[0].EventType != "expire_otm" {
		t.Fatalf("expected 1 expire_otm ledger event, got %+v", ledger)
	}
}

func TestSimBroker_Settlement_SpreadITM_UncoveredCall_LongOption_And_AccumulatedAssignment(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	// 1. Bull put spread 500P / 495P expiring 2026-05-15 -> spot 498 -> cash-settled for -$200 (no share assignment).
	shortPut := "SPY   260515P00500000"
	longPut := "SPY   260515P00495000"
	// 2. Uncovered short call 200C on AAPL -> spot 205 -> cash-settled for -$500.
	shortCall := "AAPL  260515C00200000"
	// 3. Unpaired long call 100C on MSFT -> spot 104 -> cash-settled for +$400.
	longCall := "MSFT  260515C00100000"
	// 4. Short put 50P on QQQ with existing 100 QQQ shares -> spot 45 -> accumulates to 200 shares.
	qqqPut := "QQQ   260515P00050000"

	md := &mockMarketData{
		quotes: map[string]float64{
			"SPY":  498.0,
			"AAPL": 205.0,
			"MSFT": 104.0,
			"QQQ":  45.0,
		},
	}

	b := New(clock, md, Config{
		InitialCash: 200000,
		InitialPositions: []broker.Position{
			{Symbol: shortPut, Quantity: -1, CostBasis: -200},
			{Symbol: longPut, Quantity: 1, CostBasis: 100},
			{Symbol: shortCall, Quantity: -1, CostBasis: -150},
			{Symbol: longCall, Quantity: 1, CostBasis: 120},
			{Symbol: "QQQ", Quantity: 100, CostBasis: 4800, DateAcquired: "2026-04-01"},
			{Symbol: qqqPut, Quantity: -1, CostBasis: -100},
		},
	})

	// Check Iron Condor collateral helper (put spread + call spread with no naked shorts -> max of the two widths).
	icCol := estimateOrderCollateral(broker.OrderRequest{
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: "SPY   260515P00500000", Quantity: 1},
			{Action: "buy", OptionSymbol: "SPY   260515P00495000", Quantity: 1},
			{Action: "sell", OptionSymbol: "SPY   260515C00520000", Quantity: 1},
			{Action: "buy", OptionSymbol: "SPY   260515C00530000", Quantity: 1},
		},
	})
	if math.Abs(icCol-1000.0) > 0.01 {
		t.Fatalf("expected iron condor collateral max(500,1000)=1000, got %.2f", icCol)
	}

	tExp := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)
	clock.Set(tExp)
	changed, err := b.Step(ctx, tExp)
	if err != nil || !changed {
		t.Fatalf("Step settlement: changed=%v err=%v", changed, err)
	}

	positions, _ := b.GetPositions(ctx, "sim")
	// Only QQQ equity should remain (200 shares, basis = 4800 + 5000 - 100 = 9700).
	if len(positions) != 1 || positions[0].Symbol != "QQQ" || positions[0].Quantity != 200 {
		t.Fatalf("expected 200 QQQ shares remaining, got %+v", positions)
	}
	if math.Abs(positions[0].CostBasis-9700.0) > 0.01 {
		t.Fatalf("expected accumulated QQQ cost basis 9700, got %.2f", positions[0].CostBasis)
	}

	// Verify ledger event types cover all 4 settlement paths.
	seen := map[string]bool{}
	for _, ev := range b.Ledger() {
		seen[ev.EventType] = true
	}
	for _, want := range []string{"spread_settle", "assign_call", "expire_long", "assign_put"} {
		if !seen[want] {
			t.Fatalf("expected ledger event %q, got %+v", want, b.Ledger())
		}
	}

	// Realized PL:
	// - SPY spread: netCash=-200, basis=(-200+100)=-100 -> PL = -200 - (-100) = -100
	// - AAPL uncovered call: cashOut=500, basis=-150 -> PL = -500 - (-150) = -350
	// - MSFT long call: cashIn=400, basis=120 -> PL = 400 - 120 = +280
	// Total RealizedPL = -170
	sum := b.Summary(ctx)
	if math.Abs(sum.RealizedPL-(-170.0)) > 0.01 {
		t.Fatalf("expected RealizedPL -170.00, got %.2f", sum.RealizedPL)
	}
}

func TestSimBroker_RestingLimitOrderFillsAtLimitPrice(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   261102P00757000"
	longPut := "SPY   261102P00752000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 760.65},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-02": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 757, ExpirationDate: "2026-11-02", Bid: 0.63, Ask: 0.65},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 752, ExpirationDate: "2026-11-02", Bid: 0.12, Ask: 0.15},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash:           100000,
		CommissionPerContract: 0.65,
	})

	// 1. Resting credit limit order: mid is $0.505 (0.64 - 0.135) at t0, limit is $0.51 -> rests on book.
	openResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.51,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder credit: %v", err)
	}
	changed, err := b.Step(ctx, t0)
	if err != nil || changed {
		t.Fatalf("expected resting credit order not to fill at t0, changed=%v err=%v", changed, err)
	}

	// At t1, market moves to $0.55 mid (0.68 - 0.13). Resting limit must fill at $0.51, NOT $0.54.
	t1 := t0.Add(time.Minute)
	clock.Set(t1)
	md.chains["SPY|2026-11-02"][0].Bid = 0.67
	md.chains["SPY|2026-11-02"][0].Ask = 0.69
	md.chains["SPY|2026-11-02"][1].Bid = 0.12
	md.chains["SPY|2026-11-02"][1].Ask = 0.14
	changed, err = b.Step(ctx, t1)
	if err != nil || !changed {
		t.Fatalf("expected resting credit order to fill at t1, changed=%v err=%v", changed, err)
	}

	orders, _ := b.GetOrders(ctx, "sim")
	if len(orders) != 1 || orders[0].ID != openResp.ID || orders[0].Status != "filled" {
		t.Fatalf("unexpected open order state: %+v", orders)
	}
	if math.Abs(orders[0].AvgFillPrice-0.51) > 1e-6 {
		t.Fatalf("resting credit limit order filled at %.4f, want exact limit 0.5100", orders[0].AvgFillPrice)
	}

	// 2. Resting debit limit close: mid is $0.32 at t2, limit is $0.30 -> rests on book.
	t2 := t1.Add(time.Minute)
	clock.Set(t2)
	md.chains["SPY|2026-11-02"][0].Bid = 0.41
	md.chains["SPY|2026-11-02"][0].Ask = 0.43
	md.chains["SPY|2026-11-02"][1].Bid = 0.09
	md.chains["SPY|2026-11-02"][1].Ask = 0.11
	closeResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.30,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder debit: %v", err)
	}
	changed, err = b.Step(ctx, t2)
	if err != nil || changed {
		t.Fatalf("expected resting debit order not to fill at t2, changed=%v err=%v", changed, err)
	}

	// At t3, market drops to $0.22 mid (0.31 - 0.09). Resting debit limit must fill at $0.30, NOT $0.23.
	t3 := t2.Add(time.Minute)
	clock.Set(t3)
	md.chains["SPY|2026-11-02"][0].Bid = 0.30
	md.chains["SPY|2026-11-02"][0].Ask = 0.32
	md.chains["SPY|2026-11-02"][1].Bid = 0.08
	md.chains["SPY|2026-11-02"][1].Ask = 0.10
	changed, err = b.Step(ctx, t3)
	if err != nil || !changed {
		t.Fatalf("expected resting debit order to fill at t3, changed=%v err=%v", changed, err)
	}

	orders, _ = b.GetOrders(ctx, "sim")
	if len(orders) != 2 || orders[1].ID != closeResp.ID || orders[1].Status != "filled" {
		t.Fatalf("unexpected close order state: %+v", orders)
	}
	if math.Abs(orders[1].AvgFillPrice-0.30) > 1e-6 {
		t.Fatalf("resting debit limit order filled at %.4f, want exact limit 0.3000", orders[1].AvgFillPrice)
	}
}

func TestSimBroker_QuoteBookOnlyFills(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 11, 2, 15, 45, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   261102P00757000"
	longPut := "SPY   261102P00752000"
	noQuotePut := "SPY   261102P00740000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 765.00},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-02": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 757, ExpirationDate: "2026-11-02", Bid: 0.20, Ask: 0.22, Last: 0.21},
				// Worthless 0DTE wing: live quote shows no buyers (0.00 x 0.01) with a stale Last of 0.12.
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 752, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.01, Last: 0.12},
				// Completely unquoted contract with stale Last only.
				{Symbol: noQuotePut, Underlying: "SPY", OptionType: "put", Strike: 740, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.00, Last: 0.25},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash:           100000,
		CommissionPerContract: 0.65,
		InitialPositions: []broker.Position{
			{Symbol: shortPut, Quantity: -1, CostBasis: -64, DateAcquired: "2026-11-02"},
			{Symbol: longPut, Quantity: 1, CostBasis: 14, DateAcquired: "2026-11-02"},
		},
	})

	// 1. No quote on book (Bid=0, Ask=0, stale Last=0.25): market order must NOT fill.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "market",
		Duration:  "day",
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: noQuotePut, Quantity: 1}},
	}); err != nil {
		t.Fatalf("PlaceOrder noQuote: %v", err)
	}

	// 2. Single-leg sell on no-bid quote (Bid=0, Ask=0.01, stale Last=0.12): must NOT fill.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "market",
		Duration:  "day",
		Legs:      []broker.OrderLeg{{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1}},
	}); err != nil {
		t.Fatalf("PlaceOrder single no-bid sell: %v", err)
	}

	changed, err := b.Step(ctx, t0)
	if err != nil || changed {
		t.Fatalf("expected neither unquoted nor single-leg no-bid market sell to fill, changed=%v err=%v", changed, err)
	}

	// Cancel those two open orders before testing multi-leg spread close.
	orders, _ := b.GetOrders(ctx, "sim")
	for _, o := range orders {
		_ = b.CancelOrder(ctx, "sim", o.ID)
	}

	// 3. Multi-leg market close where long wing is 0.00 x 0.01 (stale Last 0.12) and short leg is 0.20 x 0.22:
	// Must fill cleanly using $0.00 for the worthless sell wing + $0.22 Ask for short leg = $0.22 debit.
	closeResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder multileg close: %v", err)
	}
	changed, err = b.Step(ctx, t0)
	if err != nil || !changed {
		t.Fatalf("expected multileg market close with worthless wing to fill, changed=%v err=%v", changed, err)
	}

	orders, _ = b.GetOrders(ctx, "sim")
	var closeOrd broker.BrokerOrder
	for _, o := range orders {
		if o.ID == closeResp.ID {
			closeOrd = o
		}
	}
	if closeOrd.Status != "filled" {
		t.Fatalf("expected multileg close filled, got %+v", closeOrd)
	}
	if math.Abs(closeOrd.AvgFillPrice-0.22) > 1e-6 {
		t.Fatalf("multileg market close filled at %.4f, want 0.2200 (short Ask 0.22 - wing Bid 0.00)", closeOrd.AvgFillPrice)
	}
}

func TestSimBroker_SameBarLimitFillsAreCentAlignedAndNeverWorseThanLimit(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 11, 3, 10, 0, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   261103P00749000"
	longPut := "SPY   261103P00744000"

	// Net mid = 0.565 - 0.12 = 0.445; Net natural = 0.55 - 0.13 = 0.42.
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 753.15},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-03": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 749, ExpirationDate: "2026-11-03", Bid: 0.55, Ask: 0.58},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 744, ExpirationDate: "2026-11-03", Bid: 0.11, Ask: 0.13},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000})

	// 1. Inside-spread credit limit ($0.44, between natural $0.42 and mid $0.445):
	// must fill at exact limit ($0.44), never improving to mid ($0.445/$0.45).
	resp1, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.44,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder inside-spread credit: %v", err)
	}

	// 2. Truly marketable credit limit ($0.38 < natural $0.42):
	// improves only to natural ($0.42), never to mid ($0.445/$0.45).
	resp2, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.38,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder marketable credit: %v", err)
	}

	changed, err := b.Step(ctx, t0)
	if err != nil || !changed {
		t.Fatalf("expected immediate limit fills, changed=%v err=%v", changed, err)
	}
	orders, _ := b.GetOrders(ctx, "sim")
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}
	if got := byID[resp1.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.44) > 1e-6 {
		t.Fatalf("inside-spread credit limit: want filled @ 0.4400, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
	if got := byID[resp2.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.42) > 1e-6 {
		t.Fatalf("marketable credit limit: want filled @ natural 0.4200, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
}

func TestSimBroker_SameBarLimitFills_NaturalCapAndConservativeRounding(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 11, 30, 14, 30, 0, 0, loc)
	clock := NewClock(t0)

	// 1. Exact 4-leg XSP Iron Condor regression case (price_concession=0.5, slippage=0):
	// Net Mid = (0.220 + 0.260) - (0.020 + 0.015) = 0.445
	// Net Natural = (0.21 + 0.25) - (0.03 + 0.02) = 0.410
	// Limit = $0.43 (between Natural $0.41 and Mid $0.445) -> must fill at exact $0.43, NOT $0.45.
	sp := "XSP   261130P00733000"
	lp := "XSP   261130P00728000"
	sc := "XSP   261130C00737000"
	lc := "XSP   261130C00742000"

	// 2. Sub-penny natural credit (0.425) & debit close spread (Mid debit 0.32, Natural debit 0.36, sub-penny 0.365).
	subShort := "SPY   261130P00750000"
	subLong := "SPY   261130P00745000"
	debShort := "SPY   261130P00740000"
	debLong := "SPY   261130P00735000"
	subDebShort := "SPY   261130P00730000"
	subDebLong := "SPY   261130P00725000"

	md := &mockMarketData{
		quotes: map[string]float64{"XSP": 735.10, "SPY": 755.00},
		chains: map[string][]broker.OptionContract{
			"XSP|2026-11-30": {
				{Symbol: sp, Underlying: "XSP", OptionType: "put", Strike: 733, ExpirationDate: "2026-11-30", Bid: 0.21, Ask: 0.23},
				{Symbol: lp, Underlying: "XSP", OptionType: "put", Strike: 728, ExpirationDate: "2026-11-30", Bid: 0.01, Ask: 0.03},
				{Symbol: sc, Underlying: "XSP", OptionType: "call", Strike: 737, ExpirationDate: "2026-11-30", Bid: 0.25, Ask: 0.27},
				{Symbol: lc, Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: "2026-11-30", Bid: 0.01, Ask: 0.02},
			},
			"SPY|2026-11-30": {
				// Natural credit = 0.555 - 0.13 = 0.425 (sub-penny)
				{Symbol: subShort, Underlying: "SPY", OptionType: "put", Strike: 750, ExpirationDate: "2026-11-30", Bid: 0.555, Ask: 0.585},
				{Symbol: subLong, Underlying: "SPY", OptionType: "put", Strike: 745, ExpirationDate: "2026-11-30", Bid: 0.11, Ask: 0.13},
				// Debit close: Mid debit = 0.42 - 0.10 = 0.32, Natural debit = 0.44 - 0.08 = 0.36
				{Symbol: debShort, Underlying: "SPY", OptionType: "put", Strike: 740, ExpirationDate: "2026-11-30", Bid: 0.40, Ask: 0.44},
				{Symbol: debLong, Underlying: "SPY", OptionType: "put", Strike: 735, ExpirationDate: "2026-11-30", Bid: 0.08, Ask: 0.12},
				// Sub-penny debit close: Natural debit = 0.445 - 0.08 = 0.365
				{Symbol: subDebShort, Underlying: "SPY", OptionType: "put", Strike: 730, ExpirationDate: "2026-11-30", Bid: 0.405, Ask: 0.445},
				{Symbol: subDebLong, Underlying: "SPY", OptionType: "put", Strike: 725, ExpirationDate: "2026-11-30", Bid: 0.08, Ask: 0.12},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000, Slippage: 0})

	icResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "XSP",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.43,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: sp, Quantity: 1},
			{Action: "buy", OptionSymbol: lp, Quantity: 1},
			{Action: "sell", OptionSymbol: sc, Quantity: 1},
			{Action: "buy", OptionSymbol: lc, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder XSP IC: %v", err)
	}

	subCreditResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.40,
		Legs: []broker.OrderLeg{
			{Action: "sell", OptionSymbol: subShort, Quantity: 1},
			{Action: "buy", OptionSymbol: subLong, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder sub-penny credit: %v", err)
	}

	// Inside-spread debit limit ($0.34, between Mid debit $0.32 and Natural debit $0.36) -> exact $0.34.
	passiveDebitResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.34,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: debShort, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: debLong, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder passive debit: %v", err)
	}

	// Marketable debit limit ($0.40 > Natural debit $0.36) -> improves only to Natural $0.36 (not Mid $0.32).
	mktDebitResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.40,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: debShort, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: debLong, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder marketable debit: %v", err)
	}

	// Marketable debit limit with sub-penny Natural debit $0.365 -> ceils conservatively to $0.37.
	subDebitResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.40,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: subDebShort, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: subDebLong, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder sub-penny debit: %v", err)
	}

	changed, err := b.Step(ctx, t0)
	if err != nil || !changed {
		t.Fatalf("Step: changed=%v err=%v", changed, err)
	}

	orders, _ := b.GetOrders(ctx, "sim")
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}

	if got := byID[icResp.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.43) > 1e-6 {
		t.Fatalf("XSP IC inside-spread limit: want filled @ 0.4300, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
	if got := byID[subCreditResp.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.42) > 1e-6 {
		t.Fatalf("sub-penny marketable credit: want floored natural 0.4200, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
	if got := byID[passiveDebitResp.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.34) > 1e-6 {
		t.Fatalf("inside-spread debit limit: want filled @ 0.3400, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
	if got := byID[mktDebitResp.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.36) > 1e-6 {
		t.Fatalf("marketable debit limit: want filled @ natural 0.3600, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
	if got := byID[subDebitResp.ID]; got.Status != "filled" || math.Abs(got.AvgFillPrice-0.37) > 1e-6 {
		t.Fatalf("sub-penny marketable debit: want ceiled natural 0.3700, got status=%s avg=%.4f", got.Status, got.AvgFillPrice)
	}
}

func TestSimBroker_EarlyClose_SettlesAt1300ETAndExpiresDayOrders(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	// 2026-11-27 is Black Friday (NYSE early-close at 13:00 ET).
	tOpen := time.Date(2026, 11, 27, 10, 0, 0, 0, loc)
	tEarlyClose := time.Date(2026, 11, 27, 13, 0, 0, 0, loc)
	clock := NewClock(tOpen)

	putSym := "SPY   261127P00500000"
	unfilledPut := "SPY   261127P00490000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-27": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-11-27", Bid: 0.95, Ask: 1.05},
				{Symbol: unfilledPut, Underlying: "SPY", OptionType: "put", Strike: 490, ExpirationDate: "2026-11-27", Bid: 0.10, Ask: 0.12},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000})

	// 1. Open a 0DTE CSP that fills immediately at $1.00.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     1.00,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: putSym, Quantity: 1}},
	}); err != nil {
		t.Fatalf("PlaceOrder CSP: %v", err)
	}
	// 2. Place a non-marketable day order that should expire at 13:00 ET.
	unfilledResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     0.50,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: unfilledPut, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder unfilled: %v", err)
	}

	if _, err := b.Step(ctx, tOpen); err != nil {
		t.Fatalf("Step open: %v", err)
	}

	// Step to 13:00 ET (early close): 0DTE CSP must settle OTM and day order must expire!
	clock.Set(tEarlyClose)
	md.quotes["SPY"] = 506.0
	changed, err := b.Step(ctx, tEarlyClose)
	if err != nil || !changed {
		t.Fatalf("expected early-close settlement & day-order expiry at 13:00 ET, changed=%v err=%v", changed, err)
	}

	pos, _ := b.GetPositions(ctx, "sim")
	if len(pos) != 0 {
		t.Fatalf("expected 0DTE position settled at 13:00 ET early close, still have %+v", pos)
	}
	if b.HasOpenOrders() {
		t.Fatalf("expected day order expired at 13:00 ET early close")
	}
	orders, _ := b.GetOrders(ctx, "sim")
	for _, o := range orders {
		if o.ID == unfilledResp.ID && o.Status != "expired" {
			t.Fatalf("expected unfilled day order expired at 13:00 ET, got %s", o.Status)
		}
	}
}

func TestSimBroker_PriorDayOrderExpiresBeforeNextDayMatching(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	tDay1 := time.Date(2026, 5, 4, 15, 30, 0, 0, loc)
	tDay2Open := time.Date(2026, 5, 5, 9, 30, 0, 0, loc)
	clock := NewClock(tDay1)

	putSym := "SPY   260515P00500000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-15": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-15", Bid: 0.90, Ask: 1.00},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000})

	// Day 1: non-marketable day limit sell @ $1.50 (mid is $0.95).
	resp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     1.50,
		Legs:      []broker.OrderLeg{{Action: "sell", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder: %v", err)
	}
	if _, err := b.Step(ctx, tDay1); err != nil {
		t.Fatalf("Step day1: %v", err)
	}

	// Day 2 09:30 ET: quote jumps to $2.00/$2.20 (would be marketable if not expired first!).
	clock.Set(tDay2Open)
	md.chains["SPY|2026-05-15"][0].Bid = 2.00
	md.chains["SPY|2026-05-15"][0].Ask = 2.20
	if _, err := b.Step(ctx, tDay2Open); err != nil {
		t.Fatalf("Step day2: %v", err)
	}

	orders, _ := b.GetOrders(ctx, "sim")
	if len(orders) != 1 || orders[0].ID != resp.ID || orders[0].Status != "expired" {
		t.Fatalf("expected yesterday's day order to expire BEFORE next-day matching, got %+v", orders)
	}
}

func TestSimBroker_ZeroBidLimitFills_SingleAndMultiLeg(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 11, 2, 14, 30, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "SPY   261102P00757000"
	longPut := "SPY   261102P00752000"
	otmPut := "SPY   261102P00745000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 765.00},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-02": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 757, ExpirationDate: "2026-11-02", Bid: 0.20, Ask: 0.22, Last: 0.21},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 752, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.04, Last: 0.12},
				{Symbol: otmPut, Underlying: "SPY", OptionType: "put", Strike: 745, ExpirationDate: "2026-11-02", Bid: 0.00, Ask: 0.02, Last: 0.10},
			},
		},
	}

	b := New(clock, md, Config{
		InitialCash: 200000,
		InitialPositions: []broker.Position{
			{Symbol: otmPut, Quantity: -1, CostBasis: -50, DateAcquired: "2026-11-02"},
			{Symbol: shortPut, Quantity: -1, CostBasis: -64, DateAcquired: "2026-11-02"},
			{Symbol: longPut, Quantity: 1, CostBasis: 14, DateAcquired: "2026-11-02"},
		},
	})

	// 1. Single-leg buy_to_close limit @ $0.01 on 0.00 x 0.02 must fill at $0.01 (Ask/2).
	singleClose, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     0.01,
		Legs:      []broker.OrderLeg{{Action: "buy_to_close", OptionSymbol: otmPut, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder singleClose: %v", err)
	}

	// 2. Single-leg sell_to_open limit @ $0.01 on 0.00 x 0.02 must NOT fill (no buyers on book).
	singleSell, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     0.01,
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: otmPut, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder singleSell: %v", err)
	}

	// 3. Multi-leg debit limit close @ $0.19 must NOT fill because selling the zero-bid wing
	//    is worth $0.00 (not Ask/2 = $0.02), so net close cost is $0.21.
	tooLowSpreadClose, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.19,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder tooLowSpreadClose: %v", err)
	}

	// 4. Multi-leg debit limit close @ $0.21 must fill cleanly at $0.21.
	validSpreadClose, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     0.21,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder validSpreadClose: %v", err)
	}

	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step: %v", err)
	}

	orders, _ := b.GetOrders(ctx, "sim")
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}

	if byID[singleClose.ID].Status != "filled" || math.Abs(byID[singleClose.ID].AvgFillPrice-0.01) > 1e-6 {
		t.Fatalf("single-leg zero-bid buy_to_close expected filled @ 0.01, got %+v", byID[singleClose.ID])
	}
	if byID[singleSell.ID].Status != "open" {
		t.Fatalf("single-leg zero-bid sell_to_open must remain open, got %+v", byID[singleSell.ID])
	}
	if byID[tooLowSpreadClose.ID].Status != "open" {
		t.Fatalf("multileg close @ 0.19 must NOT credit Ask/2 for zero-bid wing; got %+v", byID[tooLowSpreadClose.ID])
	}
	if byID[validSpreadClose.ID].Status != "filled" || math.Abs(byID[validSpreadClose.ID].AvgFillPrice-0.21) > 1e-6 {
		t.Fatalf("multileg close @ 0.21 expected filled @ 0.21, got %+v", byID[validSpreadClose.ID])
	}
}

func TestSimBroker_EstimateOrderCollateral_SellToOpen(t *testing.T) {
	col := estimateOrderCollateral(broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: "SPY   260515P00500000", Quantity: 1},
		},
	})
	if math.Abs(col-50000.0) > 1e-6 {
		t.Fatalf("expected 50000.00 collateral for sell_to_open 500P, got %.2f", col)
	}
}

func TestSimBroker_SettleExpirations_SkipsWhenSpotMissing(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	tExp := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	clock := NewClock(tExp)

	putSym := "SPY   260504P00500000"
	// Missing SPY quote (spot == 0): must NOT silently expire OTM worthless and award max profit!
	md := &mockMarketData{
		quotes: map[string]float64{},
		chains: map[string][]broker.OptionContract{},
	}
	b := New(clock, md, Config{
		InitialCash: 200000,
		InitialPositions: []broker.Position{
			{Symbol: putSym, Quantity: -1, CostBasis: -100, DateAcquired: "2026-05-04"},
		},
	})

	changed, err := b.Step(ctx, tExp)
	if err != nil {
		t.Fatalf("Step: %v", err)
	}
	if changed {
		t.Fatalf("expected no settlement when underlying spot quote is missing (spot == 0)")
	}
	pos, _ := b.GetPositions(ctx, "sim")
	if len(pos) != 1 {
		t.Fatalf("expected option position to remain open when spot == 0, got %+v", pos)
	}
	if len(b.Ledger()) != 0 {
		t.Fatalf("expected 0 ledger events when spot == 0, got %+v", b.Ledger())
	}
}

func TestSimBroker_DeterministicSpreadCollateralAndSettlement(t *testing.T) {
	// Calls with spot above both short strikes, or uncovered short call with coveredContracts=1:
	// Pairing order changes which short is paired with the long vs covered/uncovered!
	// Short 500C + Short 510C + Long 520C with spot=505, coveredContracts=0:
	// - Pairing 500C with 520C (width 20 = 2000) + naked 510C (ref 510 = 51000) -> 53000
	// - Pairing 510C with 520C (width 10 = 1000) + naked 500C (ref 505 = 50500) -> 51500
	l1 := []*optionPos{
		{symbol: "SPY260504C00500000", optionType: "call", strike: 500, quantity: -1},
		{symbol: "SPY260504C00510000", optionType: "call", strike: 510, quantity: -1},
		{symbol: "SPY260504C00520000", optionType: "call", strike: 520, quantity: 1},
	}
	l2 := []*optionPos{
		{symbol: "SPY260504C00510000", optionType: "call", strike: 510, quantity: -1},
		{symbol: "SPY260504C00500000", optionType: "call", strike: 500, quantity: -1},
		{symbol: "SPY260504C00520000", optionType: "call", strike: 520, quantity: 1},
	}
	c1 := sideCollateral(l1, "call", 505, 0)
	c2 := sideCollateral(l2, "call", 505, 0)
	if math.Abs(c1-c2) > 1e-6 {
		t.Fatalf("sideCollateral must be order-independent: got %.2f vs %.2f", c1, c2)
	}
}

func TestSimBroker_HalfSpreadSlippageLimitCrossing(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1 := time.Date(2026, 5, 4, 10, 1, 0, 0, loc)
	t2 := time.Date(2026, 5, 4, 10, 2, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260504P00500000"
	// Initial book: Bid 0.90 / Ask 1.10 -> mid = 1.00, half-spread = 0.10.
	// With Slippage=0.5:
	// - Sell effective price = 1.00 - 0.5*(1.00-0.90) = 0.95
	// - Buy  effective price = 1.00 + 0.5*(1.10-1.00) = 1.05
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-04": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-04", Bid: 0.90, Ask: 1.10},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000, Slippage: 0.5})

	// 1. Place credit limit sell at exact mid ($1.00): must NOT fill on t0 because effective sell = $0.95 < $1.00.
	sellResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     1.00,
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder sell: %v", err)
	}
	changed, err := b.Step(ctx, t0)
	if err != nil || changed {
		t.Fatalf("expected resting credit limit at mid not to fill on t0 with slippage=0.5, changed=%v err=%v", changed, err)
	}

	// 2. Move quote up to Bid 0.96 / Ask 1.16 (mid 1.06, effective sell = 1.01 >= 1.00) on t1:
	// must fill at EXACT limit price ($1.00), not $1.01.
	clock.Set(t1)
	md.chains["SPY|2026-05-04"][0].Bid = 0.96
	md.chains["SPY|2026-05-04"][0].Ask = 1.16
	changed, err = b.Step(ctx, t1)
	if err != nil || !changed {
		t.Fatalf("expected credit limit to fill on t1 when mid-slippage crosses limit, changed=%v err=%v", changed, err)
	}
	orders, _ := b.GetOrders(ctx, "sim")
	if len(orders) != 1 || orders[0].ID != sellResp.ID || orders[0].Status != "filled" || math.Abs(orders[0].AvgFillPrice-1.00) > 1e-6 {
		t.Fatalf("expected sell limit filled at exact $1.00, got %+v", orders)
	}

	// 3. Place debit limit buy-to-close at exact mid ($0.50) on Bid 0.40 / Ask 0.60:
	// effective buy = 0.50 + 0.5*(0.60-0.50) = 0.55 > 0.50 -> must stay open on t1.
	md.chains["SPY|2026-05-04"][0].Bid = 0.40
	md.chains["SPY|2026-05-04"][0].Ask = 0.60
	buyResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     0.50,
		Legs:      []broker.OrderLeg{{Action: "buy_to_close", OptionSymbol: putSym, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder buy: %v", err)
	}
	changed, err = b.Step(ctx, t1)
	if err != nil || changed {
		t.Fatalf("expected debit limit at mid not to fill on t1 with slippage=0.5, changed=%v err=%v", changed, err)
	}

	// 4. Move quote down to Bid 0.30 / Ask 0.50 (mid 0.40, effective buy = 0.45 <= 0.50) on t2:
	// must fill at EXACT limit price ($0.50).
	clock.Set(t2)
	md.chains["SPY|2026-05-04"][0].Bid = 0.30
	md.chains["SPY|2026-05-04"][0].Ask = 0.50
	changed, err = b.Step(ctx, t2)
	if err != nil || !changed {
		t.Fatalf("expected debit limit to fill on t2 when mid+slippage crosses limit, changed=%v err=%v", changed, err)
	}
	orders, _ = b.GetOrders(ctx, "sim")
	for _, o := range orders {
		if o.ID == buyResp.ID {
			if o.Status != "filled" || math.Abs(o.AvgFillPrice-0.50) > 1e-6 {
				t.Fatalf("expected buy limit filled at exact $0.50, got %+v", o)
			}
		}
	}

	// 5. Verify legFillPrice edge cases: slippage=1.0 equals Bid/Ask, Bid==0 buy scales Ask/2 -> Ask, market ignores slippage.
	c := broker.OptionContract{Bid: 0.90, Ask: 1.10}
	if px, ok := legFillPrice(c, "sell_to_open", false, false, 1.0); !ok || math.Abs(px-0.90) > 1e-9 {
		t.Fatalf("slippage=1.0 sell want 0.90, got %.4f ok=%v", px, ok)
	}
	if px, ok := legFillPrice(c, "buy_to_open", false, false, 1.0); !ok || math.Abs(px-1.10) > 1e-9 {
		t.Fatalf("slippage=1.0 buy want 1.10, got %.4f ok=%v", px, ok)
	}
	zeroBid := broker.OptionContract{Bid: 0.0, Ask: 0.10}
	if px, ok := legFillPrice(zeroBid, "buy_to_close", false, false, 0.5); !ok || math.Abs(px-0.075) > 1e-9 {
		t.Fatalf("zero-bid buy slippage=0.5 want 0.075, got %.4f ok=%v", px, ok)
	}
	if px, ok := legFillPrice(c, "sell_to_open", true, false, 0.5); !ok || math.Abs(px-0.90) > 1e-9 {
		t.Fatalf("market sell must ignore slippage and use Bid 0.90, got %.4f ok=%v", px, ok)
	}
}

func TestApplyOptionFill_PartialCloseRealizesImmediately(t *testing.T) {
	b := New(NewClock(time.Now()), nil, Config{InitialCash: 100000})
	sym := "SPY   260515P00500000"
	occ := OCCContract{Underlying: "SPY", Expiration: "2026-05-15", OptionType: "put", Strike: 500}

	// 1. Sell 2 contracts @ $1.00 each -> costBasis = -200, realizedPL = 0.
	if pl := b.applyOptionFillLocked(sym, occ, -2, -200, "2026-05-04"); pl != 0 {
		t.Fatalf("open fill pl=%.2f, want 0", pl)
	}

	// 2. Partial buy-to-close 1 of 2 @ $0.40 -> immediately realize +$60, remaining qty=-1, costBasis=-100.
	pl1 := b.applyOptionFillLocked(sym, occ, 1, 40, "2026-05-05")
	if math.Abs(pl1-60) > 1e-6 || math.Abs(b.realizedPL-60) > 1e-6 {
		t.Fatalf("partial close pl=%.2f broker.realizedPL=%.2f, want 60", pl1, b.realizedPL)
	}
	pos := b.options[sym]
	if pos == nil || pos.quantity != -1 || math.Abs(pos.costBasis-(-100)) > 1e-6 {
		t.Fatalf("after partial close: pos=%+v, want qty=-1 costBasis=-100", pos)
	}

	// 3. Position flip: buy 3 @ $0.50 (+150) -> closes remaining -1 (+50 -> total realized 110), opens +2 @ costBasis +100.
	pl2 := b.applyOptionFillLocked(sym, occ, 3, 150, "2026-05-06")
	if math.Abs(pl2-50) > 1e-6 || math.Abs(b.realizedPL-110) > 1e-6 {
		t.Fatalf("flip close pl=%.2f broker.realizedPL=%.2f, want 50 / 110", pl2, b.realizedPL)
	}
	pos = b.options[sym]
	if pos == nil || pos.quantity != 2 || math.Abs(pos.costBasis-100) > 1e-6 || pos.dateAcq != "2026-05-06" {
		t.Fatalf("after flip: pos=%+v, want qty=2 costBasis=100 dateAcq=2026-05-06", pos)
	}

	// 4. Exact full close: sell 2 @ $0.80 (-160) -> realizes +60 -> total realized 170, position deleted.
	pl3 := b.applyOptionFillLocked(sym, occ, -2, -160, "2026-05-07")
	if math.Abs(pl3-60) > 1e-6 || math.Abs(b.realizedPL-170) > 1e-6 {
		t.Fatalf("full close pl=%.2f broker.realizedPL=%.2f, want 60 / 170", pl3, b.realizedPL)
	}
	if _, exists := b.options[sym]; exists {
		t.Fatalf("expected position deleted after full close")
	}
}

func TestSimBroker_RestingLimitMultiLegCostBasis_PreservesLegSigns(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1 := time.Date(2026, 5, 4, 10, 1, 0, 0, loc)
	tExp := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260504P00585000"
	callSym := "SPY   260504C00591000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 588.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-04": {
				// At t0: mid credit = 0.60 + 0.60 = 1.20 < limit 1.50 -> rests.
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 585, ExpirationDate: "2026-05-04", Bid: 0.55, Ask: 0.65},
				{Symbol: callSym, Underlying: "SPY", OptionType: "call", Strike: 591, ExpirationDate: "2026-05-04", Bid: 0.55, Ask: 0.65},
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 250000})

	_, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.50,
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: putSym, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: callSym, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder: %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step(t0): %v", err)
	}

	// At t1: underlying rallies so 585P drops to $0.20 while 591C jumps to $1.80 (sum $2.00 >= $1.50 limit).
	// Resting limit fills at $1.50 credit (grossCash = +$150).
	clock.Set(t1)
	md.quotes["SPY"] = 591.5
	md.chains["SPY|2026-05-04"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 585, ExpirationDate: "2026-05-04", Bid: 0.20, Ask: 0.20},
		{Symbol: callSym, Underlying: "SPY", OptionType: "call", Strike: 591, ExpirationDate: "2026-05-04", Bid: 1.80, Ask: 1.80},
	}
	if _, err := b.Step(ctx, t1); err != nil {
		t.Fatalf("Step(t1): %v", err)
	}

	// Verify both short legs have non-positive cost basis summing to -$150.00.
	putPos := b.options[putSym]
	callPos := b.options[callSym]
	if putPos == nil || callPos == nil {
		t.Fatalf("expected both option positions open, got put=%v call=%v", putPos, callPos)
	}
	if putPos.costBasis > 0 || callPos.costBasis > 0 {
		t.Fatalf("short leg cost basis flipped positive: put=%.2f call=%.2f", putPos.costBasis, callPos.costBasis)
	}
	if math.Abs((putPos.costBasis+callPos.costBasis)-(-150.0)) > 1e-6 {
		t.Fatalf("sum of leg cost basis = %.2f, want -150.00", putPos.costBasis+callPos.costBasis)
	}

	// At expiration (spot 591.90): 585P expires OTM with positive realized P&L (never negative).
	clock.Set(tExp)
	md.quotes["SPY"] = 591.90
	if _, err := b.Step(ctx, tExp); err != nil {
		t.Fatalf("Step(tExp): %v", err)
	}
	foundOTM := false
	for _, ev := range b.Ledger() {
		if ev.EventType == "expire_otm" && ev.ContractSymbol == putSym {
			foundOTM = true
			if ev.RealizedPLDelta <= 0 {
				t.Fatalf("expected positive expire_otm RealizedPLDelta for short 585P, got %.2f", ev.RealizedPLDelta)
			}
		}
	}
	if !foundOTM {
		t.Fatalf("expected expire_otm ledger event for %s", putSym)
	}
}

func TestSimBroker_DebitVerticalSpread_CollateralAndExpirationCashSettle(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	tExp := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	clock := NewClock(t0)

	longCall := "SPY   260504C00500000"
	shortCall := "SPY   260504C00505000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 501.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-04": {
				{Symbol: longCall, Underlying: "SPY", OptionType: "call", Strike: 500, ExpirationDate: "2026-05-04", Bid: 2.95, Ask: 3.05},
				{Symbol: shortCall, Underlying: "SPY", OptionType: "call", Strike: 505, ExpirationDate: "2026-05-04", Bid: 0.95, Ask: 1.05},
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 10000})

	// Open bull_call_spread (debit $2.00 = $200 cash paid). Must NOT reserve $50,500 naked short collateral!
	_, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     2.00,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_open", OptionSymbol: longCall, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: shortCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(debit): %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step(t0): %v", err)
	}

	bal, err := b.GetBalances(ctx, "sim")
	if err != nil {
		t.Fatalf("GetBalances: %v", err)
	}
	// Cash = 10000 - 200 = 9800; debit vertical requires $0 extra margin collateral -> OptionBP should be ~9800.
	if bal.OptionBP < 9799.0 {
		t.Fatalf("debit spread OptionBP = %.2f, want ~9800.00 (no naked short collateral)", bal.OptionBP)
	}

	// Settle ITM at spot 510: must cash-settle via spread_settle (+$500 cash, +$300 realized PL), NOT assign_call!
	clock.Set(tExp)
	md.quotes["SPY"] = 510.0
	if _, err := b.Step(ctx, tExp); err != nil {
		t.Fatalf("Step(tExp): %v", err)
	}
	foundSpreadSettle := false
	for _, ev := range b.Ledger() {
		if ev.EventType == "assign_call" {
			t.Fatalf("unexpected assign_call on debit bull_call_spread: %+v", ev)
		}
		if ev.EventType == "spread_settle" {
			foundSpreadSettle = true
			if math.Abs(ev.CashDelta-500.0) > 1e-6 || math.Abs(ev.RealizedPLDelta-300.0) > 1e-6 {
				t.Fatalf("spread_settle = (cash=%.2f, pl=%.2f), want (500.00, 300.00)", ev.CashDelta, ev.RealizedPLDelta)
			}
		}
	}
	if !foundSpreadSettle {
		t.Fatalf("expected spread_settle ledger event for debit bull_call_spread, got %+v", b.Ledger())
	}
}

func TestMarketOrder_SignedNetFillCredit_NegativeAndZero(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 5, 4, 10, 0, 0, 0, nyLocation())
	clock := NewClock(t0)

	shortPut := "SPY   260504P00500000"
	longPut := "SPY   260504P00495000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-04": {
				// Closing a credit spread: short leg ask=0.05, long leg bid=0.00 -> market close fills at -0.05 (net debit).
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-04", Bid: 0.00, Ask: 0.05},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-04", Bid: 0.00, Ask: 0.05},
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 100000})

	// 1. Negative fill (-0.05 net debit on credit spread market close).
	negResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(neg): %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step(neg): %v", err)
	}

	// 2. Exact $0.00 fill (short Ask=0.05, long Bid=0.05 -> net credit = 0.00).
	md.chains["SPY|2026-05-04"][1].Bid = 0.05
	zeroResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(zero): %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step(zero): %v", err)
	}

	orders, err := b.GetOrders(ctx, "sim")
	if err != nil {
		t.Fatalf("GetOrders: %v", err)
	}
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}
	negOrd := byID[negResp.ID]
	if negOrd.Status != "filled" || negOrd.NetFillCredit == nil || math.Abs(*negOrd.NetFillCredit-(-0.05)) > 1e-6 {
		t.Fatalf("neg market order: got status=%q avg=%.4f net=%v, want -0.05", negOrd.Status, negOrd.AvgFillPrice, negOrd.NetFillCredit)
	}
	if math.Abs(negOrd.AvgFillPrice-0.05) > 1e-6 {
		t.Fatalf("neg market order AvgFillPrice=%.4f, want 0.05", negOrd.AvgFillPrice)
	}
	zeroOrd := byID[zeroResp.ID]
	if zeroOrd.Status != "filled" || zeroOrd.NetFillCredit == nil || *zeroOrd.NetFillCredit != 0.0 {
		t.Fatalf("zero market order: got status=%q avg=%.4f net=%v, want 0.00", zeroOrd.Status, zeroOrd.AvgFillPrice, zeroOrd.NetFillCredit)
	}
}

func TestMultiLegFill_ArbitrageFreeSpreadWidthCap(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 3, 9, 15, 50, 0, 0, time.UTC)
	clock := NewClock(t0)

	shortCall := "SPY   260309C00671000"
	longCall := "SPY   260309C00676000"
	shortPut := "SPY   260309P00660000"
	longPut := "SPY   260309P00655000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 678.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-03-09": {
				// Deep-ITM $5 call spread with wide 15:50 quotes: raw close debit = 8.26 - 2.00 + 0.01 - 0.00 = $6.27 (> $5 width!).
				{Symbol: shortCall, Underlying: "SPY", OptionType: "call", Strike: 671, ExpirationDate: "2026-03-09", Bid: 6.69, Ask: 8.26},
				{Symbol: longCall, Underlying: "SPY", OptionType: "call", Strike: 676, ExpirationDate: "2026-03-09", Bid: 2.00, Ask: 2.20},
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 660, ExpirationDate: "2026-03-09", Bid: 0.00, Ask: 0.01},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 655, ExpirationDate: "2026-03-09", Bid: 0.00, Ask: 0.01},
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 100000})

	// 1. 4-leg $5-wide Iron Condor market close must cap debit at $5.00 (NetFillCredit == -5.00).
	icResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortCall, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longCall, Quantity: 1},
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(IC close): %v", err)
	}

	// 2. 2-leg $5-wide vertical call spread market close must also cap debit at $5.00.
	vertResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortCall, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(vertical close): %v", err)
	}

	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step: %v", err)
	}

	orders, err := b.GetOrders(ctx, "sim")
	if err != nil {
		t.Fatalf("GetOrders: %v", err)
	}
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}

	icOrd := byID[icResp.ID]
	if icOrd.Status != "filled" || icOrd.NetFillCredit == nil || math.Abs(*icOrd.NetFillCredit-(-5.00)) > 1e-6 {
		t.Fatalf("IC close order: got status=%q avg=%.4f net=%v, want -5.00 (capped at $5 width)", icOrd.Status, icOrd.AvgFillPrice, icOrd.NetFillCredit)
	}
	vertOrd := byID[vertResp.ID]
	if vertOrd.Status != "filled" || vertOrd.NetFillCredit == nil || math.Abs(*vertOrd.NetFillCredit-(-5.00)) > 1e-6 {
		t.Fatalf("vertical close order: got status=%q avg=%.4f net=%v, want -5.00 (capped at $5 width)", vertOrd.Status, vertOrd.AvgFillPrice, vertOrd.NetFillCredit)
	}
}

func TestMarketCloseOrder_MissingDeadFarOTMWingQuoteStillFills(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 11, 5, 15, 58, 0, 0, time.UTC)
	clock := NewClock(t0)

	shortPut := "SPY   261105P00748000"
	longPut := "SPY   261105P00743000"
	shortCall := "SPY   261105C00763000"
	longCall := "SPY   261105C00768000" // 34.5 pts OTM, evicted by 2m quote TTL -> missing from chain!

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 733.50},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-11-05": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 748, ExpirationDate: "2026-11-05", Bid: 14.40, Ask: 14.60},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 743, ExpirationDate: "2026-11-05", Bid: 9.50, Ask: 9.70},
				{Symbol: shortCall, Underlying: "SPY", OptionType: "call", Strike: 763, ExpirationDate: "2026-11-05", Bid: 0.00, Ask: 0.01},
				// longCall 768C intentionally omitted (TTL-evicted dead wing).
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 100000})

	// 1. Closing market IC must NOT hang/expire unfilled when dead 768C sell_to_close wing is missing.
	//    Put vertical close debit = 14.60 - 9.50 = 5.10 (clamped to $5.00); call vertical = 0.01 - 0.00 = 0.01;
	//    combined IC clamped to $5.00 max width -> NetFillCredit == -5.00.
	closeResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
			{Action: "buy_to_close", OptionSymbol: shortCall, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(IC close): %v", err)
	}

	// 2. Opening market IC with missing wing MUST still NOT fill (remains open).
	openResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: shortCall, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(IC open): %v", err)
	}

	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step: %v", err)
	}

	orders, err := b.GetOrders(ctx, "sim")
	if err != nil {
		t.Fatalf("GetOrders: %v", err)
	}
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}

	closeOrd := byID[closeResp.ID]
	if closeOrd.Status != "filled" || closeOrd.NetFillCredit == nil || math.Abs(*closeOrd.NetFillCredit-(-5.00)) > 1e-6 {
		t.Fatalf("IC market close with missing dead wing: got status=%q avg=%.4f net=%v, want filled / -5.00", closeOrd.Status, closeOrd.AvgFillPrice, closeOrd.NetFillCredit)
	}
	openOrd := byID[openResp.ID]
	if openOrd.Status != "open" {
		t.Fatalf("IC market open with missing wing must remain open, got status=%q", openOrd.Status)
	}
}

func TestMarketCloseOrder_MissingShortLegQuoteDoesNotStripExtrinsicBeforeClose(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation("America/New_York")
	// 2025-01-30 09:30:00 ET: 1 full DTE remaining before 2025-01-31 expiration.
	tOpen := time.Date(2025, 1, 30, 9, 30, 0, 0, loc)
	clock := NewClock(tOpen)

	shortPut := "SPY   250131P00603000"
	shortCall := "SPY   250131C00603000"
	longPut := "SPY   250131P00593000"
	longCall := "SPY   250131C00613000"

	// At 09:30:00 ET, OPRA quotes for 1DTE options have not arrived yet (empty chain).
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 603.98},
		chains: map[string][]broker.OptionContract{
			"SPY|2025-01-31": {},
		},
	}
	b := New(clock, md, Config{InitialCash: 100000})

	closeResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
			{Action: "buy_to_close", OptionSymbol: shortCall, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder(IB close): %v", err)
	}

	if _, err := b.Step(ctx, tOpen); err != nil {
		t.Fatalf("Step(09:30): %v", err)
	}
	orders, _ := b.GetOrders(ctx, "sim")
	if len(orders) != 1 || orders[0].ID != closeResp.ID {
		t.Fatalf("unexpected orders: %+v", orders)
	}
	if orders[0].Status != "open" {
		t.Fatalf("1DTE market close at 09:30 ET with missing short-leg quotes must stay open (not fill at intrinsic), got status=%q net=%v", orders[0].Status, orders[0].NetFillCredit)
	}

	// Next tick (09:31 ET): OPRA quotes arrive -> order fills at real market quotes.
	tNext := time.Date(2025, 1, 30, 9, 31, 0, 0, loc)
	md.chains["SPY|2025-01-31"] = []broker.OptionContract{
		{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 603, ExpirationDate: "2025-01-31", Bid: 4.10, Ask: 4.20},
		{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 593, ExpirationDate: "2025-01-31", Bid: 0.45, Ask: 0.55},
		{Symbol: shortCall, Underlying: "SPY", OptionType: "call", Strike: 603, ExpirationDate: "2025-01-31", Bid: 2.75, Ask: 2.85},
		{Symbol: longCall, Underlying: "SPY", OptionType: "call", Strike: 613, ExpirationDate: "2025-01-31", Bid: 0.50, Ask: 0.60},
	}
	if _, err := b.Step(ctx, tNext); err != nil {
		t.Fatalf("Step(09:31): %v", err)
	}
	orders, _ = b.GetOrders(ctx, "sim")
	// Natural close debit = (4.20 + 2.85) - (0.45 + 0.50) = 6.10 -> NetFillCredit = -6.10
	if orders[0].Status != "filled" || orders[0].NetFillCredit == nil || math.Abs(*orders[0].NetFillCredit-(-6.10)) > 1e-6 {
		t.Fatalf("1DTE market close at 09:31 ET: got status=%q net=%v, want filled / -6.10", orders[0].Status, orders[0].NetFillCredit)
	}
}

func TestSimBroker_GetOrder(t *testing.T) {
	t0 := time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	clk := NewClock(t0)
	b := New(clk, nil, Config{InitialCash: 100000})
	ctx := context.Background()

	resp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.50,
		Tag:       "tag-1",
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: "SPY260619P00580000", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("PlaceOrder: %v", err)
	}

	got, err := b.GetOrder(ctx, "sim", resp.ID)
	if err != nil {
		t.Fatalf("GetOrder: %v", err)
	}
	if got == nil || got.ID != resp.ID || got.Status != "open" || got.Price != 2.50 || got.Tag != "tag-1" {
		t.Fatalf("unexpected GetOrder result: %+v", got)
	}

	// Mutating returned pointer must not affect internal broker state.
	got.Status = "mutated"
	got2, err := b.GetOrder(ctx, "sim", resp.ID)
	if err != nil || got2.Status != "open" {
		t.Fatalf("expected isolated copy from GetOrder, got=%+v err=%v", got2, err)
	}

	if _, err := b.GetOrder(ctx, "sim", "sim-nonexistent"); err == nil {
		t.Fatal("expected error for unknown orderID")
	}
}

func TestSimBroker_RegularMarketHoursOnly_And_OptionBPGuard(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	preMarket := time.Date(2026, 5, 4, 4, 0, 0, 0, loc)
	regHours := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	afterHours := time.Date(2026, 5, 4, 16, 5, 0, 0, loc)

	shortPut := "SPY   260508P00500000"
	longPut := "SPY   260508P00495000"
	shortCall := "SPY   260508C00520000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 505.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-08": {
				{Symbol: shortPut, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: "2026-05-08", Bid: 2.00, Ask: 2.10},
				{Symbol: longPut, Underlying: "SPY", OptionType: "put", Strike: 495, ExpirationDate: "2026-05-08", Bid: 1.00, Ask: 1.10},
				{Symbol: shortCall, Underlying: "SPY", OptionType: "call", Strike: 520, ExpirationDate: "2026-05-08", Bid: 1.50, Ask: 1.60},
			},
		},
	}

	clock := NewClock(preMarket)
	// Initial cash = $500 (enough for 1x $500 wide bull put spread, NOT enough for a $50,000 CSP or 2x spreads).
	b := New(clock, md, Config{
		InitialCash: 500,
		InitialPositions: []broker.Position{
			{Symbol: "SPY", Quantity: 100, CostBasis: 50000, DateAcquired: "2026-05-01"},
		},
	})

	// 1) Naked CSP requiring $50,000 collateral must be rejected by PlaceOrder BP guard.
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     2.00,
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1}},
	}); err == nil {
		t.Fatal("expected PlaceOrder to reject $50,000 CSP when OptionBP is $500")
	}

	// 2) Covered call against 100 held SPY shares requires $0 extra cash collateral -> allowed!
	ccOrd, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "market",
		Duration:  "day",
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: shortCall, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("expected covered call to pass BP check, got: %v", err)
	}

	// 3) 1x $500-wide bull put spread fits within $500 OptionBP -> allowed!
	spreadOrd, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.90,
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("expected 1x $500 bull put spread to pass BP check, got: %v", err)
	}

	// 4) Pre-market Step at 04:00 ET must NOT fill resting orders!
	changed, err := b.Step(ctx, preMarket)
	if err != nil || changed {
		t.Fatalf("expected no pre-market fills at 04:00 ET, got changed=%v err=%v", changed, err)
	}

	// 5) Regular-hours Step at 10:00 ET fills both orders!
	clock.Set(regHours)
	changed, err = b.Step(ctx, regHours)
	if err != nil || !changed {
		t.Fatalf("expected regular-hours fills at 10:00 ET, got changed=%v err=%v", changed, err)
	}
	gotCC, _ := b.GetOrder(ctx, "sim", ccOrd.ID)
	gotSpread, _ := b.GetOrder(ctx, "sim", spreadOrd.ID)
	if gotCC.Status != "filled" || gotSpread.Status != "filled" {
		t.Fatalf("expected both orders filled at 10:00 ET, got cc=%s spread=%s", gotCC.Status, gotSpread.Status)
	}

	// 6) With $500 reserved + $245 credit received -> OptionBP = $245. A second $500 spread must be rejected,
	//    while a closing order on the open spread MUST be allowed even if OptionBP < close cost!
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     0.90,
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
		},
	}); err == nil {
		t.Fatal("expected 2nd $500 spread to be rejected when remaining OptionBP is $245")
	}

	// Submit closing order after-hours (16:05 ET): PlaceOrder succeeds, but Step at 16:05 ET must NOT fill after-hours!
	clock.Set(afterHours)
	closeOrd, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "gtc",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("closing order must bypass opening BP check: %v", err)
	}
	changed, err = b.Step(ctx, afterHours)
	if err != nil || changed {
		t.Fatalf("expected no after-hours fills at 16:05 ET, got changed=%v err=%v", changed, err)
	}
	gotClose, _ := b.GetOrder(ctx, "sim", closeOrd.ID)
	if gotClose.Status != "open" {
		t.Fatalf("expected after-hours order to stay open until next regular session, got %s", gotClose.Status)
	}
}

func TestBroker_PeakCollateralIntradayAcrossStructures(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation("America/New_York")
	tOpen := time.Date(2026, 6, 15, 10, 0, 0, 0, loc)
	tClose := time.Date(2026, 6, 15, 14, 0, 0, 0, loc)
	tEOD := time.Date(2026, 6, 15, 16, 0, 0, 0, loc)

	shortPut := "SPY260615P00500000"
	longPut := "SPY260615P00495000"
	shortCall := "SPY260615C00520000"
	longCall := "SPY260615C00525000"
	longSingle := "SPY260615C00510000"

	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 510},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-06-15": {
				{Symbol: shortPut, OptionType: "put", Strike: 500, Bid: 1.50, Ask: 1.50},
				{Symbol: longPut, OptionType: "put", Strike: 495, Bid: 0.50, Ask: 0.50},
				{Symbol: shortCall, OptionType: "call", Strike: 520, Bid: 0.60, Ask: 0.60},
				{Symbol: longCall, OptionType: "call", Strike: 525, Bid: 0.20, Ask: 0.20},
				{Symbol: longSingle, OptionType: "call", Strike: 510, Bid: 2.50, Ask: 2.50},
			},
		},
	}

	// 1) Credit spread opened and closed intraday (0DTE): EOD OptionBP == Cash, but PeakCollateral must capture $400 ($500 width - $100 credit).
	clock := NewClock(tOpen)
	b := New(clock, md, Config{InitialCash: 100000, CommissionPerContract: 0})
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.00,
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder credit spread: %v", err)
	}
	if _, err := b.Step(ctx, tOpen); err != nil {
		t.Fatalf("Step open: %v", err)
	}
	clock.Set(tClose)
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder close spread: %v", err)
	}
	if _, err := b.Step(ctx, tClose); err != nil {
		t.Fatalf("Step close: %v", err)
	}
	b.RecordEquityPoint(ctx, tEOD)
	if got := b.Summary(ctx).PeakCollateral; math.Abs(got-400) > 1e-6 {
		t.Fatalf("credit spread PeakCollateral = %.2f, want 400.00", got)
	}

	// 2) Iron Condor (5-wide both sides, $1.40 total credit -> $500 - $140 = $360).
	clock2 := NewClock(tOpen)
	b2 := New(clock2, md, Config{InitialCash: 100000, CommissionPerContract: 0})
	if _, err := b2.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.40,
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: shortCall, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longCall, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder IC: %v", err)
	}
	if _, err := b2.Step(ctx, tOpen); err != nil {
		t.Fatalf("Step IC: %v", err)
	}
	if got := b2.Summary(ctx).PeakCollateral; math.Abs(got-360) > 1e-6 {
		t.Fatalf("iron condor PeakCollateral = %.2f, want 360.00", got)
	}

	// 3) Long Call ($2.50 debit -> $250 deployed capital).
	clock3 := NewClock(tOpen)
	b3 := New(clock3, md, Config{InitialCash: 100000, CommissionPerContract: 0})
	if _, err := b3.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_open", OptionSymbol: longSingle, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder long call: %v", err)
	}
	if _, err := b3.Step(ctx, tOpen); err != nil {
		t.Fatalf("Step long call: %v", err)
	}
	if got := b3.Summary(ctx).PeakCollateral; math.Abs(got-250) > 1e-6 {
		t.Fatalf("long call PeakCollateral = %.2f, want 250.00", got)
	}
}

func TestSimBroker_ShortStrangleMaxSideCollateralAndPositionMark(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2026, 5, 4, 10, 30, 0, 0, loc)
	t1 := time.Date(2026, 5, 4, 15, 0, 0, 0, loc)
	clock := NewClock(t0)

	putSym := "SPY   260511P00600000"
	callSym := "SPY   260511C00650000"
	md := &mockMarketData{
		quotes: map[string]float64{"SPY": 625.0},
		chains: map[string][]broker.OptionContract{
			"SPY|2026-05-11": {
				{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 600, ExpirationDate: "2026-05-11", Bid: 2.00, Ask: 2.10},
				{Symbol: callSym, Underlying: "SPY", OptionType: "call", Strike: 650, ExpirationDate: "2026-05-11", Bid: 1.50, Ask: 1.60},
			},
		},
	}

	// Put collateral = $60,000, Call collateral = $65,000.
	// Same-expiration Short Strangle must require max($60k, $65k) = $65,000 (fits in $100k cash),
	// NOT $60k + $65k = $125,000.
	b := New(clock, md, Config{InitialCash: 100000, CommissionPerContract: 0})
	if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: putSym, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: callSym, Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("PlaceOrder short strangle should succeed with $100k cash, got err: %v", err)
	}
	if _, err := b.Step(ctx, t0); err != nil {
		t.Fatalf("Step t0: %v", err)
	}

	// Update quotes so both short legs lose value (profit for short strangle).
	md.chains["SPY|2026-05-11"] = []broker.OptionContract{
		{Symbol: putSym, Underlying: "SPY", OptionType: "put", Strike: 600, ExpirationDate: "2026-05-11", Bid: 1.00, Ask: 1.20},
		{Symbol: callSym, Underlying: "SPY", OptionType: "call", Strike: 650, ExpirationDate: "2026-05-11", Bid: 0.70, Ask: 0.90},
	}
	clock.Set(t1)

	positions, err := b.GetPositions(ctx, "sim")
	if err != nil {
		t.Fatalf("GetPositions: %v", err)
	}
	if len(positions) != 2 {
		t.Fatalf("expected 2 open positions, got %d", len(positions))
	}
	var sumUPL float64
	for _, pos := range positions {
		if pos.CurrentPrice <= 0 {
			t.Fatalf("expected non-zero CurrentPrice for %s, got %+v", pos.Symbol, pos)
		}
		if pos.AvgEntryPrice <= 0 {
			t.Fatalf("expected non-zero AvgEntryPrice for %s, got %+v", pos.Symbol, pos)
		}
		if pos.MarketValue == 0 {
			t.Fatalf("expected non-zero MarketValue for %s, got %+v", pos.Symbol, pos)
		}
		sumUPL += pos.UnrealizedPL
	}
	bal := b.Summary(ctx)
	if math.Abs(sumUPL-bal.UnrealizedPL) > 0.05 {
		t.Fatalf("sum(position.UnrealizedPL)=%.2f != Summary.UnrealizedPL=%.2f", sumUPL, bal.UnrealizedPL)
	}
}

func TestSimBroker_CashSettledIndexShortExpiration(t *testing.T) {
	ctx := context.Background()
	loc, _ := time.LoadLocation("America/New_York")
	t0 := time.Date(2026, 5, 11, 10, 0, 0, 0, loc)
	tExp := time.Date(2026, 5, 11, 16, 0, 0, 0, loc)

	t.Run("ITM short XSP put cash-settles without equity assignment", func(t *testing.T) {
		clock := NewClock(t0)
		putSym := "XSP260511P00695000"
		md := &mockMarketData{
			quotes: map[string]float64{"XSP": 696.0},
			chains: map[string][]broker.OptionContract{
				"XSP|2026-05-11": {
					{Symbol: putSym, Underlying: "XSP", OptionType: "put", Strike: 695, ExpirationDate: "2026-05-11", Bid: 2.00, Ask: 2.10},
				},
			},
		}
		b := New(clock, md, Config{InitialCash: 200000, CommissionPerContract: 0})
		if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
			Symbol:    "XSP",
			Class:     "option",
			OrderType: "market",
			Duration:  "day",
			Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: putSym, Quantity: 2}},
		}); err != nil {
			t.Fatalf("PlaceOrder: %v", err)
		}
		if _, err := b.Step(ctx, t0); err != nil {
			t.Fatalf("Step t0: %v", err)
		}

		// Settle ITM: XSP closes at 692.00 (intrinsic = $3.00/sh, 2 contracts => $600 cash out).
		// Entry fill on market sell_to_open is bid $2.00 => +$400 credit => net realized P&L = -$200.
		clock.Set(tExp)
		md.quotes["XSP"] = 692.0
		if _, err := b.Step(ctx, tExp); err != nil {
			t.Fatalf("Step tExp: %v", err)
		}

		positions, err := b.GetPositions(ctx, "sim")
		if err != nil {
			t.Fatalf("GetPositions: %v", err)
		}
		if len(positions) != 0 {
			t.Fatalf("expected 0 positions (no equity shares created), got %+v", positions)
		}

		bal, err := b.GetBalances(ctx, "sim")
		if err != nil {
			t.Fatalf("GetBalances: %v", err)
		}
		if math.Abs(bal.TotalCash-199800.0) > 1e-6 {
			t.Fatalf("TotalCash = %.2f, want 199800.00", bal.TotalCash)
		}

		sum := b.Summary(ctx)
		if sum.Assignments != 0 {
			t.Fatalf("expected Assignments == 0, got %d", sum.Assignments)
		}
		if math.Abs(sum.FinalEquity-199800.0) > 1e-6 {
			t.Fatalf("FinalEquity = %.2f, want 199800.00", sum.FinalEquity)
		}
		if math.Abs(sum.RealizedPL-(-200.0)) > 1e-6 {
			t.Fatalf("RealizedPL = %.2f, want -200.00", sum.RealizedPL)
		}

		var foundSettle bool
		for _, ev := range b.Ledger() {
			if ev.EventType == "assign_put" || ev.EventType == "assign_call" {
				t.Fatalf("unexpected assignment ledger event for cash-settled index: %+v", ev)
			}
			if ev.EventType == "spread_settle" && ev.ContractSymbol == putSym {
				foundSettle = true
				if math.Abs(ev.CashDelta-(-600.0)) > 1e-6 {
					t.Fatalf("spread_settle CashDelta = %.2f, want -600.00", ev.CashDelta)
				}
				if math.Abs(ev.RealizedPLDelta-(-200.0)) > 1e-6 {
					t.Fatalf("spread_settle RealizedPLDelta = %.2f, want -200.00", ev.RealizedPLDelta)
				}
			}
		}
		if !foundSettle {
			t.Fatalf("expected spread_settle ledger event for %s, ledger=%+v", putSym, b.Ledger())
		}
	})

	t.Run("ITM short XSP call cash-settles without equity assignment", func(t *testing.T) {
		clock := NewClock(t0)
		callSym := "XSP260511C00700000"
		md := &mockMarketData{
			quotes: map[string]float64{"XSP": 698.0},
			chains: map[string][]broker.OptionContract{
				"XSP|2026-05-11": {
					{Symbol: callSym, Underlying: "XSP", OptionType: "call", Strike: 700, ExpirationDate: "2026-05-11", Bid: 1.50, Ask: 1.60},
				},
			},
		}
		b := New(clock, md, Config{InitialCash: 100000, CommissionPerContract: 0})
		if _, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
			Symbol:    "XSP",
			Class:     "option",
			OrderType: "market",
			Duration:  "day",
			Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: callSym, Quantity: 1}},
		}); err != nil {
			t.Fatalf("PlaceOrder: %v", err)
		}
		if _, err := b.Step(ctx, t0); err != nil {
			t.Fatalf("Step t0: %v", err)
		}

		// Settle ITM: XSP closes at 702.50 (intrinsic = $2.50/sh, 1 contract => $250 cash out).
		// Entry fill on market sell_to_open is bid $1.50 => +$150 credit => net realized P&L = -$100.
		clock.Set(tExp)
		md.quotes["XSP"] = 702.5
		if _, err := b.Step(ctx, tExp); err != nil {
			t.Fatalf("Step tExp: %v", err)
		}

		positions, err := b.GetPositions(ctx, "sim")
		if err != nil {
			t.Fatalf("GetPositions: %v", err)
		}
		if len(positions) != 0 {
			t.Fatalf("expected 0 positions (no equity shares created), got %+v", positions)
		}

		bal, err := b.GetBalances(ctx, "sim")
		if err != nil {
			t.Fatalf("GetBalances: %v", err)
		}
		if math.Abs(bal.TotalCash-99900.0) > 1e-6 {
			t.Fatalf("TotalCash = %.2f, want 99900.00", bal.TotalCash)
		}

		sum := b.Summary(ctx)
		if sum.Assignments != 0 {
			t.Fatalf("expected Assignments == 0, got %d", sum.Assignments)
		}
		if math.Abs(sum.FinalEquity-99900.0) > 1e-6 {
			t.Fatalf("FinalEquity = %.2f, want 99900.00", sum.FinalEquity)
		}
		if math.Abs(sum.RealizedPL-(-100.0)) > 1e-6 {
			t.Fatalf("RealizedPL = %.2f, want -100.00", sum.RealizedPL)
		}

		var foundSettle bool
		for _, ev := range b.Ledger() {
			if ev.EventType == "assign_put" || ev.EventType == "assign_call" {
				t.Fatalf("unexpected assignment ledger event for cash-settled index: %+v", ev)
			}
			if ev.EventType == "spread_settle" && ev.ContractSymbol == callSym {
				foundSettle = true
				if math.Abs(ev.CashDelta-(-250.0)) > 1e-6 {
					t.Fatalf("spread_settle CashDelta = %.2f, want -250.00", ev.CashDelta)
				}
				if math.Abs(ev.RealizedPLDelta-(-100.0)) > 1e-6 {
					t.Fatalf("spread_settle RealizedPLDelta = %.2f, want -100.00", ev.RealizedPLDelta)
				}
			}
		}
		if !foundSettle {
			t.Fatalf("expected spread_settle ledger event for %s, ledger=%+v", callSym, b.Ledger())
		}
	})
}

func TestSimBroker_MarketOpeningCreditStructureRejectsNonPositiveCredit(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2025, 4, 7, 10, 30, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "XSP   250407P00500000"
	longPut := "XSP   250407P00495000"
	shortCall := "XSP   250407C00520000"
	longCall := "XSP   250407C00525000"

	md := &mockMarketData{
		quotes: map[string]float64{"XSP": 510.0},
		chains: map[string][]broker.OptionContract{
			"XSP|2025-04-07": {
				// Wide/one-sided quotes: short legs have low/zero bid, long wing has stale $6.00 ask -> raw credit < 0 (would clamp to -$5.00).
				{Symbol: shortPut, Underlying: "XSP", OptionType: "put", Strike: 500, ExpirationDate: "2025-04-07", Bid: 0.00, Ask: 0.10},
				{Symbol: longPut, Underlying: "XSP", OptionType: "put", Strike: 495, ExpirationDate: "2025-04-07", Bid: 0.05, Ask: 6.00},
				{Symbol: shortCall, Underlying: "XSP", OptionType: "call", Strike: 520, ExpirationDate: "2025-04-07", Bid: 0.10, Ask: 0.20},
				{Symbol: longCall, Underlying: "XSP", OptionType: "call", Strike: 525, ExpirationDate: "2025-04-07", Bid: 0.05, Ask: 0.15},
			},
		},
	}

	b := New(clock, md, Config{InitialCash: 100000, CommissionPerContract: 0.35})
	resp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "XSP",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
			{Action: "sell_to_open", OptionSymbol: shortCall, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder IC: %v", err)
	}

	// 1. Negative credit (-$5.00 clamped) must NOT fill.
	if changed, err := b.Step(ctx, t0); err != nil || changed {
		t.Fatalf("expected no fill on negative-credit IC market order, changed=%v err=%v", changed, err)
	}
	ord, _ := b.GetOrder(ctx, "sim", resp.ID)
	if ord.Status != "open" {
		t.Fatalf("expected IC order to remain open on negative credit, got status=%s avgFill=%.2f", ord.Status, ord.AvgFillPrice)
	}

	// 2. Zero credit ($0.00) must NOT fill.
	t1 := t0.Add(time.Minute)
	clock.Set(t1)
	md.chains["XSP|2025-04-07"] = []broker.OptionContract{
		{Symbol: shortPut, Underlying: "XSP", OptionType: "put", Strike: 500, ExpirationDate: "2025-04-07", Bid: 0.15, Ask: 0.20},
		{Symbol: longPut, Underlying: "XSP", OptionType: "put", Strike: 495, ExpirationDate: "2025-04-07", Bid: 0.05, Ask: 0.15},
		{Symbol: shortCall, Underlying: "XSP", OptionType: "call", Strike: 520, ExpirationDate: "2025-04-07", Bid: 0.15, Ask: 0.20},
		{Symbol: longCall, Underlying: "XSP", OptionType: "call", Strike: 525, ExpirationDate: "2025-04-07", Bid: 0.05, Ask: 0.15},
	}
	if changed, err := b.Step(ctx, t1); err != nil || changed {
		t.Fatalf("expected no fill on $0.00-credit IC market order, changed=%v err=%v", changed, err)
	}

	// 3. Positive credit (+$0.40) fills cleanly.
	t2 := t1.Add(time.Minute)
	clock.Set(t2)
	md.chains["XSP|2025-04-07"] = []broker.OptionContract{
		{Symbol: shortPut, Underlying: "XSP", OptionType: "put", Strike: 500, ExpirationDate: "2025-04-07", Bid: 0.35, Ask: 0.40},
		{Symbol: longPut, Underlying: "XSP", OptionType: "put", Strike: 495, ExpirationDate: "2025-04-07", Bid: 0.10, Ask: 0.15},
		{Symbol: shortCall, Underlying: "XSP", OptionType: "call", Strike: 520, ExpirationDate: "2025-04-07", Bid: 0.35, Ask: 0.40},
		{Symbol: longCall, Underlying: "XSP", OptionType: "call", Strike: 525, ExpirationDate: "2025-04-07", Bid: 0.10, Ask: 0.15},
	}
	if changed, err := b.Step(ctx, t2); err != nil || !changed {
		t.Fatalf("expected fill on positive-credit IC market order, changed=%v err=%v", changed, err)
	}
	ord, _ = b.GetOrder(ctx, "sim", resp.ID)
	if ord.Status != "filled" || ord.NetFillCredit == nil || math.Abs(*ord.NetFillCredit-0.40) > 1e-6 {
		t.Fatalf("expected filled at +0.40 credit, got status=%s netCredit=%v", ord.Status, ord.NetFillCredit)
	}

	// 4. Closing the IC at market debit (-$0.60) must still fill cleanly.
	t3 := t2.Add(time.Minute)
	clock.Set(t3)
	closeResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "XSP",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: shortPut, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longPut, Quantity: 1},
			{Action: "buy_to_close", OptionSymbol: shortCall, Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: longCall, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder close IC: %v", err)
	}
	if changed, err := b.Step(ctx, t3); err != nil || !changed {
		t.Fatalf("expected close IC market order to fill, changed=%v err=%v", changed, err)
	}
	closeOrd, _ := b.GetOrder(ctx, "sim", closeResp.ID)
	if closeOrd.Status != "filled" || closeOrd.NetFillCredit == nil || *closeOrd.NetFillCredit >= 0 {
		t.Fatalf("expected close IC filled at debit, got status=%s netCredit=%v", closeOrd.Status, closeOrd.NetFillCredit)
	}

	// 5. Opening a debit vertical spread at market debit must still fill cleanly.
	t4 := t3.Add(time.Minute)
	clock.Set(t4)
	debitResp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "XSP",
		Class:     "multileg",
		OrderType: "market",
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_open", OptionSymbol: shortCall, Quantity: 1}, // buy lower strike 520 call
			{Action: "sell_to_open", OptionSymbol: longCall, Quantity: 1}, // sell higher strike 525 call
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder debit spread: %v", err)
	}
	if changed, err := b.Step(ctx, t4); err != nil || !changed {
		t.Fatalf("expected debit spread market order to fill, changed=%v err=%v", changed, err)
	}
	debitOrd, _ := b.GetOrder(ctx, "sim", debitResp.ID)
	if debitOrd.Status != "filled" || debitOrd.NetFillCredit == nil || *debitOrd.NetFillCredit >= 0 {
		t.Fatalf("expected debit spread filled at debit, got status=%s netCredit=%v", debitOrd.Status, debitOrd.NetFillCredit)
	}
}

func TestSimBroker_LimitOpeningCreditStructureRejectsNonPositiveCredit(t *testing.T) {
	ctx := context.Background()
	loc := nyLocation()
	t0 := time.Date(2025, 4, 9, 13, 30, 0, 0, loc)
	clock := NewClock(t0)

	shortPut := "XSP   250409P00500000"
	longPut := "XSP   250409P00495000"
	md := &mockMarketData{
		quotes: map[string]float64{"XSP": 500},
		chains: map[string][]broker.OptionContract{
			"XSP|2025-04-09": {
				{Symbol: shortPut, Underlying: "XSP", OptionType: "put", Strike: 500, ExpirationDate: "2025-04-09", Bid: 0.10, Ask: 2.00},
				{Symbol: longPut, Underlying: "XSP", OptionType: "put", Strike: 495, ExpirationDate: "2025-04-09", Bid: 0.05, Ask: 3.00},
			},
		},
	}
	b := New(clock, md, Config{InitialCash: 100000, CommissionPerContract: 0.60, Slippage: 0.50})

	resp, err := b.PlaceOrder(ctx, "sim", broker.OrderRequest{
		Symbol:    "XSP",
		Class:     "multileg",
		OrderType: "debit",
		Price:     5.00,
		Duration:  "day",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: shortPut, Quantity: 1},
			{Action: "buy_to_open", OptionSymbol: longPut, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder: %v", err)
	}
	if changed, err := b.Step(ctx, t0); err != nil || changed {
		t.Fatalf("expected debit limit order opening credit spread not to fill, changed=%v err=%v", changed, err)
	}
	ord, _ := b.GetOrder(ctx, "sim", resp.ID)
	if ord.Status == "filled" {
		t.Fatalf("debit limit order opening credit spread must not fill, got %+v", ord)
	}
}
