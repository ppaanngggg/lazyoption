package scheduler

import (
	"testing"
	"time"
)

func TestEffectiveMarketTime(t *testing.T) {
	loc := NYLocation()
	base := time.Date(2026, 7, 7, 10, 30, 0, 0, loc)

	if got := EffectiveMarketTime(base, 0); !got.Equal(base) {
		t.Fatalf("delay=0: want %v, got %v", base, got)
	}
	if got := EffectiveMarketTime(base, -10); !got.Equal(base) {
		t.Fatalf("delay=-10: want %v, got %v", base, got)
	}
	want := time.Date(2026, 7, 7, 10, 15, 0, 0, loc)
	if got := EffectiveMarketTime(base, 15); !got.Equal(want) {
		t.Fatalf("delay=15: want %v, got %v", want, got)
	}
}

func TestSessionBoundsAndHolidays(t *testing.T) {
	loc := NYLocation()

	// Normal weekday in EDT (summer): 2026-07-07 (Tuesday)
	open, closeT, ok := SessionBounds(time.Date(2026, 7, 7, 12, 0, 0, 0, loc))
	if !ok || open.Hour() != 9 || open.Minute() != 30 || closeT.Hour() != 16 || closeT.Minute() != 0 {
		t.Fatalf("unexpected normal EDT session: ok=%v open=%v close=%v", ok, open, closeT)
	}

	// Normal weekday in EST (winter): 2026-01-06 (Tuesday)
	openEST, closeEST, ok := SessionBounds(time.Date(2026, 1, 6, 12, 0, 0, 0, loc))
	if !ok || openEST.Hour() != 9 || openEST.Minute() != 30 || closeEST.Hour() != 16 || closeEST.Minute() != 0 {
		t.Fatalf("unexpected normal EST session: ok=%v open=%v close=%v", ok, openEST, closeEST)
	}

	// Closed days: weekends + all NYSE holidays (fixed, observed, floating, Good Friday).
	closedDates := []struct {
		name string
		date time.Time
	}{
		{"Saturday", time.Date(2026, 7, 11, 12, 0, 0, 0, loc)},
		{"Sunday", time.Date(2026, 7, 12, 12, 0, 0, 0, loc)},
		{"New Year's Day (Thu)", time.Date(2026, 1, 1, 12, 0, 0, 0, loc)},
		{"New Year's Day observed Mon (2023-01-02)", time.Date(2023, 1, 2, 12, 0, 0, 0, loc)},
		{"New Year's Day observed prior Dec 31 (2021-12-31 for Sat 2022-01-01)", time.Date(2021, 12, 31, 12, 0, 0, 0, loc)},
		{"MLK Jr. Day (2026-01-19)", time.Date(2026, 1, 19, 12, 0, 0, 0, loc)},
		{"Presidents' Day (2026-02-16)", time.Date(2026, 2, 16, 12, 0, 0, 0, loc)},
		{"Good Friday (2026-04-03)", time.Date(2026, 4, 3, 12, 0, 0, 0, loc)},
		{"Good Friday (2025-04-18)", time.Date(2025, 4, 18, 12, 0, 0, 0, loc)},
		{"Memorial Day (2026-05-25)", time.Date(2026, 5, 25, 12, 0, 0, 0, loc)},
		{"Juneteenth (2026-06-19)", time.Date(2026, 6, 19, 12, 0, 0, 0, loc)},
		{"Independence Day observed Fri (2026-07-03)", time.Date(2026, 7, 3, 12, 0, 0, 0, loc)},
		{"Independence Day observed Mon (2021-07-05)", time.Date(2021, 7, 5, 12, 0, 0, 0, loc)},
		{"Labor Day (2026-09-07)", time.Date(2026, 9, 7, 12, 0, 0, 0, loc)},
		{"Thanksgiving (2026-11-26)", time.Date(2026, 11, 26, 12, 0, 0, 0, loc)},
		{"Christmas Day (2026-12-25)", time.Date(2026, 12, 25, 12, 0, 0, 0, loc)},
		{"Christmas observed Fri (2021-12-24)", time.Date(2021, 12, 24, 12, 0, 0, 0, loc)},
	}
	for _, tc := range closedDates {
		t.Run("closed/"+tc.name, func(t *testing.T) {
			if _, _, ok := SessionBounds(tc.date); ok {
				t.Fatalf("expected %s (%s) to be closed", tc.name, tc.date.Format("2006-01-02"))
			}
		})
	}

	// Early-close sessions (13:00 ET).
	earlyCloseDates := []struct {
		name string
		date time.Time
	}{
		{"Day after Thanksgiving (2026-11-27 Fri)", time.Date(2026, 11, 27, 11, 0, 0, 0, loc)},
		{"Christmas Eve Thu (2026-12-24)", time.Date(2026, 12, 24, 11, 0, 0, 0, loc)},
		{"July 3 Thu (2025-07-03)", time.Date(2025, 7, 3, 11, 0, 0, 0, loc)},
	}
	for _, tc := range earlyCloseDates {
		t.Run("early_close/"+tc.name, func(t *testing.T) {
			openT, closeT, ok := SessionBounds(tc.date)
			if !ok || openT.Hour() != 9 || openT.Minute() != 30 || closeT.Hour() != 13 || closeT.Minute() != 0 {
				t.Fatalf("expected %s early close 09:30-13:00 ET, got ok=%v open=%v close=%v", tc.name, ok, openT, closeT)
			}
		})
	}
}

func TestIsEffectiveRegularMarketHours(t *testing.T) {
	loc := NYLocation()

	cases := []struct {
		name  string
		wall  time.Time
		delay int
		want  bool
	}{
		{"before open", time.Date(2026, 7, 7, 9, 29, 59, 0, loc), 0, false},
		{"exact open inclusive", time.Date(2026, 7, 7, 9, 30, 0, 0, loc), 0, true},
		{"just before close", time.Date(2026, 7, 7, 15, 59, 59, 0, loc), 0, true},
		{"exact close exclusive", time.Date(2026, 7, 7, 16, 0, 0, 0, loc), 0, false},
		{"delayed before effective open", time.Date(2026, 7, 7, 9, 44, 59, 0, loc), 15, false},
		{"delayed at effective open", time.Date(2026, 7, 7, 9, 45, 0, 0, loc), 15, true},
		{"delayed before effective close", time.Date(2026, 7, 7, 16, 14, 59, 0, loc), 15, true},
		{"delayed at effective close", time.Date(2026, 7, 7, 16, 15, 0, 0, loc), 15, false},
		{"early close inside", time.Date(2026, 11, 27, 12, 59, 0, 0, loc), 0, true},
		{"early close exact close", time.Date(2026, 11, 27, 13, 0, 0, 0, loc), 0, false},
		{"holiday closed", time.Date(2026, 11, 26, 11, 0, 0, 0, loc), 0, false},
		{"weekend closed", time.Date(2026, 7, 11, 11, 0, 0, 0, loc), 0, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsEffectiveRegularMarketHours(tc.wall, tc.delay); got != tc.want {
				t.Fatalf("IsEffectiveRegularMarketHours(%v, %d) = %v, want %v", tc.wall, tc.delay, got, tc.want)
			}
		})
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

	// Negative offsets are clamped to 0 ([09:30, 16:00]).
	wall0930 := time.Date(2026, 7, 7, 9, 30, 0, 0, loc)
	if !IsWithinStrategyWindow(wall0930, 0, -10, -10) {
		t.Fatalf("expected negative offsets to clamp to 0 and include 09:30 ET")
	}

	// Inverted window (offsets exceed session length on an early-close 210m day) -> false.
	earlyMid := time.Date(2026, 11, 27, 11, 0, 0, 0, loc)
	if IsWithinStrategyWindow(earlyMid, 0, 120, 120) {
		t.Fatalf("expected inverted window (end < start) to return false")
	}

	// Non-trading day -> false.
	holiday := time.Date(2026, 11, 26, 11, 0, 0, 0, loc)
	if IsWithinStrategyWindow(holiday, 0, 0, 0) {
		t.Fatalf("expected holiday to be outside strategy window")
	}
}

func TestIsPastMinutesBeforeClose(t *testing.T) {
	loc := NYLocation()
	cases := []struct {
		name string
		ts   time.Time
		min  int
		want bool
	}{
		{"disabled zero", time.Date(2026, 11, 2, 15, 55, 0, 0, loc), 0, false},
		{"regular before cutoff", time.Date(2026, 11, 2, 15, 44, 59, 0, loc), 15, false},
		{"regular exact cutoff", time.Date(2026, 11, 2, 15, 45, 0, 0, loc), 15, true},
		{"early close before cutoff", time.Date(2026, 11, 27, 12, 44, 59, 0, loc), 15, false},
		{"early close exact cutoff", time.Date(2026, 11, 27, 12, 45, 0, 0, loc), 15, true},
		{"early close after cutoff", time.Date(2026, 11, 27, 12, 50, 0, 0, loc), 15, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPastMinutesBeforeClose(tc.ts, tc.min); got != tc.want {
				t.Fatalf("IsPastMinutesBeforeClose(%v, %d) = %v, want %v", tc.ts, tc.min, got, tc.want)
			}
		})
	}
}
