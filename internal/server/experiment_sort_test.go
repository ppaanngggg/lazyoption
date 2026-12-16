package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/app"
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
	srv, err := New(app.New(st, cfg))
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	defer srv.CloseStreams()

	mk := func(name string, sharpe float64, trades int) int64 {
		rec, err := st.CreateExperiment(store.ExperimentRecord{
			Name: name, Status: "completed", FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
			SharpeRatio: sharpe, ClosedTrades: trades, Wins: trades, Losses: 0, ProfitFactorInfinite: trades > 0,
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

func TestExperimentMetadataTagsAndBatchOperations(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	srv, err := New(app.New(st, cfg))
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	defer srv.CloseStreams()

	e1, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Exp One", Tags: []string{"SPY", "0dte"}, Status: "completed",
		FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000, RealizedPL: 500,
	})
	if err != nil {
		t.Fatalf("CreateExperiment e1: %v", err)
	}
	e2, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Exp Two", Tags: []string{"spy", "swing"}, Status: "failed",
		FromDate: "2026-01-02", ToDate: "2026-01-31", InitialCash: 100000,
	})
	if err != nil {
		t.Fatalf("CreateExperiment e2: %v", err)
	}

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		return rr
	}

	// PATCH rename & replace tags on completed experiment; results remain untouched.
	rr := doReq(http.MethodPatch, fmt.Sprintf("/api/experiments/%d", e1.ID), map[string]any{
		"name": "Exp One Renamed",
		"tags": []string{"SPY", "0dte", "baseline"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH experiment = %d: %s", rr.Code, rr.Body.String())
	}
	var patched struct {
		Name       string   `json:"name"`
		Tags       []string `json:"tags"`
		RealizedPL float64  `json:"realized_pl"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &patched); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if patched.Name != "Exp One Renamed" || len(patched.Tags) != 3 || patched.RealizedPL != 500 {
		t.Fatalf("unexpected patched response: %+v", patched)
	}

	// Empty name rejected with 400.
	rr = doReq(http.MethodPatch, fmt.Sprintf("/api/experiments/%d", e1.ID), map[string]any{"name": "   "})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty name, got %d: %s", rr.Code, rr.Body.String())
	}

	// GET /api/experiment-tags returns counts ordered by popularity.
	rr = doReq(http.MethodGet, "/api/experiment-tags", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/experiment-tags = %d: %s", rr.Code, rr.Body.String())
	}
	var tagCounts []store.ExperimentTagCount
	if err := json.Unmarshal(rr.Body.Bytes(), &tagCounts); err != nil {
		t.Fatalf("decode tags: %v", err)
	}
	if len(tagCounts) != 4 || tagCounts[0].Tag != "spy" || tagCounts[0].Count != 2 {
		t.Fatalf("unexpected tagCounts: %+v", tagCounts)
	}

	// GET /api/experiments?tags=spy,baseline uses AND semantics.
	rr = doReq(http.MethodGet, "/api/experiments?tags=spy,baseline", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET filtered experiments = %d: %s", rr.Code, rr.Body.String())
	}
	var filtered []struct {
		ID   int64    `json:"id"`
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != e1.ID {
		t.Fatalf("expected only e1 for tags=spy,baseline, got %+v", filtered)
	}
	if gotTotal := rr.Header().Get("X-Total-Count"); gotTotal != "1" {
		t.Fatalf("X-Total-Count = %q, want 1", gotTotal)
	}

	// GET /api/experiments?q=renamed&status=completed pushes search & status to SQLite and reports X-Total-Count.
	rr = doReq(http.MethodGet, "/api/experiments?q=renamed&status=completed&limit=1&offset=0", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET search+status experiments = %d: %s", rr.Code, rr.Body.String())
	}
	filtered = nil
	if err := json.Unmarshal(rr.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode search filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != e1.ID || rr.Header().Get("X-Total-Count") != "1" {
		t.Fatalf("unexpected search+status response: %+v, X-Total-Count=%q", filtered, rr.Header().Get("X-Total-Count"))
	}

	// Pagination reports full X-Total-Count even when limit < total.
	rr = doReq(http.MethodGet, "/api/experiments?limit=1&offset=0", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET paginated experiments = %d: %s", rr.Code, rr.Body.String())
	}
	filtered = nil
	if err := json.Unmarshal(rr.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("decode paginated: %v", err)
	}
	if len(filtered) != 1 || rr.Header().Get("X-Total-Count") != "2" {
		t.Fatalf("expected 1 row with X-Total-Count=2, got len=%d X-Total-Count=%q", len(filtered), rr.Header().Get("X-Total-Count"))
	}

	// POST /api/experiments/batch-tags adds and removes tags across both experiments.
	rr = doReq(http.MethodPost, "/api/experiments/batch-tags", map[string]any{
		"ids":         []int64{e1.ID, e2.ID},
		"add_tags":    []string{"batch-ok"},
		"remove_tags": []string{"baseline"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST batch-tags = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doReq(http.MethodGet, "/api/experiments?tags=spy,batch-ok", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET after batch-tags = %d: %s", rr.Code, rr.Body.String())
	}
	filtered = nil
	_ = json.Unmarshal(rr.Body.Bytes(), &filtered)
	if len(filtered) != 2 {
		t.Fatalf("expected both experiments to have spy & batch-ok, got %+v", filtered)
	}

	// POST /api/experiments/batch-delete deletes both experiments and clears tag counts.
	rr = doReq(http.MethodPost, "/api/experiments/batch-delete", map[string]any{
		"ids": []int64{e1.ID, e2.ID},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST batch-delete = %d: %s", rr.Code, rr.Body.String())
	}
	var delRes struct {
		DeletedIDs   []int64 `json:"deleted_ids"`
		DeletedCount int     `json:"deleted_count"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &delRes); err != nil {
		t.Fatalf("decode batch-delete: %v", err)
	}
	if delRes.DeletedCount != 2 || len(delRes.DeletedIDs) != 2 {
		t.Fatalf("unexpected batch-delete result: %+v", delRes)
	}
	rr = doReq(http.MethodGet, "/api/experiment-tags", nil)
	tagCounts = nil
	_ = json.Unmarshal(rr.Body.Bytes(), &tagCounts)
	if len(tagCounts) != 0 {
		t.Fatalf("expected 0 tags after batch delete, got %+v", tagCounts)
	}
}
