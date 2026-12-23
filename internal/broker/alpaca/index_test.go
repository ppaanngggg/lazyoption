package alpaca

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lazyoption/internal/engine"
)

func TestAlpacaClient_IndexSpotParity_ColdHotAndFallback(t *testing.T) {
	loc := alpacaNYLocation()
	// 2026-12-17 10:00:00 ET -> 6 hours until 16:00 ET close on 2026-12-17.
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, loc)
	expDate := "2026-12-17"
	expClose := time.Date(2026, 12, 17, 16, 0, 0, 0, loc)

	var (
		mu                  sync.Mutex
		stockSnapshotCalls  int
		contractsCalls      int
		fullChainCalls      int
		specificSnapCalls   int
		lastSpecificSymbols []string
		// Simulated true spot & quote generator state.
		simSpot          = 696.40
		hotOneSidedEmpty = false
	)

	// Helper to synthesize option bid/ask around true spot S such that:
	// cMid - pMid = (S - K) / exp(r*T)
	// => K + exp(r*T)*(cMid - pMid) == S exactly.
	makeQuote := func(optType string, strike, spot, tYears float64) (float64, float64) {
		expRT := math.Exp(engine.DefaultRiskFreeRate * tYears)
		diff := (spot - strike) / expRT
		// Add a realistic time value floor so both call and put have positive bids.
		tv := 1.20
		var mid float64
		if optType == "call" {
			if diff < 0 {
				mid = tv
			} else {
				mid = tv + diff
			}
		} else {
			if diff > 0 {
				mid = tv
			} else {
				mid = tv - diff
			}
		}
		return math.Round((mid-0.05)*10000) / 10000, math.Round((mid+0.05)*10000) / 10000
	}

	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/options/contracts" {
			t.Fatalf("unexpected trading request: %s %s", r.Method, r.URL.String())
		}
		mu.Lock()
		contractsCalls++
		curSpot := simSpot
		mu.Unlock()

		// Expiration discovery call (no exact expiration_date)
		if r.URL.Query().Get("expiration_date") == "" {
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"expiration_date":"2026-12-16"},
					{"expiration_date":"2026-12-18"},
					{"expiration_date":"2026-12-17"}
				],
				"next_page_token": null
			}`))
			return
		}

		// Chain contract list for 2026-12-17 around curSpot (plus one-sided & far strikes)
		base := math.Floor(curSpot)
		strikes := []float64{base - 5, base - 1, base, base + 1, base + 2, base + 5}
		type item struct {
			Symbol           string `json:"symbol"`
			UnderlyingSymbol string `json:"underlying_symbol"`
			Type             string `json:"type"`
			StrikePrice      string `json:"strike_price"`
			ExpirationDate   string `json:"expiration_date"`
		}
		var list []item
		expDay, _ := time.ParseInLocation("2006-01-02", expDate, loc)
		for _, k := range strikes {
			list = append(list,
				item{
					Symbol:           formatCompactOCC("XSP", expDay, "C", k),
					UnderlyingSymbol: "XSP",
					Type:             "call",
					StrikePrice:      fmt.Sprintf("%.2f", k),
					ExpirationDate:   expDate,
				},
				item{
					Symbol:           formatCompactOCC("XSP", expDay, "P", k),
					UnderlyingSymbol: "XSP",
					Type:             "put",
					StrikePrice:      fmt.Sprintf("%.2f", k),
					ExpirationDate:   expDate,
				},
			)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"option_contracts": list,
			"next_page_token":  nil,
		})
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v2/stocks/snapshots":
			mu.Lock()
			stockSnapshotCalls++
			mu.Unlock()
			t.Errorf("MUST NOT call /v2/stocks/snapshots for XSP, got query=%s", r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
			return

		case r.URL.Path == "/v1beta1/options/snapshots/XSP":
			mu.Lock()
			fullChainCalls++
			curSpot := simSpot
			curNow := now
			mu.Unlock()

			tYears := math.Max(0, expClose.Sub(curNow).Seconds()) / (365.0 * 86400.0)
			base := math.Floor(curSpot)
			expDay, _ := time.ParseInLocation("2006-01-02", expDate, loc)

			snaps := make(map[string]any)
			// Closest 2 strikes: base and base+1 -> exact parity at curSpot
			for _, k := range []float64{base, base + 1} {
				cb, ca := makeQuote("call", k, curSpot, tYears)
				pb, pa := makeQuote("put", k, curSpot, tYears)
				snaps[formatCompactOCC("XSP", expDay, "C", k)] = map[string]any{"latestQuote": map[string]any{"bp": cb, "ap": ca}}
				snaps[formatCompactOCC("XSP", expDay, "P", k)] = map[string]any{"latestQuote": map[string]any{"bp": pb, "ap": pa}}
			}
			// One-sided strike at base-1 (bid=0 on call -> must be ignored even though near ATM)
			snaps[formatCompactOCC("XSP", expDay, "C", base-1)] = map[string]any{"latestQuote": map[string]any{"bp": 0.0, "ap": 2.50}}
			snaps[formatCompactOCC("XSP", expDay, "P", base-1)] = map[string]any{"latestQuote": map[string]any{"bp": 0.50, "ap": 0.60}}
			// Missing put quote at base+2 (only call present -> must be ignored)
			snaps[formatCompactOCC("XSP", expDay, "C", base+2)] = map[string]any{"latestQuote": map[string]any{"bp": 0.40, "ap": 0.50}}
			// Far strikes (base-5, base+5) with skewed parity (+3.0 error) to prove only top 2 ATM pairs are averaged!
			for _, k := range []float64{base - 5, base + 5} {
				cb, ca := makeQuote("call", k, curSpot+3.0, tYears)
				pb, pa := makeQuote("put", k, curSpot+3.0, tYears)
				snaps[formatCompactOCC("XSP", expDay, "C", k)] = map[string]any{"latestQuote": map[string]any{"bp": cb, "ap": ca}}
				snaps[formatCompactOCC("XSP", expDay, "P", k)] = map[string]any{"latestQuote": map[string]any{"bp": pb, "ap": pa}}
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"snapshots":       snaps,
				"next_page_token": nil,
			})

		case r.URL.Path == "/v1beta1/options/snapshots":
			symsParam := r.URL.Query().Get("symbols")
			syms := strings.Split(symsParam, ",")
			sort.Strings(syms)

			mu.Lock()
			specificSnapCalls++
			lastSpecificSymbols = syms
			curSpot := simSpot
			curNow := now
			emptyMode := hotOneSidedEmpty
			mu.Unlock()

			tYears := math.Max(0, expClose.Sub(curNow).Seconds()) / (365.0 * 86400.0)
			snaps := make(map[string]any)
			for _, occ := range syms {
				_, _, optType, strike, err := parseOCCSymbol(occ)
				if err != nil {
					t.Fatalf("bad OCC symbol %q: %v", occ, err)
				}
				if emptyMode {
					snaps[occ] = map[string]any{"latestQuote": map[string]any{"bp": 0.0, "ap": 1.00}}
					continue
				}
				b, a := makeQuote(optType, strike, curSpot, tYears)
				snaps[occ] = map[string]any{"latestQuote": map[string]any{"bp": b, "ap": a}}
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"snapshots":       snaps,
				"next_page_token": nil,
			})

		default:
			t.Fatalf("unexpected data request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	ctx := context.Background()

	// --- 1. Cold start: uses full chain, picks top 2 ATM pairs, 0 stock snapshot calls ---
	snaps, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("cold-start GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snaps["XSP"].Price-696.40) > 1e-3 {
		t.Fatalf("cold-start XSP price = %.6f, want ~696.40", snaps["XSP"].Price)
	}
	mu.Lock()
	if stockSnapshotCalls != 0 || contractsCalls != 2 || fullChainCalls != 1 || specificSnapCalls != 0 {
		t.Fatalf("cold-start calls mismatch: stock=%d contracts=%d fullChain=%d specific=%d", stockSnapshotCalls, contractsCalls, fullChainCalls, specificSnapCalls)
	}
	mu.Unlock()

	// --- 1b. Within snapshotTTL (5s): returns cached value with 0 extra calls ---
	mu.Lock()
	now = now.Add(2 * time.Second)
	mu.Unlock()
	snapsCached, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("cached GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snapsCached["XSP"].Price-696.40) > 1e-3 {
		t.Fatalf("cached XSP price = %.6f, want ~696.40", snapsCached["XSP"].Price)
	}
	mu.Lock()
	if fullChainCalls != 1 || specificSnapCalls != 0 {
		t.Fatalf("expected 0 extra calls while within snapshotTTL, got fullChain=%d specific=%d", fullChainCalls, specificSnapCalls)
	}
	mu.Unlock()

	// --- 2. Hot path after snapshotTTL (5s) expires: requests ONLY 4 OCC contracts ---
	mu.Lock()
	now = now.Add(4 * time.Second) // total +6s (> 5s snapshotTTL & contractsTTL, < 20s chainTTL)
	simSpot = 696.85
	mu.Unlock()

	snapsHot, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("hot-path GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snapsHot["XSP"].Price-696.85) > 1e-3 {
		t.Fatalf("hot-path XSP price = %.6f, want ~696.85", snapsHot["XSP"].Price)
	}
	mu.Lock()
	if stockSnapshotCalls != 0 || contractsCalls != 2 || fullChainCalls != 1 || specificSnapCalls != 1 {
		t.Fatalf("hot-path calls mismatch: stock=%d contracts=%d fullChain=%d specific=%d", stockSnapshotCalls, contractsCalls, fullChainCalls, specificSnapCalls)
	}
	wantFour := []string{
		"XSP261217C00696000",
		"XSP261217C00697000",
		"XSP261217P00696000",
		"XSP261217P00697000",
	}
	if len(lastSpecificSymbols) != 4 {
		t.Fatalf("hot-path requested %d symbols (%v), want 4", len(lastSpecificSymbols), lastSpecificSymbols)
	}
	for i := range wantFour {
		if lastSpecificSymbols[i] != wantFour[i] {
			t.Fatalf("hot-path symbols = %v, want %v", lastSpecificSymbols, wantFour)
		}
	}
	mu.Unlock()

	// --- 3. Fallback when spot jumps > 2.5 steps (from 696.85 -> 702.25, delta = 5.4 > 2.5) ---
	// Still within the initial 20s chainTTL (total +12s), proving stale chain cache is evicted!
	mu.Lock()
	now = now.Add(6 * time.Second)
	simSpot = 702.25
	mu.Unlock()

	snapsJump, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("jump-fallback GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snapsJump["XSP"].Price-702.25) > 1e-3 {
		t.Fatalf("jump-fallback XSP price = %.6f, want ~702.25", snapsJump["XSP"].Price)
	}
	mu.Lock()
	if stockSnapshotCalls != 0 || specificSnapCalls != 2 || fullChainCalls != 2 {
		t.Fatalf("jump-fallback calls mismatch: stock=%d specific=%d fullChain=%d", stockSnapshotCalls, specificSnapCalls, fullChainCalls)
	}
	mu.Unlock()

	// --- 3b. Next hot-path call after jump uses new lastIndexSpot (~702.25 -> strikes 702 & 703) ---
	mu.Lock()
	now = now.Add(6 * time.Second)
	simSpot = 702.60
	mu.Unlock()

	snapsHot2, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("post-jump hot-path GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snapsHot2["XSP"].Price-702.60) > 1e-3 {
		t.Fatalf("post-jump hot-path XSP price = %.6f, want ~702.60", snapsHot2["XSP"].Price)
	}
	mu.Lock()
	if fullChainCalls != 2 || specificSnapCalls != 3 {
		t.Fatalf("post-jump hot-path calls mismatch: fullChain=%d specific=%d", fullChainCalls, specificSnapCalls)
	}
	wantNewFour := []string{
		"XSP261217C00702000",
		"XSP261217C00703000",
		"XSP261217P00702000",
		"XSP261217P00703000",
	}
	for i := range wantNewFour {
		if lastSpecificSymbols[i] != wantNewFour[i] {
			t.Fatalf("post-jump hot-path symbols = %v, want %v", lastSpecificSymbols, wantNewFour)
		}
	}
	mu.Unlock()

	// --- 3c. Fallback when hot-path 4 contracts have one-sided quotes ---
	mu.Lock()
	now = now.Add(6 * time.Second)
	hotOneSidedEmpty = true
	simSpot = 702.90
	mu.Unlock()

	snapsFallbackEmpty, err := c.GetUnderlyingSnapshots(ctx, []string{"XSP"})
	if err != nil {
		t.Fatalf("one-sided hot fallback GetUnderlyingSnapshots(XSP): %v", err)
	}
	if math.Abs(snapsFallbackEmpty["XSP"].Price-702.90) > 1e-3 {
		t.Fatalf("one-sided hot fallback price = %.6f, want ~702.90", snapsFallbackEmpty["XSP"].Price)
	}
	mu.Lock()
	if fullChainCalls != 3 || specificSnapCalls != 4 {
		t.Fatalf("one-sided hot fallback calls mismatch: fullChain=%d specific=%d", fullChainCalls, specificSnapCalls)
	}
	mu.Unlock()
}

func TestAlpacaClient_GetUnderlyingSnapshots_MixedStockAndIndex(t *testing.T) {
	loc := alpacaNYLocation()
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, loc) // 1 hour to close

	var stockQuery string
	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/options/contracts" {
			t.Fatalf("unexpected trading path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("expiration_date") == "" {
			_, _ = w.Write([]byte(`{"option_contracts":[{"expiration_date":"2026-12-18"}],"next_page_token":null}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"option_contracts": [
				{"symbol":"XSP261218C00600000","underlying_symbol":"XSP","type":"call","strike_price":"600.00","expiration_date":"2026-12-18"},
				{"symbol":"XSP261218P00600000","underlying_symbol":"XSP","type":"put","strike_price":"600.00","expiration_date":"2026-12-18"}
			],
			"next_page_token": null
		}`))
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/stocks/snapshots":
			stockQuery = r.URL.Query().Get("symbols")
			if strings.Contains(stockQuery, "XSP") {
				t.Errorf("stock snapshots must NEVER include XSP, got symbols=%s", stockQuery)
			}
			_, _ = w.Write([]byte(`{"SPY":{"latestTrade":{"p":601.50},"dailyBar":{"o":600.00,"c":601.50,"vw":600.75},"prevDailyBar":{"c":599.25}}}`))
		case "/v1beta1/options/snapshots/XSP":
			// 600 strike: cMid=2.50, pMid=1.50 => diff=1.00 => S = 600 + exp(0.045*T)*1.00
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"XSP261218C00600000": {"latestQuote": {"bp": 2.40, "ap": 2.60}},
					"XSP261218P00600000": {"latestQuote": {"bp": 1.40, "ap": 1.60}}
				},
				"next_page_token": null
			}`))
		default:
			t.Fatalf("unexpected data path: %s", r.URL.Path)
		}
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time { return now }

	snaps, err := c.GetUnderlyingSnapshots(context.Background(), []string{"SPY", "XSP"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots([SPY, XSP]): %v", err)
	}
	if stockQuery != "SPY" {
		t.Fatalf("stock snapshots symbols = %q, want %q", stockQuery, "SPY")
	}
	if snaps["SPY"].Price != 601.50 || snaps["SPY"].VWAP != 600.75 {
		t.Fatalf("unexpected SPY snapshot: %+v", snaps["SPY"])
	}
	expClose := time.Date(2026, 12, 18, 16, 0, 0, 0, loc)
	tYears := expClose.Sub(now).Seconds() / (365.0 * 86400.0)
	wantXSP := 600.0 + math.Exp(engine.DefaultRiskFreeRate*tYears)*(2.50-1.50)
	if math.Abs(snaps["XSP"].Price-wantXSP) > 1e-6 {
		t.Fatalf("XSP price = %.6f, want %.6f", snaps["XSP"].Price, wantXSP)
	}
}

func TestAlpacaClient_IndexIntradayBarsAndORB_ZeroHTTPCalls(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		t.Errorf("index symbol must NOT hit Alpaca stock bars API: %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	loc := alpacaNYLocation()
	sessionOpen := time.Date(2026, 12, 17, 9, 30, 0, 0, loc)
	c.nowFunc = func() time.Time { return sessionOpen.Add(45 * time.Minute) }

	ctx := context.Background()
	for _, sym := range []string{"XSP", "xsp", "SPX", "SPXW"} {
		bars, err := c.GetIntradayBars(ctx, sym, sessionOpen, sessionOpen.Add(30*time.Minute))
		if err != nil || bars != nil {
			t.Fatalf("GetIntradayBars(%q) = (%v, %v), want (nil, nil)", sym, bars, err)
		}
		orb, err := c.GetORBRange(ctx, sym, sessionOpen, 30)
		if err != nil || orb.Ready {
			t.Fatalf("GetORBRange(%q) = (%+v, %v), want ({Ready:false}, nil)", sym, orb, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls for index bars/ORB, got %d", hits.Load())
	}
}

func TestAlpacaClient_GetOptionChain_SkipsUntradableContracts(t *testing.T) {
	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"option_contracts": [
				{"symbol":"XSP261218P00600000","underlying_symbol":"XSP","type":"put","strike_price":"600.00","expiration_date":"2026-12-18","tradable":true},
				{"symbol":"XSP261218P00595000","underlying_symbol":"XSP","type":"put","strike_price":"595.00","expiration_date":"2026-12-18","tradable":false},
				{"symbol":"XSP261218C00605000","underlying_symbol":"XSP","type":"call","strike_price":"605.00","expiration_date":"2026-12-18"}
			],
			"next_page_token": null
		}`))
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"snapshots": {
				"XSP261218P00600000": {"latestQuote": {"bp": 2.00, "ap": 2.10}},
				"XSP261218P00595000": {"latestQuote": {"bp": 1.00, "ap": 1.10}},
				"XSP261218C00605000": {"latestQuote": {"bp": 1.50, "ap": 1.60}}
			},
			"next_page_token": null
		}`))
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	chain, err := c.GetOptionChain(context.Background(), "XSP", "2026-12-18")
	if err != nil {
		t.Fatalf("GetOptionChain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("expected 2 tradable contracts (skipping tradable:false), got %d: %+v", len(chain), chain)
	}
	for _, ct := range chain {
		if ct.Symbol == "XSP261218P00595000" {
			t.Fatalf("untradable contract XSP261218P00595000 must be skipped")
		}
	}
}

func TestAlpacaClient_SPXW_QueriesSPXAndFiltersRoot(t *testing.T) {
	loc := alpacaNYLocation()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, loc)
	expDate := "2026-12-17"
	expClose := time.Date(2026, 12, 17, 16, 0, 0, 0, loc)
	expDay, _ := time.ParseInLocation("2006-01-02", expDate, loc)

	var (
		mu                  sync.Mutex
		stockSnapshotCalls  int
		contractsCalls      int
		fullChainCalls      int
		specificSnapCalls   int
		lastSpecificSymbols []string
		simSpot             = 6962.50
	)

	makeQuote := func(optType string, strike, spot, tYears float64) (float64, float64) {
		expRT := math.Exp(engine.DefaultRiskFreeRate * tYears)
		diff := (spot - strike) / expRT
		tv := 5.00
		var mid float64
		if optType == "call" {
			if diff < 0 {
				mid = tv
			} else {
				mid = tv + diff
			}
		} else {
			if diff > 0 {
				mid = tv
			} else {
				mid = tv - diff
			}
		}
		return math.Round((mid-0.10)*100) / 100, math.Round((mid+0.10)*100) / 100
	}

	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/options/contracts" {
			t.Fatalf("unexpected trading request: %s %s", r.Method, r.URL.String())
		}
		undParam := r.URL.Query().Get("underlying_symbols")
		rootParam := r.URL.Query().Get("root_symbol")
		if undParam != "SPX" || rootParam != "SPXW" {
			t.Errorf("expected underlying_symbols=SPX&root_symbol=SPXW, got underlying_symbols=%q root_symbol=%q", undParam, rootParam)
			_, _ = w.Write([]byte(`{"option_contracts":[],"next_page_token":null}`))
			return
		}

		mu.Lock()
		contractsCalls++
		mu.Unlock()

		ppFalse := false
		type item struct {
			Symbol           string `json:"symbol"`
			UnderlyingSymbol string `json:"underlying_symbol"`
			RootSymbol       string `json:"root_symbol,omitempty"`
			Type             string `json:"type"`
			StrikePrice      string `json:"strike_price"`
			ExpirationDate   string `json:"expiration_date"`
			PPInd            *bool  `json:"ppind,omitempty"`
		}
		if r.URL.Query().Get("expiration_date") == "" {
			list := []item{
				{Symbol: formatCompactOCC("SPXW", expDay, "C", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", ExpirationDate: expDate, PPInd: &ppFalse},
				{Symbol: "SPX261218C06960000", UnderlyingSymbol: "SPX", RootSymbol: "SPX", ExpirationDate: "2026-12-18"},
				{Symbol: "SPXO261219C06960000", UnderlyingSymbol: "SPX", RootSymbol: "SPXO", ExpirationDate: "2026-12-19"},
				// Empty root_symbol fallback: must be filtered out by OCC root prefix "SPX".
				{Symbol: "SPX261224C06960000", UnderlyingSymbol: "SPX", ExpirationDate: "2026-12-24"},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"option_contracts": list, "next_page_token": nil})
			return
		}

		list := []item{
			{Symbol: formatCompactOCC("SPXW", expDay, "C", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "call", StrikePrice: "6960.00", ExpirationDate: expDate, PPInd: &ppFalse},
			{Symbol: formatCompactOCC("SPXW", expDay, "P", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "put", StrikePrice: "6960.00", ExpirationDate: expDate, PPInd: &ppFalse},
			{Symbol: formatCompactOCC("SPXW", expDay, "C", 6965), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "call", StrikePrice: "6965.00", ExpirationDate: expDate, PPInd: &ppFalse},
			{Symbol: formatCompactOCC("SPXW", expDay, "P", 6965), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "put", StrikePrice: "6965.00", ExpirationDate: expDate, PPInd: &ppFalse},
			// Non-SPXW contracts returned by server must be post-filtered out.
			{Symbol: "SPX261217C06960000", UnderlyingSymbol: "SPX", RootSymbol: "SPX", Type: "call", StrikePrice: "6960.00", ExpirationDate: expDate},
			{Symbol: "SPXO261217P06960000", UnderlyingSymbol: "SPX", RootSymbol: "SPXO", Type: "put", StrikePrice: "6960.00", ExpirationDate: expDate},
			{Symbol: "SPX261217P06965000", UnderlyingSymbol: "SPX", Type: "put", StrikePrice: "6965.00", ExpirationDate: expDate},
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"option_contracts": list, "next_page_token": nil})
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v2/stocks/snapshots":
			mu.Lock()
			stockSnapshotCalls++
			mu.Unlock()
			t.Errorf("MUST NOT call /v2/stocks/snapshots for SPXW")
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/v1beta1/options/snapshots/SPX":
			t.Errorf("MUST query /v1beta1/options/snapshots/SPXW, not /SPX")
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/v1beta1/options/snapshots/SPXW":
			if got := r.URL.Query().Get("root_symbol"); got != "" {
				t.Errorf("MUST NOT send root_symbol query param to /v1beta1/options/snapshots/SPXW, got %q", got)
			}
			mu.Lock()
			fullChainCalls++
			curSpot := simSpot
			curNow := now
			mu.Unlock()

			tYears := math.Max(0, expClose.Sub(curNow).Seconds()) / (365.0 * 86400.0)
			snaps := make(map[string]any)
			for _, k := range []float64{6960, 6965} {
				cb, ca := makeQuote("call", k, curSpot, tYears)
				pb, pa := makeQuote("put", k, curSpot, tYears)
				snaps[formatCompactOCC("SPXW", expDay, "C", k)] = map[string]any{"latestQuote": map[string]any{"bp": cb, "ap": ca}}
				snaps[formatCompactOCC("SPXW", expDay, "P", k)] = map[string]any{"latestQuote": map[string]any{"bp": pb, "ap": pa}}
			}
			// Skewed non-SPXW snapshot must be filtered out and never affect parity spot.
			snaps["SPX261217C06960000"] = map[string]any{"latestQuote": map[string]any{"bp": 90.0, "ap": 91.0}}
			snaps["SPX261217P06960000"] = map[string]any{"latestQuote": map[string]any{"bp": 1.0, "ap": 1.2}}
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": snaps, "next_page_token": nil})
		case r.URL.Path == "/v1beta1/options/snapshots":
			syms := strings.Split(r.URL.Query().Get("symbols"), ",")
			sort.Strings(syms)
			mu.Lock()
			specificSnapCalls++
			lastSpecificSymbols = syms
			curSpot := simSpot
			curNow := now
			mu.Unlock()

			tYears := math.Max(0, expClose.Sub(curNow).Seconds()) / (365.0 * 86400.0)
			snaps := make(map[string]any)
			for _, occ := range syms {
				_, _, optType, strike, err := parseOCCSymbol(occ)
				if err != nil {
					t.Fatalf("bad OCC symbol %q: %v", occ, err)
				}
				b, a := makeQuote(optType, strike, curSpot, tYears)
				snaps[occ] = map[string]any{"latestQuote": map[string]any{"bp": b, "ap": a}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": snaps, "next_page_token": nil})
		default:
			t.Fatalf("unexpected data request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	ctx := context.Background()

	// 1. GetExpirations("SPXW") returns only SPXW expiration.
	exps, err := c.GetExpirations(ctx, "SPXW", "", "")
	if err != nil {
		t.Fatalf("GetExpirations(SPXW): %v", err)
	}
	if len(exps) != 1 || exps[0] != expDate {
		t.Fatalf("GetExpirations(SPXW) = %v, want [%s]", exps, expDate)
	}

	// 2. Cold-start GetUnderlyingSnapshots("SPXW") queries /v1beta1/options/snapshots/SPXW and computes ~6962.50.
	snaps, err := c.GetUnderlyingSnapshots(ctx, []string{"SPXW"})
	if err != nil {
		t.Fatalf("cold-start GetUnderlyingSnapshots(SPXW): %v", err)
	}
	if math.Abs(snaps["SPXW"].Price-6962.50) > 1e-2 {
		t.Fatalf("cold-start SPXW price = %.4f, want ~6962.50", snaps["SPXW"].Price)
	}

	// 3. Hot-path after TTL expiry requests 4 SPXW OCC symbols at strikes 6960 & 6965.
	mu.Lock()
	now = now.Add(6 * time.Second)
	simSpot = 6963.10
	mu.Unlock()
	snapsHot, err := c.GetUnderlyingSnapshots(ctx, []string{"SPXW"})
	if err != nil {
		t.Fatalf("hot-path GetUnderlyingSnapshots(SPXW): %v", err)
	}
	if math.Abs(snapsHot["SPXW"].Price-6963.10) > 1e-2 {
		t.Fatalf("hot-path SPXW price = %.4f, want ~6963.10", snapsHot["SPXW"].Price)
	}
	wantFour := []string{
		"SPXW261217C06960000",
		"SPXW261217C06965000",
		"SPXW261217P06960000",
		"SPXW261217P06965000",
	}
	mu.Lock()
	if stockSnapshotCalls != 0 || contractsCalls != 2 || fullChainCalls != 1 || specificSnapCalls != 1 {
		t.Fatalf("calls mismatch: stock=%d contracts=%d fullChain=%d specific=%d", stockSnapshotCalls, contractsCalls, fullChainCalls, specificSnapCalls)
	}
	if len(lastSpecificSymbols) != 4 {
		t.Fatalf("hot-path symbols = %v, want %v", lastSpecificSymbols, wantFour)
	}
	for i := range wantFour {
		if lastSpecificSymbols[i] != wantFour[i] {
			t.Fatalf("hot-path symbols = %v, want %v", lastSpecificSymbols, wantFour)
		}
	}
	mu.Unlock()

	// 4. GetOptionChain("SPXW", expDate) keeps only SPXW contracts with Underlying=="SPXW" and penny metadata keyed to SPXW.
	chain, err := c.GetOptionChain(ctx, "SPXW", expDate)
	if err != nil {
		t.Fatalf("GetOptionChain(SPXW): %v", err)
	}
	if len(chain) != 4 {
		t.Fatalf("GetOptionChain(SPXW) len = %d, want 4: %+v", len(chain), chain)
	}
	for _, ct := range chain {
		if !strings.HasPrefix(ct.Symbol, "SPXW") {
			t.Errorf("unexpected non-SPXW contract %q in SPXW chain", ct.Symbol)
		}
		if ct.Underlying != "SPXW" {
			t.Errorf("contract %s Underlying = %q, want %q", ct.Symbol, ct.Underlying, "SPXW")
		}
	}
	if isPenny, ok := c.IsPennyProgram("SPXW"); !ok || isPenny {
		t.Fatalf("IsPennyProgram(SPXW) = (%v, %v), want (false, true)", isPenny, ok)
	}
}

func TestAlpacaClient_SPX_FiltersOutSPXWRoot(t *testing.T) {
	loc := alpacaNYLocation()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, loc)

	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("underlying_symbols") != "SPX" || r.URL.Query().Get("root_symbol") != "SPX" {
			t.Errorf("expected underlying_symbols=SPX&root_symbol=SPX, got %s", r.URL.RawQuery)
			_, _ = w.Write([]byte(`{"option_contracts":[],"next_page_token":null}`))
			return
		}
		if r.URL.Query().Get("expiration_date") == "" {
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"symbol":"SPX261218C06960000","underlying_symbol":"SPX","root_symbol":"SPX","expiration_date":"2026-12-18"},
					{"symbol":"SPXW261217C06960000","underlying_symbol":"SPX","root_symbol":"SPXW","expiration_date":"2026-12-17"}
				],
				"next_page_token": null
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"option_contracts": [
				{"symbol":"SPX261218C06960000","underlying_symbol":"SPX","root_symbol":"SPX","type":"call","strike_price":"6960.00","expiration_date":"2026-12-18"},
				{"symbol":"SPXW261218C06960000","underlying_symbol":"SPX","root_symbol":"SPXW","type":"call","strike_price":"6960.00","expiration_date":"2026-12-18"}
			],
			"next_page_token": null
		}`))
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1beta1/options/snapshots/SPX" {
			t.Fatalf("unexpected data request: %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{
			"snapshots": {
				"SPX261218C06960000": {"latestQuote": {"bp": 10.0, "ap": 10.5}},
				"SPXW261218C06960000": {"latestQuote": {"bp": 12.0, "ap": 12.5}}
			},
			"next_page_token": null
		}`))
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time { return now }
	ctx := context.Background()

	exps, err := c.GetExpirations(ctx, "SPX", "", "")
	if err != nil {
		t.Fatalf("GetExpirations(SPX): %v", err)
	}
	if len(exps) != 1 || exps[0] != "2026-12-18" {
		t.Fatalf("GetExpirations(SPX) = %v, want [2026-12-18]", exps)
	}

	chain, err := c.GetOptionChain(ctx, "SPX", "2026-12-18")
	if err != nil {
		t.Fatalf("GetOptionChain(SPX): %v", err)
	}
	if len(chain) != 1 || chain[0].Symbol != "SPX261218C06960000" || chain[0].Underlying != "SPX" {
		t.Fatalf("GetOptionChain(SPX) = %+v, want single SPX261218C06960000 with Underlying=SPX", chain)
	}
}

func TestAlpacaClient_SPXW_ZeroQuoteChainNotCachedAndDiagnosticError(t *testing.T) {
	loc := alpacaNYLocation()
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, loc)
	expDate := "2026-12-22"
	expClose := time.Date(2026, 12, 22, 16, 0, 0, 0, loc)
	expDay, _ := time.ParseInLocation("2006-01-02", expDate, loc)

	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/options/contracts" {
			t.Fatalf("unexpected trading request: %s %s", r.Method, r.URL.String())
		}
		ppFalse := false
		type item struct {
			Symbol           string `json:"symbol"`
			UnderlyingSymbol string `json:"underlying_symbol"`
			RootSymbol       string `json:"root_symbol,omitempty"`
			Type             string `json:"type"`
			StrikePrice      string `json:"strike_price"`
			ExpirationDate   string `json:"expiration_date"`
			PPInd            *bool  `json:"ppind,omitempty"`
		}
		if r.URL.Query().Get("expiration_date") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"option_contracts": []item{
					{Symbol: formatCompactOCC("SPXW", expDay, "C", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", ExpirationDate: expDate, PPInd: &ppFalse},
				},
				"next_page_token": nil,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"option_contracts": []item{
				{Symbol: formatCompactOCC("SPXW", expDay, "C", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "call", StrikePrice: "6960.00", ExpirationDate: expDate, PPInd: &ppFalse},
				{Symbol: formatCompactOCC("SPXW", expDay, "P", 6960), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "put", StrikePrice: "6960.00", ExpirationDate: expDate, PPInd: &ppFalse},
				{Symbol: formatCompactOCC("SPXW", expDay, "C", 6965), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "call", StrikePrice: "6965.00", ExpirationDate: expDate, PPInd: &ppFalse},
				{Symbol: formatCompactOCC("SPXW", expDay, "P", 6965), UnderlyingSymbol: "SPX", RootSymbol: "SPXW", Type: "put", StrikePrice: "6965.00", ExpirationDate: expDate, PPInd: &ppFalse},
			},
			"next_page_token": nil,
		})
	}))
	defer tradingSrv.Close()

	var serveQuotes atomic.Bool
	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1beta1/options/snapshots/SPXW" {
			t.Fatalf("unexpected data path: %s", r.URL.String())
		}
		if !serveQuotes.Load() {
			_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": map[string]any{}, "next_page_token": nil})
			return
		}
		tYears := math.Max(0, expClose.Sub(now).Seconds()) / (365.0 * 86400.0)
		expRT := math.Exp(engine.DefaultRiskFreeRate * tYears)
		quote := func(optType string, strike float64) (float64, float64) {
			diff := (6962.50 - strike) / expRT
			tv := 5.00
			mid := tv
			if optType == "call" && diff > 0 {
				mid = tv + diff
			} else if optType == "put" && diff < 0 {
				mid = tv - diff
			}
			return math.Round((mid-0.10)*100) / 100, math.Round((mid+0.10)*100) / 100
		}
		snaps := make(map[string]any)
		for _, k := range []float64{6960, 6965} {
			cb, ca := quote("call", k)
			pb, pa := quote("put", k)
			snaps[formatCompactOCC("SPXW", expDay, "C", k)] = map[string]any{"latestQuote": map[string]any{"bp": cb, "ap": ca}}
			snaps[formatCompactOCC("SPXW", expDay, "P", k)] = map[string]any{"latestQuote": map[string]any{"bp": pb, "ap": pa}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"snapshots": snaps, "next_page_token": nil})
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time { return now }

	_, err := c.GetUnderlyingSnapshots(context.Background(), []string{"SPXW"})
	if err == nil {
		t.Fatalf("expected parity error when snapshot endpoint returns empty quotes")
	}
	wantSubstr := "(contracts=4, with_quote=0, two_sided=0, crossed=0, with_last=0)"
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("error = %q, want substring %q", err.Error(), wantSubstr)
	}

	// Enable quotes at the exact same timestamp `now`: must NOT hit a poisoned cache.
	serveQuotes.Store(true)
	snaps, err := c.GetUnderlyingSnapshots(context.Background(), []string{"SPXW"})
	if err != nil {
		t.Fatalf("second GetUnderlyingSnapshots(SPXW) failed (likely poisoned cache): %v", err)
	}
	if math.Abs(snaps["SPXW"].Price-6962.50) > 1e-2 {
		t.Fatalf("SPXW price = %.4f, want ~6962.50", snaps["SPXW"].Price)
	}
}

func TestAlpacaClient_EstimateIndexSpot_NearWindowFallback(t *testing.T) {
	loc := alpacaNYLocation()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	expDate := "2026-12-18" // 17 days out -> outside 14-day near window
	expClose := time.Date(2026, 12, 18, 16, 0, 0, 0, loc)
	expDay, _ := time.ParseInLocation("2006-01-02", expDate, loc)

	var expQueries []string
	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("expiration_date") == "" {
			gte := r.URL.Query().Get("expiration_date_gte")
			lte := r.URL.Query().Get("expiration_date_lte")
			expQueries = append(expQueries, gte+".."+lte)
			if lte < expDate {
				_, _ = w.Write([]byte(`{"option_contracts":[],"next_page_token":null}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"option_contracts": []map[string]any{
					{"symbol": formatCompactOCC("SPX", expDay, "C", 6960), "underlying_symbol": "SPX", "root_symbol": "SPX", "expiration_date": expDate},
				},
				"next_page_token": nil,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"option_contracts": []map[string]any{
				{"symbol": formatCompactOCC("SPX", expDay, "C", 6960), "underlying_symbol": "SPX", "root_symbol": "SPX", "type": "call", "strike_price": "6960.00", "expiration_date": expDate},
				{"symbol": formatCompactOCC("SPX", expDay, "P", 6960), "underlying_symbol": "SPX", "root_symbol": "SPX", "type": "put", "strike_price": "6960.00", "expiration_date": expDate},
			},
			"next_page_token": nil,
		})
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tYears := math.Max(0, expClose.Sub(now).Seconds()) / (365.0 * 86400.0)
		expRT := math.Exp(engine.DefaultRiskFreeRate * tYears)
		diff := (6962.50 - 6960.00) / expRT
		_ = json.NewEncoder(w).Encode(map[string]any{
			"snapshots": map[string]any{
				formatCompactOCC("SPX", expDay, "C", 6960): map[string]any{"latestQuote": map[string]any{"bp": 5.0 + diff - 0.1, "ap": 5.0 + diff + 0.1}},
				formatCompactOCC("SPX", expDay, "P", 6960): map[string]any{"latestQuote": map[string]any{"bp": 4.9, "ap": 5.1}},
			},
			"next_page_token": nil,
		})
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PK", "SEC", nil)
	c.nowFunc = func() time.Time { return now }

	snaps, err := c.GetUnderlyingSnapshots(context.Background(), []string{"SPX"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots(SPX): %v", err)
	}
	if math.Abs(snaps["SPX"].Price-6962.50) > 1e-2 {
		t.Fatalf("SPX price = %.4f, want ~6962.50", snaps["SPX"].Price)
	}
	if len(expQueries) != 2 || expQueries[0] != "2026-12-01..2026-12-15" || expQueries[1] != "2026-12-01..2027-12-01" {
		t.Fatalf("expQueries = %v, want [2026-12-01..2026-12-15 2026-12-01..2027-12-01]", expQueries)
	}
}
