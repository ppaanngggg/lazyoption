package engine

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

// IntradayBar is a minimal OHLCV bar used by MarketSnapshot for filter feature calculation.
type IntradayBar struct {
	Timestamp time.Time
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    int64
}

// ORBLevels holds the Opening Range high/low for a given window.
type ORBLevels struct {
	High  float64
	Low   float64
	Ready bool
}

// MarketSnapshot caches lazily computed market regime features for a single (symbol, timestamp).
// Multiple strategies scanning the same symbol at the same timestamp share one MarketSnapshot.
type MarketSnapshot struct {
	Symbol           string
	Now              time.Time
	Spot             float64
	SessionOpenPrice float64
	PriorClose       float64
	SnapshotVWAP     float64
	SessionOpen      time.Time
	CompletedBars    []IntradayBar
	Chains           map[string][]domain.OptionContract
	RiskFreeRate     float64
	RateForDTE       func(dte int) float64
	OverwriteGreeks  bool

	orbCache       map[int]ORBLevels
	vwapReady      bool
	vwapVal        float64
	ivReady        bool
	atmIV          float64
	emPct          float64
	volRegimeEvals int
}

func (s *MarketSnapshot) rateForDTE(dte int) float64 {
	if s.RateForDTE != nil {
		return s.RateForDTE(dte)
	}
	return s.RiskFreeRate
}

// NewMarketSnapshot constructs a MarketSnapshot for lazy filter feature evaluation.
func NewMarketSnapshot(symbol string, now time.Time, spot, priorClose float64, sessionOpen time.Time, bars []IntradayBar, chains map[string][]domain.OptionContract, riskFreeRate float64) *MarketSnapshot {
	return &MarketSnapshot{
		Symbol:        symbol,
		Now:           now,
		Spot:          spot,
		PriorClose:    priorClose,
		SessionOpen:   sessionOpen,
		CompletedBars: bars,
		Chains:        chains,
		RiskFreeRate:  riskFreeRate,
		orbCache:      make(map[int]ORBLevels),
	}
}

// SetORB seeds a precomputed opening range for windowMin (e.g., from a broker ORBProvider cache).
func (s *MarketSnapshot) SetORB(windowMin int, lvl ORBLevels) {
	if windowMin <= 0 {
		windowMin = 30
	}
	if s.orbCache == nil {
		s.orbCache = make(map[int]ORBLevels)
	}
	s.orbCache[windowMin] = lvl
}

// ORB computes (and caches) the Opening Range High/Low over the first windowMin minutes from SessionOpen.
func (s *MarketSnapshot) ORB(windowMin int) ORBLevels {
	if windowMin <= 0 {
		windowMin = 30
	}
	if cached, ok := s.orbCache[windowMin]; ok {
		return cached
	}
	end := s.SessionOpen.Add(time.Duration(windowMin) * time.Minute)
	if s.Now.Before(end) {
		res := ORBLevels{Ready: false}
		s.orbCache[windowMin] = res
		return res
	}
	high := -math.MaxFloat64
	low := math.MaxFloat64
	count := 0
	for _, b := range s.CompletedBars {
		if b.Timestamp.Before(s.SessionOpen) || !b.Timestamp.Before(end) {
			continue
		}
		if b.High > high {
			high = b.High
		}
		if b.Low < low {
			low = b.Low
		}
		count++
	}
	res := ORBLevels{High: high, Low: low, Ready: count > 0}
	s.orbCache[windowMin] = res
	return res
}

// VWAP returns the snapshot's direct VWAP when supplied, otherwise computes cumulative intraday VWAP over CompletedBars.
func (s *MarketSnapshot) VWAP() (float64, bool) {
	if domain.IsIndexSymbol(s.Symbol) {
		return 0, false
	}
	if s.SnapshotVWAP > 0 {
		return s.SnapshotVWAP, true
	}
	if s.vwapReady {
		return s.vwapVal, s.vwapVal > 0
	}
	var sumPV, sumV float64
	for _, b := range s.CompletedBars {
		if b.Volume <= 0 {
			continue
		}
		typical := (b.High + b.Low + b.Close) / 3.0
		v := float64(b.Volume)
		sumPV += typical * v
		sumV += v
	}
	s.vwapReady = true
	if sumV <= 0 {
		s.vwapVal = 0
		return 0, false
	}
	s.vwapVal = sumPV / sumV
	return s.vwapVal, true
}

// GapPct returns the session opening gap percentage: (sessionOpenPrice - priorClose) / priorClose.
func (s *MarketSnapshot) GapPct() (float64, bool) {
	if s.PriorClose <= 0 {
		return 0, false
	}
	openPx := s.SessionOpenPrice
	if openPx <= 0 && len(s.CompletedBars) > 0 {
		openPx = s.CompletedBars[0].Open
	}
	if openPx <= 0 {
		return 0, false
	}
	return (openPx - s.PriorClose) / s.PriorClose, true
}

// SessionMovePct returns the intraday move from session open to current spot:
// (spot - sessionOpen) / sessionOpen. Returns false when either value is unavailable.
func (s *MarketSnapshot) SessionMovePct() (float64, bool) {
	if s.Spot <= 0 {
		return 0, false
	}
	openPx := s.SessionOpenPrice
	if openPx <= 0 && len(s.CompletedBars) > 0 {
		openPx = s.CompletedBars[0].Open
	}
	if openPx <= 0 {
		return 0, false
	}
	return (s.Spot - openPx) / openPx, true
}

// RollingReturnPct returns the return from the close of the latest completed 1-minute bar
// ending at or before (Now - windowMin minutes) to current spot. Returns false when there
// are not enough completed bars to cover the requested window.
func (s *MarketSnapshot) RollingReturnPct(windowMin int) (float64, bool) {
	if windowMin <= 0 || s.Spot <= 0 || len(s.CompletedBars) == 0 {
		return 0, false
	}
	cutoff := s.Now.Add(-time.Duration(windowMin) * time.Minute)
	found := false
	var refClose float64
	var refTS time.Time
	for _, b := range s.CompletedBars {
		// Bars are start-labeled 1-minute intervals; only completed bars ending at or before cutoff qualify.
		if b.Timestamp.Add(time.Minute).After(cutoff) {
			continue
		}
		if b.Close <= 0 {
			continue
		}
		if !found || b.Timestamp.After(refTS) {
			found = true
			refTS = b.Timestamp
			refClose = b.Close
		}
	}
	if !found || refClose <= 0 {
		return 0, false
	}
	return (s.Spot - refClose) / refClose, true
}

// DistanceFromVWAP returns the absolute fractional distance between spot and today's VWAP:
// |spot - vwap| / vwap. Returns false when VWAP is unavailable (e.g., index symbols).
func (s *MarketSnapshot) DistanceFromVWAP() (float64, bool) {
	if s.Spot <= 0 {
		return 0, false
	}
	vwap, ok := s.VWAP()
	if !ok || vwap <= 0 {
		return 0, false
	}
	return math.Abs(s.Spot-vwap) / vwap, true
}

// RangeToExpectedMove returns the ratio of today's realized intraday range to the
// dollar expected move: (sessionHigh - sessionLow) / (spot * expectedMovePct).
// Returns false when intraday bars or the ATM straddle expected move are unavailable.
func (s *MarketSnapshot) RangeToExpectedMove() (float64, bool) {
	if s.Spot <= 0 || len(s.CompletedBars) == 0 {
		return 0, false
	}
	_, emPct, ok := s.VolRegime()
	if !ok || emPct <= 0 {
		return 0, false
	}
	high := 0.0
	low := math.MaxFloat64
	for _, b := range s.CompletedBars {
		if b.High <= 0 || b.Low <= 0 {
			continue
		}
		if b.High > high {
			high = b.High
		}
		if b.Low < low {
			low = b.Low
		}
	}
	if s.SessionOpenPrice > 0 {
		if s.SessionOpenPrice > high {
			high = s.SessionOpenPrice
		}
		if s.SessionOpenPrice < low {
			low = s.SessionOpenPrice
		}
	}
	if s.Spot > high {
		high = s.Spot
	}
	if s.Spot < low {
		low = s.Spot
	}
	if high <= 0 || low == math.MaxFloat64 || low <= 0 {
		return 0, false
	}
	expectedMoveDollar := s.Spot * emPct
	if expectedMoveDollar <= 0 {
		return 0, false
	}
	return (high - low) / expectedMoveDollar, true
}

// VolRegime computes (and caches) nearest-expiration ATM IV and ATM straddle Expected Move %.
func (s *MarketSnapshot) VolRegime() (atmIV, expectedMovePct float64, ok bool) {
	if s.ivReady {
		return s.atmIV, s.emPct, s.atmIV > 0 || s.emPct > 0
	}
	s.ivReady = true
	if s.Spot <= 0 || len(s.Chains) == 0 {
		return 0, 0, false
	}
	exps := make([]string, 0, len(s.Chains))
	for exp := range s.Chains {
		exps = append(exps, exp)
	}
	sort.Strings(exps)

	for _, exp := range exps {
		tYears, err := TimeToExpirationYears(exp, s.Now)
		if err != nil || tYears <= 0 {
			continue
		}
		rawChain := s.Chains[exp]
		bestCallIdx := -1
		bestPutIdx := -1
		bestCallDist := math.MaxFloat64
		bestPutDist := math.MaxFloat64
		for i := range rawChain {
			c := &rawChain[i]
			if c.Ask <= 0 {
				continue
			}
			dist := math.Abs(c.Strike - s.Spot)
			if c.OptionType == "call" && dist < bestCallDist {
				bestCallDist = dist
				bestCallIdx = i
			}
			if c.OptionType == "put" && dist < bestPutDist {
				bestPutDist = dist
				bestPutIdx = i
			}
		}
		if bestCallIdx < 0 && bestPutIdx < 0 {
			continue
		}

		dte, _ := DaysToExpiration(exp, s.Now)
		r := s.rateForDTE(dte)
		if r <= 0 {
			r = DefaultRiskFreeRate
		}
		disc := math.Exp(-r * tYears)
		sqrtT := math.Sqrt(tYears)
		lastIV := 0.30

		resolveGreeks := func(c domain.OptionContract) domain.Greeks {
			if !s.OverwriteGreeks && (c.Greeks.Delta != 0 || c.Greeks.MidIV != 0) {
				return c.Greeks
			}
			s.volRegimeEvals++
			g := computeContractGreeksFast(c, s.Spot, tYears, r, disc, sqrtT, lastIV)
			if g.MidIV > 0 {
				lastIV = g.MidIV
			}
			return g
		}

		ivSum, ivCnt := 0.0, 0
		if bestCallIdx >= 0 {
			g := resolveGreeks(rawChain[bestCallIdx])
			if g.MidIV > 0 {
				ivSum += g.MidIV
				ivCnt++
			}
		}
		if bestPutIdx >= 0 {
			g := resolveGreeks(rawChain[bestPutIdx])
			if g.MidIV > 0 {
				ivSum += g.MidIV
				ivCnt++
			}
		}
		if ivCnt > 0 {
			s.atmIV = ivSum / float64(ivCnt)
		}
		if bestCallIdx >= 0 && bestPutIdx >= 0 {
			bestCall := rawChain[bestCallIdx]
			bestPut := rawChain[bestPutIdx]
			cMid := (bestCall.Bid + bestCall.Ask) / 2.0
			pMid := (bestPut.Bid + bestPut.Ask) / 2.0
			if cMid > 0 && pMid > 0 {
				s.emPct = (cMid + pMid) / s.Spot
			}
		}
		return s.atmIV, s.emPct, s.atmIV > 0 || s.emPct > 0
	}
	return 0, 0, false
}

// EvaluateBlackoutEvents rejects a candidate when any selected blackout event date
// falls inside the inclusive holding date range from entry date through the latest
// leg's expiration date in America/New_York.
func EvaluateBlackoutEvents(blackoutEvents []string, entry time.Time, legs []Leg) (bool, string) {
	if len(blackoutEvents) == 0 {
		return true, ""
	}
	if len(legs) == 0 {
		return false, "blackout_events: candidate has no legs to determine holding window"
	}
	latestExp := ""
	for _, l := range legs {
		exp := strings.TrimSpace(l.Expiration)
		if exp == "" {
			return false, "blackout_events: candidate leg missing expiration"
		}
		if exp > latestExp {
			latestExp = exp
		}
	}
	loc := marketclock.NYLocation()
	expDate, err := time.ParseInLocation("2006-01-02", latestExp, loc)
	if err != nil {
		return false, fmt.Sprintf("blackout_events: invalid expiration %q: %v", latestExp, err)
	}
	for _, ev := range blackoutEvents {
		if blocked, reason := marketclock.EventConflictsWithHolding(ev, entry, expDate); blocked {
			return false, reason
		}
	}
	return true, ""
}

// EvaluateFilters runs all FilterSpec gates in order against snap.
// Returns (true, "") if all filters pass, or (false, reason) on the first failure.
func EvaluateFilters(filters []FilterSpec, snap *MarketSnapshot) (bool, string) {
	if len(filters) == 0 {
		return true, ""
	}
	if snap == nil {
		return false, "market snapshot unavailable"
	}

	for _, f := range filters {
		switch f.Type {
		case "orb":
			orb := snap.ORB(f.WindowMin)
			if !orb.Ready {
				return false, fmt.Sprintf("ORB %dm window not yet complete", f.WindowMin)
			}
			switch f.Mode {
			case "breakout_up":
				if snap.Spot <= orb.High {
					return false, fmt.Sprintf("spot %.2f <= ORB high %.2f", snap.Spot, orb.High)
				}
			case "breakout_down":
				if snap.Spot >= orb.Low {
					return false, fmt.Sprintf("spot %.2f >= ORB low %.2f", snap.Spot, orb.Low)
				}
			case "inside_range":
				if snap.Spot < orb.Low || snap.Spot > orb.High {
					return false, fmt.Sprintf("spot %.2f outside ORB [%.2f, %.2f]", snap.Spot, orb.Low, orb.High)
				}
			}

		case "trend":
			var ref float64
			var ok bool
			switch f.Indicator {
			case "vwap":
				ref, ok = snap.VWAP()
			}
			if !ok {
				return false, fmt.Sprintf("trend %s unavailable", f.Indicator)
			}
			if f.Relation == "above" && snap.Spot <= ref {
				return false, fmt.Sprintf("spot %.2f <= %s %.2f", snap.Spot, f.Indicator, ref)
			}
			if f.Relation == "below" && snap.Spot >= ref {
				return false, fmt.Sprintf("spot %.2f >= %s %.2f", snap.Spot, f.Indicator, ref)
			}
			if f.HasMinDistance || f.HasMaxDistance {
				if ref <= 0 {
					return false, fmt.Sprintf("trend %s unavailable", f.Indicator)
				}
				dist := math.Abs(snap.Spot-ref) / ref
				if f.HasMinDistance && dist < f.MinDistance {
					return false, fmt.Sprintf("%s distance %.4f < min %.4f", f.Indicator, dist, f.MinDistance)
				}
				if f.HasMaxDistance && dist > f.MaxDistance {
					return false, fmt.Sprintf("%s distance %.4f > max %.4f", f.Indicator, dist, f.MaxDistance)
				}
			}

		case "intraday_momentum":
			var val float64
			var ok bool
			switch f.Metric {
			case "session_move_pct":
				val, ok = snap.SessionMovePct()
			case "rolling_return_pct":
				val, ok = snap.RollingReturnPct(f.WindowMin)
			case "range_to_em":
				val, ok = snap.RangeToExpectedMove()
			}
			if !ok {
				return false, fmt.Sprintf("intraday_momentum %s unavailable", f.Metric)
			}
			if f.HasMin && val < f.Min {
				return false, fmt.Sprintf("%s %.4f < min %.4f", f.Metric, val, f.Min)
			}
			if f.HasMax && val > f.Max {
				return false, fmt.Sprintf("%s %.4f > max %.4f", f.Metric, val, f.Max)
			}

		case "gap":
			gap, ok := snap.GapPct()
			if !ok {
				return false, "opening gap unavailable"
			}
			if f.HasMin && gap < f.Min {
				return false, fmt.Sprintf("gap %.4f < min %.4f", gap, f.Min)
			}
			if f.HasMax && gap > f.Max {
				return false, fmt.Sprintf("gap %.4f > max %.4f", gap, f.Max)
			}

		case "vol_regime":
			atmIV, emPct, ok := snap.VolRegime()
			if !ok {
				return false, fmt.Sprintf("vol_regime %s unavailable", f.Metric)
			}
			val := atmIV
			if f.Metric == "expected_move_pct" {
				val = emPct
			}
			if val <= 0 {
				return false, fmt.Sprintf("vol_regime %s unavailable", f.Metric)
			}
			if f.HasMin && val < f.Min {
				return false, fmt.Sprintf("%s %.4f < min %.4f", f.Metric, val, f.Min)
			}
			if f.HasMax && val > f.Max {
				return false, fmt.Sprintf("%s %.4f > max %.4f", f.Metric, val, f.Max)
			}
		}
	}
	return true, ""
}
