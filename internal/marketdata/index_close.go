package marketdata

import (
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/marketclock"
)

// IndexCloseSeriesLabel returns a human-readable label for a canonical official index daily close series.
func IndexCloseSeriesLabel(series string) string {
	switch NormalizeSymbol(series) {
	case "SP500":
		return "S&P 500 Official Close"
	default:
		return NormalizeSymbol(series)
	}
}

// ScaleIndexClose scales an official index close by a symbol multiplier (e.g. 0.1 for XSP, 1.0 for SPXW)
// and rounds to 4 decimal places to strip IEEE-754 floating-point noise while preserving 3dp XSP / 2dp SPXW precision.
func ScaleIndexClose(rawClose, scale float64) float64 {
	if rawClose <= 0 || scale <= 0 {
		return 0
	}
	return math.Round(rawClose*scale*10000.0) / 10000.0
}

// CalibrateIndexClosingBar updates the final regular-session minute bar (closeT - 1m, i.e. 15:59 ET on regular days
// or 12:59 ET on half-days) so its Close reflects the official PM settlement price while keeping Open untouched
// (preserving strict zero-lookahead causality at 15:59 ET). If the final minute bar is missing but earlier
// regular-session bars exist, a closing minute bar is appended with Open equal to the prior bar's Close.
func CalibrateIndexClosingBar(dateStr string, bars []UnderlyingBar, officialClose float64) []UnderlyingBar {
	if len(bars) == 0 || officialClose <= 0 {
		return bars
	}
	loc := NYLocation()
	day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(dateStr), loc)
	if err != nil {
		return bars
	}
	openT, closeT, isTrading := marketclock.SessionBounds(day.Add(12 * time.Hour))
	if !isTrading {
		return bars
	}

	openNs := openT.UnixNano()
	lastBarTs := closeT.Add(-time.Minute).UnixNano()

	out := make([]UnderlyingBar, len(bars))
	copy(out, bars)

	foundIdx := -1
	lastPriorIdx := -1
	for i := range out {
		ts := out[i].TsNs
		if ts == lastBarTs {
			foundIdx = i
			break
		}
		if ts >= openNs && ts < lastBarTs {
			if lastPriorIdx < 0 || ts > out[lastPriorIdx].TsNs {
				lastPriorIdx = i
			}
		}
	}

	if foundIdx >= 0 {
		b := out[foundIdx]
		b.Close = officialClose
		if b.High < officialClose {
			b.High = officialClose
		}
		if b.Open > 0 && b.High < b.Open {
			b.High = b.Open
		}
		if b.Low == 0 || b.Low > officialClose {
			b.Low = officialClose
		}
		if b.Open > 0 && b.Low > b.Open {
			b.Low = b.Open
		}
		out[foundIdx] = b
		return out
	}

	if lastPriorIdx < 0 {
		return out
	}

	openPx := out[lastPriorIdx].Close
	if openPx <= 0 {
		openPx = out[lastPriorIdx].Open
	}
	if openPx <= 0 {
		openPx = officialClose
	}
	out = append(out, UnderlyingBar{
		TsNs:   lastBarTs,
		Open:   openPx,
		High:   math.Max(openPx, officialClose),
		Low:    math.Min(openPx, officialClose),
		Close:  officialClose,
		Volume: 0,
	})
	sort.Slice(out, func(i, j int) bool { return out[i].TsNs < out[j].TsNs })
	return out
}

// MergeIndexDailyCloses merges incoming official daily closes into existing cached rows.
// Authoritative "fred" rows always win over non-"fred" sources (e.g. "yahoo") on overlapping dates,
// and previously cached "fred" rows are never downgraded to "yahoo".
func MergeIndexDailyCloses(existing, incoming []IndexDailyClose) []IndexDailyClose {
	byDate := make(map[string]IndexDailyClose, len(existing)+len(incoming))
	for _, r := range existing {
		date := strings.TrimSpace(r.Date)
		if date == "" || r.Close <= 0 {
			continue
		}
		byDate[date] = IndexDailyClose{
			Date:   date,
			Close:  r.Close,
			Source: strings.ToLower(strings.TrimSpace(r.Source)),
		}
	}
	// Apply non-FRED incoming rows first (only when date is missing or existing is non-FRED).
	for _, r := range incoming {
		date := strings.TrimSpace(r.Date)
		src := strings.ToLower(strings.TrimSpace(r.Source))
		if date == "" || r.Close <= 0 || src == "fred" {
			continue
		}
		if prev, exists := byDate[date]; exists && prev.Source == "fred" {
			continue
		}
		byDate[date] = IndexDailyClose{
			Date:   date,
			Close:  r.Close,
			Source: src,
		}
	}
	// Apply authoritative FRED incoming rows unconditionally.
	for _, r := range incoming {
		date := strings.TrimSpace(r.Date)
		src := strings.ToLower(strings.TrimSpace(r.Source))
		if date == "" || r.Close <= 0 || src != "fred" {
			continue
		}
		byDate[date] = IndexDailyClose{
			Date:   date,
			Close:  r.Close,
			Source: src,
		}
	}

	out := make([]IndexDailyClose, 0, len(byDate))
	for _, r := range byDate {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}
