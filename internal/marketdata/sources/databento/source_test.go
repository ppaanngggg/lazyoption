package databento

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/marketdata"
)

func TestSource_FetchAllSchemas(t *testing.T) {
	loc := marketdata.NYLocation()
	ts1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if strings.HasSuffix(r.URL.Path, "/v0/metadata.get_cost") {
			switch r.FormValue("schema") {
			case "ohlcv-1m":
				_, _ = w.Write([]byte("0.0005"))
			case "definition":
				_, _ = w.Write([]byte("0.0202"))
			case "cbbo-1m":
				_, _ = w.Write([]byte("0.0110"))
			default:
				http.Error(w, "unknown schema", http.StatusBadRequest)
			}
			return
		}
		switch r.FormValue("schema") {
		case "ohlcv-1m":
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"open":"580","high":"581","low":"579","close":"580.5","volume":"100"}`+"\n", ts1000)
		case "definition":
			fmt.Fprintf(w, `{"hd":{"instrument_id":1001},"raw_symbol":"SPY   261102P00570000","instrument_class":"P","strike_price":"570.000000000","unit_of_measure_qty":"100.000000000","min_price_increment":"0.010000000"}`+"\n")
			fmt.Fprintf(w, `{"hd":{"instrument_id":1002},"raw_symbol":"SPY   261218P00570000","instrument_class":"P","strike_price":"570.000000000","unit_of_measure_qty":"100.000000000","min_price_increment":"0.050000000"}`+"\n")
		case "cbbo-1m":
			if r.FormValue("stype_in") != "raw_symbol" {
				t.Errorf("expected raw_symbol, got %q", r.FormValue("stype_in"))
			}
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"ts_recv":"%d","symbol":"SPY   261102P00570000","levels":[{"bid_px":"1.10","ask_px":"1.20","bid_sz":45,"ask_sz":60}],"price":"1.15","size":"5","side":"A","flags":128}`+"\n", ts1000-5_000_000_000, ts1000)
		default:
			http.Error(w, "unknown schema", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	ctx := context.Background()

	bars, err := src.FetchUnderlyingDay(ctx, "SPY", "2026-11-02")
	if err != nil || len(bars) != 1 || bars[0].Close != 580.5 {
		t.Fatalf("FetchUnderlyingDay = (%+v, %v)", bars, err)
	}
	defs, err := src.FetchOptionDefinitionsDay(ctx, "SPY", "2026-11-02")
	if err != nil || len(defs) != 2 || defs[0].InstrumentID != 1001 || defs[0].ContractMultiplier != 100 || defs[0].MinPriceIncrement != 0.01 || defs[1].MinPriceIncrement != 0.05 {
		t.Fatalf("FetchOptionDefinitionsDay = (%+v, %v)", defs, err)
	}
	grouped := marketdata.GroupDefinitionsByExpiration(defs)
	quotes, err := src.FetchOptionQuotesForExpiration(ctx, "SPY", "2026-11-02", "2026-11-02", grouped["2026-11-02"])
	if err != nil || len(quotes) != 1 || quotes[0].Bid != 1.10 || quotes[0].Ask != 1.20 || quotes[0].BidSize != 45 || quotes[0].AskSize != 60 || quotes[0].LastSize != 5 || quotes[0].Side != "A" || quotes[0].Flags != 128 || quotes[0].TsRecvNs != ts1000 || quotes[0].TsEventNs != ts1000-5_000_000_000 {
		t.Fatalf("FetchOptionQuotesForExpiration = (%+v, %v)", quotes, err)
	}
	c1, err := src.EstimateUnderlyingDayCost(ctx, "SPY", "2026-11-02")
	if err != nil || c1 != 0.0005 {
		t.Fatalf("EstimateUnderlyingDayCost = (%v, %v)", c1, err)
	}
	c2, err := src.EstimateOptionDefinitionsDayCost(ctx, "SPY", "2026-11-02")
	if err != nil || c2 != 0.0202 {
		t.Fatalf("EstimateOptionDefinitionsDayCost = (%v, %v)", c2, err)
	}
	c3, err := src.EstimateOptionQuotesCost(ctx, "SPY", "2026-11-02", grouped["2026-11-02"])
	if err != nil || c3 != 0.0110 {
		t.Fatalf("EstimateOptionQuotesCost = (%v, %v)", c3, err)
	}
}

func TestSource_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"detail":"Insufficient credits"}`))
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	_, err := src.FetchUnderlyingDay(context.Background(), "SPY", "2026-11-02")
	if err == nil || !strings.Contains(err.Error(), "402") || !strings.Contains(err.Error(), "Insufficient credits") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSource_RetryOn429AndChunking(t *testing.T) {
	loc := marketdata.NYLocation()
	ts1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

	// 1. Missing API key fails fast without network.
	noKeySrc := New(Config{APIKey: ""})
	if _, err := noKeySrc.FetchUnderlyingDay(context.Background(), "SPY", "2026-11-02"); err == nil {
		t.Fatal("expected error when API key is missing")
	}

	// 2. HTTP 429 retries and recovers; >1500 symbols chunk into 2 HTTP requests.
	var ohlcvAttempts atomic.Int32
	var cbboChunks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if strings.HasSuffix(r.URL.Path, "/v0/metadata.get_cost") {
			switch r.FormValue("schema") {
			case "ohlcv-1m":
				_, _ = w.Write([]byte("0.0005"))
			case "definition":
				_, _ = w.Write([]byte("0.0202"))
			case "cbbo-1m":
				_, _ = w.Write([]byte("0.0110"))
			default:
				http.Error(w, "unknown schema", http.StatusBadRequest)
			}
			return
		}
		switch r.FormValue("schema") {
		case "ohlcv-1m":
			if ohlcvAttempts.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"detail":"rate limited"}`))
				return
			}
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"open":"580","high":"581","low":"579","close":"580.5","volume":"100"}`+"\n", ts1000)
		case "cbbo-1m":
			cbboChunks.Add(1)
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"symbol":"SPY   261102P00570000","levels":[{"bid_px":"1.10","ask_px":"1.20"}],"price":"1.15","size":"5"}`+"\n", ts1000)
		}
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	bars, err := src.FetchUnderlyingDay(context.Background(), "SPY", "2026-11-02")
	if err != nil || len(bars) != 1 || ohlcvAttempts.Load() != 2 {
		t.Fatalf("429 retry failed: bars=%d attempts=%d err=%v", len(bars), ohlcvAttempts.Load(), err)
	}

	manySyms := make([]string, 1600)
	for i := range manySyms {
		manySyms[i] = fmt.Sprintf("SPY   261102P%08d", (400+i)*1000)
	}
	quotes, err := src.FetchOptionQuotesForExpiration(context.Background(), "SPY", "2026-11-02", "2026-11-02", manySyms)
	if err != nil || len(quotes) != 2 || cbboChunks.Load() != 2 {
		t.Fatalf("chunking failed: quotes=%d chunks=%d err=%v", len(quotes), cbboChunks.Load(), err)
	}
}

func TestSource_IndexRoutingAndEntitlementHint(t *testing.T) {
	loc := marketdata.NYLocation()
	ts1000 := time.Date(2026, 11, 2, 10, 0, 0, 0, loc).UnixNano()

	type reqRecord struct {
		path    string
		dataset string
		schema  string
		symbols string
	}
	var recorded []reqRecord

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		rec := reqRecord{
			path:    r.URL.Path,
			dataset: r.FormValue("dataset"),
			schema:  r.FormValue("schema"),
			symbols: r.FormValue("symbols"),
		}
		recorded = append(recorded, rec)

		if strings.HasSuffix(r.URL.Path, "/v0/metadata.get_cost") {
			switch rec.schema {
			case "ohlcv-1m":
				_, _ = w.Write([]byte("0.0004"))
			case "definition":
				_, _ = w.Write([]byte("0.0150"))
			default:
				http.Error(w, "unknown schema", http.StatusBadRequest)
			}
			return
		}
		switch rec.schema {
		case "ohlcv-1m":
			fmt.Fprintf(w, `{"hd":{"ts_event":"%d"},"open":"695.10","high":"696.20","low":"694.80","close":"695.75","volume":"0"}`+"\n", ts1000)
		case "definition":
			fmt.Fprintf(w, `{"hd":{"instrument_id":2001},"raw_symbol":"XSP   261102P00690000","instrument_class":"P","strike_price":"690.000000000","unit_of_measure_qty":"100.000000000","min_price_increment":"0.010000000"}`+"\n")
		default:
			http.Error(w, "unknown schema", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	ctx := context.Background()

	cost, err := src.EstimateUnderlyingDayCost(ctx, "xsp", "2026-11-02")
	if err != nil || cost != 0.0004 {
		t.Fatalf("EstimateUnderlyingDayCost(XSP) = (%v, %v)", cost, err)
	}
	bars, err := src.FetchUnderlyingDay(ctx, "XSP", "2026-11-02")
	if err != nil || len(bars) != 1 || bars[0].Close != 695.75 || bars[0].Volume != 0 {
		t.Fatalf("FetchUnderlyingDay(XSP) = (%+v, %v)", bars, err)
	}
	defCost, err := src.EstimateOptionDefinitionsDayCost(ctx, "XSP", "2026-11-02")
	if err != nil || defCost != 0.0150 {
		t.Fatalf("EstimateOptionDefinitionsDayCost(XSP) = (%v, %v)", defCost, err)
	}
	defs, err := src.FetchOptionDefinitionsDay(ctx, "XSP", "2026-11-02")
	if err != nil || len(defs) != 1 || defs[0].Strike != 690 {
		t.Fatalf("FetchOptionDefinitionsDay(XSP) = (%+v, %v)", defs, err)
	}

	want := []reqRecord{
		{path: "/v0/metadata.get_cost", dataset: "DBIX.CORE", schema: "ohlcv-1m", symbols: "XSP"},
		{path: "/v0/timeseries.get_range", dataset: "DBIX.CORE", schema: "ohlcv-1m", symbols: "XSP"},
		{path: "/v0/metadata.get_cost", dataset: "OPRA.PILLAR", schema: "definition", symbols: "XSP.OPT"},
		{path: "/v0/timeseries.get_range", dataset: "OPRA.PILLAR", schema: "definition", symbols: "XSP.OPT"},
	}
	if len(recorded) != len(want) {
		t.Fatalf("recorded %d requests (%+v), want %d", len(recorded), recorded, len(want))
	}
	for i := range want {
		if recorded[i] != want[i] {
			t.Errorf("request[%d] = %+v, want %+v", i, recorded[i], want[i])
		}
	}

	// Verify 402 and 403 for index symbols include DBIX.CORE entitlement hint, while SPY does not.
	for _, code := range []int{http.StatusPaymentRequired, http.StatusForbidden} {
		errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"detail":"dataset not entitled"}`))
		}))
		errSrc := New(Config{APIKey: "db-test", BaseURL: errSrv.URL})

		_, fetchErr := errSrc.FetchUnderlyingDay(ctx, "XSP", "2026-11-02")
		if fetchErr == nil || !strings.Contains(fetchErr.Error(), "DBIX.CORE") {
			t.Errorf("FetchUnderlyingDay(XSP) HTTP %d err = %v, want DBIX.CORE hint", code, fetchErr)
		}
		_, costErr := errSrc.EstimateUnderlyingDayCost(ctx, "XSP", "2026-11-02")
		if costErr == nil || !strings.Contains(costErr.Error(), "DBIX.CORE") {
			t.Errorf("EstimateUnderlyingDayCost(XSP) HTTP %d err = %v, want DBIX.CORE hint", code, costErr)
		}
		_, spyErr := errSrc.FetchUnderlyingDay(ctx, "SPY", "2026-11-02")
		if spyErr == nil || strings.Contains(spyErr.Error(), "DBIX.CORE") {
			t.Errorf("FetchUnderlyingDay(SPY) HTTP %d err = %v, should not mention DBIX.CORE", code, spyErr)
		}
		errSrv.Close()
	}
}

func TestSource_IndexUnavailableRangeCachesStart(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"detail":{"case":"dataset_unavailable_range","message":"unavailable","payload":{"available_start":"2026-12-03T00:00:00.000000000Z","dataset":"DBIX.CORE"}}}`))
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	ctx := context.Background()

	// First call hits server, returns ErrUnderlyingUnavailable, and caches available_start = 2026-12-03.
	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2026-11-20"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2026-11-20) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// Subsequent earlier date must short-circuit with 0 HTTP hits.
	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2026-11-19"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2026-11-19) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected short-circuit with 0 additional HTTP hits, got %d total", hits.Load())
	}
}

func TestSource_IndexBeforeAvailableStartUpgradesToSubscriptionStart(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
		if n == 1 {
			_, _ = w.Write([]byte(`{"case":"data_start_before_available_start","payload":{"available_start":"2025-12-07T00:00:00.000000000Z","dataset":"DBIX.CORE"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"case":"dataset_unavailable_range","payload":{"available_start":"2026-12-03T00:00:00.000000000Z","dataset":"DBIX.CORE"}}`))
	}))
	defer srv.Close()

	src := New(Config{APIKey: "db-test", BaseURL: srv.URL})
	ctx := context.Background()

	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2025-01-02"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2025-01-02) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2025-01-03"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2025-01-03) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 hit after caching 2025-12-07, got %d", hits.Load())
	}
	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2025-12-08"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2025-12-08) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if _, err := src.FetchUnderlyingDay(ctx, "XSP", "2026-11-20"); !errors.Is(err, marketdata.ErrUnderlyingUnavailable) {
		t.Fatalf("FetchUnderlyingDay(2026-11-20) err = %v, want ErrUnderlyingUnavailable", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 total hits after upgrading available_start to 2026-12-03, got %d", hits.Load())
	}
}
