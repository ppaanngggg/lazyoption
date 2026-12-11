package marketdata

import (
	"context"
	"testing"
	"time"

	"lazyoption/internal/broker/sim"
)

// RunCacheStoreContractSuite verifies every method and invariant of a CacheStore implementation.
func RunCacheStoreContractSuite(t *testing.T, newStore func(t *testing.T) CacheStore) {
	t.Helper()

	t.Run("WriteReadAndExistence", func(t *testing.T) {
		cs := newStore(t)
		loc := NYLocation()
		t0930 := time.Date(2026, 11, 2, 9, 30, 0, 0, loc)
		t1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc)

		if cs.HasUnderlying("SPY", "2026-11-02") || cs.HasOptionOI("SPY", "2026-11-02") || cs.HasOptionExpiration("SPY", "2026-11-02", "2026-11-02") {
			t.Fatal("fresh store reported existing partitions")
		}

		sz1, err := cs.WriteUnderlyingBars("SPY", "2026-11-02", []UnderlyingBar{
			{Symbol: "SPY", TsNs: t0930.UnixNano(), Open: 580, High: 581, Low: 579, Close: 580.5, Volume: 100},
			{Symbol: "SPY", TsNs: t1000.UnixNano(), Open: 580.5, High: 582, Low: 580, Close: 581.5, Volume: 200},
		})
		if err != nil || sz1 <= 0 {
			t.Fatalf("WriteUnderlyingBars = (%d, %v)", sz1, err)
		}
		sz2, err := cs.WriteOptionOI("SPY", "2026-11-02", []OptionOI{
			{Underlying: "SPY", RawSymbol: "SPY   261102P00570000", TradeDate: "2026-11-02", OpenInterest: 450},
		})
		if err != nil || sz2 <= 0 {
			t.Fatalf("WriteOptionOI = (%d, %v)", sz2, err)
		}
		sz3, err := cs.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02", []OptionQuote{
			{Underlying: "SPY", Expiration: "2026-11-02", TsNs: t1000.UnixNano(), RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1.1, Ask: 1.2},
		})
		if err != nil || sz3 <= 0 {
			t.Fatalf("WriteOptionExpirationQuotes = (%d, %v)", sz3, err)
		}

		if !cs.HasUnderlying("SPY", "2026-11-02") || !cs.HasOptionOI("SPY", "2026-11-02") || !cs.HasOptionExpiration("SPY", "2026-11-02", "2026-11-02") {
			t.Fatal("expected partitions to exist after writes")
		}

		bars, err := cs.ReadUnderlyingBars("SPY", "2026-11-02")
		if err != nil || len(bars) != 2 {
			t.Fatalf("ReadUnderlyingBars = (%d, %v), want 2", len(bars), err)
		}
		ois, err := cs.ReadOptionOI("SPY", "2026-11-02")
		if err != nil || len(ois) != 1 || ois[0].OpenInterest != 450 {
			t.Fatalf("ReadOptionOI = (%+v, %v)", ois, err)
		}
		exps, err := cs.ListOptionExpirations("SPY", "2026-11-02")
		if err != nil || len(exps) != 1 || exps[0] != "2026-11-02" {
			t.Fatalf("ListOptionExpirations = (%+v, %v)", exps, err)
		}
		quotes, err := cs.ReadOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02")
		if err != nil || len(quotes) != 1 || quotes[0].Strike != 570 {
			t.Fatalf("ReadOptionExpirationQuotes = (%+v, %v)", quotes, err)
		}

		// ReplayProvider integration & no-lookahead check
		clock := sim.NewClock(t0930.Add(time.Minute))
		prov := NewReplayProvider(cs, clock)
		intraday, err := prov.GetIntradayBars(context.Background(), "SPY", t0930, t1000.Add(time.Minute))
		if err != nil || len(intraday) != 1 {
			t.Fatalf("GetIntradayBars early = (%d, %v), want 1 (no lookahead)", len(intraday), err)
		}
		clock.Set(t1000)
		chain, err := prov.GetOptionChain(context.Background(), "SPY", "2026-11-02")
		if err != nil || len(chain) != 1 || chain[0].OpenInterest != 450 {
			t.Fatalf("GetOptionChain = (%+v, %v)", chain, err)
		}
	})

	t.Run("InventoryDeleteAndClear", func(t *testing.T) {
		cs := newStore(t)
		loc := NYLocation()
		tJan := time.Date(2026, 1, 2, 10, 0, 0, 0, loc).UnixNano()
		tNov := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

		for _, tc := range []struct {
			date string
			ts   int64
		}{{"2026-01-02", tJan}, {"2026-11-02", tNov}} {
			_, _ = cs.WriteUnderlyingBars("SPY", tc.date, []UnderlyingBar{{Symbol: "SPY", TsNs: tc.ts, Close: 580}})
			_, _ = cs.WriteOptionOI("SPY", tc.date, []OptionOI{{Underlying: "SPY", RawSymbol: "SPY   261102P00570000", TradeDate: tc.date, OpenInterest: 100}})
			_, _ = cs.WriteOptionExpirationQuotes("SPY", tc.date, tc.date, []OptionQuote{{Underlying: "SPY", Expiration: tc.date, TsNs: tc.ts, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1, Ask: 1.1}})
		}

		inv, err := cs.Inventory()
		if err != nil || inv.TotalSymbols != 1 || inv.TotalCompleteDays != 2 || len(inv.Symbols[0].CoverageRanges) != 2 {
			t.Fatalf("Inventory = (%+v, %v)", inv, err)
		}

		delRes, err := cs.DeletePartitions("SPY", "2026-01-01", "2026-01-31")
		if err != nil || delRes.FilesDeleted != 3 {
			t.Fatalf("DeletePartitions Jan = (%+v, %v), want 3", delRes, err)
		}
		st, err := cs.Stats()
		if err != nil || !st.Exists || st.MinDate != "2026-11-02" || st.MaxDate != "2026-11-02" {
			t.Fatalf("Stats after partial delete = (%+v, %v)", st, err)
		}

		if err := cs.Clear(); err != nil {
			t.Fatalf("Clear: %v", err)
		}
		stAfter, err := cs.Stats()
		if err != nil || stAfter.Exists {
			t.Fatalf("Stats after Clear = (%+v, %v), want Exists=false", stAfter, err)
		}
	})
}
