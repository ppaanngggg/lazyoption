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

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	databentosrc "lazyoption/internal/marketdata/sources/databento"
	"lazyoption/internal/server"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func setupTestServer(t *testing.T) (*server.Server, store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("new settings manager: %v", err)
	}

	svc := app.New(st, cfgMgr, app.Options{
		CacheStoreFactory: func(dir string) (marketdata.CacheStore, error) {
			return parquet.Open(dir)
		},
		HistoricalSourceFactory: func(cfg marketdata.SourceConfig) (marketdata.HistoricalSource, error) {
			switch cfg.Provider {
			case "", "databento":
				return databentosrc.New(databentosrc.Config{
					APIKey:  cfg.APIKey,
					BaseURL: cfg.BaseURL,
				}), nil
			default:
				return nil, fmt.Errorf("%w: unsupported historical market data source %q", app.ErrInvalidInput, cfg.Provider)
			}
		},
		IndexCloseFetcher: &fakeHTTPIndexCloseFetcher{
			rows: []marketdata.IndexDailyClose{{Date: "2026-11-02", Close: 6001.50, Source: "fred"}},
		},
	})
	srv, err := server.New(svc)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}

	mockTreasury := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-04T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.30</d:BC_1MONTH>
    <d:BC_2MONTH>4.32</d:BC_2MONTH>
    <d:BC_3MONTH>4.35</d:BC_3MONTH>
    <d:BC_6MONTH>4.28</d:BC_6MONTH>
    <d:BC_1YEAR>4.15</d:BC_1YEAR>
  </m:properties></content></entry>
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

	return srv, st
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

func mustPreset(t *testing.T, id string, symbols ...string) engine.StrategySpec {
	t.Helper()
	spec, err := engine.BuildPreset(id, engine.PresetOptions{
		Symbols:   symbols,
		MinDTE:    14,
		MaxDTE:    45,
		MinDelta:  0.15,
		MaxDelta:  0.35,
		WingWidth: 5.0,
	})
	if err != nil {
		t.Fatalf("BuildPreset(%s): %v", id, err)
	}
	return spec
}

func TestStrategiesCRUD(t *testing.T) {
	srv, _ := setupTestServer(t)
	h := srv.Handler()

	// Strategy presets endpoint
	rec := doJSON(t, h, http.MethodGet, "/api/strategy-presets", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/strategy-presets status=%d body=%s", rec.Code, rec.Body.String())
	}
	var presets []engine.PresetInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &presets); err != nil || len(presets) < 10 {
		t.Fatalf("expected >=10 presets, got %d err=%v", len(presets), err)
	}

	// Initially empty
	rec = doJSON(t, h, http.MethodGet, "/api/strategies", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/strategies status=%d body=%s", rec.Code, rec.Body.String())
	}
	var initial []store.StrategyRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal strategies: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 strategies, got %d", len(initial))
	}

	// Create strategy
	spec := mustPreset(t, "csp", "aapl", "nvda")
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.25
	spec.Constraints.MinAnnualReturn = 0.05
	spec.Entry.ValuationMode = engine.ValuationMid
	spec.Entry.OrderType = "limit"
	spec.Sizing = engine.SizingSpec{Mode: "fixed", Quantity: 2}
	spec.MaxOpenPositions = 3

	createPayload := map[string]any{
		"name": "AAPL CSP",
		"spec": spec,
	}
	rec = doJSON(t, h, http.MethodPost, "/api/strategies", createPayload)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/strategies status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created store.StrategyRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created strategy: %v", err)
	}
	if created.ID == 0 || created.Name != "AAPL CSP" || len(created.Spec.Symbols) != 2 || created.Spec.Symbols[0] != "AAPL" ||
		created.Spec.Sizing.Quantity != 2 || created.Spec.MaxOpenPositions != 3 {
		t.Fatalf("unexpected created strategy: %+v", created)
	}

	// Update strategy
	createPayload["name"] = "AAPL CSP Updated"
	rec = doJSON(t, h, http.MethodPut, fmt.Sprintf("/api/strategies/%d", created.ID), createPayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/strategies/%d status=%d body=%s", created.ID, rec.Code, rec.Body.String())
	}
	var updated store.StrategyRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated strategy: %v", err)
	}
	if updated.Name != "AAPL CSP Updated" {
		t.Fatalf("unexpected updated strategy: %+v", updated)
	}

	// Delete strategy
	rec = doJSON(t, h, http.MethodDelete, fmt.Sprintf("/api/strategies/%d", created.ID), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/strategies/%d status=%d body=%s", created.ID, rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodGet, "/api/strategies", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("unmarshal strategies after delete: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 strategies after delete, got %d", len(initial))
	}
}

type stubBroker struct {
	exp            string
	placedOrders   []broker.OrderRequest
	modifiedOrders []broker.ModifyOrderRequest
	brokerOrders   []broker.BrokerOrder
	canceledIDs    []string
	nextOrderID    int
}

func (b *stubBroker) PlaceOrder(_ context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	b.nextOrderID++
	id := fmt.Sprintf("ORD-%d", b.nextOrderID)
	b.placedOrders = append(b.placedOrders, req)
	b.brokerOrders = append(b.brokerOrders, broker.BrokerOrder{
		ID:           id,
		Class:        req.Class,
		Symbol:       req.Symbol,
		Type:         req.OrderType,
		Duration:     req.Duration,
		Price:        req.Price,
		AvgFillPrice: req.Price,
		Status:       "filled",
		Tag:          req.Tag,
	})
	return broker.OrderResponse{ID: id, Status: "ok"}, nil
}

func (b *stubBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	return b.brokerOrders, nil
}

func (b *stubBroker) GetOrder(_ context.Context, _, orderID string) (*broker.BrokerOrder, error) {
	for i := range b.brokerOrders {
		if b.brokerOrders[i].ID == orderID {
			cp := b.brokerOrders[i]
			return &cp, nil
		}
	}
	return nil, nil
}

func (b *stubBroker) CancelOrder(_ context.Context, _ string, orderID string) error {
	b.canceledIDs = append(b.canceledIDs, orderID)
	for i := range b.brokerOrders {
		if b.brokerOrders[i].ID == orderID {
			b.brokerOrders[i].Status = "canceled"
		}
	}
	return nil
}

func (b *stubBroker) ModifyOrder(_ context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	b.modifiedOrders = append(b.modifiedOrders, req)
	for i := range b.brokerOrders {
		if b.brokerOrders[i].ID == orderID {
			b.brokerOrders[i].Price = req.Price
			return broker.OrderResponse{ID: orderID, Status: b.brokerOrders[i].Status}, nil
		}
	}
	return broker.OrderResponse{ID: orderID, Status: "open"}, nil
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

func (b *stubBroker) GetExpirations(_ context.Context, _, _, _ string) ([]string, error) {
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

func TestUnconfiguredBroker(t *testing.T) {
	srv, _ := setupTestServer(t)
	h := srv.Handler()

	// Health must report unconfigured
	rec := doJSON(t, h, http.MethodGet, "/api/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health status=%d", rec.Code)
	}
	var health struct {
		Mode             string `json:"mode"`
		BrokerConfigured bool   `json:"broker_configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("unmarshal health: %v", err)
	}
	if health.Mode != "unconfigured" || health.BrokerConfigured {
		t.Fatalf("expected unconfigured health, got %+v", health)
	}

	// Removed legacy manual scan & execute routes must not return 200/201.
	rec = doJSON(t, h, http.MethodPost, "/api/scans/run", nil)
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("expected removed POST /api/scans/run not to succeed, got %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodPost, "/api/signals/1/execute", nil)
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("expected removed POST /api/signals/1/execute not to succeed, got %d", rec.Code)
	}
}

func TestSignalsAndPayoffEndpoints(t *testing.T) {
	srv, st := setupTestServer(t)
	h := srv.Handler()

	exp := time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")
	run, err := st.CreateScanRun("scheduled", nil, "sandbox")
	if err != nil {
		t.Fatalf("CreateScanRun: %v", err)
	}
	if err := st.SaveScanSignals(run.ID, []store.SignalRecord{
		{
			Symbol: "AAPL", Structure: "csp", Expiration: exp, DTE: 30, UnderlyingPrice: 200,
			NetCredit: 3.50, Collateral: 19000, MaxProfit: 350, MaxLoss: 18650, POP: 0.72, SufficientBP: true,
			Legs: []store.SignalLegRecord{
				{Action: "sell", OptionType: "put", Strike: 190, Expiration: exp, ContractSymbol: "AAPL261218P00190000", Quantity: 1, Mid: 3.50},
			},
		},
	}); err != nil {
		t.Fatalf("SaveScanSignals: %v", err)
	}
	if err := st.FinishScanRun(run.ID, "completed", 1, 0, ""); err != nil {
		t.Fatalf("FinishScanRun: %v", err)
	}

	// List scan runs (unfiltered & invalid strategy_id check)
	rec := doJSON(t, h, http.MethodGet, "/api/scans/runs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scans/runs status=%d", rec.Code)
	}
	var runs []store.ScanRunRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil || len(runs) != 1 {
		t.Fatalf("expected 1 scan run, got %d (err=%v)", len(runs), err)
	}
	badRec := doJSON(t, h, http.MethodGet, "/api/scans/runs?strategy_id=abc", nil)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/scans/runs?strategy_id=abc status=%d, want 400", badRec.Code)
	}
	missRec := doJSON(t, h, http.MethodGet, "/api/scans/runs?strategy_id=999", nil)
	if missRec.Code != http.StatusOK {
		t.Fatalf("GET /api/scans/runs?strategy_id=999 status=%d, want 200", missRec.Code)
	}
	var missRuns []store.ScanRunRecord
	if err := json.Unmarshal(missRec.Body.Bytes(), &missRuns); err != nil || len(missRuns) != 0 {
		t.Fatalf("expected 0 scan runs for strategy_id=999, got %d (err=%v)", len(missRuns), err)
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
	if sigResp.Run == nil || len(sigResp.Signals) != 1 {
		t.Fatalf("expected 1 signal, got %+v", sigResp)
	}

	// Check payoff endpoint
	targetSig := sigResp.Signals[0]
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/signals/%d/payoff", targetSig.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/signals/%d/payoff status=%d body=%s", targetSig.ID, rec.Code, rec.Body.String())
	}
	var payoffResp struct {
		SignalID  int64  `json:"signal_id"`
		Symbol    string `json:"symbol"`
		Structure string `json:"structure"`
		Series    []struct {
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
	srv, _ := setupTestServer(t)
	h := srv.Handler()

	// Invalid schedule.mode on strategy -> 400
	badMode := mustPreset(t, "csp", "SPY")
	badMode.Schedule = engine.ScheduleSpec{Mode: "cron"}
	rec := doJSON(t, h, http.MethodPost, "/api/strategies", map[string]any{
		"name": "Bad Schedule",
		"spec": badMode,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid schedule.mode, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Invalid fixed time -> 400
	badTime := mustPreset(t, "csp", "SPY")
	badTime.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"25:99"}}
	rec = doJSON(t, h, http.MethodPost, "/api/strategies", map[string]any{
		"name": "Bad Fixed Time",
		"spec": badTime,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid schedule.fixed_times, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Valid fixed_times strategy -> 201
	goodSched := mustPreset(t, "csp", "SPY")
	goodSched.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"14:30", "10:00"}}
	rec = doJSON(t, h, http.MethodPost, "/api/strategies", map[string]any{
		"name":    "Scheduled CSP",
		"enabled": true,
		"spec":    goodSched,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/strategies status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created store.StrategyRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal strategy: %v", err)
	}
	if created.Spec.Schedule.Mode != "fixed_times" || len(created.Spec.Schedule.FixedTimes) != 2 ||
		created.Spec.Schedule.FixedTimes[0] != "10:00" || created.Spec.Schedule.FixedTimes[1] != "14:30" {
		t.Fatalf("unexpected created strategy schedule: %+v", created)
	}
}

func TestRiskFreeRateSettingsAndTreasurySync(t *testing.T) {
	srv, st := setupTestServer(t)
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

	// Historical daily curves from the synced month are also stored in treasury_yield_curves
	storedCurves, err := st.ListTreasuryCurves("", "", 0)
	if err != nil || len(storedCurves) != 2 || storedCurves[0].AsOf != "2026-12-07" || storedCurves[1].AsOf != "2026-12-04" {
		t.Fatalf("expected 2 historical curves stored [2026-12-07, 2026-12-04], got %+v (err=%v)", storedCurves, err)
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

func TestAccountStrategiesCRUDAndOrderFiltering(t *testing.T) {
	srv, st := setupTestServer(t)
	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Sandbox Auto",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-AUTO",
		Token:     "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	acc2, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Sandbox Signal",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK-SIG",
		Token:     "tok-2",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}
	exp := time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")
	sb := &stubBroker{
		exp: exp,
		brokerOrders: []broker.BrokerOrder{
			{ID: "ORD-1", Status: "filled", AvgFillPrice: 1.50, ExecQuantity: 1},
			{ID: "ORD-2", Status: "open"},
		},
	}
	srv.Service().SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	h := srv.Handler()

	strat, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "NVDA Bull Put",
		Structure: "bull_put_spread",
		Spec:      mustPreset(t, "bull_put_spread", "NVDA"),
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	// 1. Bind strategy to acc2 as signal_only (default) and acc as auto via REST.
	rec := doJSON(t, h, http.MethodPut, fmt.Sprintf("/api/broker-accounts/%d/strategies/%d", acc2.ID, strat.ID), map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/broker-accounts/%d/strategies/%d status=%d body=%s", acc2.ID, strat.ID, rec.Code, rec.Body.String())
	}
	var bindSig store.AccountStrategyRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &bindSig)
	if bindSig.Mode != store.AccountStrategyModeSignalOnly || !bindSig.Enabled {
		t.Fatalf("unexpected signal_only binding: %+v", bindSig)
	}

	rec = doJSON(t, h, http.MethodPut, fmt.Sprintf("/api/broker-accounts/%d/strategies/%d", acc.ID, strat.ID), map[string]any{
		"mode": "auto",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/broker-accounts/%d/strategies/%d (auto) status=%d body=%s", acc.ID, strat.ID, rec.Code, rec.Body.String())
	}
	var bindAuto store.AccountStrategyRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &bindAuto)
	if bindAuto.BrokerAccountID != acc.ID || bindAuto.StrategyID != strat.ID || !bindAuto.Enabled || bindAuto.BrokerAccountName != acc.Name || bindAuto.StrategyName != strat.Name {
		t.Fatalf("unexpected auto binding: %+v", bindAuto)
	}

	// 2. List with filters.
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/account-strategies?strategy_id=%d&mode=auto&enabled=true", strat.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/account-strategies status=%d body=%s", rec.Code, rec.Body.String())
	}
	var binds []store.AccountStrategyRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &binds)
	if len(binds) != 1 || binds[0].BrokerAccountID != acc.ID {
		t.Fatalf("expected 1 filtered auto binding, got %+v", binds)
	}

	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/strategies", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/broker-accounts/%d/strategies status=%d body=%s", acc.ID, rec.Code, rec.Body.String())
	}

	// 3. Update (pause) binding.
	rec = doJSON(t, h, http.MethodPut, fmt.Sprintf("/api/broker-accounts/%d/strategies/%d", acc.ID, strat.ID), map[string]any{"enabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/broker-accounts/%d/strategies/%d pause status=%d body=%s", acc.ID, strat.ID, rec.Code, rec.Body.String())
	}
	var updated store.AccountStrategyRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Enabled || updated.Mode != store.AccountStrategyModeAuto {
		t.Fatalf("expected binding paused with mode preserved, got %+v", updated)
	}

	// 4. Seed orders stamped with broker_account_id and verify GET /api/orders?broker_account_id=...
	ord1, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name,
		BrokerAccountID: &acc.ID, BrokerAccountName: acc.Name, BrokerOrderID: "ORD-1",
		Mode: "sandbox", Symbol: "NVDA", Structure: "bull_put_spread", Expiration: exp,
		Quantity: 1, LimitPrice: 1.50, Status: "open", OrderIntent: "open", TriggerSource: "auto",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder 1: %v", err)
	}
	ord2, err := st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID: &strat.ID, StrategyName: strat.Name,
		BrokerAccountID: &acc2.ID, BrokerAccountName: acc2.Name, BrokerOrderID: "ORD-2",
		Mode: "sandbox", Symbol: "NVDA", Structure: "bull_put_spread", Expiration: exp,
		Quantity: 1, LimitPrice: 1.50, Status: "open", OrderIntent: "open", TriggerSource: "auto",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder 2: %v", err)
	}

	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/orders?broker_account_id=%d", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/orders?broker_account_id status=%d body=%s", rec.Code, rec.Body.String())
	}
	var filteredOrders []store.TradeOrderRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &filteredOrders)
	if len(filteredOrders) != 1 || filteredOrders[0].ID != ord1.ID {
		t.Fatalf("expected only ord1 for broker_account_id=%d, got %+v", acc.ID, filteredOrders)
	}

	// Sync orders -> ord1 becomes filled; cancel ord2.
	rec = doJSON(t, h, http.MethodPost, "/api/orders/sync", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/orders/sync status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/orders/%d/cancel", ord2.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/orders/%d/cancel status=%d body=%s", ord2.ID, rec.Code, rec.Body.String())
	}

	// Detach signal_only binding.
	rec = doJSON(t, h, http.MethodDelete, fmt.Sprintf("/api/broker-accounts/%d/strategies/%d", acc2.ID, strat.ID), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/broker-accounts/%d/strategies/%d status=%d body=%s", acc2.ID, strat.ID, rec.Code, rec.Body.String())
	}

	// One-click deploy from Experiment via POST /api/experiments/{id}/deploy.
	ephem := strat
	ephem.ID = 0
	ephem.Name = "Ephemeral Leg"
	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:               "Dual Exp",
		Status:             "completed",
		FromDate:           "2025-01-01",
		ToDate:             "2025-01-31",
		InitialCash:        100000,
		StrategiesSnapshot: []store.StrategyRecord{strat, ephem},
		RiskPolicy:         engine.PortfolioRiskSpec{MaxOpenPositions: 2},
	})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/experiments/%d/deploy", expRec.ID), map[string]any{
		"mode":              "auto",
		"broker_account_id": acc.ID,
		"apply_risk_policy": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/experiments/%d/deploy status=%d body=%s", expRec.ID, rec.Code, rec.Body.String())
	}
	var deployRes app.DeployExperimentResult
	_ = json.Unmarshal(rec.Body.Bytes(), &deployRes)
	if len(deployRes.AccountStrategies) != 2 || len(deployRes.CreatedStrategies) != 2 || !deployRes.RiskPolicyApplied {
		t.Fatalf("unexpected deploy experiment result: %+v", deployRes)
	}
}

type mdOnlyStub struct {
	delegate *stubBroker
}

func (m *mdOnlyStub) Name() string { return "md-only" }
func (m *mdOnlyStub) GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error) {
	return m.delegate.GetQuotes(ctx, symbols)
}
func (m *mdOnlyStub) GetExpirations(ctx context.Context, symbol, minDate, maxDate string) ([]string, error) {
	return m.delegate.GetExpirations(ctx, symbol, minDate, maxDate)
}
func (m *mdOnlyStub) GetOptionChain(ctx context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	return m.delegate.GetOptionChain(ctx, symbol, expiration)
}

type tradingOnlyStub struct {
	delegate *stubBroker
}

func (t *tradingOnlyStub) Name() string { return "trading-only" }
func (t *tradingOnlyStub) GetBalances(ctx context.Context, accountID string) (broker.Balance, error) {
	return t.delegate.GetBalances(ctx, accountID)
}
func (t *tradingOnlyStub) GetPositions(ctx context.Context, accountID string) ([]broker.Position, error) {
	return t.delegate.GetPositions(ctx, accountID)
}
func (t *tradingOnlyStub) PlaceOrder(ctx context.Context, accountID string, req broker.OrderRequest) (broker.OrderResponse, error) {
	return t.delegate.PlaceOrder(ctx, accountID, req)
}
func (t *tradingOnlyStub) GetOrders(ctx context.Context, accountID string) ([]broker.BrokerOrder, error) {
	return t.delegate.GetOrders(ctx, accountID)
}
func (t *tradingOnlyStub) GetOrder(ctx context.Context, accountID, orderID string) (*broker.BrokerOrder, error) {
	return t.delegate.GetOrder(ctx, accountID, orderID)
}
func (t *tradingOnlyStub) CancelOrder(ctx context.Context, accountID string, orderID string) error {
	return t.delegate.CancelOrder(ctx, accountID, orderID)
}
func (t *tradingOnlyStub) ModifyOrder(ctx context.Context, accountID string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	return t.delegate.ModifyOrder(ctx, accountID, orderID, req)
}

func TestAccountPortfolioAndAccountScopedOrders(t *testing.T) {
	srv, st := setupTestServer(t)
	exp := time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")
	backing := &stubBroker{exp: exp}
	srv.Service().SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return backing, "sandbox", nil
	})
	h := srv.Handler()

	acc1, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Tradier Sandbox #1",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA1111",
		Token:     "tok-1",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc1: %v", err)
	}
	acc2, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Alpaca Paper #2",
		Provider:  "alpaca",
		Env:       "sandbox",
		AccountID: "PK2222",
		Token:     "tok-2",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount acc2: %v", err)
	}

	// Portfolio endpoint: 404 for unknown account
	rec := doJSON(t, h, http.MethodGet, "/api/broker-accounts/9999/portfolio", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing account portfolio, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Portfolio endpoint: 200 with balances and positions
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/portfolio", acc1.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET portfolio status=%d body=%s", rec.Code, rec.Body.String())
	}
	var portfolio struct {
		BrokerAccountID int64             `json:"broker_account_id"`
		Name            string            `json:"name"`
		Balance         broker.Balance    `json:"balance"`
		Positions       []broker.Position `json:"positions"`
		FetchedAt       string            `json:"fetched_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &portfolio); err != nil {
		t.Fatalf("unmarshal portfolio: %v", err)
	}
	if portfolio.BrokerAccountID != acc1.ID || portfolio.Name != acc1.Name || portfolio.Balance.OptionBP <= 0 || portfolio.FetchedAt == "" {
		t.Fatalf("unexpected portfolio response: %+v", portfolio)
	}

	// Seed orders across two accounts
	_, err = st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID:   &acc1.ID,
		BrokerAccountName: acc1.Name,
		BrokerOrderID:     "ord-100",
		Mode:              "sandbox",
		Symbol:            "AAPL",
		Structure:         "csp",
		Expiration:        exp,
		ContractKey:       "sell:AAPL",
		Quantity:          1,
		LimitPrice:        1.50,
		Status:            "open",
		TriggerSource:     "manual",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder acc1: %v", err)
	}
	_, err = st.CreateTradeOrder(store.TradeOrderRecord{
		BrokerAccountID:   &acc2.ID,
		BrokerAccountName: acc2.Name,
		BrokerOrderID:     "ord-200",
		Mode:              "sandbox",
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        exp,
		ContractKey:       "sell:SPY",
		Quantity:          1,
		LimitPrice:        2.50,
		Status:            "open",
		TriggerSource:     "manual",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder acc2: %v", err)
	}

	// Filter orders by broker_account_id
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/orders?broker_account_id=%d", acc2.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/orders?broker_account_id=%d status=%d body=%s", acc2.ID, rec.Code, rec.Body.String())
	}
	var filtered []store.TradeOrderRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("unmarshal filtered orders: %v", err)
	}
	if len(filtered) != 1 || filtered[0].BrokerOrderID != "ord-200" {
		t.Fatalf("expected only ord-200 for acc2, got %+v", filtered)
	}

	// Sync orders scoped to acc1
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/orders/sync?broker_account_id=%d", acc1.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/orders/sync?broker_account_id=%d status=%d body=%s", acc1.ID, rec.Code, rec.Body.String())
	}
	var synced []store.TradeOrderRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &synced); err != nil {
		t.Fatalf("unmarshal synced orders: %v", err)
	}
	if len(synced) != 1 || synced[0].BrokerOrderID != "ord-100" {
		t.Fatalf("expected only acc1 orders after scoped sync, got %+v", synced)
	}
}

type reconcileStubBroker struct {
	*stubBroker
	positions []broker.Position
}

func (r *reconcileStubBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	return r.positions, nil
}

func TestTradeGroupsLifecycleAndReconciliation(t *testing.T) {
	srv, st := setupTestServer(t)
	expTime := time.Now().UTC().AddDate(0, 0, 30)
	exp := expTime.Format("2006-01-02")
	backing := &reconcileStubBroker{
		stubBroker: &stubBroker{exp: exp},
	}
	srv.Service().SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return backing, "sandbox", nil
	})
	h := srv.Handler()

	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:      "Tradier Sandbox",
		Provider:  "tradier",
		Env:       "sandbox",
		AccountID: "VA9001",
		Token:     "tok-9001",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}

	strat1, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY CSP #1",
		Structure: "csp",
		Spec:      mustPreset(t, "csp", "SPY"),
	})
	if err != nil {
		t.Fatalf("CreateStrategy strat1: %v", err)
	}
	strat2, err := st.CreateStrategy(store.StrategyRecord{
		Name:      "SPY CSP #2",
		Structure: "csp",
		Spec:      mustPreset(t, "csp", "SPY"),
	})
	if err != nil {
		t.Fatalf("CreateStrategy strat2: %v", err)
	}

	occ := fmt.Sprintf("SPY%sP00550000", expTime.Format("060102"))
	// Two separate orders from two strategies selling the SAME contract.
	_, err = st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:        &strat1.ID,
		StrategyName:      strat1.Name,
		BrokerAccountID:   &acc.ID,
		BrokerAccountName: acc.Name,
		BrokerOrderID:     "B-1",
		Mode:              "sandbox",
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        exp,
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 550, ContractSymbol: occ, Quantity: 1}},
		ContractKey:       "sell:" + occ,
		Quantity:          1,
		LimitPrice:        2.00,
		Collateral:        55000,
		Status:            "open",
		OrderIntent:       "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder B-1: %v", err)
	}
	_, err = st.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:        &strat2.ID,
		StrategyName:      strat2.Name,
		BrokerAccountID:   &acc.ID,
		BrokerAccountName: acc.Name,
		BrokerOrderID:     "B-2",
		Mode:              "sandbox",
		Symbol:            "SPY",
		Structure:         "csp",
		Expiration:        exp,
		Legs:              []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 550, ContractSymbol: occ, Quantity: 1}},
		ContractKey:       "sell:" + occ,
		Quantity:          2,
		LimitPrice:        2.10,
		Collateral:        110000,
		Status:            "open",
		OrderIntent:       "open",
	})
	if err != nil {
		t.Fatalf("CreateTradeOrder B-2: %v", err)
	}

	// Broker reports both filled.
	backing.brokerOrders = []broker.BrokerOrder{
		{ID: "B-1", Status: "filled", AvgFillPrice: 2.00},
		{ID: "B-2", Status: "filled", AvgFillPrice: 2.20},
	}
	// Broker nets both into -3 contracts (+ 100 shares stock which should be ignored by option reconciliation).
	backing.positions = []broker.Position{
		{Symbol: "AAPL", Quantity: 100, CostBasis: 18000},
		{Symbol: occ, Quantity: -3, CostBasis: -640},
	}

	// Sync orders -> should auto-create 2 TradeGroups.
	rec := doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/orders/sync?broker_account_id=%d", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync orders status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/trade-groups?broker_account_id=%d&status=open", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list trade-groups status=%d body=%s", rec.Code, rec.Body.String())
	}
	var groups []store.TradeGroupRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &groups); err != nil {
		t.Fatalf("unmarshal trade-groups: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 trade groups, got %d", len(groups))
	}

	// Reconciliation should report Synced=true (local -3 vs broker -3).
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/reconciliation", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reconcile status=%d body=%s", rec.Code, rec.Body.String())
	}
	var recon struct {
		Synced     bool `json:"synced"`
		DriftCount int  `json:"drift_count"`
		Items      []struct {
			ContractSymbol string `json:"contract_symbol"`
			LocalQty       int    `json:"local_qty"`
			BrokerQty      int    `json:"broker_qty"`
			Delta          int    `json:"delta"`
			Status         string `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &recon); err != nil {
		t.Fatalf("unmarshal reconciliation: %v", err)
	}
	if !recon.Synced || recon.DriftCount != 0 || len(recon.Items) != 1 || recon.Items[0].LocalQty != -3 || recon.Items[0].BrokerQty != -3 {
		t.Fatalf("expected synced reconciliation, got %+v", recon)
	}

	// Add an external broker option position -> broker_excess drift.
	extraOCC := fmt.Sprintf("QQQ%sP00480000", expTime.Format("060102"))
	backing.positions = append(backing.positions, broker.Position{Symbol: extraOCC, Quantity: -1, CostBasis: -150})
	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/reconciliation", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reconcile drift status=%d body=%s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &recon)
	if recon.Synced || recon.DriftCount != 1 {
		t.Fatalf("expected DriftCount=1, got %+v", recon)
	}

	// Claim the extra position -> resolves drift.
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/broker-accounts/%d/trade-groups/claim", acc.ID), map[string]any{
		"symbol":       "QQQ",
		"structure":    "csp",
		"expiration":   exp,
		"quantity":     1,
		"entry_credit": 1.50,
		"legs": []map[string]any{
			{"action": "sell", "option_type": "put", "strike": 480, "contract_symbol": extraOCC, "quantity": 1},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("claim status=%d body=%s", rec.Code, rec.Body.String())
	}
	var claimed store.TradeGroupRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &claimed)

	rec = doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/reconciliation", acc.ID), nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &recon)
	if !recon.Synced || recon.DriftCount != 0 {
		t.Fatalf("expected synced after claim, got %+v", recon)
	}

	// Close 1 contract of strat2's group (which had 2 contracts at $2.20).
	var strat2GroupID int64
	for _, g := range groups {
		if g.StrategyID != nil && *g.StrategyID == strat2.ID {
			strat2GroupID = g.ID
			break
		}
	}
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/trade-groups/%d/close", strat2GroupID), map[string]any{
		"quantity":    1,
		"order_type":  "limit",
		"limit_price": 0.90,
		"duration":    "day",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("close trade-group status=%d body=%s", rec.Code, rec.Body.String())
	}
	var closeOrd store.TradeOrderRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &closeOrd)
	if closeOrd.OrderIntent != "close" || closeOrd.TradeGroupID == nil || *closeOrd.TradeGroupID != strat2GroupID {
		t.Fatalf("unexpected close order: %+v", closeOrd)
	}
	if len(closeOrd.Legs) != 1 || closeOrd.Legs[0].Action != "buy_to_close" {
		t.Fatalf("expected buy_to_close leg, got %+v", closeOrd.Legs)
	}

	// Sync orders -> close order fills, reducing remaining_quantity to 1 and recording RealizedPL = (2.20 - 0.90) * 100 = 130.
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/orders/sync?broker_account_id=%d", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync after close status=%d body=%s", rec.Code, rec.Body.String())
	}
	updatedG, err := st.GetTradeGroup(strat2GroupID)
	if err != nil || updatedG == nil || updatedG.RemainingQuantity != 1 || math.Abs(updatedG.RealizedPL-130) > 1e-6 {
		t.Fatalf("expected remaining=1 and realized_pl=130, got %+v (err=%v)", updatedG, err)
	}

	// Mark claimed group as expired -> RealizedPL = 1.50 * 100 = 150 and status = expired.
	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/trade-groups/%d/mark", claimed.ID), map[string]any{
		"status": "expired",
		"notes":  "expired worthless",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("mark expired status=%d body=%s", rec.Code, rec.Body.String())
	}
	var marked store.TradeGroupRecord
	_ = json.Unmarshal(rec.Body.Bytes(), &marked)
	if marked.Status != "expired" || marked.RemainingQuantity != 0 || math.Abs(marked.RealizedPL-150) > 1e-6 {
		t.Fatalf("expected expired group with realized_pl=150, got %+v", marked)
	}
}

func TestSPAFallbackRouting(t *testing.T) {
	srv, _ := setupTestServer(t)
	h := srv.Handler()

	spaRoutes := []string{
		"/",
		"/signals",
		"/signals?run=latest&structure=csp",
		"/accounts",
		"/accounts/42",
		"/accounts/42?tab=reconciliation",
		"/experiments",
		"/experiments/7?tab=ledger",
	}

	for _, path := range spaRoutes {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("GET %s Content-Type=%q, want text/html", path, ct)
		}
		if !strings.Contains(rec.Body.String(), "<div id=\"root\"></div>") {
			t.Fatalf("GET %s did not return index.html", path)
		}
	}

	// Unknown API endpoints must still return 404 rather than falling back to index.html.
	req := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/does-not-exist status=%d, want 404", rec.Code)
	}
}

func TestBrokerOrdersAndReconciliationSummaryRoutes(t *testing.T) {
	srv, st := setupTestServer(t)
	acc, err := st.CreateBrokerAccount(store.BrokerAccountRecord{
		Name: "Paper Orders", Provider: "alpaca", Env: "sandbox", AccountID: "PK-ORD", Token: "tok",
	})
	if err != nil {
		t.Fatalf("CreateBrokerAccount: %v", err)
	}
	sb := &stubBroker{
		brokerOrders: []broker.BrokerOrder{
			{ID: "ALP-100", Symbol: "SPY", Status: "open", Price: 1.25, Quantity: 1},
		},
	}
	srv.Service().SetBrokerFactory(func(_ broker.Credentials) (broker.Broker, string, error) {
		return sb, "sandbox", nil
	})
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodGet, fmt.Sprintf("/api/broker-accounts/%d/broker-orders", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET broker-orders status=%d body=%s", rec.Code, rec.Body.String())
	}
	var orders []app.BrokerAccountOrder
	if err := json.Unmarshal(rec.Body.Bytes(), &orders); err != nil || len(orders) != 1 || orders[0].ID != "ALP-100" {
		t.Fatalf("unexpected broker-orders response: %+v err=%v", orders, err)
	}

	rec = doJSON(t, h, http.MethodPost, fmt.Sprintf("/api/broker-accounts/%d/broker-orders/ALP-100/cancel", acc.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST cancel broker order status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(sb.canceledIDs) != 1 || sb.canceledIDs[0] != "ALP-100" {
		t.Fatalf("expected ALP-100 canceled at broker, got %+v", sb.canceledIDs)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/reconciliation/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET reconciliation summary status=%d body=%s", rec.Code, rec.Body.String())
	}
	var sum app.ReconciliationSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil || sum.TotalDriftCount != 0 {
		t.Fatalf("unexpected reconciliation summary: %+v err=%v", sum, err)
	}
}
