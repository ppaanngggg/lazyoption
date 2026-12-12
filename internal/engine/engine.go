package engine

import (
	"fmt"
	"math"
	"time"
)

// AnnualizedReturn calculates simple annualized yield for a cash-secured or covered option.
// collateral is the capital at risk (e.g. strike * 100 for CSP, or costBasis * 100 for CC).
func AnnualizedReturn(premiumPerShare, collateralPerShare float64, dte int) float64 {
	if collateralPerShare <= 0 || dte <= 0 || premiumPerShare < 0 {
		return 0
	}
	return (premiumPerShare / collateralPerShare) * (365.0 / float64(dte))
}

// BreakevenCSP returns the expiration breakeven price for a Cash-Secured Put.
func BreakevenCSP(strike, premiumPerShare float64) float64 {
	return math.Max(0, strike-premiumPerShare)
}

// BreakevenCC returns the expiration breakeven price for a Covered Call given stock cost basis.
func BreakevenCC(costBasis, premiumPerShare float64) float64 {
	return math.Max(0, costBasis-premiumPerShare)
}

// DaysToExpiration computes whole calendar days from now (in NY time) to YYYY-MM-DD expiration.
func DaysToExpiration(expiration string, now time.Time) (int, error) {
	exp, err := time.Parse("2006-01-02", expiration)
	if err != nil {
		return 0, fmt.Errorf("parse expiration %q: %w", expiration, err)
	}
	nowNY := now.In(nyLocation())
	nowDate := time.Date(nowNY.Year(), nowNY.Month(), nowNY.Day(), 0, 0, 0, 0, time.UTC)
	expDate := time.Date(exp.Year(), exp.Month(), exp.Day(), 0, 0, 0, 0, time.UTC)
	days := int(expDate.Sub(nowDate).Hours() / 24)
	if days < 0 {
		return 0, nil
	}
	return days, nil
}

// TimeToExpirationYears returns the remaining time until NYSE market close
// (16:00 ET regular, 13:00 ET on early-close days) on expiration in years.
// Returns 0 if now is at or past market close on the expiration date.
func TimeToExpirationYears(expiration string, now time.Time) (float64, error) {
	exp, err := time.Parse("2006-01-02", expiration)
	if err != nil {
		return 0, fmt.Errorf("parse expiration %q: %w", expiration, err)
	}
	loc := nyLocation()
	closeHour := 16
	if isNYSEEarlyClose(exp.Year(), exp.Month(), exp.Day(), exp.Weekday()) {
		closeHour = 13
	}
	expiryTime := time.Date(exp.Year(), exp.Month(), exp.Day(), closeHour, 0, 0, 0, loc)
	rem := expiryTime.Sub(now.In(loc))
	if rem <= 0 {
		return 0, nil
	}
	return rem.Seconds() / (365.0 * 86400.0), nil
}

// isNYSEEarlyClose matches scheduler.SessionBounds early-close rules without introducing an engine->scheduler->store->engine import cycle.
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

func nthWeekdayOfMonth(y int, m time.Month, target time.Weekday, n int) int {
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Weekday()
	offset := (int(target) - int(first) + 7) % 7
	return 1 + offset + (n-1)*7
}

// EffectiveAnnualizedDTE returns 1 for 0DTE contracts so single-day trades annualize cleanly without dividing by zero.
func EffectiveAnnualizedDTE(dte int) int {
	if dte <= 0 {
		return 1
	}
	return dte
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
