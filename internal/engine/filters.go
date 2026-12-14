package engine

import (
	"fmt"
	"math"
	"sort"
	"time"

	"lazyoption/internal/broker"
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
	Symbol        string
	Now           time.Time
	Spot          float64
	PriorClose    float64
	SessionOpen   time.Time
	CompletedBars []IntradayBar
	Chains        map[string][]broker.OptionContract
	RiskFreeRate  float64

	orbCache  map[int]ORBLevels
	emaCache  map[int]float64
	vwapReady bool
	vwapVal   float64
	ivReady   bool
	atmIV     float64
	emPct     float64
}

// NewMarketSnapshot constructs a MarketSnapshot for lazy filter feature evaluation.
func NewMarketSnapshot(symbol string, now time.Time, spot, priorClose float64, sessionOpen time.Time, bars []IntradayBar, chains map[string][]broker.OptionContract, riskFreeRate float64) *MarketSnapshot {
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
		emaCache:      make(map[int]float64),
	}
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

// VWAP computes (and caches) cumulative intraday VWAP over CompletedBars.
func (s *MarketSnapshot) VWAP() (float64, bool) {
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

// EMA computes (and caches) an exponential moving average of CompletedBars closes over period bars.
func (s *MarketSnapshot) EMA(period int) (float64, bool) {
	if period <= 0 || len(s.CompletedBars) < period {
		return 0, false
	}
	if val, ok := s.emaCache[period]; ok {
		return val, true
	}
	// Seed with SMA of first `period` bars, then apply standard EMA multiplier.
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += s.CompletedBars[i].Close
	}
	ema := sum / float64(period)
	k := 2.0 / float64(period+1)
	for i := period; i < len(s.CompletedBars); i++ {
		ema = s.CompletedBars[i].Close*k + ema*(1.0-k)
	}
	s.emaCache[period] = ema
	return ema, true
}

// GapPct returns the session opening gap percentage: (sessionOpenPrice - priorClose) / priorClose.
func (s *MarketSnapshot) GapPct() (float64, bool) {
	if s.PriorClose <= 0 || len(s.CompletedBars) == 0 {
		return 0, false
	}
	openPx := s.CompletedBars[0].Open
	if openPx <= 0 {
		return 0, false
	}
	return (openPx - s.PriorClose) / s.PriorClose, true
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
		chain := EnrichChainGreeksWithTime(s.Chains[exp], s.Spot, tYears, s.RiskFreeRate, false)
		var bestCall, bestPut *broker.OptionContract
		bestCallDist := math.MaxFloat64
		bestPutDist := math.MaxFloat64
		for i := range chain {
			c := &chain[i]
			dist := math.Abs(c.Strike - s.Spot)
			if c.OptionType == "call" && dist < bestCallDist && c.Ask > 0 {
				bestCallDist = dist
				bestCall = c
			}
			if c.OptionType == "put" && dist < bestPutDist && c.Ask > 0 {
				bestPutDist = dist
				bestPut = c
			}
		}
		if bestCall == nil && bestPut == nil {
			continue
		}
		ivSum, ivCnt := 0.0, 0
		if bestCall != nil && bestCall.Greeks.MidIV > 0 {
			ivSum += bestCall.Greeks.MidIV
			ivCnt++
		}
		if bestPut != nil && bestPut.Greeks.MidIV > 0 {
			ivSum += bestPut.Greeks.MidIV
			ivCnt++
		}
		if ivCnt > 0 {
			s.atmIV = ivSum / float64(ivCnt)
		}
		if bestCall != nil && bestPut != nil {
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
			case "ema":
				ref, ok = snap.EMA(f.Period)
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
