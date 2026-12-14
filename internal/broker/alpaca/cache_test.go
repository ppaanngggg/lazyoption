package alpaca

import (
	"context"
	"net/http"
	"net/http/httptest"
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

	exps, err := c.GetExpirations(context.Background(), "SPY")
	if err != nil || len(exps) != 2 || gotGTE != "2026-06-10" {
		t.Fatalf("GetExpirations: exps=%v gotGTE=%q err=%v", exps, gotGTE, err)
	}
	// Second call hits 15m TTL cache.
	exps2, err := c.GetExpirations(context.Background(), "SPY")
	if err != nil || len(exps2) != 2 || hits.Load() != 1 {
		t.Fatalf("cached GetExpirations: exps=%v hits=%d err=%v", exps2, hits.Load(), err)
	}
}
