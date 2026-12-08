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

	span := maxStrike - minStrike
	pad := span * 0.4
	if pad < 5.0 {
		ref := underlyingPrice
		if ref <= 0 {
			ref = (minStrike + maxStrike) / 2.0
		}
		pad = math.Max(10.0, ref*0.15)
	}

	low := math.Max(0, minStrike-pad)
	high := maxStrike + pad
	if high <= low {
		high = low + 20.0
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
