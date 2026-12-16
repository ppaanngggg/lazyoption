package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestListExperimentsSortAndMinTradesQuery(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	srv, err := New(st, cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	defer srv.CloseStreams()

	mk := func(name string, sharpe float64, trades int) int64 {
		rec, err := st.CreateExperiment(store.ExperimentRecord{
			Name: name, Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
			HasExtendedMetrics: true, SharpeRatio: sharpe, ClosedTrades: trades, Wins: trades, Losses: 0,
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}
		return rec.ID
	}
	low := mk("low", 0.5, 40)
	high := mk("high", 2.5, 12)
	tiny := mk("tiny", 9.0, 2)

	get := func(url string) []struct {
		ID int64 `json:"id"`
	} {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", url, rr.Code, rr.Body.String())
		}
		var out []struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}

	got := get("/api/experiments?sort_by=sharpe_ratio&sort_dir=desc")
	if len(got) != 3 || got[0].ID != tiny || got[1].ID != high || got[2].ID != low {
		t.Fatalf("sharpe desc order = %+v", got)
	}
	got = get("/api/experiments?sort_by=sharpe_ratio&sort_dir=desc&min_trades=10")
	if len(got) != 2 || got[0].ID != high || got[1].ID != low {
		t.Fatalf("min_trades=10 order = %+v", got)
	}
}
