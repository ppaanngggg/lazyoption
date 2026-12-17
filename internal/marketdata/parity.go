package marketdata

import (
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/marketclock"
)

const defaultParityRiskFreeRate = 0.045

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

	r := riskFreeRate
	if r <= 0 {
		r = defaultParityRiskFreeRate
	}

	sorted := make([]OptionQuote, len(quotes))
	copy(sorted, quotes)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].TsRecvNs < sorted[j].TsRecvNs })

	latest := make(map[string]OptionQuote)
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

		type strikePair struct {
			strike float64
			cMid   float64
			pMid   float64
			hasC   bool
			hasP   bool
		}
		byStrike := make(map[float64]*strikePair)
		for _, q := range latest {
			sp := byStrike[q.Strike]
			if sp == nil {
				sp = &strikePair{strike: q.Strike}
				byStrike[q.Strike] = sp
			}
			mid := (q.Bid + q.Ask) / 2.0
			switch strings.ToLower(strings.TrimSpace(q.OptionType)) {
			case "call":
				sp.cMid = mid
				sp.hasC = true
			case "put":
				sp.pMid = mid
				sp.hasP = true
			}
		}

		pairs := make([]strikePair, 0, len(byStrike))
		for _, sp := range byStrike {
			if sp.hasC && sp.hasP {
				pairs = append(pairs, *sp)
			}
		}
		if len(pairs) == 0 {
			continue
		}
		sort.Slice(pairs, func(i, j int) bool {
			di := math.Abs(pairs[i].cMid - pairs[i].pMid)
			dj := math.Abs(pairs[j].cMid - pairs[j].pMid)
			if math.Abs(di-dj) > 1e-9 {
				return di < dj
			}
			return pairs[i].strike < pairs[j].strike
		})
		if len(pairs) > 2 {
			pairs = pairs[:2]
		}

		tYears := expCloseT.Sub(bucketEnd).Seconds() / (365.25 * 86400.0)
		if tYears < 0 {
			tYears = 0
		}
		expRT := math.Exp(r * tYears)

		var sumSpot float64
		for _, p := range pairs {
			sumSpot += p.strike + expRT*(p.cMid-p.pMid)
		}
		spot := math.Round((sumSpot/float64(len(pairs)))*10000.0) / 10000.0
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
