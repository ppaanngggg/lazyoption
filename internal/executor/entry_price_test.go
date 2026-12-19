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
