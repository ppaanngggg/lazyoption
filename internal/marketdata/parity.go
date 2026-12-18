package marketdata

import (
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/marketclock"
)

// SynthesizeIndexBarsFromOptionQuotes causally synthesizes 1-minute underlying index bars
// for dateStr from a single expiration's OPRA option quotes (cbbo-1m) using Put-Call Parity
// on the 2 closest ATM Call/Put pairs (4 contracts) at each minute bucket.
// Returns nil on market holidays or when no valid two-sided Call/Put pairs exist.
func SynthesizeIndexBarsFromOptionQuotes(dateStr, expStr string, quotes []OptionQuote, riskFreeRate float64) []UnderlyingBar {
	if len(quotes) == 0 {
		return nil
	}
	loc := NYLocation()
	dayMid, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(dateStr), loc)
	if err != nil {
		return nil
	}
	dayMid = dayMid.Add(12 * time.Hour)
	openT, closeT, isTrading := marketclock.SessionBounds(dayMid)
	if !isTrading {
		return nil
	}

	expCloseT := closeT
	if expTrim := strings.TrimSpace(expStr); expTrim != "" && expTrim != strings.TrimSpace(dateStr) {
		if expDay, pErr := time.ParseInLocation("2006-01-02", expTrim, loc); pErr == nil {
			if _, expClose, ok := marketclock.SessionBounds(expDay.Add(12 * time.Hour)); ok {
				expCloseT = expClose
			} else {
				expCloseT = time.Date(expDay.Year(), expDay.Month(), expDay.Day(), 16, 0, 0, 0, loc)
			}
		}
	}

	sorted := make([]OptionQuote, len(quotes))
	copy(sorted, quotes)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].TsRecvNs < sorted[j].TsRecvNs })

	latest := make(map[string]OptionQuote)
	parityBuf := make([]engine.ParityQuote, 0, 128)
	cursor := 0
	var bars []UnderlyingBar

	for ts := openT; ts.Before(closeT); ts = ts.Add(time.Minute) {
		bucketEnd := ts.Add(time.Minute)
		bucketEndNs := bucketEnd.UnixNano()
		for cursor < len(sorted) && sorted[cursor].TsRecvNs < bucketEndNs {
			q := sorted[cursor]
			cursor++
			if q.Bid > 0 && q.Ask > 0 && q.Ask >= q.Bid && q.Strike > 0 {
				latest[q.RawSymbol] = q
			}
		}
		if len(latest) < 2 {
			continue
		}

		parityBuf = parityBuf[:0]
		for _, q := range latest {
			parityBuf = append(parityBuf, engine.ParityQuote{
				OptionType: q.OptionType,
				Strike:     q.Strike,
				Bid:        q.Bid,
				Ask:        q.Ask,
			})
		}

		tYears := expCloseT.Sub(bucketEnd).Seconds() / (365.0 * 86400.0)
		if tYears < 0 {
			tYears = 0
		}

		spot, ok := engine.EstimateParitySpot(parityBuf, tYears, riskFreeRate, 2)
		if !ok {
			continue
		}
		spot = math.Round(spot*10000.0) / 10000.0
		if spot <= 0 {
			continue
		}
		bars = append(bars, UnderlyingBar{
			TsNs:   ts.UnixNano(),
			Open:   spot,
			High:   spot,
			Low:    spot,
			Close:  spot,
			Volume: 0,
		})
	}
	return bars
}
