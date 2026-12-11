package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker/databento"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func setupTestAppService(t *testing.T) (*Service, store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	svc := New(st, cfg)
	svc.SetDataDir(dir)
	return svc, st, dir
}

func seedMinimalLake(t *testing.T, dataDir string) {
	t.Helper()
	lake, err := databento.OpenLake(filepath.Join(dataDir, "market"))
	if err != nil {
		t.Fatal(err)
	}
	loc := nyLocation()
	ts := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	if err := lake.WriteUnderlyingBars("SPY", "2026-05-04", []databento.UnderlyingBarRow{
		{Symbol: "SPY", TsNs: ts.UnixNano(), Open: 510, High: 510, Low: 510, Close: 510, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateExperiment_ValidationErrors(t *testing.T) {
	svc, st, dir := setupTestAppService(t)

	// 1. Invalid from_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "bad", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad from_date, got %v", err)
	}
	// 2. Invalid to_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad to_date, got %v", err)
	}
	// 3. to_date < from_date
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-05", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for to_date < from_date, got %v", err)
	}
	// 4. No enabled or selected strategies
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput with no strategies, got %v", err)
	}

	// Create an enabled strategy; still no market data lake.
	if _, err := st.CreateStrategy(store.StrategyRecord{
		Name: "SPY CSP", Structure: "csp", Symbols: []string{"SPY"},
		MinDTE: 1, MaxDTE: 21, MinDelta: 0.1, MaxDelta: 0.4, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 5. Missing market data lake without auto_download + api_key
	if _, err := svc.CreateExperiment(CreateExperimentInput{FromDate: "2026-05-04", ToDate: "2026-05-05"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput with missing market lake, got %v", err)
	}

	// 6. Seed lake, then launch with invalid cron_spec -> async failure persisted as status="failed".
	seedMinimalLake(t, dir)
	created, err := svc.CreateExperiment(CreateExperimentInput{
		FromDate:   "2026-05-04",
		ToDate:     "2026-05-04",
		CronSpec:   "not-a-valid-cron",
		Commission: -1,
		Slippage:   -1,
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	if created.InitialCash != 100000 || created.Commission != 0.65 || created.Slippage != 0.01 || created.FillModel != "mid" || created.StepMode != "auto" {
		t.Fatalf("expected normalized defaults, got %+v", created)
	}

	deadline := time.Now().Add(5 * time.Second)
	var detail ExperimentDetail
	for time.Now().Before(deadline) {
		detail, err = svc.GetExperiment(created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Status == "failed" || detail.Status == "completed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if detail.Status != "failed" || !strings.Contains(detail.ErrorMsg, "parse cron") {
		t.Fatalf("expected failed experiment with cron parse error, got status=%q err=%q", detail.Status, detail.ErrorMsg)
	}

	// ListExperiments returns the created experiment.
	list, err := svc.ListExperiments(0)
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListExperiments: list=%+v err=%v", list, err)
	}
}

func TestExperimentGettersAndDelete_InvalidAndNotFound(t *testing.T) {
	svc, _, _ := setupTestAppService(t)

	if _, err := svc.GetExperiment(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for GetExperiment(0), got %v", err)
	}
	if _, err := svc.GetExperiment(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for GetExperiment(999), got %v", err)
	}
	if _, err := svc.ListExperimentOrders(0, 10); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentOrders(0), got %v", err)
	}
	if _, err := svc.ListExperimentOrders(999, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentOrders(999), got %v", err)
	}
	if _, err := svc.ListExperimentSignals(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentSignals(0), got %v", err)
	}
	if _, err := svc.ListExperimentSignals(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentSignals(999), got %v", err)
	}
	if _, err := svc.ListExperimentLedger(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ListExperimentLedger(0), got %v", err)
	}
	if _, err := svc.ListExperimentLedger(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ListExperimentLedger(999), got %v", err)
	}
	if err := svc.DeleteExperiment(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for DeleteExperiment(0), got %v", err)
	}
	if err := svc.DeleteExperiment(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for DeleteExperiment(999), got %v", err)
	}
}

func TestMarketDataService_StatusDownloadAndClear(t *testing.T) {
	svc, _, _ := setupTestAppService(t)
	ctx := context.Background()

	// Validation errors
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty symbols, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "bad", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad from_date, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "2026-05-04", ToDate: "bad"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad to_date, got %v", err)
	}
	if _, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{Symbols: []string{"SPY"}, FromDate: "2026-05-04", ToDate: "2026-05-04"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for missing api key, got %v", err)
	}

	// Mock Databento HTTP endpoint
	loc := nyLocation()
	ts := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	tsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		schema := r.FormValue("schema")
		w.WriteHeader(http.StatusOK)
		switch schema {
		case "ohlcv-1m":
			_, _ = w.Write([]byte(`{"hd":{"ts_event":"` + ts.UTC().Format(time.RFC3339Nano) + `"},"symbol":"SPY","open":510,"high":511,"low":509,"close":510.5,"volume":100}` + "\n"))
		case "cbbo-1m":
			_, _ = w.Write([]byte(`{"hd":{"ts_event":"` + ts.UTC().Format(time.RFC3339Nano) + `"},"symbol":"SPY   260515P00500000","levels":[{"bid_px":2.4,"ask_px":2.6}],"price":2.5,"size":10}` + "\n"))
		case "statistics":
			_, _ = w.Write([]byte(`{"hd":{"ts_event":"` + ts.UTC().Format(time.RFC3339Nano) + `"},"symbol":"SPY   260515P00500000","stat_type":9,"quantity":500}` + "\n"))
		}
	}))
	defer tsSrv.Close()
	svc.databentoBaseURL = tsSrv.URL

	res, err := svc.DownloadMarketData(ctx, DownloadMarketDataInput{
		APIKey:   "db-test-key",
		Symbols:  []string{"SPY"},
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
	})
	if err != nil {
		t.Fatalf("DownloadMarketData: %v", err)
	}
	if !res.Status.Exists || res.Status.MinDate != "2026-05-04" || res.Summary.DownloadedFiles != 3 {
		t.Fatalf("unexpected download result: %+v", res)
	}

	status, err := svc.GetMarketDataStatus()
	if err != nil || !status.Exists {
		t.Fatalf("GetMarketDataStatus: status=%+v err=%v", status, err)
	}

	if err := svc.ClearMarketData(); err != nil {
		t.Fatalf("ClearMarketData: %v", err)
	}
	statusAfter, err := svc.GetMarketDataStatus()
	if err != nil || statusAfter.Exists {
		t.Fatalf("expected empty lake after ClearMarketData, got %+v err=%v", statusAfter, err)
	}
}
