package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/server"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func newTestServer(t *testing.T) (*server.Server, store.Store, *settings.Manager) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}
	srv, err := server.New(st, cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, st, cfg
}

func TestBrokerAccountsEndpointsAndHealth(t *testing.T) {
	srv, _, _ := newTestServer(t)
	h := srv.Handler()

	// Initial health shows unconfigured.
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status: %d", rec.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["broker_configured"] != false {
		t.Fatalf("expected broker_configured=false initially, got %v", health["broker_configured"])
	}

	// Create broker account with portfolio risk policy.
	body := `{"name":"Paper Account","provider":"alpaca","env":"sandbox","account_id":"PK100","token":"secret-1","risk_policy":{"max_open_positions":5,"max_trades_per_day":3}}`
	req = httptest.NewRequest(http.MethodPost, "/api/broker-accounts", bytes.NewBufferString(body))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create broker account status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created store.BrokerAccountRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || !created.TokenSet || created.RiskPolicy.MaxOpenPositions != 5 || created.RiskPolicy.MaxTradesPerDay != 3 {
		t.Fatalf("unexpected created account: %+v", created)
	}

	// Health now reflects configured broker account.
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["broker_configured"] != true || health["broker_accounts_count"] != float64(1) {
		t.Fatalf("unexpected health after create: %+v", health)
	}

	// Legacy default endpoint is removed (SPA fallback or 404/405; must not be 200).
	req = httptest.NewRequest(http.MethodPost, "/api/broker-accounts/1/default", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("expected removed /default endpoint not to return 200, got %d", rec.Code)
	}

	// Creating a pure static strategy succeeds.
	goodStrat := `{"name":"Good","spec":{"symbols":["SPY"],"legs":[{"id":"short_put","side":"sell","right":"put","qty_ratio":1,"dte":{"min":14,"max":45},"selector":{"mode":"delta","min_delta":0.15,"max_delta":0.35}}]}}`
	req = httptest.NewRequest(http.MethodPost, "/api/strategies", bytes.NewBufferString(goodStrat))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid strategy, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Creating a deployment with invalid broker_account_id returns 400.
	badDep := `{"strategy_id":1,"mode":"auto","broker_account_id":9999}`
	req = httptest.NewRequest(http.MethodPost, "/api/deployments", bytes.NewBufferString(badDep))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid broker_account_id in deployment, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Creating a valid auto deployment returns 201; duplicate returns 409 Conflict.
	goodDep := `{"strategy_id":1,"mode":"auto","broker_account_id":1}`
	req = httptest.NewRequest(http.MethodPost, "/api/deployments", bytes.NewBufferString(goodDep))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid deployment, got %d body=%s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/deployments", bytes.NewBufferString(goodDep))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate deployment, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Saving market_data_account_id and Databento API Key in settings succeeds.
	settingsBody := `{"risk_free_rate_mode":"auto","risk_free_rate_manual":0.045,"market_data_account_id":1,"market_data":{"sources":[{"provider":"databento","api_key":"db-test-key"}]}}`
	req = httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewBufferString(settingsBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings status=%d body=%s", rec.Code, rec.Body.String())
	}
	var pub settings.PublicConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	if pub.MarketDataAccountID == nil || *pub.MarketDataAccountID != 1 {
		t.Fatalf("expected market_data_account_id=1, got %+v", pub.MarketDataAccountID)
	}
	if len(pub.MarketData.Sources) == 0 || !pub.MarketData.Sources[0].KeySet || !pub.MarketData.Sources[0].Configured {
		t.Fatalf("expected databento market_data source configured, got %+v", pub.MarketData)
	}

	// Create an Alpaca paper broker account.
	alpacaBody := `{"name":"Alpaca Paper","provider":"alpaca","env":"sandbox","account_id":"PKTEST123","token":"SECRET456"}`
	req = httptest.NewRequest(http.MethodPost, "/api/broker-accounts", bytes.NewBufferString(alpacaBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create alpaca broker account status=%d body=%s", rec.Code, rec.Body.String())
	}
	var alpacaCreated store.BrokerAccountRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &alpacaCreated); err != nil {
		t.Fatal(err)
	}
	if alpacaCreated.Provider != "alpaca" || !alpacaCreated.TokenSet {
		t.Fatalf("unexpected alpaca account: %+v", alpacaCreated)
	}
}
