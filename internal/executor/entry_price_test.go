package executor

import (
	"math"
	"testing"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func TestLimitEntryPriceUsesConcessionNotValuationMode(t *testing.T) {
	sig := store.SignalRecord{
		Symbol:    "SPY",
		Structure: "bull_put_spread",
		NetCredit: 0.80, // natural valuation snapshot
		Legs: []store.SignalLegRecord{
			{Action: "sell", ContractSymbol: "SPY261219P00500000", Quantity: 1, Bid: 2.00, Ask: 2.20, Mid: 2.10},
			{Action: "buy", ContractSymbol: "SPY261219P00490000", Quantity: 1, Bid: 1.00, Ask: 1.20, Mid: 1.10},
		},
	}

	reqMid := buildOrderRequestForEntry(sig, 1, engine.EntrySpec{
		OrderType:       "limit",
		ValuationMode:   engine.ValuationNatural,
		PriceConcession: 0,
	}, "day", 1, true)
	if reqMid.OrderType != "credit" || math.Abs(reqMid.Price-1.00) > 1e-9 {
		t.Fatalf("limit concession=0: got type=%q price=%.4f, want credit/1.0000", reqMid.OrderType, reqMid.Price)
	}

	reqHalf := buildOrderRequestForEntry(sig, 1, engine.EntrySpec{
		OrderType:       "limit",
		ValuationMode:   engine.ValuationNatural,
		PriceConcession: 0.5,
	}, "day", 1, true)
	if reqHalf.OrderType != "credit" || math.Abs(reqHalf.Price-0.90) > 1e-9 {
		t.Fatalf("limit concession=0.5: got type=%q price=%.4f, want credit/0.9000", reqHalf.OrderType, reqHalf.Price)
	}

	reqMarket := buildOrderRequestForEntry(sig, 1, engine.EntrySpec{
		OrderType:     "market",
		ValuationMode: engine.ValuationNatural,
	}, "day", 1, true)
	if reqMarket.OrderType != "market" || reqMarket.Price != 0 {
		t.Fatalf("market: got type=%q price=%.4f, want market/0", reqMarket.OrderType, reqMarket.Price)
	}
}

func TestLimitEntryOrderCredit_GuardsInvalidQuotesAndSignFlip(t *testing.T) {
	// 1. Crossed quote must fall back to sig.NetCredit instead of pricing off inverted book.
	crossed := store.SignalRecord{
		Symbol:    "SPY",
		Structure: "bull_put_spread",
		NetCredit: 0.45,
		Legs: []store.SignalLegRecord{
			{Action: "sell", ContractSymbol: "SPY261219P00500000", Quantity: 1, Bid: 2.20, Ask: 2.00},
			{Action: "buy", ContractSymbol: "SPY261219P00490000", Quantity: 1, Bid: 1.00, Ask: 1.20},
		},
	}
	reqCrossed := buildOrderRequestForEntry(crossed, 1, engine.EntrySpec{OrderType: "limit", PriceConcession: 0.5}, "day", 1, true)
	if reqCrossed.OrderType != "credit" || math.Abs(reqCrossed.Price-0.45) > 1e-9 {
		t.Fatalf("crossed quote: got %s/%.4f, want fallback credit/0.4500", reqCrossed.OrderType, reqCrossed.Price)
	}

	// 2. Non-finite quote (NaN) must fall back to sig.NetCredit.
	nanSig := store.SignalRecord{
		Symbol:    "SPY",
		Structure: "bull_put_spread",
		NetCredit: 0.45,
		Legs: []store.SignalLegRecord{
			{Action: "sell", ContractSymbol: "SPY261219P00500000", Quantity: 1, Bid: math.NaN(), Ask: 2.00},
			{Action: "buy", ContractSymbol: "SPY261219P00490000", Quantity: 1, Bid: 1.00, Ask: 1.20},
		},
	}
	reqNaN := buildOrderRequestForEntry(nanSig, 1, engine.EntrySpec{OrderType: "limit"}, "day", 1, true)
	if reqNaN.OrderType != "credit" || math.Abs(reqNaN.Price-0.45) > 1e-9 {
		t.Fatalf("NaN quote: got %s/%.4f, want fallback credit/0.4500", reqNaN.OrderType, reqNaN.Price)
	}

	// 3. Aggressive concession flipping a credit signal into net debit must fall back to sig.NetCredit.
	flipSig := store.SignalRecord{
		Symbol:    "SPY",
		Structure: "bull_put_spread",
		NetCredit: 0.15,
		Legs: []store.SignalLegRecord{
			{Action: "sell", ContractSymbol: "SPY261219P00500000", Quantity: 1, Bid: 1.00, Ask: 1.40},
			{Action: "buy", ContractSymbol: "SPY261219P00490000", Quantity: 1, Bid: 0.90, Ask: 1.20},
		},
	}
	reqFlip := buildOrderRequestForEntry(flipSig, 1, engine.EntrySpec{OrderType: "limit", PriceConcession: 1.0}, "day", 1, true)
	if reqFlip.OrderType != "credit" || math.Abs(reqFlip.Price-0.15) > 1e-9 {
		t.Fatalf("sign flip: got %s/%.4f, want fallback credit/0.1500", reqFlip.OrderType, reqFlip.Price)
	}

	// 4. sell_to_open action must be treated identically to sell.
	stoSig := store.SignalRecord{
		Symbol:    "SPY",
		Structure: "bull_put_spread",
		NetCredit: 0.80,
		Legs: []store.SignalLegRecord{
			{Action: "sell_to_open", ContractSymbol: "SPY261219P00500000", Quantity: 1, Bid: 2.00, Ask: 2.20},
			{Action: "buy_to_open", ContractSymbol: "SPY261219P00490000", Quantity: 1, Bid: 1.00, Ask: 1.20},
		},
	}
	reqSTO := buildOrderRequestForEntry(stoSig, 1, engine.EntrySpec{OrderType: "limit", PriceConcession: 0.5}, "day", 1, true)
	if reqSTO.OrderType != "credit" || math.Abs(reqSTO.Price-0.90) > 1e-9 {
		t.Fatalf("sell_to_open: got %s/%.4f, want credit/0.9000", reqSTO.OrderType, reqSTO.Price)
	}
}
