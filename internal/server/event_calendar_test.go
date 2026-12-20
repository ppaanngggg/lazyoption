package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"lazyoption/internal/marketclock"
)

func TestEventCalendarSyncRoute(t *testing.T) {
	defer marketclock.ClearEventCalendar("FOMC")
	marketclock.ClearEventCalendar("FOMC")

	srv, _ := setupTestServer(t)
	h := srv.Handler()

	mockFed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body>
<div class="panel-heading"><h4><a id="2026">2026 FOMC Meetings</a></h4></div>
<div class="row fomc-meeting">
  <div class="fomc-meeting__month"><strong>December</strong></div>
  <div class="fomc-meeting__date">8-9*</div>
  <div><strong>Statement:</strong></div>
</div>
</body></html>`))
	}))
	defer mockFed.Close()
	srv.SetEventCalendarURL(mockFed.URL)

	rec := doJSON(t, h, http.MethodPost, "/api/settings/events/sync", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/events/sync status=%d body=%s", rec.Code, rec.Body.String())
	}
	var status marketclock.EventCalendarStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("unmarshal event calendar status: %v", err)
	}
	if status.EventCount != 1 || status.CoverageStart != "2026-01-01" || status.CoverageEnd != "2026-12-31" {
		t.Fatalf("unexpected synced status: %+v", status)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings status=%d body=%s", rec.Code, rec.Body.String())
	}
	var settingsResp struct {
		EventCalendar *marketclock.EventCalendarStatus `json:"event_calendar"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settingsResp); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	if settingsResp.EventCalendar == nil || settingsResp.EventCalendar.EventCount != 1 {
		t.Fatalf("expected synced event_calendar in settings, got %+v", settingsResp.EventCalendar)
	}
}
