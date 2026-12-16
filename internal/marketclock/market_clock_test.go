package marketclock

import (
	"testing"
	"time"
)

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

func TestIsRegularMarketHours(t *testing.T) {
	loc := NYLocation()

	cases := []struct {
		name string
		wall time.Time
		want bool
	}{
		{"before open", time.Date(2026, 7, 7, 9, 29, 59, 0, loc), false},
		{"exact open inclusive", time.Date(2026, 7, 7, 9, 30, 0, 0, loc), true},
		{"just before close", time.Date(2026, 7, 7, 15, 59, 59, 0, loc), true},
		{"exact close exclusive", time.Date(2026, 7, 7, 16, 0, 0, 0, loc), false},
		{"early close inside", time.Date(2026, 11, 27, 12, 59, 0, 0, loc), true},
		{"early close exact close", time.Date(2026, 11, 27, 13, 0, 0, 0, loc), false},
		{"holiday closed", time.Date(2026, 11, 26, 11, 0, 0, 0, loc), false},
		{"weekend closed", time.Date(2026, 7, 11, 11, 0, 0, 0, loc), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsRegularMarketHours(tc.wall); got != tc.want {
				t.Fatalf("IsRegularMarketHours(%v) = %v, want %v", tc.wall, got, tc.want)
			}
		})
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
