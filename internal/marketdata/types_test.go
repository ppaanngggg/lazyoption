package marketdata

import (
	"reflect"
	"testing"
	"time"
)

func TestFilterExpirationsByDTE(t *testing.T) {
	exps := []string{"2026-10-30", "2026-11-02", "2026-11-03", "2026-11-09", "2026-12-18", "bad-date"}

	t.Run("0DTE only", func(t *testing.T) {
		got := FilterExpirationsByDTE("2026-11-02", exps, 0, 0)
		want := []string{"2026-11-02"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("0DTE got %v, want %v", got, want)
		}
	})

	t.Run("weekly 0..7 DTE", func(t *testing.T) {
		got := FilterExpirationsByDTE("2026-11-02", exps, 0, 7)
		want := []string{"2026-11-02", "2026-11-03", "2026-11-09"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("weekly got %v, want %v", got, want)
		}
	})

	t.Run("full chain maxDTE=-1 ignores expired", func(t *testing.T) {
		got := FilterExpirationsByDTE("2026-11-02", exps, 0, -1)
		want := []string{"2026-11-02", "2026-11-03", "2026-11-09", "2026-12-18"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("full chain got %v, want %v", got, want)
		}
	})
}

func TestWeekdaysInRange(t *testing.T) {
	loc := NYLocation()
	// Fri 2026-11-06 through Mon 2026-11-09 -> skips Sat 07 & Sun 08.
	from := time.Date(2026, 11, 6, 0, 0, 0, 0, loc)
	to := time.Date(2026, 11, 9, 23, 59, 0, 0, loc)
	got := WeekdaysInRange(from, to)
	want := []string{"2026-11-06", "2026-11-09"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("WeekdaysInRange = %v, want %v", got, want)
	}
}

func TestBuildContiguousWeekdayRanges(t *testing.T) {
	// Fri 11-06 -> Mon 11-09 is contiguous; Tue 11-10 missing -> Wed 11-11 starts a new range.
	dates := []string{"2026-11-05", "2026-11-06", "2026-11-09", "2026-11-11", "2026-11-12"}
	got := BuildContiguousWeekdayRanges(dates)
	want := []DateRange{
		{FromDate: "2026-11-05", ToDate: "2026-11-09", Days: 3},
		{FromDate: "2026-11-11", ToDate: "2026-11-12", Days: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildContiguousWeekdayRanges = %+v, want %+v", got, want)
	}
}
