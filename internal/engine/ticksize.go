package engine

import (
	"math"
	"strings"
)

// OptionTickSize returns the exchange-compliant minimum price increment (in USD per share)
// for an option order based on underlying symbol, price tier, Penny Interval Program status,
// multi-leg status, and optional exchange-provided minIncrement (e.g., from Databento definition).
func OptionTickSize(symbol string, price float64, isPenny bool, isMultiLeg bool, minIncrement float64) float64 {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	absPx := math.Abs(price)

	var tick float64
	switch sym {
	case "SPY", "QQQ", "IWM":
		// Broad-based ETF penny exceptions trade in $0.01 increments across all price tiers.
		tick = 0.01
	case "XSP":
		// Mini-SPX (XSP) options trade in $0.01 increments below $3.00 and $0.05 at or above $3.00
		// ($0.01 for multi-leg complex orders).
		if isMultiLeg {
			tick = 0.01
		} else if absPx < 3.0 {
			tick = 0.01
		} else {
			tick = 0.05
		}
	case "SPX", "SPXW":
		// Index options: $0.05 below $3.00, $0.10 at or above $3.00.
		if absPx < 3.0 {
			tick = 0.05
		} else {
			tick = 0.10
		}
	default:
		if isMultiLeg {
			// Equity/ETF multi-leg complex orders (COB) quote in $0.01 increments.
			tick = 0.01
		} else if isPenny {
			if absPx < 3.0 {
				tick = 0.01
			} else {
				tick = 0.05
			}
		} else {
			if absPx < 3.0 {
				tick = 0.05
			} else {
				tick = 0.10
			}
		}
	}

	if minIncrement > tick && minIncrement <= 1.0 {
		tick = math.Round(minIncrement*100) / 100
	}
	if tick <= 0 {
		tick = 0.01
	}
	return tick
}

// AlignOptionPrice rounds price to the nearest valid option tick increment (minimum 1 tick for non-zero prices).
func AlignOptionPrice(symbol string, price float64, isPenny bool, isMultiLeg bool, minIncrement float64) float64 {
	if price == 0 {
		return 0
	}
	sign := 1.0
	if price < 0 {
		sign = -1.0
	}
	absPx := math.Abs(price)
	tick := OptionTickSize(symbol, absPx, isPenny, isMultiLeg, minIncrement)
	aligned := math.Round(absPx/tick) * tick
	if aligned < tick {
		aligned = tick
	}
	// Re-check boundary crossing (e.g., $2.99 rounded up to $3.00 on a $0.05/$0.10 tier).
	tick2 := OptionTickSize(symbol, aligned, isPenny, isMultiLeg, minIncrement)
	if tick2 > tick {
		aligned = math.Round(aligned/tick2) * tick2
	}
	aligned = math.Round(aligned*100) / 100
	return sign * aligned
}

// EffectiveChaseStep returns a chase price step that is at least 1 valid option tick so
// order chasing never stalls due to tick-size rounding.
func EffectiveChaseStep(symbol string, currentPrice float64, requestedStep float64, isPenny bool, isMultiLeg bool, minIncrement float64) float64 {
	tick := OptionTickSize(symbol, currentPrice, isPenny, isMultiLeg, minIncrement)
	if requestedStep <= 0 {
		return tick
	}
	if requestedStep < tick {
		return tick
	}
	steps := math.Ceil(requestedStep / tick)
	return math.Round(steps*tick*100) / 100
}
