package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lazyoption/internal/app"
	"lazyoption/internal/marketclock"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

const mockFOMCHTML = `<html><body>
<div class="panel-heading"><h4><a id="2026">2026 FOMC Meetings</a></h4></div>
<div class="row fomc-meeting">
  <div class="fomc-meeting__month"><strong>December</strong></div>
  <div class="fomc-meeting__date">8-9*</div>
  <div><strong>Statement:</strong></div>
</div>
<div class="panel-heading"><h4><a id="2027">2027 FOMC Meetings</a></h4></div>
<div class="row fomc-meeting">
  <div class="fomc-meeting__month"><strong>January</strong></div>
  <div class="fomc-meeting__date">26-27</div>
  <div></div>
</div>
</body></html>`

func TestSyncEventCalendarAndReload(t *testing.T) {
	defer marketclock.ClearEventCalendar("FOMC")
	marketclock.ClearEventCalendar("FOMC")

	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	mockFed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mockFOMCHTML))
	}))
	defer mockFed.Close()

	svc := app.New(st, cfgMgr, app.Options{DataDir: dataDir, EventCalendarURL: mockFed.URL, EventCalendarHTTPClient: mockFed.Client()})
	status, err := svc.SyncEventCalendar(context.Background())
	if err != nil {
		t.Fatalf("SyncEventCalendar: %v", err)
	}
	if status.EventCount != 2 || status.CoverageStart != "2026-01-01" || status.CoverageEnd != "2027-12-31" {
		t.Fatalf("unexpected synced status: %+v", status)
	}
	got := svc.GetSettings()
	if got.EventCalendar == nil || got.EventCalendar.EventCount != 2 {
		t.Fatalf("expected synced event_calendar in settings, got %+v", got.EventCalendar)
	}

	path := filepath.Join(dataDir, "market", "calendar", "fomc.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected persisted calendar at %s: %v", path, err)
	}

	// A fresh service loads the persisted synced calendar from dataDir.
	marketclock.ClearEventCalendar("FOMC")
	svc2 := app.New(st, cfgMgr, app.Options{DataDir: dataDir})
	reloaded := svc2.GetSettings()
	if reloaded.EventCalendar == nil || reloaded.EventCalendar.EventCount != 2 {
		t.Fatalf("expected reloaded synced calendar, got %+v", reloaded.EventCalendar)
	}

	// Upstream failure maps to ErrUpstream.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer broken.Close()
	svc.SetEventCalendarURL(broken.URL)
	if _, err := svc.SyncEventCalendar(context.Background()); !errors.Is(err, app.ErrUpstream) {
		t.Fatalf("SyncEventCalendar(broken) err=%v, want ErrUpstream", err)
	}
	if !strings.Contains(path, "calendar") {
		t.Fatal("unreachable")
	}
}
