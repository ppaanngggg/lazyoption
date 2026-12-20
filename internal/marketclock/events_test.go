package marketclock

import (
	"strings"
	"testing"
	"time"
)

const testFOMCCalendarJSON = `{
  "event_type": "FOMC",
  "name": "FOMC Rate Decision",
  "coverage_start": "2025-01-01",
  "coverage_end": "2026-12-31",
  "source": "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm",
  "fetched_at": "2026-12-20T00:00:00Z",
  "events": [
    {"date": "2025-01-29", "time_et": "14:00", "status": "confirmed"},
    {"date": "2026-07-29", "time_et": "14:00", "status": "confirmed"},
    {"date": "2026-12-09", "time_et": "14:00", "status": "confirmed"}
  ]
}`

func TestSupportedEventTypes(t *testing.T) {
	ClearEventCalendar("FOMC")
	if !IsSupportedEventType("fomc") {
		t.Fatal("expected FOMC to be a supported event type even before sync")
	}
	if !IsSupportedEventType(" FOMC ") {
		t.Fatal("expected trimmed FOMC to be supported")
	}
	if IsSupportedEventType("CPI") {
		t.Fatal("CPI should not be supported")
	}
	types := SupportedEventTypes()
	if len(types) != 1 || types[0] != "FOMC" {
		t.Fatalf("unexpected SupportedEventTypes: %v", types)
	}
}

func TestEventConflictsWithHolding_UnsyncedFailsClosed(t *testing.T) {
	ClearEventCalendar("FOMC")
	loc := NYLocation()
	entry := time.Date(2026, 12, 9, 10, 30, 0, 0, loc)
	exit := time.Date(2026, 12, 9, 16, 0, 0, 0, loc)
	if blocked, reason := EventConflictsWithHolding("FOMC", entry, exit); !blocked || !strings.Contains(reason, "not synced") {
		t.Fatalf("expected fail-closed unsynced reason, got blocked=%v reason=%q", blocked, reason)
	}
	if got := EventCalendarSummary("FOMC"); got != nil {
		t.Fatalf("expected nil summary when unsynced, got %+v", got)
	}
}

func TestEventConflictsWithHolding(t *testing.T) {
	defer ClearEventCalendar("FOMC")
	if _, err := SetEventCalendar([]byte(testFOMCCalendarJSON)); err != nil {
		t.Fatalf("SetEventCalendar: %v", err)
	}

	loc := NYLocation()
	cases := []struct {
		name    string
		entry   time.Time
		exit    time.Time
		blocked bool
	}{
		{"event inside multi-day hold", time.Date(2026, 12, 7, 10, 30, 0, 0, loc), time.Date(2026, 12, 10, 16, 0, 0, 0, loc), true},
		{"same-day 0DTE on FOMC morning", time.Date(2026, 12, 9, 10, 30, 0, 0, loc), time.Date(2026, 12, 9, 16, 0, 0, 0, loc), true},
		{"same-day 0DTE after 14:00 still blocked full day", time.Date(2026, 12, 9, 15, 0, 0, 0, loc), time.Date(2026, 12, 9, 16, 0, 0, 0, loc), true},
		{"expiration on FOMC day", time.Date(2026, 12, 7, 10, 30, 0, 0, loc), time.Date(2026, 12, 9, 16, 0, 0, 0, loc), true},
		{"expiration day before FOMC", time.Date(2026, 12, 7, 10, 30, 0, 0, loc), time.Date(2026, 12, 8, 16, 0, 0, 0, loc), false},
		{"hold day after FOMC", time.Date(2026, 12, 10, 10, 30, 0, 0, loc), time.Date(2026, 12, 10, 16, 0, 0, 0, loc), false},
		{"invalid reversed holding range", time.Date(2026, 12, 10, 10, 30, 0, 0, loc), time.Date(2026, 12, 9, 16, 0, 0, 0, loc), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blocked, reason := EventConflictsWithHolding("FOMC", tc.entry, tc.exit)
			if blocked != tc.blocked {
				t.Fatalf("blocked=%v reason=%q, want blocked=%v", blocked, reason, tc.blocked)
			}
		})
	}

	// UTC timestamp converts to ET calendar date (2026-12-10 01:00 UTC == 2026-12-09 20:00 EST).
	if blocked, _ := EventConflictsWithHolding("FOMC", time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC), time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)); !blocked {
		t.Fatal("expected UTC timestamp on 2026-12-09 EST to be blocked")
	}
	// Dates outside synced coverage fail closed.
	farFutureEntry := time.Date(2030, 1, 15, 10, 30, 0, 0, loc)
	if blocked, reason := EventConflictsWithHolding("FOMC", farFutureEntry, farFutureEntry.Add(6*time.Hour)); !blocked || !strings.Contains(reason, "coverage") {
		t.Fatalf("expected fail-closed coverage reason, got blocked=%v reason=%q", blocked, reason)
	}
	if blocked, reason := EventConflictsWithHolding("CPI", time.Date(2026, 12, 9, 10, 0, 0, 0, loc), time.Date(2026, 12, 9, 16, 0, 0, 0, loc)); !blocked || !strings.Contains(reason, "unsupported") {
		t.Fatalf("expected unsupported event to fail closed, got blocked=%v reason=%q", blocked, reason)
	}
}
