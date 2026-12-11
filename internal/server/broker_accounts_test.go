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
	if health["tradier_configured"] != false {
		t.Fatalf("expected tradier_configured=false initially, got %v", health["tradier_configured"])
	}

	// Create broker account.
	body := `{"name":"Paper Account","provider":"tradier","env":"sandbox","account_id":"VA100","token":"secret-1"}`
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
	if created.ID == 0 || !created.IsDefault || !created.TokenSet {
		t.Fatalf("unexpected created account: %+v", created)
	}

	// Health now reflects default broker account.
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["tradier_configured"] != true || health["broker_accounts_count"] != float64(1) {
		t.Fatalf("unexpected health after create: %+v", health)
	}

	// Creating strategy with invalid broker_account_id returns 400.
	badStrat := `{"name":"Bad","structure":"csp","symbols":["SPY"],"broker_account_id":9999}`
	req = httptest.NewRequest(http.MethodPost, "/api/strategies", bytes.NewBufferString(badStrat))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid broker_account_id, got %d", rec.Code)
	}

	// Creating strategy with valid broker_account_id succeeds.
	goodStrat := `{"name":"Good","structure":"csp","symbols":["SPY"],"broker_account_id":1}`
	req = httptest.NewRequest(http.MethodPost, "/api/strategies", bytes.NewBufferString(goodStrat))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid strategy, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Saving Databento API Key in settings sets market_data.sources[databento].key_set=true.
	settingsBody := `{"risk_free_rate_mode":"auto","risk_free_rate_manual":0.045,"market_data":{"sources":[{"provider":"databento","api_key":"db-test-key"}]}}`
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
