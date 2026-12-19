package marketdata

import (
	"context"
	"math"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

func TestReplayProvider_SkipsCrossedInvalidOptionQuotes(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1001 := time.Date(2026, 5, 1, 10, 1, 0, 0, loc)
	t1002 := time.Date(2026, 5, 1, 10, 2, 0, 0, loc)

	contractA := "SPY   260501P00490000"
	contractB := "SPY   260501P00500000"
	cache := &memCacheStore{
		quotes: map[string][]OptionQuote{
			"SPY|" + dateStr + "|" + dateStr: {
				{TsRecvNs: t1000.UnixNano(), RawSymbol: contractA, OptionType: "put", Strike: 490, Bid: 1.00, Ask: 1.20},
				{TsRecvNs: t1000.UnixNano(), RawSymbol: contractB, OptionType: "put", Strike: 500, Bid: 2.00, Ask: 1.90}, // crossed
				{TsRecvNs: t1001.UnixNano(), RawSymbol: contractA, OptionType: "put", Strike: 490, Bid: 1.30, Ask: 1.20}, // crossed
				{TsRecvNs: t1002.UnixNano(), RawSymbol: contractA, OptionType: "put", Strike: 490, Bid: 1.10, Ask: 1.25},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(t1000)
	prov := NewReplayProvider(cache, clock)

	chain, err := prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 1 || chain[0].Symbol != contractA {
		t.Fatalf("at 10:00 expected only valid contractA, got %+v err=%v", chain, err)
	}

	// Invalid crossed snapshot must be skipped, leaving the previous valid quote in place.
	clock.Set(t1001)
	got, err := prov.GetOptionContracts(ctx, "SPY", dateStr, []string{contractA, contractB})
	if err != nil || len(got) != 1 {
		t.Fatalf("at 10:01 expected only contractA, got %+v err=%v", got, err)
	}
	if math.Abs(got[0].Bid-1.00) > 1e-9 || math.Abs(got[0].Ask-1.20) > 1e-9 {
		t.Fatalf("at 10:01 expected previous valid quote 1.00/1.20, got %.4f/%.4f", got[0].Bid, got[0].Ask)
	}

	// Next valid snapshot updates normally.
	clock.Set(t1002)
	got, err = prov.GetOptionContracts(ctx, "SPY", dateStr, []string{contractA})
	if err != nil || len(got) != 1 || math.Abs(got[0].Bid-1.10) > 1e-9 || math.Abs(got[0].Ask-1.25) > 1e-9 {
		t.Fatalf("at 10:02 expected updated valid quote 1.10/1.25, got %+v err=%v", got, err)
	}
}
