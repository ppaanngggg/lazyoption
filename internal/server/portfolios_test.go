package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestPortfolioHTTPRoutes(t *testing.T) {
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

	seedExp := func(name string, eqs []float64) int64 {
		rec, err := st.CreateExperiment(store.ExperimentRecord{
			Name:          name,
			Status:        "completed",
			FromDate:      "2026-01-02",
			ToDate:        "2026-01-06",
			InitialCash:   100000,
			InitialEquity: 100000,
			FinalEquity:   eqs[len(eqs)-1],
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}
		dates := []string{"2026-01-02", "2026-01-05", "2026-01-06"}
		pts := make([]store.EquityPointRecord, len(dates))
		for i, d := range dates {
			pts[i] = store.EquityPointRecord{Timestamp: d + "T20:00:00Z", TotalEquity: eqs[i], TotalCash: eqs[i], OptionBP: eqs[i]}
		}
		if err := st.SaveExperimentEquityPoints(rec.ID, pts); err != nil {
			t.Fatalf("SaveExperimentEquityPoints: %v", err)
		}
		return rec.ID
	}

	e1 := seedExp("Exp 1", []float64{100500, 101000, 101800})
	e2 := seedExp("Exp 2", []float64{100200, 99800, 100900})

	// Create 2 portfolios
	createPortfolio := func(name, mode string) app.PortfolioDetail {
		body, _ := json.Marshal(app.CreatePortfolioInput{
			Name:          name,
			ExperimentIDs: []int64{e1, e2},
			WeightingMode: mode,
			DateAlignment: app.DateAlignmentOverlap,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/portfolios", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /api/portfolios status=%d body=%s", rec.Code, rec.Body.String())
		}
		var out app.PortfolioDetail
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode create portfolio: %v", err)
		}
		return out
	}

	p1 := createPortfolio("Equal Blend", app.WeightingModeEqual)
	p2 := createPortfolio("InvVol Blend", app.WeightingModeInverseVol)

	// List
	req := httptest.NewRequest(http.MethodGet, "/api/portfolios", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/portfolios status=%d", rec.Code)
	}
	var list []app.PortfolioListItem
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("GET /api/portfolios len=%d err=%v", len(list), err)
	}

	// Get detail with benchmark query param
	req = httptest.NewRequest(http.MethodGet, "/api/portfolios/"+strconv.FormatInt(p1.ID, 10)+"?benchmark=QQQ", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/portfolios/%d status=%d", p1.ID, rec.Code)
	}

	// Compare portfolios
	cmpBody, _ := json.Marshal(app.ComparePortfoliosInput{IDs: []int64{p1.ID, p2.ID}})
	req = httptest.NewRequest(http.MethodPost, "/api/portfolios/compare", bytes.NewReader(cmpBody))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/portfolios/compare status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Delete
	req = httptest.NewRequest(http.MethodDelete, "/api/portfolios/"+strconv.FormatInt(p1.ID, 10), nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/portfolios/%d status=%d", p1.ID, rec.Code)
	}

	// Get deleted -> 404
	req = httptest.NewRequest(http.MethodGet, "/api/portfolios/"+strconv.FormatInt(p1.ID, 10), nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET deleted portfolio status=%d, want 404", rec.Code)
	}
}
