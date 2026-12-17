package indexclose

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lazyoption/internal/marketdata"
)

func yahooPayload(ts []int64, closes []*float64) []byte {
	obj := map[string]any{
		"chart": map[string]any{
			"result": []map[string]any{
				{
					"timestamp": ts,
					"indicators": map[string]any{
						"quote": []map[string]any{
							{"close": closes},
						},
					},
				},
			},
			"error": nil,
		},
	}
	b, _ := json.Marshal(obj)
	return b
}

func f64p(v float64) *float64 { return &v }

func TestFetcher_FREDPrimaryAndYahooSupplement(t *testing.T) {
	loc := marketdata.NYLocation()
	// 2026-11-03 16:30 ET (after regular close)
	now := time.Date(2026, 11, 3, 16, 30, 0, 0, loc)

	fredCalls := 0
	fredSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fredCalls++
		w.Header().Set("Content-Type", "text/csv")
		fmt.Fprint(w, "observation_date,SP500\n2026-11-01,.\n2026-11-02,6001.50\n")
	}))
	defer fredSrv.Close()

	yahooCalls := 0
	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		yahooCalls++
		tNov2 := time.Date(2026, 11, 2, 9, 30, 0, 0, loc).Unix()
		tNov3 := time.Date(2026, 11, 3, 9, 30, 0, 0, loc).Unix()
		w.Header().Set("Content-Type", "application/json")
		// Yahoo has slightly different float noise on Nov 2 (FRED must win) and T+0 close on Nov 3.
		_, _ = w.Write(yahooPayload([]int64{tNov2, tNov3}, []*float64{f64p(6001.490234375), f64p(6012.75012207)}))
	}))
	defer yahooSrv.Close()

	f := New(Config{
		FREDBaseURL:  fredSrv.URL,
		YahooBaseURL: yahooSrv.URL,
		Now:          func() time.Time { return now },
	})

	rows, err := f.FetchIndexDailyCloses(context.Background(), "SP500", "", "")
	if err != nil {
		t.Fatalf("FetchIndexDailyCloses: %v", err)
	}
	if fredCalls != 1 || yahooCalls != 1 {
		t.Fatalf("calls fred=%d yahoo=%d, want 1 and 1", fredCalls, yahooCalls)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(rows), rows)
	}
	// Nov 2 must use authoritative FRED close.
	if rows[0].Date != "2026-11-02" || rows[0].Close != 6001.50 || rows[0].Source != "fred" {
		t.Fatalf("rows[0] = %+v, want Nov 2 FRED 6001.50", rows[0])
	}
	// Nov 3 supplemented from Yahoo and rounded to 2dp.
	if rows[1].Date != "2026-11-03" || rows[1].Close != 6012.75 || rows[1].Source != "yahoo" {
		t.Fatalf("rows[1] = %+v, want Nov 3 Yahoo 6012.75", rows[1])
	}
}

func TestFetcher_YahooIntradayGuard(t *testing.T) {
	loc := marketdata.NYLocation()
	// 2026-11-03 14:00 ET (before 16:00 regular close -> must drop today's unclosed Yahoo candle)
	nowBeforeClose := time.Date(2026, 11, 3, 14, 0, 0, 0, loc)

	fredSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fred down", http.StatusServiceUnavailable)
	}))
	defer fredSrv.Close()

	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tNov2 := time.Date(2026, 11, 2, 9, 30, 0, 0, loc).Unix()
		tNov3 := time.Date(2026, 11, 3, 9, 30, 0, 0, loc).Unix()
		_, _ = w.Write(yahooPayload([]int64{tNov2, tNov3}, []*float64{f64p(6001.50), f64p(6050.00)}))
	}))
	defer yahooSrv.Close()

	f := New(Config{
		FREDBaseURL:  fredSrv.URL,
		YahooBaseURL: yahooSrv.URL,
		Now:          func() time.Time { return nowBeforeClose },
	})

	rows, err := f.FetchIndexDailyCloses(context.Background(), "SP500", "", "")
	if err != nil {
		t.Fatalf("FetchIndexDailyCloses fallback: %v", err)
	}
	if len(rows) != 1 || rows[0].Date != "2026-11-02" {
		t.Fatalf("expected only Nov 2 (Nov 3 intraday dropped), got %+v", rows)
	}
}

func TestFetcher_YahooFailureIgnoredWhenFREDSucceeds(t *testing.T) {
	loc := marketdata.NYLocation()
	now := time.Date(2026, 11, 3, 16, 30, 0, 0, loc)

	fredSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "DATE,SP500\n2026-11-02,6001.50\n")
	}))
	defer fredSrv.Close()

	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer yahooSrv.Close()

	f := New(Config{
		FREDBaseURL:  fredSrv.URL,
		YahooBaseURL: yahooSrv.URL,
		Now:          func() time.Time { return now },
	})

	rows, err := f.FetchIndexDailyCloses(context.Background(), "SP500", "", "")
	if err != nil {
		t.Fatalf("expected FRED success despite Yahoo 429, got err: %v", err)
	}
	if len(rows) != 1 || rows[0].Close != 6001.50 {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}

func TestFetcher_BothFailReturnsError(t *testing.T) {
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer badSrv.Close()

	f := New(Config{
		FREDBaseURL:  badSrv.URL,
		YahooBaseURL: badSrv.URL,
	})
	if _, err := f.FetchIndexDailyCloses(context.Background(), "SP500", "", ""); err == nil {
		t.Fatal("expected error when both FRED and Yahoo fail")
	}
}
