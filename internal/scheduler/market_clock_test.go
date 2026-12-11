package scheduler

import (
	"testing"
	"time"
)

func TestSessionBoundsAndHolidays(t *testing.T) {
	loc := NYLocation()

	// Normal weekday: 2026-07-07 (Tuesday)
	open, closeT, ok := SessionBounds(time.Date(2026, 7, 7, 12, 0, 0, 0, loc))
	if !ok || open.Hour() != 9 || open.Minute() != 30 || closeT.Hour() != 16 || closeT.Minute() != 0 {
		t.Fatalf("unexpected normal session: ok=%v open=%v close=%v", ok, open, closeT)
	}

	// Independence Day 2026 is Saturday Jul 4 -> observed Friday Jul 3 is closed.
	if _, _, ok := SessionBounds(time.Date(2026, 7, 3, 12, 0, 0, 0, loc)); ok {
		t.Fatalf("expected 2026-07-03 (observed July 4) to be closed")
	}

	// Thanksgiving 2026 is Thursday Nov 26 (closed), Friday Nov 27 is early close 13:00 ET.
	if _, _, ok := SessionBounds(time.Date(2026, 11, 26, 12, 0, 0, 0, loc)); ok {
		t.Fatalf("expected Thanksgiving 2026-11-26 to be closed")
	}
	_, earlyClose, ok := SessionBounds(time.Date(2026, 11, 27, 11, 0, 0, 0, loc))
	if !ok || earlyClose.Hour() != 13 || earlyClose.Minute() != 0 {
		t.Fatalf("expected day after Thanksgiving early close 13:00 ET, got ok=%v close=%v", ok, earlyClose)
	}

	// Good Friday 2026 is April 3 (Easter is April 5).
	if _, _, ok := SessionBounds(time.Date(2026, 4, 3, 12, 0, 0, 0, loc)); ok {
		t.Fatalf("expected Good Friday 2026-04-03 to be closed")
	}
}

func TestStrategyWindowWithSandboxDelay(t *testing.T) {
	loc := NYLocation()

	// 09:50 ET wall time, open+15m / close-15m:
	// - Realtime (delay=0): effective 09:50 -> inside [09:45, 15:45]
	// - 15m delayed Sandbox (delay=15): effective 09:35 -> outside [09:45, 15:45]
	wall0950 := time.Date(2026, 7, 7, 9, 50, 0, 0, loc)
	if !IsWithinStrategyWindow(wall0950, 0, 15, 15) {
		t.Fatalf("expected 09:50 ET realtime to be inside window")
	}
	if IsWithinStrategyWindow(wall0950, 15, 15, 15) {
		t.Fatalf("expected 09:50 ET with 15m delay (effective 09:35) to be outside [09:45, 15:45]")
	}

	// 10:00 ET wall time with 15m delay -> effective 09:45 -> inside!
	wall1000 := time.Date(2026, 7, 7, 10, 0, 0, 0, loc)
	if !IsWithinStrategyWindow(wall1000, 15, 15, 15) {
		t.Fatalf("expected 10:00 ET with 15m delay (effective 09:45) to be inside window")
	}

	// 16:00 ET wall time with 15m delay -> effective 15:45 -> still inside [09:45, 15:45]
	wall1600 := time.Date(2026, 7, 7, 16, 0, 0, 0, loc)
	if !IsWithinStrategyWindow(wall1600, 15, 15, 15) {
		t.Fatalf("expected 16:00 ET with 15m delay (effective 15:45) to be inside window")
	}
	// 16:01 ET wall time with 15m delay -> effective 15:46 -> outside
	wall1601 := time.Date(2026, 7, 7, 16, 1, 0, 0, loc)
	if IsWithinStrategyWindow(wall1601, 15, 15, 15) {
		t.Fatalf("expected 16:01 ET with 15m delay (effective 15:46) to be outside window")
	}
}
