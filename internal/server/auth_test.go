package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func newTestServerWithAuth(t *testing.T, token string) *Server {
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

	svc := app.New(st, cfgMgr, app.Options{})
	srv, err := NewWithOptions(svc, Options{AuthToken: token})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	srv.MountMCP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	return srv
}

func TestAuthDisabledAllowsAllEndpoints(t *testing.T) {
	srv := newTestServerWithAuth(t, "")
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status = %d, want 200", rec.Code)
	}
	var status struct {
		AuthRequired  bool `json:"auth_required"`
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("unmarshal auth status: %v", err)
	}
	if status.AuthRequired || !status.Authenticated {
		t.Fatalf("unexpected auth status when disabled: %+v", status)
	}

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/strategies"},
		{http.MethodPost, "/mcp"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d, want 200", tc.method, tc.path, rec.Code)
		}
	}
}

func TestAuthEnabledProtectsAPIAndMCP(t *testing.T) {
	const secret = "test-secret-token-123"
	srv := newTestServerWithAuth(t, secret)
	h := srv.Handler()

	// 1. Public SPA and /api/auth/status remain accessible.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status = %d, want 200", rec.Code)
	}
	var status struct {
		AuthRequired  bool `json:"auth_required"`
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("unmarshal auth status: %v", err)
	}
	if !status.AuthRequired || status.Authenticated {
		t.Fatalf("expected auth_required=true, authenticated=false, got %+v", status)
	}

	// 2. Unauthenticated protected endpoints return 401 + WWW-Authenticate.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/strategies"},
		{http.MethodGet, "/api/events"},
		{http.MethodPost, "/mcp"},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}
		if rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("expected WWW-Authenticate header on %s %s", tc.method, tc.path)
		}
	}

	// 3. Valid Bearer token grants access to API and MCP.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/strategies"},
		{http.MethodPost, "/mcp"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("Bearer %s %s = %d, want 200", tc.method, tc.path, rec.Code)
		}
	}

	// 4. Valid X-Auth-Token header grants access; invalid token is rejected.
	req := httptest.NewRequest(http.MethodGet, "/api/strategies", nil)
	req.Header.Set("X-Auth-Token", secret)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("X-Auth-Token GET /api/strategies = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/strategies", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong Bearer GET /api/strategies = %d, want 401", rec.Code)
	}
}

func TestAuthLoginCookieLogoutAndRateLimit(t *testing.T) {
	const secret = "my-strong-token"
	srv := newTestServerWithAuth(t, secret)
	h := srv.Handler()

	// 1. Login over plain HTTP sets HttpOnly cookie with Secure=false.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"`+secret+`"}`))
	loginReq.RemoteAddr = "203.0.113.10:54321"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/login = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != authCookieName {
		t.Fatalf("expected %s cookie, got %+v", authCookieName, cookies)
	}
	sessionCookie := cookies[0]
	if !sessionCookie.HttpOnly || sessionCookie.Secure {
		t.Fatalf("plain HTTP cookie should be HttpOnly=true, Secure=false, got %+v", sessionCookie)
	}
	if sessionCookie.Value == secret {
		t.Fatalf("session cookie must not store raw token")
	}

	// 2. Cookie authenticates /api/strategies and /api/auth/status.
	req := httptest.NewRequest(http.MethodGet, "/api/strategies", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie GET /api/strategies = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var status struct {
		AuthRequired  bool `json:"auth_required"`
		Authenticated bool `json:"authenticated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("unmarshal auth status: %v", err)
	}
	if !status.AuthRequired || !status.Authenticated {
		t.Fatalf("expected authenticated=true with cookie, got %+v", status)
	}

	// 3. Login with X-Forwarded-Proto: https sets Secure=true.
	httpsLogin := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"`+secret+`"}`))
	httpsLogin.Header.Set("X-Forwarded-Proto", "https")
	httpsLogin.RemoteAddr = "203.0.113.11:54321"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httpsLogin)
	if rec.Code != http.StatusOK {
		t.Fatalf("HTTPS login = %d, want 200", rec.Code)
	}
	httpsCookies := rec.Result().Cookies()
	if len(httpsCookies) == 0 || !httpsCookies[0].Secure {
		t.Fatalf("expected Secure=true cookie behind HTTPS proxy, got %+v", httpsCookies)
	}

	// 4. Logout clears the cookie.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, logoutReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/logout = %d, want 200", rec.Code)
	}
	cleared := rec.Result().Cookies()
	if len(cleared) == 0 || cleared[0].MaxAge >= 0 {
		t.Fatalf("expected cleared cookie (MaxAge < 0), got %+v", cleared)
	}

	// 5. Rate limiting blocks after loginRateMaxFailures bad attempts from same IP.
	for i := 0; i < loginRateMaxFailures; i++ {
		bad := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"nope"}`))
		bad.RemoteAddr = "198.51.100.7:12345"
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, bad)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad login #%d = %d, want 401", i+1, rec.Code)
		}
	}
	throttled := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"`+secret+`"}`))
	throttled.RemoteAddr = "198.51.100.7:12345"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, throttled)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after %d failures, got %d", loginRateMaxFailures, rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}
}
