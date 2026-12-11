package parquet

import (
	"os"
	"path/filepath"
	"testing"

	"lazyoption/internal/marketdata"
)

func TestParquetStore_ContractSuite(t *testing.T) {
	marketdata.RunCacheStoreContractSuite(t, func(t *testing.T) marketdata.CacheStore {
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
		{Underlying: "SPY", Expiration: "2026-11-02", TsNs: 1, RawSymbol: "SPY   261102P00570000", OptionType: "put", Strike: 570, Bid: 1, Ask: 1.1},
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
