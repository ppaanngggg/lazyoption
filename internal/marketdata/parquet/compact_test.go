package parquet

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	pq "github.com/parquet-go/parquet-go"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
)

// legacyCacheStoreWrapper wraps *Store while hiding CompactOptionQuoteReader so tests and
// benchmarks can exercise ReplayProvider's legacy ReadOptionExpirationQuotes fallback path.
type legacyCacheStoreWrapper struct {
	s *Store
}

func (w legacyCacheStoreWrapper) Name() string { return w.s.Name() }
func (w legacyCacheStoreWrapper) WriteUnderlyingBars(symbol, date string, rows []marketdata.UnderlyingBar) (int64, error) {
	return w.s.WriteUnderlyingBars(symbol, date, rows)
}
func (w legacyCacheStoreWrapper) WriteOptionDefinitions(symbol, date string, defs []marketdata.OptionDefinition) (int64, error) {
	return w.s.WriteOptionDefinitions(symbol, date, defs)
}
func (w legacyCacheStoreWrapper) WriteOptionExpirationQuotes(symbol, date, expiration string, rows []marketdata.OptionQuote) (int64, error) {
	return w.s.WriteOptionExpirationQuotes(symbol, date, expiration, rows)
}
func (w legacyCacheStoreWrapper) HasUnderlying(symbol, date string) bool {
	return w.s.HasUnderlying(symbol, date)
}
func (w legacyCacheStoreWrapper) HasOptionDefinitions(symbol, date string) bool {
	return w.s.HasOptionDefinitions(symbol, date)
}
func (w legacyCacheStoreWrapper) HasOptionExpiration(symbol, date, expiration string) bool {
	return w.s.HasOptionExpiration(symbol, date, expiration)
}
func (w legacyCacheStoreWrapper) ReadUnderlyingBars(symbol, date string) ([]marketdata.UnderlyingBar, error) {
	return w.s.ReadUnderlyingBars(symbol, date)
}
func (w legacyCacheStoreWrapper) ReadOptionDefinitions(symbol, date string) ([]marketdata.OptionDefinition, error) {
	return w.s.ReadOptionDefinitions(symbol, date)
}
func (w legacyCacheStoreWrapper) ReadOptionExpirationQuotes(symbol, date, expiration string) ([]marketdata.OptionQuote, error) {
	return w.s.ReadOptionExpirationQuotes(symbol, date, expiration)
}
func (w legacyCacheStoreWrapper) ListOptionExpirations(symbol, date string) ([]string, error) {
	return w.s.ListOptionExpirations(symbol, date)
}
func (w legacyCacheStoreWrapper) WriteIndexDailyCloses(series string, rows []marketdata.IndexDailyClose) (int64, error) {
	return w.s.WriteIndexDailyCloses(series, rows)
}
func (w legacyCacheStoreWrapper) ReadIndexDailyCloses(series string) ([]marketdata.IndexDailyClose, error) {
	return w.s.ReadIndexDailyCloses(series)
}
func (w legacyCacheStoreWrapper) ListSymbols() ([]string, error) { return w.s.ListSymbols() }
func (w legacyCacheStoreWrapper) ListTimestamps(from, to time.Time) ([]time.Time, error) {
	return w.s.ListTimestamps(from, to)
}
func (w legacyCacheStoreWrapper) Stats() (marketdata.Stats, error)         { return w.s.Stats() }
func (w legacyCacheStoreWrapper) Inventory() (marketdata.Inventory, error) { return w.s.Inventory() }
func (w legacyCacheStoreWrapper) DeletePartitions(symbol, fromDate, toDate string) (marketdata.DeleteResult, error) {
	return w.s.DeletePartitions(symbol, fromDate, toDate)
}
func (w legacyCacheStoreWrapper) Clear() error                      { return w.s.Clear() }
func (w legacyCacheStoreWrapper) CleanStaleTempFiles() (int, error) { return w.s.CleanStaleTempFiles() }

var _ marketdata.CacheStore = legacyCacheStoreWrapper{}

func generateSyntheticOptionQuotes(nContracts, nMinutes int, baseTime time.Time) []marketdata.OptionQuote {
	rows := make([]marketdata.OptionQuote, 0, nContracts*nMinutes)
	type contractSpec struct {
		sym    string
		opt    string
		strike float64
	}
	contracts := make([]contractSpec, 0, nContracts)
	half := nContracts / 2
	for i := 0; i < half; i++ {
		strike := 450.0 + float64(i)*1.0
		contracts = append(contracts,
			contractSpec{
				sym:    fmt.Sprintf("SPY   261102P%08d", int(strike*1000)),
				opt:    "put",
				strike: strike,
			},
			contractSpec{
				sym:    fmt.Sprintf("SPY   261102C%08d", int(strike*1000)),
				opt:    "call",
				strike: strike,
			},
		)
	}
	for m := 0; m < nMinutes; m++ {
		ts := baseTime.Add(time.Duration(m) * time.Minute).UnixNano()
		for ci, c := range contracts {
			bid := 0.10 + float64((m+ci)%50)*0.05
			ask := bid + 0.05
			rows = append(rows, marketdata.OptionQuote{
				TsRecvNs:   ts,
				TsEventNs:  ts - 1000,
				RawSymbol:  c.sym,
				OptionType: c.opt,
				Strike:     c.strike,
				Bid:        bid,
				Ask:        ask,
				BidSize:    uint32(10 + (m+ci)%100),
				AskSize:    uint32(15 + (m+ci)%120),
				Last:       bid + 0.02,
				LastSize:   uint32(1 + (m+ci)%20),
				Side:       "B",
				Flags:      128,
			})
		}
	}
	return rows
}

func assertCompactMatchesLegacy(t *testing.T, legacy []marketdata.OptionQuote, compact *marketdata.CompactOptionExpirationData) {
	t.Helper()
	if len(compact.Quotes) != len(legacy) {
		t.Fatalf("row count mismatch: compact=%d legacy=%d", len(compact.Quotes), len(legacy))
	}
	for i, want := range legacy {
		gotQ := compact.Quotes[i]
		if int(gotQ.ContractID) >= len(compact.Contracts) {
			t.Fatalf("row %d: ContractID %d out of range (len=%d)", i, gotQ.ContractID, len(compact.Contracts))
		}
		gotC := compact.Contracts[gotQ.ContractID]
		if gotQ.TsRecvNs != want.TsRecvNs ||
			gotC.RawSymbol != want.RawSymbol ||
			gotC.OptionType != want.OptionType ||
			gotC.Strike != want.Strike ||
			gotQ.Bid != want.Bid ||
			gotQ.Ask != want.Ask ||
			gotQ.BidSize != want.BidSize ||
			gotQ.AskSize != want.AskSize ||
			gotQ.Last != want.Last ||
			gotQ.LastSize != want.LastSize {
			t.Fatalf("row %d mismatch:\n  got:  quote=%+v contract=%+v\n  want: %+v", i, gotQ, gotC, want)
		}
	}
}

func TestReadOptionExpirationCompact_EdgeCasesAndMultiRowGroup(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	loc := marketdata.NYLocation()
	baseT := time.Date(2026, 11, 2, 9, 30, 0, 0, loc)

	// 1) Missing file -> found=false, err=nil
	var dst marketdata.CompactOptionExpirationData
	found, err := s.ReadOptionExpirationCompact("SPY", "2026-11-02", "2026-11-02", &dst)
	if err != nil || found {
		t.Fatalf("missing file: got (found=%v, err=%v), want (false, nil)", found, err)
	}

	// 2) Empty (0-row) file -> found=true, len=0, Sorted=true
	if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-02", nil); err != nil {
		t.Fatalf("write empty: %v", err)
	}
	found, err = s.ReadOptionExpirationCompact("SPY", "2026-11-02", "2026-11-02", &dst)
	if err != nil || !found || len(dst.Quotes) != 0 || len(dst.Contracts) != 0 || !dst.Sorted {
		t.Fatalf("empty file: got (found=%v, quotes=%d, contracts=%d, sorted=%v, err=%v)", found, len(dst.Quotes), len(dst.Contracts), dst.Sorted, err)
	}

	// 3) Sorted multi-page file (200 contracts * 60 minutes = 12,000 rows)
	sortedRows := generateSyntheticOptionQuotes(200, 60, baseT)
	if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-03", sortedRows); err != nil {
		t.Fatalf("write sorted: %v", err)
	}
	found, err = s.ReadOptionExpirationCompact("SPY", "2026-11-02", "2026-11-03", &dst)
	if err != nil || !found || !dst.Sorted {
		t.Fatalf("sorted file: found=%v sorted=%v err=%v", found, dst.Sorted, err)
	}
	legacySorted, err := s.ReadOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-03")
	if err != nil {
		t.Fatalf("ReadOptionExpirationQuotes: %v", err)
	}
	assertCompactMatchesLegacy(t, legacySorted, &dst)

	// 4) Reuse dst on a smaller unsorted file (Sorted=false)
	unsortedRows := []marketdata.OptionQuote{
		{TsRecvNs: baseT.Add(2 * time.Minute).UnixNano(), RawSymbol: "SPY   261104P00500000", OptionType: "put", Strike: 500, Bid: 1.2, Ask: 1.3, BidSize: 5, AskSize: 6, Last: 1.25, LastSize: 2},
		{TsRecvNs: baseT.Add(1 * time.Minute).UnixNano(), RawSymbol: "SPY   261104C00510000", OptionType: "call", Strike: 510, Bid: 0.8, Ask: 0.9, BidSize: 7, AskSize: 8, Last: 0.85, LastSize: 3},
	}
	if _, err := s.WriteOptionExpirationQuotes("SPY", "2026-11-02", "2026-11-04", unsortedRows); err != nil {
		t.Fatalf("write unsorted: %v", err)
	}
	found, err = s.ReadOptionExpirationCompact("SPY", "2026-11-02", "2026-11-04", &dst)
	if err != nil || !found || dst.Sorted {
		t.Fatalf("unsorted file: found=%v sorted=%v err=%v, want found=true sorted=false", found, dst.Sorted, err)
	}
	assertCompactMatchesLegacy(t, unsortedRows, &dst)

	// 5) Multi-row-group file with new contracts appearing in row group 2
	rgPath := s.optionExpirationPath("SPY", "2026-11-02", "2026-11-05")
	if err := os.MkdirAll(filepath.Dir(rgPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(rgPath)
	if err != nil {
		t.Fatalf("create multi-rg: %v", err)
	}
	pw := pq.NewGenericWriter[marketdata.OptionQuote](f, pq.Compression(&pq.Zstd), pq.MaxRowsPerRowGroup(500))
	rg1 := generateSyntheticOptionQuotes(20, 40, baseT)
	rg2 := []marketdata.OptionQuote{
		{TsRecvNs: baseT.Add(50 * time.Minute).UnixNano(), RawSymbol: "SPY   261105P00999000", OptionType: "put", Strike: 999, Bid: 9.1, Ask: 9.2, BidSize: 11, AskSize: 12, Last: 9.15, LastSize: 4},
		{TsRecvNs: baseT.Add(51 * time.Minute).UnixNano(), RawSymbol: "SPY   261105C00999000", OptionType: "call", Strike: 999, Bid: 0.05, Ask: 0.10, BidSize: 13, AskSize: 14, Last: 0.07, LastSize: 1},
	}
	allRG := append(append([]marketdata.OptionQuote(nil), rg1...), rg2...)
	if _, err := pw.Write(allRG); err != nil {
		t.Fatalf("write multi-rg: %v", err)
	}
	if err := pw.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	_ = f.Close()

	found, err = s.ReadOptionExpirationCompact("SPY", "2026-11-02", "2026-11-05", &dst)
	if err != nil || !found || !dst.Sorted {
		t.Fatalf("multi-rg file: found=%v sorted=%v err=%v", found, dst.Sorted, err)
	}
	assertCompactMatchesLegacy(t, allRG, &dst)
}

func TestReplayProvider_CompactVsLegacyParquetParity(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	loc := marketdata.NYLocation()
	dateStr := "2026-11-02"
	expStr := "2026-11-02"
	baseT := time.Date(2026, 11, 2, 9, 30, 0, 0, loc)

	rows := generateSyntheticOptionQuotes(40, 30, baseT)
	if _, err := s.WriteOptionExpirationQuotes("SPY", dateStr, expStr, rows); err != nil {
		t.Fatalf("WriteOptionExpirationQuotes: %v", err)
	}
	defs := []marketdata.OptionDefinition{
		{RawSymbol: rows[0].RawSymbol, Expiration: expStr, OptionType: rows[0].OptionType, Strike: rows[0].Strike, MinPriceIncrement: 0.01},
		{RawSymbol: rows[1].RawSymbol, Expiration: expStr, OptionType: rows[1].OptionType, Strike: rows[1].Strike, MinPriceIncrement: 0.05},
	}
	if _, err := s.WriteOptionDefinitions("SPY", dateStr, defs); err != nil {
		t.Fatalf("WriteOptionDefinitions: %v", err)
	}

	clockFast := domain.NewClock(baseT)
	clockLegacy := domain.NewClock(baseT)
	provFast := marketdata.NewReplayProvider(s, clockFast)
	provLegacy := marketdata.NewReplayProvider(legacyCacheStoreWrapper{s: s}, clockLegacy)

	ctx := context.Background()
	checkAt := func(ts time.Time) {
		t.Helper()
		clockFast.Set(ts)
		clockLegacy.Set(ts)
		cFast, err1 := provFast.GetOptionChain(ctx, "SPY", expStr)
		cLegacy, err2 := provLegacy.GetOptionChain(ctx, "SPY", expStr)
		if err1 != nil || err2 != nil {
			t.Fatalf("GetOptionChain(%s): fastErr=%v legacyErr=%v", ts, err1, err2)
		}
		if !reflect.DeepEqual(cFast, cLegacy) {
			t.Fatalf("GetOptionChain(%s) mismatch:\n  fast:   len=%d\n  legacy: len=%d", ts, len(cFast), len(cLegacy))
		}

		directSyms := []string{rows[0].RawSymbol, rows[1].RawSymbol}
		dFast, err1 := provFast.GetOptionContracts(ctx, "SPY", expStr, directSyms)
		dLegacy, err2 := provLegacy.GetOptionContracts(ctx, "SPY", expStr, directSyms)
		if err1 != nil || err2 != nil {
			t.Fatalf("GetOptionContracts(%s): fastErr=%v legacyErr=%v", ts, err1, err2)
		}
		if !reflect.DeepEqual(dFast, dLegacy) {
			t.Fatalf("GetOptionContracts(%s) mismatch:\n  fast:   %+v\n  legacy: %+v", ts, dFast, dLegacy)
		}
	}

	// Forward ticks
	for m := 0; m < 30; m += 5 {
		checkAt(baseT.Add(time.Duration(m) * time.Minute))
	}
	// Backward clock rewind
	checkAt(baseT.Add(3 * time.Minute))
	// TTL eviction
	provFast.SetOptionQuoteTTL(2 * time.Minute)
	provLegacy.SetOptionQuoteTTL(2 * time.Minute)
	checkAt(baseT.Add(35 * time.Minute))
}

func setupBenchmarkParquetStore(b *testing.B) (*Store, string, string, time.Time) {
	b.Helper()
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	loc := marketdata.NYLocation()
	dateStr := "2026-11-02"
	expStr := "2026-11-02"
	baseT := time.Date(2026, 11, 2, 9, 30, 0, 0, loc)
	// 300 contracts * 334 minutes = 100,200 rows
	rows := generateSyntheticOptionQuotes(300, 334, baseT)
	if _, err := s.WriteOptionExpirationQuotes("SPY", dateStr, expStr, rows); err != nil {
		b.Fatalf("WriteOptionExpirationQuotes: %v", err)
	}
	return s, dateStr, expStr, baseT
}

func BenchmarkReadOptionExpirationQuotes_Legacy(b *testing.B) {
	s, dateStr, expStr, _ := setupBenchmarkParquetStore(b)
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rows, err := s.ReadOptionExpirationQuotes("SPY", dateStr, expStr)
		if err != nil || len(rows) == 0 {
			b.Fatalf("ReadOptionExpirationQuotes: len=%d err=%v", len(rows), err)
		}
	}
}

func BenchmarkReadOptionExpirationCompact(b *testing.B) {
	s, dateStr, expStr, _ := setupBenchmarkParquetStore(b)
	var dst marketdata.CompactOptionExpirationData
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		found, err := s.ReadOptionExpirationCompact("SPY", dateStr, expStr, &dst)
		if err != nil || !found || len(dst.Quotes) == 0 {
			b.Fatalf("ReadOptionExpirationCompact: found=%v len=%d err=%v", found, len(dst.Quotes), err)
		}
	}
}

func BenchmarkReplayProvider_LegacyPath(b *testing.B) {
	s, _, expStr, baseT := setupBenchmarkParquetStore(b)
	legacyStore := legacyCacheStoreWrapper{s: s}
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		clock := domain.NewClock(baseT)
		prov := marketdata.NewReplayProvider(legacyStore, clock)
		for m := 0; m < 334; m += 15 {
			clock.Set(baseT.Add(time.Duration(m) * time.Minute))
			chain, err := prov.GetOptionChain(ctx, "SPY", expStr)
			if err != nil || len(chain) == 0 {
				b.Fatalf("GetOptionChain: len=%d err=%v", len(chain), err)
			}
		}
	}
}

// TestRealMarketData_ParityAndPerf is an opt-in verification test against local ./data/market
// Parquet files. It is skipped by default so `go test ./...` remains 100% offline-deterministic.
// Run with: LAZYOPTION_REAL_PARQUET_VERIFY=1 go test -v -run TestRealMarketData_ParityAndPerf ./internal/marketdata/parquet
func TestRealMarketData_ParityAndPerf(t *testing.T) {
	if os.Getenv("LAZYOPTION_REAL_PARQUET_VERIFY") != "1" {
		t.Skip("set LAZYOPTION_REAL_PARQUET_VERIFY=1 to run against local data/market Parquet files")
	}

	root := filepath.Join("..", "..", "..", "data", "market")
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open(%s): %v", root, err)
	}

	type partitionTarget struct {
		sym, date, exp, path string
	}
	base := filepath.Join(root, "opra", "cbbo-1m")
	var all []partitionTarget
	if err := filepath.WalkDir(base, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".parquet") || !strings.HasPrefix(d.Name(), "exp=") {
			return nil
		}
		rel, rErr := filepath.Rel(base, path)
		if rErr != nil {
			return rErr
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 4 || !strings.HasPrefix(parts[0], "symbol=") {
			return nil
		}
		all = append(all, partitionTarget{
			sym:  strings.TrimPrefix(parts[0], "symbol="),
			date: parts[2],
			exp:  strings.TrimSuffix(strings.TrimPrefix(parts[3], "exp="), ".parquet"),
			path: path,
		})
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", base, err)
	}
	if len(all) == 0 {
		t.Skipf("no parquet files found in %s", base)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].path < all[j].path })

	targets := all
	const maxFiles = 100
	if len(all) > maxFiles {
		step := len(all) / maxFiles
		targets = make([]partitionTarget, 0, maxFiles)
		for i := 0; i < len(all) && len(targets) < maxFiles; i += step {
			targets = append(targets, all[i])
		}
	}

	// 1. 100% row-by-row parity check across real Parquet files.
	var totalRows int64
	var sortedFiles, unsortedFiles int
	var compact marketdata.CompactOptionExpirationData
	for _, tgt := range targets {
		legacy, err := s.ReadOptionExpirationQuotes(tgt.sym, tgt.date, tgt.exp)
		if err != nil {
			t.Fatalf("legacy read %s: %v", tgt.path, err)
		}
		found, err := s.ReadOptionExpirationCompact(tgt.sym, tgt.date, tgt.exp, &compact)
		if err != nil || !found {
			t.Fatalf("compact read %s: found=%v err=%v", tgt.path, found, err)
		}
		if compact.Sorted {
			sortedFiles++
		} else {
			unsortedFiles++
		}
		assertCompactMatchesLegacy(t, legacy, &compact)
		totalRows += int64(len(legacy))
	}
	t.Logf("[PARITY 1 - Raw Parquet] %d real files, %d total rows verified: 0 mismatches (sorted=%d, unsorted=%d)",
		len(targets), totalRows, sortedFiles, unsortedFiles)

	// 2. End-to-end ReplayProvider tick-by-tick parity on 5 real trading days (every 5 minutes 09:30..16:00 ET).
	loc := marketdata.NYLocation()
	ctx := context.Background()
	replayDays := min(5, len(targets))
	var totalTicks, totalContracts int64
	for _, tgt := range targets[:replayDays] {
		d, err := time.ParseInLocation("2006-01-02", tgt.date, loc)
		if err != nil {
			continue
		}
		openT := time.Date(d.Year(), d.Month(), d.Day(), 9, 30, 0, 0, loc)
		clkFast := domain.NewClock(openT)
		clkLeg := domain.NewClock(openT)
		provFast := marketdata.NewReplayProvider(s, clkFast)
		provLeg := marketdata.NewReplayProvider(legacyCacheStoreWrapper{s: s}, clkLeg)

		for m := 0; m <= 390; m += 5 {
			ts := openT.Add(time.Duration(m) * time.Minute)
			clkFast.Set(ts)
			clkLeg.Set(ts)
			cFast, err1 := provFast.GetOptionChain(ctx, tgt.sym, tgt.exp)
			cLeg, err2 := provLeg.GetOptionChain(ctx, tgt.sym, tgt.exp)
			if err1 != nil || err2 != nil {
				t.Fatalf("ReplayProvider %s %s: fast=%v leg=%v", tgt.sym, ts, err1, err2)
			}
			if !reflect.DeepEqual(cFast, cLeg) {
				t.Fatalf("ReplayProvider GetOptionChain mismatch %s %s: fast=%d leg=%d", tgt.sym, ts, len(cFast), len(cLeg))
			}
			if len(cFast) > 0 {
				pick := []string{cFast[0].Symbol, cFast[len(cFast)/2].Symbol, cFast[len(cFast)-1].Symbol}
				dFast, _ := provFast.GetOptionContracts(ctx, tgt.sym, tgt.exp, pick)
				dLeg, _ := provLeg.GetOptionContracts(ctx, tgt.sym, tgt.exp, pick)
				if !reflect.DeepEqual(dFast, dLeg) {
					t.Fatalf("ReplayProvider GetOptionContracts mismatch %s %s", tgt.sym, ts)
				}
			}
			totalTicks++
			totalContracts += int64(len(cFast))
		}
	}
	t.Logf("[PARITY 2 - ReplayProvider] %d real days, %d ticks, %d chain contracts verified: 0 mismatches",
		replayDays, totalTicks, totalContracts)

	// 3. Before vs After Performance & GC comparison on all sampled real files.
	runtime.GC()
	var mBefore1, mAfter1 runtime.MemStats
	runtime.ReadMemStats(&mBefore1)
	t0 := time.Now()
	var legChecksum int64
	for _, tgt := range targets {
		rows, err := s.ReadOptionExpirationQuotes(tgt.sym, tgt.date, tgt.exp)
		if err != nil {
			t.Fatalf("legacy read: %v", err)
		}
		latest := make(map[string]broker.OptionContract, 256)
		for _, q := range rows {
			latest[q.RawSymbol] = broker.OptionContract{
				Symbol: q.RawSymbol, Underlying: tgt.sym, OptionType: q.OptionType,
				Strike: q.Strike, ExpirationDate: tgt.exp, Bid: q.Bid, Ask: q.Ask,
				BidSize: q.BidSize, AskSize: q.AskSize, Last: q.Last, Volume: int64(q.LastSize),
			}
		}
		legChecksum += int64(len(latest))
	}
	legDur := time.Since(t0)
	runtime.ReadMemStats(&mAfter1)

	runtime.GC()
	var mBefore2, mAfter2 runtime.MemStats
	runtime.ReadMemStats(&mBefore2)
	t1 := time.Now()
	var cmpChecksum int64
	clk := domain.NewClock(time.Now())
	prov := marketdata.NewReplayProvider(s, clk)
	for _, tgt := range targets {
		d, err := time.ParseInLocation("2006-01-02", tgt.date, loc)
		if err != nil {
			continue
		}
		clk.Set(time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc))
		chain, err := prov.GetOptionChain(ctx, tgt.sym, tgt.exp)
		if err != nil {
			t.Fatalf("compact ReplayProvider: %v", err)
		}
		cmpChecksum += int64(len(chain))
	}
	cmpDur := time.Since(t1)
	runtime.ReadMemStats(&mAfter2)

	legAllocMB := float64(mAfter1.TotalAlloc-mBefore1.TotalAlloc) / (1024 * 1024)
	cmpAllocMB := float64(mAfter2.TotalAlloc-mBefore2.TotalAlloc) / (1024 * 1024)
	legMallocs := mAfter1.Mallocs - mBefore1.Mallocs
	cmpMallocs := mAfter2.Mallocs - mBefore2.Mallocs
	legGC := mAfter1.NumGC - mBefore1.NumGC
	cmpGC := mAfter2.NumGC - mBefore2.NumGC
	legGCPauseMs := float64(mAfter1.PauseTotalNs-mBefore1.PauseTotalNs) / 1e6
	cmpGCPauseMs := float64(mAfter2.PauseTotalNs-mBefore2.PauseTotalNs) / 1e6

	t.Logf("[PERF - %d Real Parquet Files (%d total rows)]", len(targets), totalRows)
	t.Logf("  BEFORE (Legacy ReadOptionExpirationQuotes + map cursor): %v | Alloc: %.1f MB | Mallocs: %d | NumGC: %d | GC Pause: %.2f ms (checksum=%d)",
		legDur.Round(time.Millisecond), legAllocMB, legMallocs, legGC, legGCPauseMs, legChecksum)
	t.Logf("  AFTER  (Compact ReadOptionExpirationCompact + ReplayProvider): %v | Alloc: %.1f MB | Mallocs: %d | NumGC: %d | GC Pause: %.2f ms (checksum=%d)",
		cmpDur.Round(time.Millisecond), cmpAllocMB, cmpMallocs, cmpGC, cmpGCPauseMs, cmpChecksum)
	t.Logf("  SPEEDUP: %.2fx faster | %.1fx less TotalAlloc | %.1fx fewer Mallocs | GC cycles: %d -> %d",
		float64(legDur)/float64(cmpDur), legAllocMB/cmpAllocMB, float64(legMallocs)/float64(cmpMallocs), legGC, cmpGC)
}

func BenchmarkReplayProvider_CompactPath(b *testing.B) {
	s, _, expStr, baseT := setupBenchmarkParquetStore(b)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		clock := domain.NewClock(baseT)
		prov := marketdata.NewReplayProvider(s, clock)
		for m := 0; m < 334; m += 15 {
			clock.Set(baseT.Add(time.Duration(m) * time.Minute))
			chain, err := prov.GetOptionChain(ctx, "SPY", expStr)
			if err != nil || len(chain) == 0 {
				b.Fatalf("GetOptionChain: len=%d err=%v", len(chain), err)
			}
		}
	}
}
