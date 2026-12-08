package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/server"
	"lazyoption/internal/store"
)

func setupTestServer(t *testing.T) (*server.Server, *store.Store, *scheduler.Scheduler) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	sched := scheduler.New()
	sched.Start()
	t.Cleanup(func() { sched.Stop() })

	srv, err := server.New(st, sched)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}

	mockTreasury := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-07T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.20</d:BC_1MONTH>
    <d:BC_2MONTH>4.24</d:BC_2MONTH>
    <d:BC_3MONTH>4.26</d:BC_3MONTH>
    <d:BC_6MONTH>4.18</d:BC_6MONTH>
    <d:BC_1YEAR>4.05</d:BC_1YEAR>
  </m:properties></content></entry>
</feed>`))
	}))
	t.Cleanup(mockTreasury.Close)
	srv.SetTreasuryBaseURL(mockTreasury.URL)

	return srv, st, sched
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRulesCRUD(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	h := srv.Handler()

	// Initially empty
	rec := doJSON(t, h, http.MethodGet, "/api/rules", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/rules status=%d body=%s", rec.Code, rec.Body.String())
	}
	var initial []store.RuleRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal rules: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 rules, got %d", len(initial))
	}

	// Create rule
	createPayload := map[string]any{
		"name":              "AAPL CSP",
		"strategy":          "csp",
		"symbols":           []string{"aapl", "nvda"},
		"min_dte":           14,
		"max_dte":           45,
		"min_delta":         0.15,
		"max_delta":         0.35,
		"min_annual_return": 0.05,
		"pricing_mode":      "mid",
		"min_open_interest": 50,
		"max_spread_pct":    0.25,
		"enabled":           true,
	}
	rec = doJSON(t, h, http.MethodPost, "/api/rules", createPayload)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/rules status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created store.RuleRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created rule: %v", err)
	}
	if created.ID == 0 || created.Name != "AAPL CSP" || len(created.Symbols) != 2 || created.Symbols[0] != "AAPL" {
		t.Fatalf("unexpected created rule: %+v", created)
	}

	// Update rule
	createPayload["name"] = "AAPL CSP Updated"
	createPayload["enabled"] = false
	rec = doJSON(t, h, http.MethodPut, fmt.Sprintf("/api/rules/%d", created.ID), createPayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/rules/%d status=%d body=%s", created.ID, rec.Code, rec.Body.String())
	}
	var updated store.RuleRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated rule: %v", err)
	}
	if updated.Name != "AAPL CSP Updated" || updated.Enabled {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}

	// Delete rule
	rec = doJSON(t, h, http.MethodDelete, fmt.Sprintf("/api/rules/%d", created.ID), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/rules/%d status=%d body=%s", created.ID, rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodGet, "/api/rules", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal rules after delete: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 rules after delete, got %d", len(initial))
	}
}

type stubBroker struct {
	exp string
}

func (b *stubBroker) Name() string { return "stub" }

func (b *stubBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	return broker.Balance{TotalEquity: 100000, TotalCash: 64500, OptionBP: 64500}, nil
}

func (b *stubBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return []broker.Position{
		{Symbol: "AAPL", Quantity: 100, CostBasis: 18200, DateAcquired: "2026-01-15"},
	}, nil
}

func (b *stubBroker) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	prices := map[string]float64{"AAPL": 190, "NVDA": 135, "SPY": 580, "TSLA": 250}
	out := make(map[string]float64, len(symbols))
	for _, s := range symbols {
		sym := strings.ToUpper(strings.TrimSpace(s))
		if p, ok := prices[sym]; ok {
			out[sym] = p
		} else {
			out[sym] = 150
		}
	}
	return out, nil
}

func (b *stubBroker) GetExpirations(_ context.Context, _ string) ([]string, error) {
	return []string{b.exp}, nil
}

func (b *stubBroker) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	spotMap := map[string]float64{"AAPL": 190, "NVDA": 135, "SPY": 580, "TSLA": 250}
	spot := spotMap[strings.ToUpper(symbol)]
	if spot == 0 {
		spot = 150
	}
	// Provide raw market quotes only (no Greeks) around spot; local BS engine derives IV & Greeks.
	// Use ~5% OTM short strikes with $5 wings so |Delta| falls in [0.15, 0.35] across all spot levels.
	tYears := 30.0 / 365.0
	sigma := 0.30
	putShort := math.Round(spot * 0.95)
	putLong := putShort - 5
	callShort := math.Round(spot * 1.05)
	callLong := callShort + 5
	mk := func(suffix, optType string, strike float64) broker.OptionContract {
		mid := engine.BSPrice(optType, spot, strike, tYears, engine.DefaultRiskFreeRate, sigma)
		bid := mid - 0.05
		if bid < 0.05 {
			bid = 0.05
		}
		return broker.OptionContract{
			Symbol:         symbol + suffix,
			Underlying:     symbol,
			OptionType:     optType,
			Strike:         strike,
			ExpirationDate: expiration,
			Bid:            bid,
			Ask:            mid + 0.05,
			OpenInterest:   500,
			Volume:         150,
		}
	}
	return []broker.OptionContract{
		mk("P_LOW", "put", putLong),
		mk("P_SHORT", "put", putShort),
		mk("C_SHORT", "call", callShort),
		mk("C_HIGH", "call", callLong),
	}, nil
}

func TestUnconfiguredBrokerAndDashboard(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	h := srv.Handler()

	// Health must report unconfigured
	rec := doJSON(t, h, http.MethodGet, "/api/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status=%d", rec.Code)
	}
	var health struct {
		Mode              string `json:"mode"`
		TradierConfigured bool   `json:"tradier_configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("unmarshal health: %v", err)
	}
	if health.Mode != "unconfigured" || health.TradierConfigured {
		t.Fatalf("expected unconfigured health, got %+v", health)
	}

	// Dashboard must return null metrics and empty arrays
	rec = doJSON(t, h, http.MethodGet, "/api/dashboard/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/dashboard/summary status=%d", rec.Code)
	}
	var dash struct {
		Mode           string   `json:"mode"`
		Configured     bool     `json:"configured"`
		Equity         *float64 `json:"equity"`
		CashAvailable  *float64 `json:"cash_available"`
		OpenPositions  *int     `json:"open_positions"`
		NetDelta       *float64 `json:"net_delta"`
		DailyTheta     *float64 `json:"daily_theta"`
		PayoffSeries   []any    `json:"payoff_series"`
		SectorExposure []any    `json:"sector_exposure"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dash); err != nil {
		t.Fatalf("unmarshal dashboard: %v", err)
	}
	if dash.Mode != "unconfigured" || dash.Configured {
		t.Fatalf("expected unconfigured dashboard, got %+v", dash)
	}
	if dash.Equity != nil || dash.CashAvailable != nil || dash.OpenPositions != nil || dash.NetDelta != nil || dash.DailyTheta != nil {
		t.Fatalf("expected nil metrics when unconfigured, got %+v", dash)
	}
	if len(dash.PayoffSeries) != 0 || len(dash.SectorExposure) != 0 {
		t.Fatalf("expected empty payoff_series and sector_exposure, got %+v", dash)
	}

	// Scan without broker configured must return 400
	rec = doJSON(t, h, http.MethodPost, "/api/scans/run", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when broker unconfigured, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestScanAllFiveStrategiesAndPayoff(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	exp := time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")
	srv.SetBrokerFactory(func(_ map[string]string) (broker.Broker, string, error) {
		return &stubBroker{exp: exp}, "sandbox", nil
	})
	h := srv.Handler()

	rulesToCreate := []map[string]any{
		{
			"name":              "Demo CSP",
			"strategy":          "csp",
			"symbols":           []string{"AAPL"},
			"min_dte":           14,
			"max_dte":           45,
			"min_delta":         0.15,
			"max_delta":         0.35,
			"min_annual_return": 0.01,
			"pricing_mode":      "mid",
			"min_open_interest": 10,
			"max_spread_pct":    0.50,
			"enabled":           true,
		},
		{
			"name":              "Demo CC Auto",
			"strategy":          "cc",
			"symbols":           []string{},
			"min_dte":           14,
			"max_dte":           45,
			"min_delta":         0.15,
			"max_delta":         0.35,
			"min_annual_return": 0.01,
			"pricing_mode":      "mid",
			"min_open_interest": 10,
			"max_spread_pct":    0.50,
			"auto_cc_positions": true,
			"enabled":           true,
		},
		{
			"name":              "Demo Bull Put",
			"strategy":          "bull_put_spread",
			"symbols":           []string{"NVDA"},
			"min_dte":           14,
			"max_dte":           45,
			"min_delta":         0.15,
			"max_delta":         0.35,
			"wing_mode":         "width",
			"wing_width":        5.0,
			"min_annual_return": 0.01,
			"pricing_mode":      "mid",
			"min_open_interest": 10,
			"max_spread_pct":    0.50,
			"enabled":           true,
		},
		{
			"name":              "Demo Bear Call",
			"strategy":          "bear_call_spread",
			"symbols":           []string{"SPY"},
			"min_dte":           14,
			"max_dte":           45,
			"min_delta":         0.15,
			"max_delta":         0.35,
			"wing_mode":         "width",
			"wing_width":        5.0,
			"min_annual_return": 0.01,
			"pricing_mode":      "mid",
			"min_open_interest": 10,
			"max_spread_pct":    0.50,
			"enabled":           true,
		},
		{
			"name":              "Demo Iron Condor",
			"strategy":          "iron_condor",
			"symbols":           []string{"TSLA"},
			"min_dte":           14,
			"max_dte":           45,
			"min_delta":         0.15,
			"max_delta":         0.35,
			"wing_mode":         "width",
			"wing_width":        5.0,
			"min_annual_return": 0.01,
			"pricing_mode":      "mid",
			"min_open_interest": 10,
			"max_spread_pct":    0.50,
			"enabled":           true,
		},
	}

	for _, r := range rulesToCreate {
		rec := doJSON(t, h, http.MethodPost, "/api/rules", r)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create rule %s failed: status=%d body=%s", r["name"], rec.Code, rec.Body.String())
		}
	}

	// Execute global scan
	rec := doJSON(t, h, http.MethodPost, "/api/scans/run", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/scans/run status=%d body=%s", rec.Code, rec.Body.String())
	}
	var run store.ScanRunRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatalf("unmarshal scan run: %v", err)
	}
	if run.Mode != "sandbox" || run.Status != "completed" || run.SignalCount == 0 {
		t.Fatalf("unexpected scan run: %+v", run)
	}

	// List scan runs
	rec = doJSON(t, h, http.MethodGet, "/api/scans/runs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scans/runs status=%d", rec.Code)
	}
	var runs []store.ScanRunRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil || len(runs) != 1 {
		t.Fatalf("expected 1 scan run, got %d (err=%v)", len(runs), err)
	}

	// List signals for latest run
	rec = doJSON(t, h, http.MethodGet, "/api/signals?run_id=latest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/signals status=%d body=%s", rec.Code, rec.Body.String())
	}
	var sigResp struct {
		Run     *store.ScanRunRecord `json:"run"`
		Signals []store.SignalRecord `json:"signals"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sigResp); err != nil {
		t.Fatalf("unmarshal signals: %v", err)
	}
	if sigResp.Run == nil || len(sigResp.Signals) == 0 {
		t.Fatalf("expected signals, got %+v", sigResp)
	}

	// Verify all 5 strategies produced at least 1 signal and sorting is DESC
	seenStrategies := map[string]bool{}
	prevReturn := 1e9
	for _, sig := range sigResp.Signals {
		seenStrategies[sig.Strategy] = true
		if sig.AnnualReturn > prevReturn+1e-9 {
			t.Fatalf("signals not sorted by annual_return DESC: prev=%f curr=%f", prevReturn, sig.AnnualReturn)
		}
		prevReturn = sig.AnnualReturn
		if len(sig.Legs) == 0 {
			t.Fatalf("signal %d missing legs", sig.ID)
		}
	}
	for _, expected := range []string{"csp", "cc", "bull_put_spread", "bear_call_spread", "iron_condor"} {
		if !seenStrategies[expected] {
			t.Errorf("missing signals for strategy %s", expected)
		}
	}

	// Check payoff endpoint on an iron condor or first signal
	targetSig := sigResp.Signals[0]
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/signals/%d/payoff", targetSig.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/signals/%d/payoff status=%d body=%s", targetSig.ID, rec.Code, rec.Body.String())
	}
	var payoffResp struct {
		SignalID int64     `json:"signal_id"`
		Symbol   string    `json:"symbol"`
		Strategy string    `json:"strategy"`
		Series   []struct {
			Price float64 `json:"price"`
			PnL   float64 `json:"pnl"`
		} `json:"series"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payoffResp); err != nil {
		t.Fatalf("unmarshal payoff: %v", err)
	}
	if payoffResp.SignalID != targetSig.ID || len(payoffResp.Series) < 20 {
		t.Fatalf("unexpected payoff response: %+v", payoffResp)
	}
}

func TestScheduleSettingsUpdate(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	h := srv.Handler()

	// Check defaults
	rec := doJSON(t, h, http.MethodGet, "/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings status=%d", rec.Code)
	}
	var settings struct {
		ScanScheduleEnabled bool   `json:"scan_schedule_enabled"`
		ScanScheduleCron    string `json:"scan_schedule_cron"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	if settings.ScanScheduleEnabled || settings.ScanScheduleCron != "0 10 * * 1-5" {
		t.Fatalf("unexpected default schedule settings: %+v", settings)
	}

	// Invalid cron when enabled -> 400
	rec = doJSON(t, h, http.MethodPut, "/api/settings", map[string]any{
		"scan_schedule_enabled": true,
		"scan_schedule_cron":    "not a valid cron",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid cron, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Valid cron when enabled -> 200
	rec = doJSON(t, h, http.MethodPut, "/api/settings", map[string]any{
		"scan_schedule_enabled": true,
		"scan_schedule_cron":    "30 9 * * 1-5",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings valid cron status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatalf("unmarshal updated settings: %v", err)
	}
	if !settings.ScanScheduleEnabled || settings.ScanScheduleCron != "30 9 * * 1-5" {
		t.Fatalf("unexpected updated schedule settings: %+v", settings)
	}
}

func TestRiskFreeRateSettingsAndTreasurySync(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	h := srv.Handler()

	// Check default risk-free rate settings
	rec := doJSON(t, h, http.MethodGet, "/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings status=%d", rec.Code)
	}
	var initial struct {
		RiskFreeRateMode   string  `json:"risk_free_rate_mode"`
		RiskFreeRateManual float64 `json:"risk_free_rate_manual"`
		TreasuryCurve      any     `json:"treasury_curve"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	if initial.RiskFreeRateMode != "auto" || initial.RiskFreeRateManual != 0.045 || initial.TreasuryCurve != nil {
		t.Fatalf("unexpected default rate settings: %+v", initial)
	}

	// Sync Treasury yield curve
	rec = doJSON(t, h, http.MethodPost, "/api/settings/rates/sync", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/rates/sync status=%d body=%s", rec.Code, rec.Body.String())
	}
	var curve struct {
		AsOf   string `json:"as_of"`
		Source string `json:"source"`
		Points []struct {
			Days int     `json:"days"`
			Rate float64 `json:"rate"`
		} `json:"points"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &curve); err != nil {
		t.Fatalf("unmarshal curve: %v", err)
	}
	if curve.AsOf != "2026-12-07" || curve.Source != "us_treasury" || len(curve.Points) != 5 {
		t.Fatalf("unexpected synced curve: %+v", curve)
	}

	// GET /api/settings now includes cached treasury_curve
	rec = doJSON(t, h, http.MethodGet, "/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings after sync status=%d", rec.Code)
	}
	var afterSync struct {
		TreasuryCurve *struct {
			AsOf string `json:"as_of"`
		} `json:"treasury_curve"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &afterSync); err != nil || afterSync.TreasuryCurve == nil || afterSync.TreasuryCurve.AsOf != "2026-12-07" {
		t.Fatalf("expected cached treasury_curve in settings, got %s (err=%v)", rec.Body.String(), err)
	}

	// Switch to manual override
	rec = doJSON(t, h, http.MethodPut, "/api/settings", map[string]any{
		"risk_free_rate_mode":   "manual",
		"risk_free_rate_manual": 0.038,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings manual rate status=%d body=%s", rec.Code, rec.Body.String())
	}
	var updated struct {
		RiskFreeRateMode   string  `json:"risk_free_rate_mode"`
		RiskFreeRateManual float64 `json:"risk_free_rate_manual"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated settings: %v", err)
	}
	if updated.RiskFreeRateMode != "manual" || updated.RiskFreeRateManual != 0.038 {
		t.Fatalf("unexpected updated rate settings: %+v", updated)
	}
}
