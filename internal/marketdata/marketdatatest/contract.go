package marketdatatest

import (
	"context"
	"testing"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
)

// RunCacheStoreContractSuite verifies every method and invariant of a CacheStore implementation.
func RunCacheStoreContractSuite(t *testing.T, newStore func(t *testing.T) marketdata.CacheStore) {
	t.Helper()

	t.Run("WriteReadAndExistence", func(t *testing.T) {
		cs := newStore(t)
		loc := marketdata.NYLocation()
		t0930 := time.Date(2026, 11, 2, 9, 30, 0, 0, loc)
		t1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc)

		if cs.HasUnderlying("SPY", "2026-11-02") || cs.HasOptionDefinitions("SPY", "2026-11-02") || cs.HasOptionExpiration("SPY", "2026-11-02", "2026-11-02") {
			t.Fatal("fresh store reported existing partitions")
		}

		sz1, err := cs.WriteUnderlyingBars("SPY", "2026-11-02", []marketdata.UnderlyingBar{
			{TsNs: t0930.UnixNano(), Open: 580, High: 581, Low: 579, Close: 580.5, Volume: 100},
			{TsNs: t1000.UnixNano(), Open: 580.5, High: 582, Low: 580, Close: 581.5, Volume: 200},
		})
		if err != nil || sz1 <= 0 {
			t.Fatalf("WriteUnderlyingBars = (%d, %v)", sz1, err)
		}
		szDef, err := cs.WriteOptionDefinitions("SPY", "2026-11-02", []marketdata.OptionDefinition{
			{
				RawSymbol:          "SPY   261102P00570000",
				InstrumentID:       1001,
				Expiration:         "2026-11-02",
				OptionType:         "put",
				Strike:             570,
				ContractMultiplier: 100,
				MinPriceIncrement:  0.01,
			},
			{
				RawSymbol:          "SPY   261218P00570000",
				InstrumentID:       1002,
				Expiration:         "2026-12-18",
				OptionType:         "put",
				Strike:             570,
				ContractMultiplier: 100,
				MinPriceIncrement:  0.01,
			},
		})
		if err != nil || szDef <= 0 {
			t.Fatalf("WriteOptionDefinitions = (%d, %v)", szDef, err)
		}
		sz3, err := cs.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02", []marketdata.OptionQuote{
			{TsRecvNs: t0930.UnixNano(), TsEventNs: t0930.UnixNano() - 5_000_000_000, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 0.9, Ask: 1.0, BidSize: 42, AskSize: 55, Last: 0.95, LastSize: 3, Side: "B", Flags: 128},
			{TsRecvNs: t1000.UnixNano(), TsEventNs: t1000.UnixNano() - 2_000_000_000, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1.1, Ask: 1.2, BidSize: 80, AskSize: 64, Last: 1.15, LastSize: 7, Side: "A", Flags: 128},
		})
		if err != nil || sz3 <= 0 {
			t.Fatalf("WriteOptionExpirationQuotes = (%d, %v)", sz3, err)
		}

		if !cs.HasUnderlying("SPY", "2026-11-02") || !cs.HasOptionDefinitions("SPY", "2026-11-02") || !cs.HasOptionExpiration("SPY", "2026-11-02", "2026-11-02") {
			t.Fatal("expected partitions to exist after writes")
		}

		bars, err := cs.ReadUnderlyingBars("SPY", "2026-11-02")
		if err != nil || len(bars) != 2 {
			t.Fatalf("ReadUnderlyingBars = (%d, %v), want 2", len(bars), err)
		}
		defs, err := cs.ReadOptionDefinitions("SPY", "2026-11-02")
		if err != nil || len(defs) != 2 || defs[0].RawSymbol != "SPY   261102P00570000" || defs[0].InstrumentID != 1001 || defs[0].ContractMultiplier != 100 || defs[0].MinPriceIncrement != 0.01 {
			t.Fatalf("ReadOptionDefinitions = (%+v, %v)", defs, err)
		}
		exps, err := cs.ListOptionExpirations("SPY", "2026-11-02")
		if err != nil || len(exps) != 1 || exps[0] != "2026-11-02" {
			t.Fatalf("ListOptionExpirations = (%+v, %v)", exps, err)
		}
		quotes, err := cs.ReadOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02")
		if err != nil || len(quotes) != 2 || quotes[0].Strike != 570 || quotes[0].BidSize != 42 || quotes[0].AskSize != 55 || quotes[0].LastSize != 3 || quotes[0].Side != "B" || quotes[0].Flags != 128 {
			t.Fatalf("ReadOptionExpirationQuotes = (%+v, %v)", quotes, err)
		}

		tsList, err := cs.ListTimestamps(t0930.Add(-time.Minute), t1000.Add(time.Minute))
		if err != nil || len(tsList) != 2 {
			t.Fatalf("ListTimestamps = (%d, %v), want 2", len(tsList), err)
		}

		// ReplayProvider integration, monotonic cursor, backward-clock reset & no-lookahead check
		clock := domain.NewClock(t0930.Add(time.Minute))
		prov := marketdata.NewReplayProvider(cs, clock)
		intraday, err := prov.GetIntradayBars(context.Background(), "SPY", t0930, t1000.Add(time.Minute))
		if err != nil || len(intraday) != 1 {
			t.Fatalf("GetIntradayBars early = (%d, %v), want 1 (no lookahead)", len(intraday), err)
		}
		earlyChain, err := prov.GetOptionChain(context.Background(), "SPY", "2026-11-02")
		if err != nil || len(earlyChain) != 1 || earlyChain[0].Bid != 0.9 {
			t.Fatalf("GetOptionChain early = (%+v, %v), want bid=0.9", earlyChain, err)
		}
		clock.Set(t1000)
		chain, err := prov.GetOptionChain(context.Background(), "SPY", "2026-11-02")
		if err != nil || len(chain) != 1 || chain[0].Strike != 570 || chain[0].Bid != 1.1 || chain[0].BidSize != 80 || chain[0].AskSize != 64 || chain[0].Volume != 7 {
			t.Fatalf("GetOptionChain = (%+v, %v), want bid=1.1 bidSz=80 askSz=64 vol=7", chain, err)
		}
		// Moving clock backwards resets the cursor and never leaks future quotes.
		clock.Set(t0930)
		rewoundChain, err := prov.GetOptionChain(context.Background(), "SPY", "2026-11-02")
		if err != nil || len(rewoundChain) != 1 || rewoundChain[0].Bid != 0.9 {
			t.Fatalf("GetOptionChain rewound = (%+v, %v), want bid=0.9", rewoundChain, err)
		}
	})

	t.Run("InventoryDeleteAndClear", func(t *testing.T) {
		cs := newStore(t)
		loc := marketdata.NYLocation()
		tJan := time.Date(2026, 1, 2, 10, 0, 0, 0, loc).UnixNano()
		tNov := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

		for _, tc := range []struct {
			date string
			ts   int64
		}{{"2026-01-02", tJan}, {"2026-11-02", tNov}} {
			_, _ = cs.WriteUnderlyingBars("SPY", tc.date, []marketdata.UnderlyingBar{{TsNs: tc.ts, Close: 580}})
			_, _ = cs.WriteOptionExpirationQuotes("SPY", tc.date, tc.date, []marketdata.OptionQuote{{TsRecvNs: tc.ts, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1, Ask: 1.1}})
		}

		inv, err := cs.Inventory()
		if err != nil || inv.TotalSymbols != 1 || inv.TotalCompleteDays != 2 || len(inv.Symbols[0].CoverageRanges) != 2 {
			t.Fatalf("Inventory = (%+v, %v)", inv, err)
		}

		delRes, err := cs.DeletePartitions("SPY", "2026-01-01", "2026-01-31")
		if err != nil || delRes.FilesDeleted != 2 {
			t.Fatalf("DeletePartitions Jan = (%+v, %v), want 2", delRes, err)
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
