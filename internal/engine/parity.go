package engine

import (
	"math"
	"sort"
	"strings"
)

// ParityQuote is the minimal two-sided option quote input required for
// Put-Call Parity spot estimation.
type ParityQuote struct {
	OptionType string // "call" or "put" (case-insensitive)
	Strike     float64
	Bid        float64
	Ask        float64
}

// EstimateParitySpot estimates the underlying spot price via Put-Call Parity:
//
//	S = K + exp(r * T) * (C_mid - P_mid)
//
// It pairs valid two-sided Call/Put quotes (Strike > 0, Bid > 0, Ask > 0, Ask >= Bid)
// by strike (millidollars key to avoid float precision drift), ranks pairs by
// ascending |C_mid - P_mid| (closest ATM first, tie-broken by ascending strike),
// averages up to maxPairs (if maxPairs > 0; averages all valid pairs when <= 0),
// and returns (spot, true) when at least one finite positive estimate is produced.
//
// If tYears < 0 it is clamped to 0. If riskFreeRate <= 0 it falls back to DefaultRiskFreeRate.
func EstimateParitySpot(quotes []ParityQuote, tYears, riskFreeRate float64, maxPairs int) (float64, bool) {
	if len(quotes) == 0 {
		return 0, false
	}
	if tYears < 0 {
		tYears = 0
	}
	r := riskFreeRate
	if r <= 0 {
		r = DefaultRiskFreeRate
	}

	type strikeQuotes struct {
		strike  float64
		callMid float64
		hasCall bool
		putMid  float64
		hasPut  bool
	}

	byStrike := make(map[int64]*strikeQuotes)
	for _, q := range quotes {
		if q.Strike <= 0 || q.Bid <= 0 || q.Ask <= 0 || q.Ask < q.Bid {
			continue
		}
		mid := (q.Bid + q.Ask) / 2.0
		key := int64(math.Round(q.Strike * 1000.0))
		sq, exists := byStrike[key]
		if !exists {
			sq = &strikeQuotes{strike: q.Strike}
			byStrike[key] = sq
		}
		switch strings.ToLower(strings.TrimSpace(q.OptionType)) {
		case "call":
			sq.callMid = mid
			sq.hasCall = true
		case "put":
			sq.putMid = mid
			sq.hasPut = true
		}
	}

	type strikePair struct {
		strike  float64
		callMid float64
		putMid  float64
		diff    float64
	}
	pairs := make([]strikePair, 0, len(byStrike))
	for _, sq := range byStrike {
		if sq.hasCall && sq.hasPut {
			pairs = append(pairs, strikePair{
				strike:  sq.strike,
				callMid: sq.callMid,
				putMid:  sq.putMid,
				diff:    math.Abs(sq.callMid - sq.putMid),
			})
		}
	}
	if len(pairs) == 0 {
		return 0, false
	}

	sort.Slice(pairs, func(i, j int) bool {
		if math.Abs(pairs[i].diff-pairs[j].diff) > 1e-9 {
			return pairs[i].diff < pairs[j].diff
		}
		return pairs[i].strike < pairs[j].strike
	})
	if maxPairs > 0 && len(pairs) > maxPairs {
		pairs = pairs[:maxPairs]
	}

	expRT := math.Exp(r * tYears)
	var sum float64
	var count int
	for _, p := range pairs {
		s := p.strike + expRT*(p.callMid-p.putMid)
		if s > 0 && !math.IsNaN(s) && !math.IsInf(s, 0) {
			sum += s
			count++
		}
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}
