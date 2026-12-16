package parquet

import (
	"os"
	"path/filepath"
	"testing"

	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/marketdatatest"
)

func TestParquetStore_ContractSuite(t *testing.T) {
	marketdatatest.RunCacheStoreContractSuite(t, func(t *testing.T) marketdata.CacheStore {
		t.Helper()
		s, err := Open(t.TempDir())
		if err != nil {
			t.Fatalf("parquet.Open: %v", err)
		}
		return s
	})
}

func TestParquetStore_OptionDateDirectoryLayoutAndPruning(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatalf("parquet.Open: %v", err)
	}

	if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02", []marketdata.OptionQuote{
		{TsRecvNs: 1, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1, Ask: 1.1},
	}); err != nil {
		t.Fatalf("WriteOptionExpirationQuotes: %v", err)
	}

	expectedPath := filepath.Join(root, "opra", "cbbo-1m", "symbol=SPY", "2026-11", "2026-11-02", "exp=2026-11-02.parquet")
	if _, err := os.Stat(expectedPath); err != nil {
		t.Fatalf("expected parquet file at %s, got err=%v", expectedPath, err)
	}

	res, err := s.DeletePartitions("SPY", "2026-11-02", "2026-11-02")
	if err != nil || res.FilesDeleted != 1 {
		t.Fatalf("DeletePartitions = (%+v, %v), want 1 deleted", res, err)
	}
	if _, err := os.Stat(filepath.Dir(expectedPath)); !os.IsNotExist(err) {
		t.Fatalf("expected empty date directory pruned, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Dir(expectedPath))); !os.IsNotExist(err) {
		t.Fatalf("expected empty month directory pruned, stat err=%v", err)
	}
}

func TestParquetStore_InventoryDTEBuckets(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("parquet.Open: %v", err)
	}

	bar := []marketdata.UnderlyingBar{{TsNs: 1, Open: 570, High: 571, Low: 569, Close: 570.5, Volume: 100}}
	quote := []marketdata.OptionQuote{{TsRecvNs: 1, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1, Ask: 1.1}}

	// 2026-11-02: 0DTE + two weekly exps (DTE=1, DTE=4) + one monthly (DTE=18)
	if _, err := s.WriteUnderlyingBars("SPY", "2026-11-02", bar); err != nil {
		t.Fatalf("WriteUnderlyingBars: %v", err)
	}
	for _, exp := range []string{"2026-11-02", "2026-11-03", "2026-11-06", "2026-11-20"} {
		if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-02", exp, quote); err != nil {
			t.Fatalf("WriteOptionExpirationQuotes(%s): %v", exp, err)
		}
	}

	// 2026-11-03: 0DTE + one 60DTE far-dated exp (no 1-7D on this day -> partial weekly coverage)
	if _, err := s.WriteUnderlyingBars("SPY", "2026-11-03", bar); err != nil {
		t.Fatalf("WriteUnderlyingBars: %v", err)
	}
	for _, exp := range []string{"2026-11-03", "2027-01-02"} {
		if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-03", exp, quote); err != nil {
			t.Fatalf("WriteOptionExpirationQuotes(%s): %v", exp, err)
		}
	}

	// 2026-10-30: underlying only (holiday placeholder, no options)
	if _, err := s.WriteUnderlyingBars("SPY", "2026-10-30", bar); err != nil {
		t.Fatalf("WriteUnderlyingBars: %v", err)
	}

	inv, err := s.Inventory()
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	if len(inv.Symbols) != 1 {
		t.Fatalf("Symbols len = %d, want 1", len(inv.Symbols))
	}
	sym := inv.Symbols[0]
	if sym.MinDTE == nil || *sym.MinDTE != 0 || sym.MaxDTE == nil || *sym.MaxDTE != 60 {
		t.Fatalf("symbol DTE bounds = (%v, %v), want (0, 60)", sym.MinDTE, sym.MaxDTE)
	}
	if len(sym.DTEBuckets) != 4 {
		t.Fatalf("symbol DTEBuckets = %+v, want 4 buckets", sym.DTEBuckets)
	}
	wantBuckets := []struct {
		key      string
		days     int
		expFiles int
	}{
		{"0dte", 2, 2},
		{"1_7dte", 1, 2},
		{"8_45dte", 1, 1},
		{"46p_dte", 1, 1},
	}
	for i, w := range wantBuckets {
		got := sym.DTEBuckets[i]
		if got.Key != w.key || got.Days != w.days || got.ExpFiles != w.expFiles {
			t.Errorf("bucket[%d] = %+v, want key=%s days=%d expFiles=%d", i, got, w.key, w.days, w.expFiles)
		}
	}

	// Verify months sorted descending: 2026-11 then 2026-10
	if len(sym.Months) != 2 || sym.Months[0].Month != "2026-11" || sym.Months[1].Month != "2026-10" {
		t.Fatalf("months = %+v", sym.Months)
	}
	oct := sym.Months[1]
	if oct.MinDTE != nil || oct.MaxDTE != nil || len(oct.DTEBuckets) != 0 {
		t.Fatalf("underlying-only month should have nil DTE bounds and empty buckets, got min=%v max=%v buckets=%+v", oct.MinDTE, oct.MaxDTE, oct.DTEBuckets)
	}
}
