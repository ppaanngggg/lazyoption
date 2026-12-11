package scheduler

import (
	"log"
	"sync"
	"time"
)

var (
	nyLocOnce sync.Once
	nyLoc     *time.Location
)

// NYLocation returns the America/New_York location (handling US EDT/EST DST automatically).
func NYLocation() *time.Location {
	nyLocOnce.Do(func() {
		loc, err := time.LoadLocation("America/New_York")
		if err != nil {
			log.Printf("warning: failed to load America/New_York timezone (%v); using fixed EST (-05:00)", err)
			loc = time.FixedZone("EST", -5*3600)
		}
		nyLoc = loc
	})
	return nyLoc
}

// EffectiveMarketTime shifts wallNow backwards by quoteDelayMin to align with delayed market data feeds
// (e.g., 15-minute delayed Tradier Sandbox quotes).
func EffectiveMarketTime(wallNow time.Time, quoteDelayMin int) time.Time {
	if quoteDelayMin <= 0 {
		return wallNow
	}
	return wallNow.Add(-time.Duration(quoteDelayMin) * time.Minute)
}

// SessionBounds returns the US equity regular trading session open/close timestamps in America/New_York
// for the date of t, and whether that date is a NYSE trading day.
// Early-close sessions (day after Thanksgiving, Christmas Eve, July 3 when weekday) close at 13:00 ET.
func SessionBounds(t time.Time) (openTime, closeTime time.Time, tradingDay bool) {
	loc := NYLocation()
	et := t.In(loc)
	y, m, d := et.Date()
	wd := et.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return time.Time{}, time.Time{}, false
	}
	if isNYSEHoliday(y, m, d) {
		return time.Time{}, time.Time{}, false
	}

	openTime = time.Date(y, m, d, 9, 30, 0, 0, loc)
	closeHour := 16
	if isNYSEEarlyClose(y, m, d, wd) {
		closeHour = 13
	}
	closeTime = time.Date(y, m, d, closeHour, 0, 0, 0, loc)
	return openTime, closeTime, true
}

// IsEffectiveRegularMarketHours reports whether the effective market time (wallNow - quoteDelayMin)
// falls inside the US regular trading session [open, close).
func IsEffectiveRegularMarketHours(wallNow time.Time, quoteDelayMin int) bool {
	eff := EffectiveMarketTime(wallNow, quoteDelayMin)
	openTime, closeTime, ok := SessionBounds(eff)
	if !ok {
		return false
	}
	return !eff.Before(openTime) && eff.Before(closeTime)
}

// IsWithinStrategyWindow reports whether the effective market time (wallNow - quoteDelayMin)
// is on a US trading day and inside [open + openOffsetMin, close - closeOffsetMin].
func IsWithinStrategyWindow(wallNow time.Time, quoteDelayMin, openOffsetMin, closeOffsetMin int) bool {
	eff := EffectiveMarketTime(wallNow, quoteDelayMin)
	openTime, closeTime, ok := SessionBounds(eff)
	if !ok {
		return false
	}
	if openOffsetMin < 0 {
		openOffsetMin = 0
	}
	if closeOffsetMin < 0 {
		closeOffsetMin = 0
	}
	start := openTime.Add(time.Duration(openOffsetMin) * time.Minute)
	end := closeTime.Add(-time.Duration(closeOffsetMin) * time.Minute)
	if end.Before(start) {
		return false
	}
	return !eff.Before(start) && !eff.After(end)
}

// IsPastMinutesBeforeClose reports whether t (in US Eastern) is on or after
// (sessionClose - minutesBeforeClose) for that trading day.
// Uses NYSE SessionBounds (16:00 ET regular close, 13:00 ET early close).
// On non-trading days (e.g., synthetic tests), falls back to 16:00 ET.
func IsPastMinutesBeforeClose(t time.Time, minutesBeforeClose int) bool {
	if minutesBeforeClose <= 0 {
		return false
	}
	loc := NYLocation()
	et := t.In(loc)
	_, closeT, ok := SessionBounds(et)
	if !ok {
		closeT = time.Date(et.Year(), et.Month(), et.Day(), 16, 0, 0, 0, loc)
	}
	cutoff := closeT.Add(-time.Duration(minutesBeforeClose) * time.Minute)
	return !et.Before(cutoff)
}

func isNYSEHoliday(y int, m time.Month, d int) bool {
	// Fixed-date holidays with NYSE observed rules (Sat -> Fri, Sun -> Mon).
	if isObservedFixedHoliday(y, m, d, time.January, 1) {
		return true // New Year's Day
	}
	// If next year's Jan 1 is Saturday, Dec 31 of this year is observed on Friday.
	if m == time.December && d == 31 && time.Date(y+1, time.January, 1, 0, 0, 0, 0, time.UTC).Weekday() == time.Saturday {
		return true
	}
	if isObservedFixedHoliday(y, m, d, time.June, 19) {
		return true // Juneteenth
	}
	if isObservedFixedHoliday(y, m, d, time.July, 4) {
		return true // Independence Day
	}
	if isObservedFixedHoliday(y, m, d, time.December, 25) {
		return true // Christmas Day
	}

	// Floating weekday holidays.
	if m == time.January && d == nthWeekdayOfMonth(y, time.January, time.Monday, 3) {
		return true // MLK Jr. Day
	}
	if m == time.February && d == nthWeekdayOfMonth(y, time.February, time.Monday, 3) {
		return true // Presidents' Day
	}
	if m == time.May && d == lastWeekdayOfMonth(y, time.May, time.Monday) {
		return true // Memorial Day
	}
	if m == time.September && d == nthWeekdayOfMonth(y, time.September, time.Monday, 1) {
		return true // Labor Day
	}
	if m == time.November && d == nthWeekdayOfMonth(y, time.November, time.Thursday, 4) {
		return true // Thanksgiving Day
	}

	// Good Friday (Easter Sunday - 2 days).
	easter := easterSunday(y)
	goodFriday := easter.AddDate(0, 0, -2)
	if m == goodFriday.Month() && d == goodFriday.Day() {
		return true
	}
	return false
}

func isNYSEEarlyClose(y int, m time.Month, d int, wd time.Weekday) bool {
	// Day after Thanksgiving (Friday).
	if m == time.November && wd == time.Friday && d == nthWeekdayOfMonth(y, time.November, time.Thursday, 4)+1 {
		return true
	}
	// Christmas Eve (Mon-Thu).
	if m == time.December && d == 24 && wd >= time.Monday && wd <= time.Thursday {
		return true
	}
	// July 3 (Mon-Thu).
	if m == time.July && d == 3 && wd >= time.Monday && wd <= time.Thursday {
		return true
	}
	return false
}

func isObservedFixedHoliday(y int, m time.Month, d int, hm time.Month, hd int) bool {
	actual := time.Date(y, hm, hd, 0, 0, 0, 0, time.UTC)
	obs := actual
	switch actual.Weekday() {
	case time.Saturday:
		obs = actual.AddDate(0, 0, -1)
	case time.Sunday:
		obs = actual.AddDate(0, 0, 1)
	}
	return obs.Year() == y && obs.Month() == m && obs.Day() == d
}

func nthWeekdayOfMonth(y int, m time.Month, target time.Weekday, n int) int {
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Weekday()
	offset := (int(target) - int(first) + 7) % 7
	return 1 + offset + (n-1)*7
}

func lastWeekdayOfMonth(y int, m time.Month, target time.Weekday) int {
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(last.Weekday()) - int(target) + 7) % 7
	return last.Day() - offset
}

// easterSunday computes Gregorian Easter Sunday using the Meeus/Jones/Butcher algorithm.
func easterSunday(y int) time.Time {
	a := y % 19
	b := y / 100
	c := y % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}
