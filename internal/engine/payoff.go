package engine

import (
	"math"
	"sort"
)

// BuildPayoffSeries generates an expiration payoff curve (~51 evenly spaced points plus
// exact leg strikes) spanning [minStrike-pad, maxStrike+pad] for crisp inflection corners.
func BuildPayoffSeries(strategy StrategyType, legs []Leg, underlyingPrice, costBasis, netCredit float64) []PayoffPoint {
	if len(legs) == 0 {
		return nil
	}

	minStrike := legs[0].Strike
	maxStrike := legs[0].Strike
	for _, leg := range legs[1:] {
		if leg.Strike < minStrike {
			minStrike = leg.Strike
		}
		if leg.Strike > maxStrike {
			maxStrike = leg.Strike
		}
	}

	anchorMin := minStrike
	anchorMax := maxStrike
	if underlyingPrice > 0 {
		if underlyingPrice < anchorMin {
			anchorMin = underlyingPrice
		}
		if underlyingPrice > anchorMax {
			anchorMax = underlyingPrice
		}
	}

	strikeSpan := maxStrike - minStrike
	anchorSpan := anchorMax - anchorMin
	var pad float64
	if strikeSpan > 0 {
		// Defined-risk spreads/condors plateau outside [minStrike, maxStrike]; keep padding tight
		// around the active inflection zone and current spot so the slope is clearly readable.
		pad = math.Max(anchorSpan*0.45, strikeSpan*0.8)
		if pad < 1.0 {
			pad = 1.0
		}
	} else {
		// Single-leg CSP/CC: frame tightly around strike and spot (~5-8%).
		ref := underlyingPrice
		if ref <= 0 {
			ref = minStrike
		}
		pad = math.Max(anchorSpan*0.8, ref*0.05)
		if pad < 2.0 {
			pad = 2.0
		}
	}

	low := math.Max(0, anchorMin-pad)
	high := anchorMax + pad
	if high <= low {
		high = low + 10.0
	}

	const steps = 50
	prices := make([]float64, 0, steps+1+len(legs))
	stepSize := (high - low) / float64(steps)
	for i := 0; i <= steps; i++ {
		prices = append(prices, low+float64(i)*stepSize)
	}
	for _, leg := range legs {
		prices = append(prices, leg.Strike)
	}

	sort.Float64s(prices)

	// Deduplicate prices that are virtually identical.
	unique := make([]float64, 0, len(prices))
	for _, p := range prices {
		if len(unique) == 0 || math.Abs(p-unique[len(unique)-1]) > 1e-6 {
			unique = append(unique, p)
		}
	}

	cb := costBasis
	if cb <= 0 {
		cb = underlyingPrice
	}

	points := make([]PayoffPoint, 0, len(unique))
	for _, price := range unique {
		pl := netCredit * 100.0
		if strategy == StrategyCC {
			pl += (price - cb) * 100.0
		}
		for _, leg := range legs {
			var intrinsic float64
			switch leg.OptionType {
			case "put":
				intrinsic = math.Max(0, leg.Strike-price)
			case "call":
				intrinsic = math.Max(0, price-leg.Strike)
			}
			switch leg.Action {
			case "sell":
				pl -= intrinsic * 100.0
			case "buy":
				pl += intrinsic * 100.0
			}
		}
		points = append(points, PayoffPoint{
			Price: math.Round(price*100.0) / 100.0,
			PL:    math.Round(pl*100.0) / 100.0,
		})
	}
	return points
}
