package alpaca

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/broker"
)

func TestAlpacaClient_UnderlyingSnapshotsAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/v2/stocks/snapshots" && r.URL.Query().Get("feed") == "" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"subscription does not permit querying recent SIP data"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"SPY": {
				"latestTrade": {"p": 602.50},
				"dailyBar": {"o": 600.00, "c": 602.50, "vw": 601.20},
				"prevDailyBar": {"c": 598.00}
			}
		}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	snaps, err := c.GetUnderlyingSnapshots(ctx, []string{"SPY"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots: %v", err)
	}
	spy := snaps["SPY"]
	if spy.Price != 602.50 || spy.SessionOpen != 600.00 || spy.PriorClose != 598.00 || spy.VWAP != 601.20 {
		t.Fatalf("unexpected snapshot: %+v", spy)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 requests (SIP 403 + IEX fallback), got %d", hits.Load())
	}

	// Second call within TTL must hit cache (0 additional HTTP calls).
	snaps2, err := c.GetUnderlyingSnapshots(ctx, []string{"SPY"})
	if err != nil || snaps2["SPY"].VWAP != 601.20 {
		t.Fatalf("cached GetUnderlyingSnapshots: snaps=%+v err=%v", snaps2, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected cache hit with 0 extra HTTP requests, got %d total", hits.Load())
	}
}

func TestAlpacaClient_GetORBRange_DailyCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"bars": [
				{"t": "2026-06-10T13:30:00Z", "o": 600.0, "h": 601.5, "l": 599.2, "c": 601.0, "v": 1000},
				{"t": "2026-06-10T13:44:00Z", "o": 601.0, "h": 602.3, "l": 600.1, "c": 602.0, "v": 1200}
			]
		}`))
	}))
	defer srv.Close()

	loc := alpacaNYLocation()
	openET := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	// Before window closes (09:40 ET < 09:45 ET): not ready, 0 HTTP calls.
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 9, 40, 0, 0, loc) }
	rng, err := c.GetORBRange(context.Background(), "SPY", openET, 15)
	if err != nil || rng.Ready || hits.Load() != 0 {
		t.Fatalf("before window: rng=%+v err=%v hits=%d", rng, err, hits.Load())
	}

	// After window closes (09:46 ET): fetches once and caches permanently for the day.
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 9, 46, 0, 0, loc) }
	rng, err = c.GetORBRange(context.Background(), "SPY", openET, 15)
	if err != nil || !rng.Ready || rng.High != 602.3 || rng.Low != 599.2 {
		t.Fatalf("after window: rng=%+v err=%v", rng, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", hits.Load())
	}

	// Later in the same day (14:00 ET): cache hit, still 1 HTTP call total.
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, loc) }
	rng2, err := c.GetORBRange(context.Background(), "SPY", openET, 15)
	if err != nil || rng2 != rng || hits.Load() != 1 {
		t.Fatalf("cached ORB: rng2=%+v err=%v hits=%d", rng2, err, hits.Load())
	}
}

func TestAlpacaClient_GetOptionContracts_AndChainCacheReuse(t *testing.T) {
	var chainHits, contractSnapHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/options/contracts":
			chainHits.Add(1)
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"symbol": "SPY260610P00595000", "underlying_symbol": "SPY", "type": "put", "strike_price": "595", "expiration_date": "2026-06-10", "open_interest": "5000", "ppind": true}
				]
			}`))
		case "/v1beta1/options/snapshots/SPY":
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610P00595000": {"latestQuote": {"bp": 1.20, "ap": 1.24, "bs": 50, "as": 40}, "latestTrade": {"p": 1.22, "s": 10}}
				}
			}`))
		case "/v1beta1/options/snapshots":
			contractSnapHits.Add(1)
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610C00605000": {"latestQuote": {"bp": 0.90, "ap": 0.94, "bs": 20, "as": 30}, "latestTrade": {"p": 0.92, "s": 5}}
				}
			}`))
		}
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	// Warm full chain cache + ppind metadata.
	chain, err := c.GetOptionChain(ctx, "SPY", "2026-06-10")
	if err != nil || len(chain) != 1 || !chain[0].PennyProgram {
		t.Fatalf("GetOptionChain: chain=%+v err=%v", chain, err)
	}
	if isPenny, known := c.IsPennyProgram("SPY"); !known || !isPenny {
		t.Fatalf("IsPennyProgram(SPY) = (%v, %v), want (true, true)", isPenny, known)
	}

	// Lookup contract already in unexpired chain cache -> 0 contractSnapHits!
	got, err := c.GetOptionContracts(ctx, "SPY", "2026-06-10", []string{"SPY260610P00595000"})
	if err != nil || len(got) != 1 || got[0].Bid != 1.20 || contractSnapHits.Load() != 0 {
		t.Fatalf("GetOptionContracts chain reuse: got=%+v err=%v hits=%d", got, err, contractSnapHits.Load())
	}

	// Lookup contract NOT in chain cache -> hits /v1beta1/options/snapshots?symbols=...
	got2, err := c.GetOptionContracts(ctx, "SPY", "2026-06-10", []string{"SPY260610C00605000"})
	if err != nil || len(got2) != 1 || got2[0].Strike != 605 || got2[0].OptionType != "call" || got2[0].Bid != 0.90 || !got2[0].PennyProgram {
		t.Fatalf("GetOptionContracts direct lookup: got=%+v err=%v", got2, err)
	}
	if contractSnapHits.Load() != 1 {
		t.Fatalf("expected 1 direct contract snapshot call, got %d", contractSnapHits.Load())
	}
}

func TestAlpacaClient_SingleflightChainAnd429Retry(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if r.URL.Path == "/v2/options/contracts" && n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"rate limit exceeded"}`))
			return
		}
		if r.URL.Path == "/v2/options/contracts" {
			time.Sleep(15 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"option_contracts":[{"symbol":"SPY260610P00595000","underlying_symbol":"SPY","type":"put","strike_price":"595","expiration_date":"2026-06-10","ppind":true}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"snapshots":{"SPY260610P00595000":{"latestQuote":{"bp":1.10,"ap":1.14}}}}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	// 5 concurrent callers for the same chain should coalesce into 1 flight (2 contract attempts due to 429 retry + 1 snapshot call = 3).
	var wg sync.WaitGroup
	results := make([][]broker.OptionContract, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ch, err := c.GetOptionChain(ctx, "SPY", "2026-06-10")
			if err != nil {
				t.Errorf("caller %d error: %v", idx, err)
				return
			}
			// Mutate returned slice to verify shallow-clone isolation under -race.
			if len(ch) > 0 {
				ch[0].Greeks.Delta = float64(idx)
			}
			results[idx] = ch
		}(i)
	}
	wg.Wait()

	if attempts.Load() != 3 {
		t.Fatalf("expected 3 HTTP calls total (1 429 + 1 retry + 1 snapshot) across 5 concurrent callers, got %d", attempts.Load())
	}
	for i, ch := range results {
		if len(ch) != 1 || ch[0].Greeks.Delta != float64(i) {
			t.Fatalf("caller %d got unexpected isolated slice: %+v", i, ch)
		}
	}
}

func TestAlpacaClient_PostOrderNotRetriedOn429(t *testing.T) {
	var postHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		postHits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"too many requests"}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	_, err := c.PlaceOrder(context.Background(), "", broker.OrderRequest{
		Symbol:    "SPY",
		OrderType: "limit",
		Price:     1.0,
		Legs:      []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: "SPY260610P00595000", Quantity: 1}},
	})
	if err == nil {
		t.Fatal("expected PlaceOrder 429 error")
	}
	if postHits.Load() != 1 {
		t.Fatalf("POST /v2/orders must NEVER retry on 429, got %d attempts", postHits.Load())
	}
}

func TestSharedClientPool(t *testing.T) {
	a := SharedClient("sandbox", "PK-POOL-1", "SEC-1")
	b := SharedClient("sandbox", "PK-POOL-1", "SEC-1")
	c := SharedClient("production", "PK-POOL-1", "SEC-1")
	if a != b {
		t.Fatal("expected identical credentials to return same shared client instance")
	}
	if a == c {
		t.Fatal("expected different env to return distinct shared client instance")
	}
}

func TestAlpacaClient_GetExpirations_ETTimezoneAndCache(t *testing.T) {
	var gotGTE string
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotGTE = r.URL.Query().Get("expiration_date_gte")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"option_contracts": [
				{"symbol": "SPY260610P00595000", "underlying_symbol": "SPY", "type": "put", "strike_price": "595", "expiration_date": "2026-06-10", "ppind": true},
				{"symbol": "SPY260612P00595000", "underlying_symbol": "SPY", "type": "put", "strike_price": "595", "expiration_date": "2026-06-12", "ppind": true}
			]
		}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	// 2026-06-10 21:30 EDT == 2026-06-11 01:30 UTC: must query ET date 2026-06-10, not UTC 2026-06-11.
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 11, 1, 30, 0, 0, time.UTC)
	}

	exps, err := c.GetExpirations(context.Background(), "SPY", "", "")
	if err != nil || len(exps) != 2 || gotGTE != "2026-06-10" {
		t.Fatalf("GetExpirations: exps=%v gotGTE=%q err=%v", exps, gotGTE, err)
	}
	// Second call hits 15m TTL cache.
	exps2, err := c.GetExpirations(context.Background(), "SPY", "", "")
	if err != nil || len(exps2) != 2 || hits.Load() != 1 {
		t.Fatalf("cached GetExpirations: exps=%v hits=%d err=%v", exps2, hits.Load(), err)
	}
}

func TestAlpacaClient_OptionSnapshotVolume_DailyBarPreferred(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/options/contracts":
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"symbol": "SPY260610P00595000", "underlying_symbol": "SPY", "type": "put", "strike_price": "595", "expiration_date": "2026-06-10", "open_interest": "5000"},
					{"symbol": "SPY260610P00590000", "underlying_symbol": "SPY", "type": "put", "strike_price": "590", "expiration_date": "2026-06-10", "open_interest": "2000"}
				]
			}`))
		case "/v1beta1/options/snapshots/SPY":
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610P00595000": {
						"dailyBar": {"o": 1.10, "h": 1.35, "l": 1.05, "c": 1.22, "v": 4250},
						"latestQuote": {"bp": 1.20, "ap": 1.24},
						"latestTrade": {"p": 1.22, "s": 10}
					},
					"SPY260610P00590000": {
						"latestQuote": {"bp": 0.60, "ap": 0.64},
						"latestTrade": {"p": 0.62, "s": 17}
					}
				}
			}`))
		case "/v1beta1/options/snapshots":
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610C00605000": {
						"dailyBar": {"v": 9100},
						"latestQuote": {"bp": 0.90, "ap": 0.94},
						"latestTrade": {"p": 0.92, "s": 5}
					}
				}
			}`))
		}
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	chain, err := c.GetOptionChain(ctx, "SPY", "2026-06-10")
	if err != nil || len(chain) != 2 {
		t.Fatalf("GetOptionChain: chain=%+v err=%v", chain, err)
	}
	if chain[0].Volume != 4250 {
		t.Fatalf("expected dailyBar.v=4250 for chain[0], got %d", chain[0].Volume)
	}
	if chain[1].Volume != 17 {
		t.Fatalf("expected fallback latestTrade.s=17 when dailyBar nil, got %d", chain[1].Volume)
	}

	got, err := c.GetOptionContracts(ctx, "SPY", "2026-06-10", []string{"SPY260610C00605000"})
	if err != nil || len(got) != 1 || got[0].Volume != 9100 {
		t.Fatalf("GetOptionContracts dailyBar.v: got=%+v err=%v", got, err)
	}
}

func TestAlpacaClient_GetOptionContracts_NoStaleChainCacheAndPagination(t *testing.T) {
	var snapHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/options/contracts":
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"symbol": "SPY260610P00595000", "underlying_symbol": "SPY", "type": "put", "strike_price": "595", "expiration_date": "2026-06-10"}
				]
			}`))
		case "/v1beta1/options/snapshots/SPY":
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610P00595000": {"latestQuote": {"bp": 1.20, "ap": 1.24}}
				}
			}`))
		case "/v1beta1/options/snapshots":
			snapHits.Add(1)
			if r.URL.Query().Get("limit") != "100" {
				t.Fatalf("expected limit=100 on option contract snapshots, got %q", r.URL.Query().Get("limit"))
			}
			if r.URL.Query().Get("page_token") == "" {
				_, _ = w.Write([]byte(`{
					"snapshots": {
						"SPY260610P00595000": {"latestQuote": {"bp": 1.80, "ap": 1.84}}
					},
					"next_page_token": "tok2"
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY260610P00590000": {"latestQuote": {"bp": 0.95, "ap": 0.99}}
				},
				"next_page_token": null
			}`))
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time { return now }
	ctx := context.Background()

	// Warm full chain cache at t=0 (chains TTL=20s, optionContracts TTL=5s).
	if _, err := c.GetOptionChain(ctx, "SPY", "2026-06-10"); err != nil {
		t.Fatalf("GetOptionChain: %v", err)
	}

	// At t=2s (< 5s): hits fresh optionContracts cache (0 extra HTTP calls).
	now = now.Add(2 * time.Second)
	got1, err := c.GetOptionContracts(ctx, "SPY", "2026-06-10", []string{"SPY260610P00595000"})
	if err != nil || len(got1) != 1 || got1[0].Bid != 1.20 || snapHits.Load() != 0 {
		t.Fatalf("t=2s cache hit failed: got=%+v hits=%d err=%v", got1, snapHits.Load(), err)
	}

	// At t=6s (> 5s contractsTTL, still < 20s chainTTL): MUST NOT return 20s-stale chain cache!
	// Must fetch fresh quotes with limit=100 and paginate next_page_token.
	now = now.Add(4 * time.Second)
	got2, err := c.GetOptionContracts(ctx, "SPY", "2026-06-10", []string{"SPY260610P00595000", "SPY260610P00590000"})
	if err != nil || len(got2) != 2 {
		t.Fatalf("t=6s fresh fetch failed: got=%+v err=%v", got2, err)
	}
	if got2[0].Bid != 1.80 || got2[1].Bid != 0.95 {
		t.Fatalf("expected fresh paginated quotes (1.80, 0.95), got %+v", got2)
	}
	if snapHits.Load() != 2 {
		t.Fatalf("expected 2 paginated snapshot HTTP calls, got %d", snapHits.Load())
	}
}

func TestAlpacaClient_SIP403_RememberedPerClient(t *testing.T) {
	var sipCalls, iexCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		feed := r.URL.Query().Get("feed")
		if feed == "" {
			sipCalls.Add(1)
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"subscription does not permit SIP"}`))
			return
		}
		iexCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v2/stocks/snapshots" {
			_, _ = w.Write([]byte(`{"SPY":{"latestTrade":{"p":600.0}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"bars":[{"t":"2026-06-10T13:30:00Z","o":600,"h":601,"l":599,"c":600.5,"v":100}]}`))
	}))
	defer srv.Close()

	loc := alpacaNYLocation()
	now := time.Date(2026, 6, 10, 10, 0, 0, 0, loc)
	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time { return now }
	ctx := context.Background()

	// First call: 1 SIP 403 + 1 IEX success.
	if _, err := c.GetUnderlyingSnapshots(ctx, []string{"SPY"}); err != nil {
		t.Fatalf("first snapshot: %v", err)
	}
	if sipCalls.Load() != 1 || iexCalls.Load() != 1 {
		t.Fatalf("after first snapshot: sip=%d iex=%d, want 1, 1", sipCalls.Load(), iexCalls.Load())
	}

	// Advance past snapshotTTL (5s): second call must go directly to IEX (0 additional SIP calls).
	now = now.Add(10 * time.Second)
	if _, err := c.GetUnderlyingSnapshots(ctx, []string{"SPY"}); err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	if sipCalls.Load() != 1 || iexCalls.Load() != 2 {
		t.Fatalf("after second snapshot: sip=%d iex=%d, want 1, 2", sipCalls.Load(), iexCalls.Load())
	}

	// ORB bars on the same client must also go directly to IEX without retrying SIP.
	openET := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	if _, err := c.GetORBRange(ctx, "SPY", openET, 15); err != nil {
		t.Fatalf("GetORBRange: %v", err)
	}
	if sipCalls.Load() != 1 || iexCalls.Load() != 3 {
		t.Fatalf("after ORB: sip=%d iex=%d, want 1, 3", sipCalls.Load(), iexCalls.Load())
	}
}

func TestAlpacaClient_GetExpirations_Limit10000AndNoEmptyCache(t *testing.T) {
	var hits atomic.Int32
	var gotLimit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		gotLimit = r.URL.Query().Get("limit")
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"option_contracts":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"option_contracts":[{"expiration_date":"2026-06-12"}]}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	// First call returns empty -> must NOT be cached for 15 minutes.
	exps1, err := c.GetExpirations(ctx, "SPY", "", "")
	if err != nil || len(exps1) != 0 {
		t.Fatalf("first GetExpirations: exps=%v err=%v", exps1, err)
	}
	if gotLimit != "10000" {
		t.Fatalf("expected limit=10000, got %q", gotLimit)
	}

	// Second call must re-query and return the populated expiration.
	exps2, err := c.GetExpirations(ctx, "SPY", "", "")
	if err != nil || len(exps2) != 1 || exps2[0] != "2026-06-12" || hits.Load() != 2 {
		t.Fatalf("second GetExpirations: exps=%v hits=%d err=%v", exps2, hits.Load(), err)
	}
}

func TestAlpacaClient_GetExpirations_DateRangeAndSubsumptionCache(t *testing.T) {
	var hits atomic.Int32
	var lastQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		lastQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"option_contracts": [
				{"expiration_date": "2026-06-10"},
				{"expiration_date": "2026-06-12"},
				{"expiration_date": "2026-06-15"},
				{"expiration_date": "2026-06-26"}
			]
		}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	// 1) Inverted range returns empty with zero HTTP calls.
	inv, err := c.GetExpirations(ctx, "SPY", "2026-06-15", "2026-06-10")
	if err != nil || len(inv) != 0 || hits.Load() != 0 {
		t.Fatalf("inverted range: exps=%v hits=%d err=%v", inv, hits.Load(), err)
	}

	// 2) 0DTE (minDate == maxDate) sends exact expiration_date=2026-06-10.
	exps0, err := c.GetExpirations(ctx, "SPY", "2026-06-10", "2026-06-10")
	if err != nil || len(exps0) != 1 || exps0[0] != "2026-06-10" || hits.Load() != 1 {
		t.Fatalf("0DTE query: exps=%v hits=%d err=%v", exps0, hits.Load(), err)
	}
	if !strings.Contains(lastQuery, "expiration_date=2026-06-10") || strings.Contains(lastQuery, "expiration_date_gte=") {
		t.Fatalf("0DTE query expected exact expiration_date, got %q", lastQuery)
	}

	// 3) Narrow 0DTE cache must NOT satisfy wider 3-5DTE query.
	exps35, err := c.GetExpirations(ctx, "SPY", "2026-06-13", "2026-06-15")
	if err != nil || len(exps35) != 1 || exps35[0] != "2026-06-15" || hits.Load() != 2 {
		t.Fatalf("3-5DTE query: exps=%v hits=%d err=%v", exps35, hits.Load(), err)
	}

	// 4) Fetch wider [2026-06-10, 2026-06-24]; subsequent narrower queries hit cache with zero extra calls.
	expsWide, err := c.GetExpirations(ctx, "SPY", "2026-06-10", "2026-06-24")
	if err != nil || len(expsWide) != 3 || hits.Load() != 3 {
		t.Fatalf("wide query: exps=%v hits=%d err=%v", expsWide, hits.Load(), err)
	}
	expsSub1, err := c.GetExpirations(ctx, "SPY", "2026-06-10", "2026-06-10")
	if err != nil || len(expsSub1) != 1 || expsSub1[0] != "2026-06-10" || hits.Load() != 3 {
		t.Fatalf("subsumed 0DTE query: exps=%v hits=%d err=%v", expsSub1, hits.Load(), err)
	}
	expsSub2, err := c.GetExpirations(ctx, "SPY", "2026-06-13", "2026-06-15")
	if err != nil || len(expsSub2) != 1 || expsSub2[0] != "2026-06-15" || hits.Load() != 3 {
		t.Fatalf("subsumed 3-5DTE query: exps=%v hits=%d err=%v", expsSub2, hits.Load(), err)
	}
}

func TestAlpacaClient_GetORBRange_FinalizationDelayAndPagination(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			// Early call at 09:45:05 before final bar settles.
			_, _ = w.Write([]byte(`{
				"bars": [{"t":"2026-06-10T13:30:00Z","o":600,"h":601.0,"l":599.5,"c":600.5,"v":100}]
			}`))
			return
		}
		if r.URL.Query().Get("page_token") == "" {
			_, _ = w.Write([]byte(`{
				"bars": [{"t":"2026-06-10T13:30:00Z","o":600,"h":601.0,"l":599.5,"c":600.5,"v":100}],
				"next_page_token": "bars-p2"
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"bars": [{"t":"2026-06-10T13:44:00Z","o":601,"h":603.5,"l":598.8,"c":602.0,"v":200}],
			"next_page_token": null
		}`))
	}))
	defer srv.Close()

	loc := alpacaNYLocation()
	openET := time.Date(2026, 6, 10, 9, 30, 0, 0, loc)
	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	c.nowFunc = func() time.Time {
		return time.Date(2026, 6, 10, 14, 0, 0, 0, time.UTC)
	}
	ctx := context.Background()

	// At 09:45:05 (within 10s of end=09:45:00): returns Ready=true, does NOT permanently cache.
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 9, 45, 5, 0, loc) }
	rng1, err := c.GetORBRange(ctx, "SPY", openET, 15)
	if err != nil || !rng1.Ready || rng1.High != 601.0 || rng1.Low != 599.5 || hits.Load() != 1 {
		t.Fatalf("early ORB: rng=%+v hits=%d err=%v", rng1, hits.Load(), err)
	}

	// At 09:45:15 (>= end+10s): re-fetches across 2 paginated pages and permanently caches.
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 9, 45, 15, 0, loc) }
	rng2, err := c.GetORBRange(ctx, "SPY", openET, 15)
	if err != nil || !rng2.Ready || rng2.High != 603.5 || rng2.Low != 598.8 || hits.Load() != 3 {
		t.Fatalf("finalized paginated ORB: rng=%+v hits=%d err=%v", rng2, hits.Load(), err)
	}

	// Subsequent call hits permanent daily cache (0 extra HTTP calls).
	c.nowFunc = func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, loc) }
	rng3, err := c.GetORBRange(ctx, "SPY", openET, 15)
	if err != nil || rng3 != rng2 || hits.Load() != 3 {
		t.Fatalf("cached ORB: rng=%+v hits=%d err=%v", rng3, hits.Load(), err)
	}
}

func TestAlpacaClient_SeparateTradingAndDataLimiters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/orders":
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`{"SPY":{"latestTrade":{"p":600}}}`))
		}
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	// Exhaust dataLimiter completely with a very slow refill rate.
	c.dataLimiter = &tokenBucket{
		ratePerSec: 0.01,
		burst:      1,
		tokens:     0,
		last:       time.Now(),
	}
	c.tradingLimiter = newTokenBucket(10, 10)

	// Trading API call must NOT be blocked by the exhausted dataLimiter.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := c.GetOrders(ctx, ""); err != nil {
		t.Fatalf("Trading API GetOrders was starved by dataLimiter: %v", err)
	}
}

func TestAlpacaClient_GlobalPennyProgramSharedAcrossClients(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/options/contracts":
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"symbol": "MELI260619P01500000", "underlying_symbol": "MELI", "type": "put", "strike_price": "1500", "expiration_date": "2026-06-19", "ppind": false}
				]
			}`))
		case "/v1beta1/options/snapshots/MELI":
			_, _ = w.Write([]byte(`{"snapshots": {"MELI260619P01500000": {"latestQuote": {"bp": 2.20, "ap": 2.40}}}}`))
		}
	}))
	defer srv.Close()

	// Dedicated market-data client fetches the chain and learns ppind=false for MELI.
	mdClient := NewClientWithBaseURLs(srv.URL, srv.URL, "PK-MD-ONLY", "SEC-MD-ONLY", srv.Client())
	// Separate trading account client never calls GetOptionChain or GetExpirations.
	tradeClient := NewClientWithBaseURLs(srv.URL, srv.URL, "PK-TRADE-ONLY", "SEC-TRADE-ONLY", srv.Client())

	chain, err := mdClient.GetOptionChain(context.Background(), "MELI", "2026-06-19")
	if err != nil || len(chain) != 1 || chain[0].PennyProgram || chain[0].MinPriceIncrement != 0.05 {
		t.Fatalf("unexpected MELI chain: %+v err=%v", chain, err)
	}

	if isPenny, known := tradeClient.IsPennyProgram("MELI"); !known || isPenny {
		t.Fatalf("expected separate tradeClient.IsPennyProgram(MELI) = (false, true) via shared ppind cache, got (%v, %v)", isPenny, known)
	}
}
