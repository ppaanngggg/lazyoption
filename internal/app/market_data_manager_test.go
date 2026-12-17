package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/marketdata"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestMarketDataManager_SingleflightDTEFilterAndDeleteGuard(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	var (
		ohlcvHits atomic.Int32
		defHits   atomic.Int32
		cbboHits  atomic.Int32
		gateOnce  sync.Once
		inFlight  = make(chan struct{})
		release   = make(chan struct{})
	)

	loc, _ := time.LoadLocation("America/New_York")
	ts1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		schema := r.FormValue("schema")
		if strings.HasSuffix(r.URL.Path, "/v0/metadata.get_cost") {
			switch schema {
			case "ohlcv-1m":
				_, _ = w.Write([]byte("0.0005"))
			case "definition":
				_, _ = w.Write([]byte("0.0200"))
			case "cbbo-1m":
				_, _ = w.Write([]byte("0.0100"))
			default:
				http.Error(w, "unexpected cost schema "+schema, http.StatusBadRequest)
			}
			return
		}
		switch schema {
		case "ohlcv-1m":
			ohlcvHits.Add(1)
			// Hold first ohlcv request briefly so concurrent job + delete guard can observe active state.
			gateOnce.Do(func() {
				close(inFlight)
				<-release
			})
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"open":"580.0","high":"581.0","low":"579.5","close":"580.5","volume":"1000"}`+"\n", ts1000)
		case "definition":
			defHits.Add(1)
			// Return both a 0DTE contract (2026-11-02) and a 46DTE contract (2026-12-18).
			fmt.Fprintf(w, `{"raw_symbol":"SPY   261102P00570000"}`+"\n")
			fmt.Fprintf(w, `{"raw_symbol":"SPY   261218P00570000"}`+"\n")
		case "cbbo-1m":
			cbboHits.Add(1)
			if r.FormValue("stype_in") != "raw_symbol" {
				t.Errorf("expected stype_in=raw_symbol, got %q", r.FormValue("stype_in"))
			}
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"symbol":"SPY   261102P00570000","levels":[{"bid_px":"1.10","ask_px":"1.20"}],"price":"1.15","size":"10"}`+"\n", ts1000)
		default:
			http.Error(w, "unexpected schema "+schema, http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	svc := New(st, cfgMgr, defaultTestServiceOptions(t.TempDir()))
	svc.SetDatabentoBaseURL(srv.URL)

	req := CreateMarketDataJobInput{
		APIKey:      "db-test-key",
		Symbols:     []string{"SPY"},
		FromDate:    "2026-11-02",
		ToDate:      "2026-11-02",
		MinDTE:      0,
		MaxDTE:      0, // 0DTE only
		Concurrency: 4,
		Source:      "manual",
	}

	// Launch two identical jobs concurrently; singleflight must deduplicate every Databento request.
	var wg sync.WaitGroup
	var job1, job2 store.MarketDataJobRecord
	var err1, err2 error

	wg.Add(1)
	go func() {
		defer wg.Done()
		job1, err1 = svc.mdManager.EnsureRangeBlocking(context.Background(), req)
	}()

	// Wait until job1 is actively in-flight.
	<-inFlight

	// Delete Guard MUST reject deletion while job1 is running.
	if _, delErr := svc.DeleteMarketDataPartitions(DeleteMarketDataInput{Symbol: "SPY"}); !errors.Is(delErr, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput from Delete Guard while job active, got %v", delErr)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		job2, err2 = svc.mdManager.EnsureRangeBlocking(context.Background(), req)
	}()

	// Let both jobs share the in-flight partition calls and finish.
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	if err1 != nil || err2 != nil {
		t.Fatalf("concurrent jobs failed: err1=%v err2=%v", err1, err2)
	}
	if job1.Status != "completed" || job2.Status != "completed" {
		t.Fatalf("expected both jobs completed, got job1=%s job2=%s", job1.Status, job2.Status)
	}
	if ohlcvHits.Load() != 1 || defHits.Load() != 1 || cbboHits.Load() != 1 {
		t.Fatalf("expected exactly 1 singleflight call per schema, got ohlcv=%d def=%d cbbo=%d",
			ohlcvHits.Load(), defHits.Load(), cbboHits.Load())
	}
	// Combined cost across both singleflight jobs must equal exactly 1x (0.0005 + 0.0200 + 0.0100 = 0.0305).
	totalCost := job1.CostUSD + job2.CostUSD
	if totalCost < 0.0304 || totalCost > 0.0306 {
		t.Fatalf("expected combined singleflight CostUSD ~0.0305, got job1=%f job2=%f total=%f", job1.CostUSD, job2.CostUSD, totalCost)
	}

	// Verify inventory shows 1 complete 0DTE day and did NOT download the 46DTE expiration.
	inv, err := svc.GetMarketDataInventory()
	if err != nil {
		t.Fatalf("GetMarketDataInventory: %v", err)
	}
	if inv.TotalSymbols != 1 || inv.TotalCompleteDays != 1 || inv.TotalOptionFiles != 1 {
		t.Fatalf("unexpected inventory: %+v", inv)
	}
	if inv.Symbols[0].ZeroDTEDays != 1 || len(inv.Symbols[0].CoverageRanges) != 1 {
		t.Fatalf("unexpected symbol inventory: %+v", inv.Symbols[0])
	}

	// Expanding DTE scope on the same date must reuse cached definitions on disk (0 additional definition calls).
	expandReq := req
	expandReq.MaxDTE = 60
	if expJob, expErr := svc.mdManager.EnsureRangeBlocking(context.Background(), expandReq); expErr != nil || expJob.Status != "completed" {
		t.Fatalf("expanded DTE job = (%+v, %v), want completed", expJob, expErr)
	}
	if defHits.Load() != 1 {
		t.Fatalf("expected cached definition to be reused on expanded DTE job, got defHits=%d", defHits.Load())
	}
	if cbboHits.Load() != 2 {
		t.Fatalf("expected cbbo-1m to fetch only the new 46DTE expiration, got cbboHits=%d", cbboHits.Load())
	}

	// Add a distant cached day in Jan to verify gap-aware coverage ranges (2 separate ranges, not 1 fake span).
	cache, _ := svc.openCacheStore()
	_, _ = cache.WriteUnderlyingBars("SPY", "2026-01-02", []marketdata.UnderlyingBar{{TsNs: ts1000, Close: 550}})
	_, _ = cache.WriteOptionExpirationQuotes("SPY", "2026-01-02", "2026-01-02", []marketdata.OptionQuote{{TsRecvNs: ts1000, RawSymbol: "SPY   260102P00540000", OptionType: "put", Strike: 540, Bid: 1, Ask: 1.1}})

	inv2, err := svc.GetMarketDataInventory()
	if err != nil {
		t.Fatalf("GetMarketDataInventory 2: %v", err)
	}
	if len(inv2.Symbols[0].CoverageRanges) != 2 {
		t.Fatalf("expected 2 separate coverage ranges (Jan + Nov), got %+v", inv2.Symbols[0].CoverageRanges)
	}

	// Targeted delete of Jan only must leave Nov intact.
	delRes, err := svc.DeleteMarketDataPartitions(DeleteMarketDataInput{
		Symbol:   "SPY",
		FromDate: "2026-01-01",
		ToDate:   "2026-01-31",
	})
	if err != nil || delRes.FilesDeleted != 2 {
		t.Fatalf("DeleteMarketDataPartitions Jan = (%+v, %v), want 2 files", delRes, err)
	}
	inv3, _ := svc.GetMarketDataInventory()
	if inv3.TotalCompleteDays != 1 || inv3.Symbols[0].Months[0].Month != "2026-11" {
		t.Fatalf("expected only 2026-11 remaining, got %+v", inv3)
	}
}

func TestMarketDataManager_HolidayCancelAndRecoverOnStartup(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	// 1. Holiday handling: 0 ohlcv-1m bars must skip definition & cbbo-1m calls.
	var defOrCbboHits atomic.Int32
	holidaySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.FormValue("schema") {
		case "ohlcv-1m":
			w.WriteHeader(http.StatusOK) // empty body = holiday
		case "definition", "cbbo-1m":
			defOrCbboHits.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer holidaySrv.Close()

	svc := New(st, cfgMgr, defaultTestServiceOptions(t.TempDir()))
	svc.SetDatabentoBaseURL(holidaySrv.URL)

	holJob, err := svc.mdManager.EnsureRangeBlocking(context.Background(), CreateMarketDataJobInput{
		APIKey:      "db-test",
		Symbols:     []string{"SPY"},
		FromDate:    "2026-01-01",
		ToDate:      "2026-01-01",
		MinDTE:      0,
		MaxDTE:      0,
		Concurrency: 2,
	})
	if err != nil || holJob.Status != "completed" {
		t.Fatalf("holiday job = (%+v, %v), want completed", holJob, err)
	}
	if defOrCbboHits.Load() != 0 {
		t.Fatalf("expected 0 definition/cbbo calls on market holiday, got %d", defOrCbboHits.Load())
	}

	// 2. Active job cancellation: CancelMarketDataJob transitions in-flight job to canceled.
	started := make(chan struct{})
	unblock := make(chan struct{})
	blockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-r.Context().Done():
		case <-unblock:
		}
	}))
	defer func() {
		close(unblock)
		blockSrv.Close()
	}()
	svc.SetDatabentoBaseURL(blockSrv.URL)

	activeJob, err := svc.CreateMarketDataJob(CreateMarketDataJobInput{
		APIKey:      "db-test",
		Symbols:     []string{"SPY"},
		FromDate:    "2026-11-02",
		ToDate:      "2026-11-02",
		MinDTE:      0,
		MaxDTE:      0,
		Concurrency: 1,
	})
	if err != nil {
		t.Fatalf("CreateMarketDataJob: %v", err)
	}
	<-started

	if _, err := svc.CancelMarketDataJob(activeJob.ID); err != nil {
		t.Fatalf("CancelMarketDataJob: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := st.GetMarketDataJob(activeJob.ID)
		if cur != nil && cur.Status == "canceled" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cur, _ := st.GetMarketDataJob(activeJob.ID)
	if cur == nil || cur.Status != "canceled" {
		t.Fatalf("expected canceled status after CancelMarketDataJob, got %+v", cur)
	}

	// 3. RecoverOnStartup: cleans stale *.tmp files and marks orphaned running jobs as canceled.
	staleTmp := filepath.Join(svc.marketLakeDir(), "equities", "ohlcv-1m", "symbol=SPY", "2026-11", "stale.123.tmp")
	if err := os.MkdirAll(filepath.Dir(staleTmp), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleTmp, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	orphan, err := st.CreateMarketDataJob(store.MarketDataJobRecord{
		Source:   "manual",
		Status:   "running",
		Symbols:  []string{"SPY"},
		FromDate: "2026-11-02",
		ToDate:   "2026-11-02",
	})
	if err != nil {
		t.Fatal(err)
	}

	svc.mdManager.RecoverOnStartup()

	if _, statErr := os.Stat(staleTmp); !os.IsNotExist(statErr) {
		t.Fatalf("expected stale tmp file removed, statErr=%v", statErr)
	}
	recovered, _ := st.GetMarketDataJob(orphan.ID)
	if recovered == nil || recovered.Status != "canceled" {
		t.Fatalf("expected orphaned running job marked canceled on startup, got %+v", recovered)
	}
}

func TestMarketDataManager_RejectsUnconfiguredOrUnsupportedProvider(t *testing.T) {
	t.Setenv("DATABENTO_API_KEY", "")

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	svc := New(st, cfgMgr, defaultTestServiceOptions(t.TempDir()))

	if _, err := svc.CreateMarketDataJob(CreateMarketDataJobInput{
		Symbols:  []string{"SPY"},
		FromDate: "2026-11-02",
		ToDate:   "2026-11-02",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when no market data source configured, got %v", err)
	}

	if _, err := svc.CreateMarketDataJob(CreateMarketDataJobInput{
		Provider: "unknown",
		Symbols:  []string{"SPY"},
		FromDate: "2026-11-02",
		ToDate:   "2026-11-02",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported provider, got %v", err)
	}

	if _, err := svc.CreateMarketDataJob(CreateMarketDataJobInput{
		Provider: "databento",
		Symbols:  []string{"SPY"},
		FromDate: "2026-11-02",
		ToDate:   "2026-11-02",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when databento is unconfigured, got %v", err)
	}
}

func TestMarketDataManager_SynthesizesHistoricalIndexBarsFromOPRA(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	loc := marketdata.NYLocation()
	t0930 := time.Date(2026, 11, 19, 9, 30, 5, 0, loc).UnixNano()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/v0/metadata.get_cost" {
			_, _ = w.Write([]byte("0.01"))
			return
		}
		ds := r.Form.Get("dataset")
		schema := r.Form.Get("schema")
		switch {
		case ds == "DBIX.CORE" && schema == "ohlcv-1m":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"case":"dataset_unavailable_range","payload":{"available_start":"2026-12-03T00:00:00.000000000Z","dataset":"DBIX.CORE"}}`))
		case ds == "OPRA.PILLAR" && schema == "definition":
			_, _ = w.Write([]byte(
				`{"hd":{"instrument_id":1},"raw_symbol":"XSP   261119C00600000","instrument_class":"C","strike_price":"600.0","unit_of_measure_qty":"100","min_price_increment":"0.01"}` + "\n" +
					`{"hd":{"instrument_id":2},"raw_symbol":"XSP   261119P00600000","instrument_class":"P","strike_price":"600.0","unit_of_measure_qty":"100","min_price_increment":"0.01"}` + "\n",
			))
		case ds == "OPRA.PILLAR" && schema == "cbbo-1m":
			_, _ = w.Write([]byte(
				fmt.Sprintf(`{"ts_recv":"%d","symbol":"XSP   261119C00600000","levels":[{"bid_px":"1.40","ask_px":"1.50","bid_sz":10,"ask_sz":10}]}`, t0930) + "\n" +
					fmt.Sprintf(`{"ts_recv":"%d","symbol":"XSP   261119P00600000","levels":[{"bid_px":"0.90","ask_px":"1.00","bid_sz":10,"ask_sz":10}]}`, t0930) + "\n",
			))
		default:
			http.Error(w, "unexpected request: "+ds+"/"+schema, http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	svc := New(st, cfgMgr, defaultTestServiceOptions(t.TempDir()))
	svc.SetDatabentoBaseURL(srv.URL)

	job, err := svc.mdManager.EnsureRangeBlocking(context.Background(), CreateMarketDataJobInput{
		Provider:    "databento",
		APIKey:      "db-test",
		Symbols:     []string{"XSP"},
		FromDate:    "2026-11-19",
		ToDate:      "2026-11-19",
		MinDTE:      0,
		MaxDTE:      0,
		Concurrency: 1,
		Source:      "test",
	})
	if err != nil {
		t.Fatalf("EnsureRangeBlocking: %v", err)
	}
	if job.Status != "completed" {
		t.Fatalf("job.Status = %q, err=%q, want completed", job.Status, job.ErrorMsg)
	}

	cache, err := svc.openCacheStore()
	if err != nil {
		t.Fatalf("openCacheStore: %v", err)
	}
	if !cache.HasUnderlying("XSP", "2026-11-19") {
		t.Fatal("expected synthesized XSP underlying bars cached on disk")
	}
	bars, err := cache.ReadUnderlyingBars("XSP", "2026-11-19")
	if err != nil || len(bars) != 390 {
		t.Fatalf("ReadUnderlyingBars(XSP, 2026-11-19) = (%d bars, %v), want 390 bars", len(bars), err)
	}
	if bars[0].Close < 600.45 || bars[0].Close > 600.55 {
		t.Fatalf("synthesized XSP spot = %.4f, want ~600.50", bars[0].Close)
	}
}
