package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	"lazyoption/internal/store"
)

func TestMarketDataAndExperimentsAPI(t *testing.T) {
	srv, st := setupTestServer(t)
	h := srv.Handler()

	dataDir := t.TempDir()
	srv.SetDataDir(dataDir)

	// 1. Initially empty market lake.
	rec := doJSON(t, h, http.MethodGet, "/api/market-data/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/market-data/status: %d %s", rec.Code, rec.Body.String())
	}
	var mStatus marketdata.Stats
	if err := json.Unmarshal(rec.Body.Bytes(), &mStatus); err != nil {
		t.Fatal(err)
	}
	if mStatus.Exists {
		t.Fatalf("expected empty market lake initially, got %+v", mStatus)
	}

	// 2. Seed Parquet cache for 2026-05-04 and 2026-05-15.
	cache, err := parquet.Open(filepath.Join(dataDir, "market"))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/New_York")
	if loc == nil {
		loc = time.FixedZone("EST", -5*3600)
	}
	t1 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t2 := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)

	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-04", []marketdata.UnderlyingBar{
		{TsNs: t1.UnixNano(), Open: 510, High: 510, Low: 510, Close: 510, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.WriteOptionExpirationQuotes("SPY", "2026-05-04", "2026-05-15", []marketdata.OptionQuote{
		{
			TsRecvNs:   t1.UnixNano(),
			RawSymbol:  "SPY   260515P00500000",
			OptionType: "put",
			Strike:     500,
			Bid:        2.40,
			Ask:        2.60,
			Last:       2.50,
			LastSize:   50,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-15", []marketdata.UnderlyingBar{
		{TsNs: t2.UnixNano(), Open: 505, High: 505, Low: 505, Close: 505, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/market-data/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/market-data/status: %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mStatus); err != nil {
		t.Fatal(err)
	}
	if !mStatus.Exists || mStatus.MinDate != "2026-05-04" || mStatus.MaxDate != "2026-05-15" {
		t.Fatalf("unexpected market lake stats: %+v", mStatus)
	}

	// 3. Create an enabled auto-execute strategy.
	spec, err := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols:  []string{"SPY"},
		MinDTE:   1,
		MaxDTE:   21,
		MinDelta: 0.10,
		MaxDelta: 0.45,
	})
	if err != nil {
		t.Fatal(err)
	}
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	spec.Constraints.MinAnnualReturn = 0.05
	spec.Entry.ValuationMode = engine.ValuationMid
	spec.Entry.OrderType = "market"
	spec.Sizing = engine.SizingSpec{Mode: "fixed", Quantity: 1}
	spec.MaxOpenPositions = 1
	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY CSP Test",
		Structure: "csp",
		Spec:      spec,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 4. Launch experiment via POST /api/experiments.
	rec = doJSON(t, h, http.MethodPost, "/api/experiments", map[string]any{
		"name":           "May Replay",
		"from_date":      "2026-05-04",
		"to_date":        "2026-05-15",
		"initial_cash":   100000,
		"commission":     0.65,
		"risk_free_rate": 0.045,
		"strategy_ids":   []int64{strat.ID},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/experiments: %d %s", rec.Code, rec.Body.String())
	}

	var created struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// 5. Poll until completed.
	var detail struct {
		ID                 int64                  `json:"id"`
		Status             string                 `json:"status"`
		ErrorMsg           string                 `json:"error_msg"`
		OrdersFilled       int                    `json:"orders_filled"`
		TotalSignals       int                    `json:"total_signals"`
		FinalEquity        float64                `json:"final_equity"`
		StrategiesSnapshot []store.StrategyRecord `json:"strategies_snapshot"`
		EquityCurve        []json.RawMessage      `json:"equity_curve"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		gRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d", created.ID), nil)
		if gRec.Code != http.StatusOK {
			t.Fatalf("GET /api/experiments/%d: %d", created.ID, gRec.Code)
		}
		if err := json.Unmarshal(gRec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Status == "completed" || detail.Status == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if detail.Status != "completed" {
		t.Fatalf("expected experiment completed, got status=%q err=%q", detail.Status, detail.ErrorMsg)
	}
	if detail.OrdersFilled != 1 || detail.TotalSignals != 1 || len(detail.StrategiesSnapshot) != 1 || len(detail.EquityCurve) != 2 {
		t.Fatalf("unexpected experiment detail: %+v", detail)
	}

	// 6. Verify experiment orders, signals, ledger, and single-DB isolation.
	if _, err := os.Stat(filepath.Join(dataDir, "experiments")); !os.IsNotExist(err) {
		t.Fatalf("expected no separate experiments directory, got err=%v", err)
	}

	liveOrdersRec := doJSON(t, h, http.MethodGet, "/api/orders", nil)
	if liveOrdersRec.Code != http.StatusOK {
		t.Fatalf("GET /api/orders: %d", liveOrdersRec.Code)
	}
	var liveOrders []store.TradeOrderRecord
	if err := json.Unmarshal(liveOrdersRec.Body.Bytes(), &liveOrders); err != nil || len(liveOrders) != 0 {
		t.Fatalf("expected 0 live orders (strict experiment_id isolation), got %d err=%v", len(liveOrders), err)
	}

	oRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d/orders?limit=50&offset=0", created.ID), nil)
	if oRec.Code != http.StatusOK {
		t.Fatalf("GET orders: %d", oRec.Code)
	}
	var ordersPage app.ExperimentOrdersPage
	if err := json.Unmarshal(oRec.Body.Bytes(), &ordersPage); err != nil || len(ordersPage.Items) != 1 || ordersPage.Total != 1 || ordersPage.HasMore {
		t.Fatalf("expected 1 order page, got %+v err=%v", ordersPage, err)
	}

	lRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d/ledger?limit=50&offset=0", created.ID), nil)
	if lRec.Code != http.StatusOK {
		t.Fatalf("GET ledger: %d", lRec.Code)
	}
	var ledgerPage app.ExperimentLedgerPage
	if err := json.Unmarshal(lRec.Body.Bytes(), &ledgerPage); err != nil || len(ledgerPage.Items) != 2 || ledgerPage.Total != 2 {
		t.Fatalf("expected 2 ledger events (fill + expire_otm), got %+v err=%v", ledgerPage, err)
	}
	if ledgerPage.Items[0].EventType != "fill" || ledgerPage.Items[1].EventType != "expire_otm" {
		t.Fatalf("unexpected ledger event types: %+v", ledgerPage.Items)
	}

	sRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d/signals?limit=50&offset=0", created.ID), nil)
	if sRec.Code != http.StatusOK {
		t.Fatalf("GET signals: %d", sRec.Code)
	}
	var sigPage app.ExperimentSignalsPage
	if err := json.Unmarshal(sRec.Body.Bytes(), &sigPage); err != nil || len(sigPage.Items) != 1 || sigPage.Total != 1 {
		t.Fatalf("expected 1 signal page, got %+v err=%v", sigPage, err)
	}

	// Experiment signal payoff endpoint reads strictly from experiment_signals, while live /api/signals/{id}/payoff returns 404.
	expSigID := sigPage.Items[0].ID
	expPayoffRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d/signals/%d/payoff", created.ID, expSigID), nil)
	if expPayoffRec.Code != http.StatusOK {
		t.Fatalf("GET experiment signal payoff: %d %s", expPayoffRec.Code, expPayoffRec.Body.String())
	}
	var expPayoff app.SignalPayoff
	if err := json.Unmarshal(expPayoffRec.Body.Bytes(), &expPayoff); err != nil || expPayoff.SignalID != expSigID || len(expPayoff.Series) < 20 {
		t.Fatalf("unexpected experiment signal payoff: %+v err=%v", expPayoff, err)
	}
	livePayoffRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/signals/%d/payoff", expSigID), nil)
	if livePayoffRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 from live /api/signals/%d/payoff for experiment signal, got %d", expSigID, livePayoffRec.Code)
	}

	tRec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d/timeline?limit=50&offset=0&include_chart_trades=true", created.ID), nil)
	if tRec.Code != http.StatusOK {
		t.Fatalf("GET timeline: %d", tRec.Code)
	}
	var tlPage app.ExperimentTimeline
	if err := json.Unmarshal(tRec.Body.Bytes(), &tlPage); err != nil || tlPage.Total < 1 || len(tlPage.Items) < 1 || len(tlPage.ChartTrades) != 1 {
		t.Fatalf("unexpected timeline page: %+v err=%v", tlPage, err)
	}

	// 7. List experiments before deleting.
	listRec := doJSON(t, h, http.MethodGet, "/api/experiments", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/experiments: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp []json.RawMessage
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil || len(listResp) != 1 {
		t.Fatalf("expected 1 experiment in list, got %d err=%v", len(listResp), err)
	}

	// 8. Delete experiment & verify 404 afterwards.
	dRec := doJSON(t, h, http.MethodDelete, fmt.Sprintf("/api/experiments/%d", created.ID), nil)
	if dRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/experiments/%d: %d", created.ID, dRec.Code)
	}
	gAfter := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/experiments/%d", created.ID), nil)
	if gAfter.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", gAfter.Code)
	}

	// 9. Validation & error endpoints on market-data download, clear, and invalid experiment IDs.
	badDl := doJSON(t, h, http.MethodPost, "/api/market-data/download", map[string]any{
		"symbols":   []string{},
		"from_date": "2026-05-04",
		"to_date":   "2026-05-04",
	})
	if badDl.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty download symbols, got %d", badDl.Code)
	}

	clrRec := doJSON(t, h, http.MethodDelete, "/api/market-data", nil)
	if clrRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/market-data: %d %s", clrRec.Code, clrRec.Body.String())
	}
	stAfterClr := doJSON(t, h, http.MethodGet, "/api/market-data/status", nil)
	if stAfterClr.Code != http.StatusOK {
		t.Fatalf("GET /api/market-data/status after clear: %d", stAfterClr.Code)
	}
	if err := json.Unmarshal(stAfterClr.Body.Bytes(), &mStatus); err != nil || mStatus.Exists {
		t.Fatalf("expected empty lake after DELETE /api/market-data, got %+v err=%v", mStatus, err)
	}

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/experiments/notanid", http.StatusBadRequest},
		{http.MethodGet, "/api/experiments?symbol=XSP", http.StatusOK},
		{http.MethodGet, "/api/experiment-symbols", http.StatusOK},
		{http.MethodGet, "/api/experiments/999/orders", http.StatusNotFound},
		{http.MethodGet, "/api/experiments/999/signals", http.StatusNotFound},
		{http.MethodGet, "/api/experiments/999/ledger", http.StatusNotFound},
		{http.MethodDelete, "/api/experiments/999", http.StatusNotFound},
		{http.MethodGet, "/api/market-data/inventory", http.StatusOK},
		{http.MethodGet, "/api/market-data/jobs", http.StatusOK},
		{http.MethodPost, "/api/market-data/jobs/notanid/cancel", http.StatusBadRequest},
		{http.MethodPost, "/api/market-data/jobs/9999/cancel", http.StatusNotFound},
		{http.MethodDelete, "/api/market-data/partitions?symbol=SPY&from_date=bad-date", http.StatusBadRequest},
		{http.MethodDelete, "/api/market-data/partitions?symbol=SPY&from_date=2026-11-01&to_date=2026-11-30", http.StatusOK},
	} {
		r := doJSON(t, h, tc.method, tc.path, nil)
		if r.Code != tc.want {
			t.Fatalf("%s %s: expected %d, got %d (%s)", tc.method, tc.path, tc.want, r.Code, r.Body.String())
		}
	}

	badJob := doJSON(t, h, http.MethodPost, "/api/market-data/jobs", map[string]any{
		"symbols":   []string{},
		"from_date": "2026-11-01",
		"to_date":   "2026-11-30",
	})
	if badJob.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/market-data/jobs empty symbols = %d, want 400", badJob.Code)
	}

	// Invalid index close series returns 400.
	badSync := doJSON(t, h, http.MethodPost, "/api/market-data/index-closes/sync", map[string]any{
		"series": "UNKNOWN",
	})
	if badSync.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/market-data/index-closes/sync invalid series = %d, want 400", badSync.Code)
	}

	// Happy-path index close sync + inventory reflection.
	okSync := doJSON(t, h, http.MethodPost, "/api/market-data/index-closes/sync", map[string]any{})
	if okSync.Code != http.StatusOK {
		t.Fatalf("POST /api/market-data/index-closes/sync = %d %s, want 200", okSync.Code, okSync.Body.String())
	}
	var syncRes app.SyncIndexClosesResult
	if err := json.Unmarshal(okSync.Body.Bytes(), &syncRes); err != nil || syncRes.Series != "SP500" || syncRes.TotalDays != 1 {
		t.Fatalf("unexpected syncRes: %+v err=%v", syncRes, err)
	}
	invRec := doJSON(t, h, http.MethodGet, "/api/market-data/inventory", nil)
	if invRec.Code != http.StatusOK {
		t.Fatalf("GET /api/market-data/inventory = %d", invRec.Code)
	}
	var inv marketdata.Inventory
	if err := json.Unmarshal(invRec.Body.Bytes(), &inv); err != nil || len(inv.IndexCloses) == 0 || !inv.IndexCloses[0].Synced {
		t.Fatalf("expected synced SP500 in inventory, got %+v err=%v", inv.IndexCloses, err)
	}
}

type fakeHTTPIndexCloseFetcher struct {
	rows []marketdata.IndexDailyClose
}

func (f *fakeHTTPIndexCloseFetcher) FetchIndexDailyCloses(_ context.Context, _, _, _ string) ([]marketdata.IndexDailyClose, error) {
	return f.rows, nil
}
