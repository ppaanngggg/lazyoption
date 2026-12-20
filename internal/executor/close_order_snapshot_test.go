package executor

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestCloseOrderLegsUseCurrentMarketSnapshot(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)

	const expiry = "2026-12-18"
	const contract = "SPY261218P00500000"

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name: "Close snapshot TP", Structure: "csp",
		Spec: engine.StrategySpec{
			Symbols: []string{"SPY"},
			Exits:   []engine.ExitRuleSpec{{Name: "TP", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.5}, OrderType: "market"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}
	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name, Symbol: "SPY", Structure: "csp",
		Expiration: expiry, OpenQuantity: 1, RemainingQuantity: 1,
		EntryCredit: 1.00, Status: "open",
		Legs: []store.SignalLegRecord{{
			Action: "sell", OptionType: "put", ContractSymbol: contract, Strike: 500,
			Expiration: expiry, Quantity: 1,
			Bid: 3.00, Ask: 3.10, Mid: 3.05, Delta: -0.90, Theta: -0.50, IV: 0.90,
			OpenInterest: 1, Volume: 1, SpreadPct: 0.10,
		}},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}

	// Current close-time quote is much lower than the opening snapshot and triggers TP.
	mock.positions = []broker.Position{{Symbol: contract, Quantity: -1}}
	mock.quotes["SPY"] = 500
	mock.chains["SPY|"+expiry] = []broker.OptionContract{{
		Symbol: contract, Underlying: "SPY", OptionType: "put", Strike: 500, ExpirationDate: expiry,
		Bid: 0.40, Ask: 0.50, Volume: 123, OpenInterest: 456, MinPriceIncrement: 0.05,
	}}

	res, stillOpen, err := exec.SuperviseTradeGroup(ctx, tg.ID)
	if err != nil {
		t.Fatalf("SuperviseTradeGroup: %v", err)
	}
	if !stillOpen || res.ExitsTriggered != 1 {
		t.Fatalf("expected TP close order (stillOpen=%v exits=%d), got res=%+v", stillOpen, res.ExitsTriggered, res)
	}

	orders, err := st.ListTradeOrders(store.TradeOrderFilter{TradeGroupID: &tg.ID})
	if err != nil || len(orders) != 1 {
		t.Fatalf("ListTradeOrders: orders=%d err=%v", len(orders), err)
	}
	ord := orders[0]
	if ord.OrderIntent != "close" || len(ord.Legs) != 1 {
		t.Fatalf("expected one close order with one leg, got intent=%q legs=%d", ord.OrderIntent, len(ord.Legs))
	}
	leg := ord.Legs[0]
	if leg.Action != "buy_to_close" {
		t.Fatalf("leg action = %q, want buy_to_close", leg.Action)
	}
	if math.Abs(leg.Bid-0.40) > 1e-9 || math.Abs(leg.Ask-0.50) > 1e-9 || math.Abs(leg.Mid-0.45) > 1e-9 {
		t.Fatalf("close leg quotes not refreshed: bid=%.4f ask=%.4f mid=%.4f", leg.Bid, leg.Ask, leg.Mid)
	}
	if math.Abs(leg.SpreadPct-(0.10/0.45)) > 1e-9 {
		t.Fatalf("spread_pct = %.6f, want %.6f", leg.SpreadPct, 0.10/0.45)
	}
	if leg.Volume != 123 || leg.OpenInterest != 456 || math.Abs(leg.MinPriceIncrement-0.05) > 1e-9 {
		t.Fatalf("close leg metadata not refreshed: vol=%d oi=%d minInc=%.4f", leg.Volume, leg.OpenInterest, leg.MinPriceIncrement)
	}
	if math.Abs(leg.Delta-(-0.90)) < 1e-6 || math.Abs(leg.IV-0.90) < 1e-6 || leg.IV <= 0 {
		t.Fatalf("close leg Greeks/IV not recomputed: delta=%.6f iv=%.6f theta=%.6f", leg.Delta, leg.IV, leg.Theta)
	}
}

func TestComputeTradeGroupCloseCostRejectsCrossedQuote(t *testing.T) {
	tg := store.TradeGroupRecord{
		Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2025-04-08",
		Legs: []store.SignalLegRecord{
			{Action: "sell", OptionType: "put", ContractSymbol: "SPY   250408P00499000", Strike: 499, Expiration: "2025-04-08", Quantity: 1},
			{Action: "buy", OptionType: "put", ContractSymbol: "SPY   250408P00489000", Strike: 489, Expiration: "2025-04-08", Quantity: 1},
		},
	}
	chain := []broker.OptionContract{
		{Symbol: "SPY   250408P00499000", OptionType: "put", Strike: 499, ExpirationDate: "2025-04-08", Bid: 16.39, Ask: 16.82},
		{Symbol: "SPY   250408P00489000", OptionType: "put", Strike: 489, ExpirationDate: "2025-04-08", Bid: 11.30, Ask: 11.27},
	}
	if _, _, ok := computeTradeGroupCloseCostAt(tg, chain, time.Date(2025, 4, 7, 9, 31, 0, 0, time.UTC)); ok {
		t.Fatal("expected crossed quote to be rejected as unavailable")
	}
}

func TestApplyCloseOrderContractSnapshot_ClearsStaleGreeks(t *testing.T) {
	leg := store.SignalLegRecord{
		Action: "buy_to_close", OptionType: "put", ContractSymbol: "SPY261218P00500000", Strike: 500,
		Expiration: "2026-12-18", Quantity: 1,
		Bid: 3.00, Ask: 3.10, Mid: 3.05, Delta: -0.90, Theta: -0.50, IV: 0.90,
		OpenInterest: 100, Volume: 50, SpreadPct: 0.03,
	}
	applyCloseOrderContractSnapshot(&leg, broker.OptionContract{
		Symbol: "SPY261218P00500000", Bid: 0.01, Ask: 0.02, OpenInterest: 120, Volume: 80,
		// Greeks intentionally zero (e.g. missing spot or zero IV on deep OTM wing).
	})
	if math.Abs(leg.Bid-0.01) > 1e-9 || math.Abs(leg.Ask-0.02) > 1e-9 {
		t.Fatalf("expected updated quotes 0.01/0.02, got %.4f/%.4f", leg.Bid, leg.Ask)
	}
	if leg.Delta != 0 || leg.Theta != 0 || leg.IV != 0 {
		t.Fatalf("expected zeroed Greeks when current snapshot has none, got delta=%.4f theta=%.4f iv=%.4f", leg.Delta, leg.Theta, leg.IV)
	}
}

func TestCloseOrderLegsClearOpeningSnapshotWhenQuoteUnavailable(t *testing.T) {
	ctx := context.Background()
	st, exec, mock, nowPtr := setupSupervisorTest(t, false)
	*nowPtr = time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)

	const expiry = "2026-12-18"
	const contract = "SPY261218P00500000"
	tg, err := st.CreateTradeGroup(store.TradeGroupRecord{
		Symbol: "SPY", Structure: "csp", Expiration: expiry,
		OpenQuantity: 1, RemainingQuantity: 1, EntryCredit: 1.00, Status: "open",
		Legs: []store.SignalLegRecord{{
			LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: contract, Strike: 500,
			Expiration: expiry, Quantity: 1, MinPriceIncrement: 0.05,
			Bid: 3.00, Ask: 3.10, Mid: 3.05, Delta: -0.90, Theta: -0.50, IV: 0.90,
			OpenInterest: 12, Volume: 34, SpreadPct: 0.032,
		}},
	})
	if err != nil {
		t.Fatalf("CreateTradeGroup: %v", err)
	}
	// No option chain / quote available for contract.
	mock.positions = []broker.Position{{Symbol: contract, Quantity: -1}}
	mock.chains = map[string][]broker.OptionContract{}

	ord, err := exec.CloseTradeGroup(ctx, tg.ID, CloseTradeGroupOptions{
		Quantity: 1, OrderType: "market", TriggerSource: "manual",
	})
	if err != nil {
		t.Fatalf("CloseTradeGroup: %v", err)
	}
	if len(ord.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(ord.Legs))
	}
	leg := ord.Legs[0]
	if leg.Action != "buy_to_close" || leg.ContractSymbol != contract || leg.Strike != 500 || leg.Expiration != expiry || leg.Quantity != 1 {
		t.Fatalf("identity fields damaged: %+v", leg)
	}
	if leg.Bid != 0 || leg.Ask != 0 || leg.Mid != 0 || leg.SpreadPct != 0 || leg.OpenInterest != 0 || leg.Volume != 0 || leg.Delta != 0 || leg.Theta != 0 || leg.IV != 0 {
		t.Fatalf("stale opening snapshot leaked onto close order leg: %+v", leg)
	}
}
