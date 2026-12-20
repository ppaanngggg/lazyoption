package marketclock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sampleFOMCHTML = `<html><body>
<div class="panel">
  <div class="panel-heading"><h4><a id="2024">2024 FOMC Meetings</a></h4></div>
  <div class="row fomc-meeting">
    <div class="fomc-meeting__month"><strong>January</strong></div>
    <div class="fomc-meeting__date">30-31</div>
    <div><strong>Statement:</strong> <a href="/newsevents/pressreleases/monetary20240131a.htm">HTML</a></div>
  </div>
  <div class="row fomc-meeting">
    <div class="fomc-meeting__month"><strong>Apr/May</strong></div>
    <div class="fomc-meeting__date">30-1</div>
    <div><strong>Statement:</strong> <a href="/newsevents/pressreleases/monetary20240501a.htm">HTML</a></div>
  </div>
</div>
<div class="panel">
  <div class="panel-heading"><h4><a id="2027">2027 FOMC Meetings</a></h4></div>
  <div class="row fomc-meeting">
    <div class="fomc-meeting__month"><strong>January</strong></div>
    <div class="fomc-meeting__date">26-27</div>
    <div></div>
  </div>
  <div class="row fomc-meeting">
    <div class="fomc-meeting__month"><strong>October</strong></div>
    <div class="fomc-meeting__date">26-27</div>
    <div class="fomc-meeting__minutes"><p>Monetary Policy Strategy Meeting</p></div>
  </div>
  <div class="row fomc-meeting">
    <div class="fomc-meeting__month"><strong>November</strong></div>
    <div class="fomc-meeting__date">16-17*</div>
    <div></div>
  </div>
</div>
<p>Note: A two-day meeting is scheduled for January 25-26, 2028.</p>
</body></html>`

func TestParseFOMCCalendarHTML(t *testing.T) {
	now := time.Date(2024, 12, 1, 12, 0, 0, 0, time.UTC)
	raw, err := FetchFOMCCalendarJSON(context.Background(), &http.Client{}, mustTestServer(t, sampleFOMCHTML), now)
	if err != nil {
		t.Fatalf("FetchFOMCCalendarJSON: %v", err)
	}
	cal, err := parseEventCalendarJSON(raw)
	if err != nil {
		t.Fatalf("parseEventCalendarJSON: %v", err)
	}
	if cal.EventType != "FOMC" || cal.CoverageStart != "2024-01-01" || cal.CoverageEnd != "2028-01-31" {
		t.Fatalf("unexpected calendar metadata: %+v", cal)
	}
	want := []MarketEvent{
		{Date: "2024-01-31", TimeET: "14:00", Status: "confirmed"},
		{Date: "2024-05-01", TimeET: "14:00", Status: "confirmed"},
		{Date: "2027-01-27", TimeET: "14:00", Status: "tentative"},
		{Date: "2027-11-17", TimeET: "14:00", Status: "tentative"},
		{Date: "2028-01-26", TimeET: "14:00", Status: "tentative"},
	}
	if len(cal.Events) != len(want) {
		t.Fatalf("events len=%d want %d: %+v", len(cal.Events), len(want), cal.Events)
	}
	for i := range want {
		if cal.Events[i] != want[i] {
			t.Errorf("event[%d] = %+v, want %+v", i, cal.Events[i], want[i])
		}
	}
	if len(cal.Events) != 5 {
		t.Fatal("unreachable")
	}
}

func mustTestServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchFOMCCalendar_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	if _, err := FetchFOMCCalendarJSON(context.Background(), srv.Client(), srv.URL, time.Now()); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
}

func TestSetEventCalendarAndSummary(t *testing.T) {
	defer ClearEventCalendar("FOMC")
	ClearEventCalendar("FOMC")
	if before := EventCalendarSummary("FOMC"); before != nil {
		t.Fatalf("expected nil summary before sync, got %+v", before)
	}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	raw, err := FetchFOMCCalendarJSON(context.Background(), &http.Client{}, mustTestServer(t, sampleFOMCHTML), now)
	if err != nil {
		t.Fatalf("FetchFOMCCalendarJSON: %v", err)
	}
	status, err := SetEventCalendar(raw)
	if err != nil {
		t.Fatalf("SetEventCalendar: %v", err)
	}
	if status.EventCount != 5 || status.CoverageEnd != "2028-01-31" {
		t.Fatalf("unexpected synced status: %+v", status)
	}
	after := EventCalendarSummary("FOMC")
	if after == nil || after.EventCount != 5 || after.CoverageEnd != "2028-01-31" {
		t.Fatalf("expected synced summary, got %+v", after)
	}

	loc := NYLocation()
	if blocked, _ := EventConflictsWithHolding("FOMC", time.Date(2024, 4, 30, 10, 30, 0, 0, loc), time.Date(2024, 5, 1, 16, 0, 0, 0, loc)); !blocked {
		t.Fatal("expected synced 2024-05-01 event to block holding window")
	}
	// Note-only year 2028 is covered only through January; February must fail closed.
	if blocked, reason := EventConflictsWithHolding("FOMC", time.Date(2028, 2, 1, 10, 30, 0, 0, loc), time.Date(2028, 2, 1, 16, 0, 0, 0, loc)); !blocked || !strings.Contains(reason, "coverage") {
		t.Fatalf("expected Feb 2028 to fail closed outside note-only coverage, got blocked=%v reason=%q", blocked, reason)
	}

	ClearEventCalendar("FOMC")
	if cleared := EventCalendarSummary("FOMC"); cleared != nil {
		t.Fatalf("expected nil summary after clear, got %+v", cleared)
	}
}
