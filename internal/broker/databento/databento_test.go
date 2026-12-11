package databento

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker/sim"
)

func TestParquetEmptyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	lake, err := OpenLake(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := lake.WriteOptionQuotes("SPY", "2026-05-01", nil); err != nil {
		t.Fatalf("write empty parquet: %v", err)
	}
	rows, err := lake.ReadOptionQuotes("SPY", "2026-05-01")
	if err != nil {
		t.Fatalf("read empty parquet: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("expected 0 rows, got %d", len(rows))
	}
}

func TestDownloaderAndProviderEndToEnd(t *testing.T) {
	var reqCount atomic.Int32

	ts14 := time.Date(2026, 5, 1, 14, 0, 0, 0, time.UTC).UnixNano()
	ts15 := time.Date(2026, 5, 1, 15, 0, 0, 0, time.UTC).UnixNano()
	tsStats := time.Date(2026, 5, 1, 10, 30, 0, 0, time.UTC).UnixNano()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		user, _, ok := r.BasicAuth()
		if !ok || user != "db-test-key" {
			http.Error(w, `{"detail":"Invalid API key"}`, http.StatusUnauthorized)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		schema := r.FormValue("schema")
		w.Header().Set("Content-Type", "application/x-ndjson")
		switch schema {
		case "ohlcv-1m":
			fmt.Fprintf(w, "{\"ts_event\":%d,\"symbol\":\"SPY\",\"open\":\"510.00\",\"high\":\"510.50\",\"low\":\"509.80\",\"close\":\"510.25\",\"volume\":100000}\n", ts14)
			fmt.Fprintf(w, "{\"ts_event\":%d,\"symbol\":\"SPY\",\"open\":\"509.00\",\"high\":\"509.50\",\"low\":\"508.20\",\"close\":\"508.50\",\"volume\":120000}\n", ts15)
		case "cbbo-1m":
			fmt.Fprintf(w, "{\"ts_recv\":%d,\"symbol\":\"SPY   260515P00500000\",\"price\":\"2.50\",\"size\":15,\"levels\":[{\"bid_px\":\"2.40\",\"ask_px\":\"2.60\"}]}\n", ts14)
			fmt.Fprintf(w, "{\"ts_recv\":%d,\"symbol\":\"SPY   260515P00500000\",\"price\":\"2.80\",\"size\":20,\"levels\":[{\"bid_px\":\"2.70\",\"ask_px\":\"2.90\"}]}\n", ts15)
			fmt.Fprintf(w, "{\"ts_recv\":%d,\"symbol\":\"SPY   260515C00520000\",\"price\":\"1.20\",\"size\":10,\"levels\":[{\"bid_px\":\"1.10\",\"ask_px\":\"1.30\"}]}\n", ts14)
		case "statistics":
			fmt.Fprintf(w, "{\"ts_event\":%d,\"symbol\":\"SPY   260515P00500000\",\"stat_type\":9,\"quantity\":1250}\n", tsStats)
			fmt.Fprintf(w, "{\"ts_event\":%d,\"symbol\":\"SPY   260515P00500000\",\"stat_type\":1,\"quantity\":9999}\n", tsStats)
			fmt.Fprintf(w, "{\"ts_event\":%d,\"symbol\":\"SPY   260515C00520000\",\"stat_type\":9,\"quantity\":840}\n", tsStats)
		default:
			http.Error(w, fmt.Sprintf(`{"detail":"unsupported schema %s"}`, schema), http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	lake, err := OpenLake(dir)
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	day := time.Date(2026, 5, 1, 0, 0, 0, 0, loc)
	ctx := context.Background()

	dl := NewDownloader(DownloadConfig{
		APIKey:  "db-test-key",
		BaseURL: srv.URL,
	})
	sum1, err := dl.EnsureRange(ctx, lake, []string{"SPY"}, day, day)
	if err != nil {
		t.Fatalf("EnsureRange 1: %v", err)
	}
	if sum1.DownloadedFiles != 3 || sum1.SkippedFiles != 0 || sum1.RowsWritten != 7 {
		t.Fatalf("unexpected summary 1: %+v", sum1)
	}
	if reqCount.Load() != 3 {
		t.Fatalf("expected 3 HTTP calls, got %d", reqCount.Load())
	}

	// Second call must reuse cached Parquet files and make 0 HTTP requests.
	sum2, err := dl.EnsureRange(ctx, lake, []string{"SPY"}, day, day)
	if err != nil {
		t.Fatalf("EnsureRange 2: %v", err)
	}
	if sum2.DownloadedFiles != 0 || sum2.SkippedFiles != 3 {
		t.Fatalf("unexpected summary 2: %+v", sum2)
	}
	if reqCount.Load() != 3 {
		t.Fatalf("expected 0 new HTTP calls on reuse, total=%d", reqCount.Load())
	}

	// Query via Provider at two virtual timestamps.
	clock := sim.NewClock(time.Unix(0, ts14))
	prov := NewProvider(lake, clock)

	q1, err := prov.GetQuotes(ctx, []string{"SPY"})
	if err != nil || q1["SPY"] != 510.25 {
		t.Fatalf("GetQuotes t1: %+v err=%v", q1, err)
	}

	exps, err := prov.GetExpirations(ctx, "SPY")
	if err != nil || len(exps) != 1 || exps[0] != "2026-05-15" {
		t.Fatalf("GetExpirations: %+v err=%v", exps, err)
	}

	chain1, err := prov.GetOptionChain(ctx, "SPY", "2026-05-15")
	if err != nil || len(chain1) != 2 {
		t.Fatalf("GetOptionChain t1: len=%d err=%v", len(chain1), err)
	}
	if chain1[0].OptionType != "call" || chain1[0].Bid != 1.10 || chain1[0].OpenInterest != 840 {
		t.Fatalf("unexpected call contract at t1: %+v", chain1[0])
	}
	if chain1[1].OptionType != "put" || chain1[1].Bid != 2.40 || chain1[1].OpenInterest != 1250 {
		t.Fatalf("unexpected put contract at t1: %+v", chain1[1])
	}

	// Advance clock to 15:00Z -> updated put bid 2.70 and underlying 508.50.
	clock.Set(time.Unix(0, ts15))
	q2, err := prov.GetQuotes(ctx, []string{"SPY"})
	if err != nil || q2["SPY"] != 508.50 {
		t.Fatalf("GetQuotes t2: %+v err=%v", q2, err)
	}
	chain2, err := prov.GetOptionChain(ctx, "SPY", "2026-05-15")
	if err != nil || chain2[1].Bid != 2.70 || chain2[1].Ask != 2.90 {
		t.Fatalf("unexpected put contract at t2: %+v err=%v", chain2, err)
	}

	tsList, err := prov.Timestamps(day, day.Add(24*time.Hour))
	if err != nil || len(tsList) != 2 {
		t.Fatalf("Timestamps: len=%d err=%v", len(tsList), err)
	}
	dates, err := prov.TradingDates(day, day.Add(24*time.Hour))
	if err != nil || !dates["2026-05-01"] {
		t.Fatalf("TradingDates: %+v err=%v", dates, err)
	}
}

func TestDownloaderErrorLeavesNoCorruptFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"Insufficient credits for request"}`, http.StatusPaymentRequired)
	}))
	defer srv.Close()

	dir := t.TempDir()
	lake, err := OpenLake(dir)
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	day := time.Date(2026, 5, 1, 0, 0, 0, 0, loc)
	dl := NewDownloader(DownloadConfig{
		APIKey:  "db-test-key",
		BaseURL: srv.URL,
	})

	_, err = dl.EnsureRange(context.Background(), lake, []string{"SPY"}, day, day)
	if err == nil {
		t.Fatal("expected error on HTTP 402, got nil")
	}
	if !strings.Contains(err.Error(), "402") || !strings.Contains(err.Error(), "Insufficient credits") {
		t.Fatalf("unexpected error message: %v", err)
	}

	// Ensure no .parquet or .tmp file was created.
	var files []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if len(files) != 0 {
		t.Fatalf("expected no files on failed download, found %v", files)
	}
}

func TestProvider_GetIntradayBars_NoLookahead(t *testing.T) {
	dir := t.TempDir()
	lake, err := OpenLake(dir)
	if err != nil {
		t.Fatalf("OpenLake: %v", err)
	}

	loc := nyLocation()
	t0930 := time.Date(2026, 5, 1, 9, 30, 0, 0, loc)
	t0945 := time.Date(2026, 5, 1, 9, 45, 0, 0, loc)
	t0959 := time.Date(2026, 5, 1, 9, 59, 0, 0, loc)
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)

	if err := lake.WriteUnderlyingBars("SPY", "2026-05-01", []UnderlyingBarRow{
		{TsNs: t0930.UnixNano(), Open: 500, High: 501, Low: 499, Close: 500.5, Volume: 100},
		{TsNs: t0945.UnixNano(), Open: 500.5, High: 503, Low: 498, Close: 502, Volume: 200},
		{TsNs: t0959.UnixNano(), Open: 502, High: 502.5, Low: 501, Close: 502, Volume: 150},
		{TsNs: t1000.UnixNano(), Open: 502, High: 510, Low: 490, Close: 509, Volume: 300},
	}); err != nil {
		t.Fatalf("WriteUnderlyingBars: %v", err)
	}

	clock := sim.NewClock(t0945.Add(time.Minute))
	prov := NewProvider(lake, clock)

	// At 09:46 ET, querying [09:30, 10:00) must clamp to 09:46 (no lookahead into 09:59 or 10:00).
	barsEarly, err := prov.GetIntradayBars(context.Background(), "SPY", t0930, t1000)
	if err != nil {
		t.Fatalf("GetIntradayBars early: %v", err)
	}
	if len(barsEarly) != 2 {
		t.Fatalf("expected 2 bars at 09:46 ET, got %d", len(barsEarly))
	}

	// At 10:00 ET, querying [09:30, 10:00) returns the 3 bars in [09:30, 10:00) and excludes 10:00.
	clock.Set(t1000)
	barsFull, err := prov.GetIntradayBars(context.Background(), "SPY", t0930, t1000)
	if err != nil {
		t.Fatalf("GetIntradayBars full: %v", err)
	}
	if len(barsFull) != 3 {
		t.Fatalf("expected 3 bars in [09:30, 10:00), got %d", len(barsFull))
	}
	if barsFull[1].High != 503 || barsFull[1].Low != 498 {
		t.Fatalf("unexpected bar values: %+v", barsFull[1])
	}
}

func TestLake_Stats_HasMissingInRange_And_Helpers(t *testing.T) {
	dir := t.TempDir()
	lake, err := OpenLake(dir)
	if err != nil {
		t.Fatalf("OpenLake: %v", err)
	}

	// Empty lake stats
	emptyStats, err := lake.Stats()
	if err != nil {
		t.Fatalf("Stats empty: %v", err)
	}
	if emptyStats.Exists || len(emptyStats.Symbols) != 0 {
		t.Fatalf("expected empty stats, got %+v", emptyStats)
	}

	// Missing range before writing files
	if !lake.HasMissingInRange([]string{"SPY", " "}, "2026-05-04", "2026-05-04", []string{"2026-05-04"}) {
		t.Fatalf("expected HasMissingInRange=true on empty lake")
	}

	// Write all 3 Parquet datasets for SPY on 2026-05-04 and underlying only on 2026-05-05
	if err := lake.WriteUnderlyingBars("SPY", "2026-05-04", []UnderlyingBarRow{{TsNs: 1, Close: 500}}); err != nil {
		t.Fatal(err)
	}
	if err := lake.WriteOptionQuotes("SPY", "2026-05-04", []OptionQuoteRow{{TsNs: 1, RawSymbol: "SPY   260515P00500000"}}); err != nil {
		t.Fatal(err)
	}
	if err := lake.WriteOptionOI("SPY", "2026-05-04", []OptionOIRow{{RawSymbol: "SPY   260515P00500000", OpenInterest: 100}}); err != nil {
		t.Fatal(err)
	}
	if err := lake.WriteUnderlyingBars("QQQ", "2026-05-05", []UnderlyingBarRow{{TsNs: 2, Close: 450}}); err != nil {
		t.Fatal(err)
	}

	if lake.HasMissingInRange([]string{"SPY"}, "2026-05-04", "2026-05-04", []string{"2026-05-04"}) {
		t.Fatalf("expected HasMissingInRange=false when all 3 files exist")
	}
	if !lake.HasMissingInRange([]string{"SPY"}, "2026-05-04", "2026-05-05", []string{"2026-05-04", "2026-05-05"}) {
		t.Fatalf("expected HasMissingInRange=true when 2026-05-05 is missing for SPY")
	}

	st, err := lake.Stats()
	if err != nil {
		t.Fatalf("Stats populated: %v", err)
	}
	if !st.Exists || st.UnderlyingFiles != 2 || st.OptionQuoteFiles != 1 || st.OIFiles != 1 {
		t.Fatalf("unexpected lake stats counts: %+v", st)
	}
	if st.MinDate != "2026-05-04" || st.MaxDate != "2026-05-05" || len(st.Symbols) != 2 {
		t.Fatalf("unexpected lake stats range/symbols: %+v", st)
	}

	prov := NewProvider(lake, nil)
	if prov.Name() != "databento-parquet" {
		t.Fatalf("expected provider Name() == 'databento-parquet', got %q", prov.Name())
	}
}
