package parquet

import (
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
