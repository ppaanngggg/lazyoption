package engine

import (
	"math"
	"strings"

	"lazyoption/internal/domain"
)

// DefaultRiskFreeRate is the annualized risk-free rate used when MarketContext.RiskFreeRate <= 0.
const DefaultRiskFreeRate = 0.045

const (
	minBSVol   = 0.005
	maxBSVol   = 5.0
	invSqrt2   = 1.0 / math.Sqrt2
	invSqrt2Pi = 0.39894228040143267793994605993438 // 1 / sqrt(2*pi)
)

func normCDF(x float64) float64 {
	return 0.5 * math.Erfc(-x*invSqrt2)
}

func normPDF(x float64) float64 {
	return math.Exp(-0.5*x*x) * invSqrt2Pi
}

func bsPriceFast(isPut bool, spot, discK, logSK, t, rt, sqrtT, sigma float64) float64 {
	volSqrtT := sigma * sqrtT
	d1 := (logSK + rt + 0.5*sigma*sigma*t) / volSqrtT
	d2 := d1 - volSqrtT
	if isPut {
		return discK*normCDF(-d2) - spot*normCDF(-d1)
	}
	return spot*normCDF(d1) - discK*normCDF(d2)
}

func bsPriceAndVegaFast(isPut bool, spot, discK, logSK, t, rt, sqrtT, sigma float64) (price, vega float64) {
	volSqrtT := sigma * sqrtT
	d1 := (logSK + rt + 0.5*sigma*sigma*t) / volSqrtT
	d2 := d1 - volSqrtT
	if isPut {
		price = discK*normCDF(-d2) - spot*normCDF(-d1)
	} else {
		price = spot*normCDF(d1) - discK*normCDF(d2)
	}
	vega = spot * normPDF(d1) * sqrtT
	return price, vega
}

func bsGreeksFast(isPut bool, spot, discK, logSK, t, r, rt, sqrtT, sigma float64) domain.Greeks {
	volSqrtT := sigma * sqrtT
	d1 := (logSK + rt + 0.5*sigma*sigma*t) / volSqrtT
	d2 := d1 - volSqrtT

	pdfD1 := normPDF(d1)
	gamma := pdfD1 / (spot * volSqrtT)
	vega := (spot * pdfD1 * sqrtT) / 100.0

	var delta, thetaAnnual float64
	if isPut {
		delta = normCDF(d1) - 1.0
		thetaAnnual = -(spot*pdfD1*sigma)/(2*sqrtT) + r*discK*normCDF(-d2)
	} else {
		delta = normCDF(d1)
		thetaAnnual = -(spot*pdfD1*sigma)/(2*sqrtT) - r*discK*normCDF(d2)
	}

	return domain.Greeks{
		Delta: delta,
		Gamma: gamma,
		Theta: thetaAnnual / 365.0,
		Vega:  vega,
		MidIV: sigma,
	}
}

func impliedVolatilityFast(isPut bool, marketPrice, spot, discK, logSK, t, rt, sqrtT, ivHint float64) (iv float64, ok bool, priceAtMinVol float64) {
	if marketPrice <= 0 || spot <= 0 || discK <= 0 || t <= 0 {
		return 0, false, 0
	}

	var intrinsic, upperBound float64
	if isPut {
		intrinsic = math.Max(0, discK-spot)
		upperBound = discK
	} else {
		intrinsic = math.Max(0, spot-discK)
		upperBound = spot
	}
	if marketPrice <= intrinsic+1e-6 {
		return 0, false, intrinsic
	}
	if marketPrice >= upperBound {
		return 0, false, 0
	}

	low := minBSVol
	high := maxBSVol
	pLow := bsPriceFast(isPut, spot, discK, logSK, t, rt, sqrtT, low)
	if pLow-marketPrice > 0 {
		return 0, false, pLow
	}
	if bsPriceFast(isPut, spot, discK, logSK, t, rt, sqrtT, high)-marketPrice < 0 {
		return 0, false, pLow
	}

	sigma := ivHint
	if sigma <= low || sigma >= high || math.IsNaN(sigma) || math.IsInf(sigma, 0) {
		sigma = 0.30
	}
	if sigma <= low || sigma >= high {
		sigma = 0.5 * (low + high)
	}

	for i := 0; i < 64; i++ {
		price, vega := bsPriceAndVegaFast(isPut, spot, discK, logSK, t, rt, sqrtT, sigma)
		diff := price - marketPrice
		if math.Abs(diff) < 1e-6 {
			return sigma, true, pLow
		}

		if diff < 0 {
			low = sigma
		} else {
			high = sigma
		}

		next := 0.5 * (low + high)
		if vega > 1e-8 {
			cand := sigma - diff/vega
			if cand > low && cand < high {
				next = cand
			}
		}
		if math.Abs(next-sigma) < 1e-7 {
			return next, true, pLow
		}
		sigma = next
	}

	return 0.5 * (low + high), true, pLow
}

func computeContractGreeksFast(c domain.OptionContract, spot, tYears, r, disc, sqrtT, ivHint float64) domain.Greeks {
	if spot <= 0 || tYears <= 0 || c.Strike <= 0 {
		return domain.Greeks{}
	}
	var marketPrice float64
	if c.Bid > 0 && c.Ask > 0 {
		marketPrice = 0.5 * (c.Bid + c.Ask)
	} else if c.Bid == 0 && c.Ask > 0 {
		// Live zero-bid quote: use 0.5*Ask rather than falling back to stale Last,
		// which could fabricate a phantom delta on a worthless $0.00/$0.02 option.
		marketPrice = 0.5 * c.Ask
	} else if c.Last > 0 {
		marketPrice = c.Last
	}
	if marketPrice <= 0 {
		return domain.Greeks{}
	}

	isPut := strings.EqualFold(c.OptionType, "put")
	discK := c.Strike * disc
	logSK := math.Log(spot / c.Strike)
	rt := r * tYears

	iv, ok, priceAtMinVol := impliedVolatilityFast(isPut, marketPrice, spot, discK, logSK, tYears, rt, sqrtT, ivHint)
	if !ok {
		// When an ITM option trades at or below intrinsic / minimal-vol value (common near
		// expiry when time value vanishes or quotes lag spot), IV inversion fails. Fall back
		// to intrinsic delta (±1.0) so ITM risk rules (e.g. short_delta_gte) never see delta = 0.
		if isPut {
			if spot < discK && marketPrice < discK && marketPrice <= priceAtMinVol+1e-6 {
				return domain.Greeks{Delta: -1.0}
			}
		} else {
			if spot > discK && marketPrice < spot && marketPrice <= priceAtMinVol+1e-6 {
				return domain.Greeks{Delta: 1.0}
			}
		}
		return domain.Greeks{}
	}
	return bsGreeksFast(isPut, spot, discK, logSK, tYears, r, rt, sqrtT, iv)
}

// BSPrice computes the European Black-Scholes option price for "call" or "put".
func BSPrice(optionType string, spot, strike, t, r, sigma float64) float64 {
	if spot <= 0 || strike <= 0 {
		return 0
	}
	isPut := strings.EqualFold(optionType, "put")
	if t <= 0 || sigma <= 0 {
		if isPut {
			return math.Max(0, strike-spot)
		}
		return math.Max(0, spot-strike)
	}

	sqrtT := math.Sqrt(t)
	volSqrtT := sigma * sqrtT
	d1 := (math.Log(spot/strike) + (r+0.5*sigma*sigma)*t) / volSqrtT
	d2 := d1 - volSqrtT
	discK := strike * math.Exp(-r*t)

	if isPut {
		return discK*normCDF(-d2) - spot*normCDF(-d1)
	}
	return spot*normCDF(d1) - discK*normCDF(d2)
}

// BSGreeks computes Black-Scholes Greeks for a European "call" or "put".
// Theta is returned per calendar day (/365) and Vega per 1% IV change (/100).
func BSGreeks(optionType string, spot, strike, t, r, sigma float64) domain.Greeks {
	if spot <= 0 || strike <= 0 || t <= 0 || sigma <= 0 {
		return domain.Greeks{}
	}

	sqrtT := math.Sqrt(t)
	volSqrtT := sigma * sqrtT
	d1 := (math.Log(spot/strike) + (r+0.5*sigma*sigma)*t) / volSqrtT
	d2 := d1 - volSqrtT

	pdfD1 := normPDF(d1)
	discK := strike * math.Exp(-r*t)

	gamma := pdfD1 / (spot * volSqrtT)
	vega := (spot * pdfD1 * sqrtT) / 100.0

	var delta, thetaAnnual float64
	if strings.EqualFold(optionType, "put") {
		delta = normCDF(d1) - 1.0
		thetaAnnual = -(spot*pdfD1*sigma)/(2*sqrtT) + r*discK*normCDF(-d2)
	} else {
		delta = normCDF(d1)
		thetaAnnual = -(spot*pdfD1*sigma)/(2*sqrtT) - r*discK*normCDF(d2)
	}

	return domain.Greeks{
		Delta: delta,
		Gamma: gamma,
		Theta: thetaAnnual / 365.0,
		Vega:  vega,
		MidIV: sigma,
	}
}

// ImpliedVolatility solves for Black-Scholes implied volatility using hybrid Newton-Raphson + bisection.
func ImpliedVolatility(optionType string, marketPrice, spot, strike, t, r float64) (float64, bool) {
	if marketPrice <= 0 || spot <= 0 || strike <= 0 || t <= 0 {
		return 0, false
	}
	isPut := strings.EqualFold(optionType, "put")
	discK := strike * math.Exp(-r*t)
	logSK := math.Log(spot / strike)
	rt := r * t
	sqrtT := math.Sqrt(t)
	iv, ok, _ := impliedVolatilityFast(isPut, marketPrice, spot, discK, logSK, t, rt, sqrtT, 0.30)
	return iv, ok
}

// ComputeContractGreeks derives local Black-Scholes IV and Greeks from raw market quotes using whole-day DTE.
func ComputeContractGreeks(c domain.OptionContract, spot float64, dte int, r float64) domain.OptionContract {
	if dte <= 0 {
		return c
	}
	return ComputeContractGreeksWithTime(c, spot, float64(dte)/365.0, r)
}

// ComputeContractGreeksWithTime derives local Black-Scholes IV and Greeks using an exact year fraction tYears.
// Always clears any pre-existing Greeks on the contract so a failed IV inversion never leaves stale values.
func ComputeContractGreeksWithTime(c domain.OptionContract, spot, tYears, r float64) domain.OptionContract {
	c.Greeks = domain.Greeks{}
	if spot <= 0 || tYears <= 0 {
		return c
	}
	if r <= 0 {
		r = DefaultRiskFreeRate
	}
	disc := math.Exp(-r * tYears)
	sqrtT := math.Sqrt(tYears)
	c.Greeks = computeContractGreeksFast(c, spot, tYears, r, disc, sqrtT, 0.30)
	return c
}

// EnrichChainGreeks computes local Black-Scholes IV and Greeks across an option chain using whole-day DTE.
func EnrichChainGreeks(chain []domain.OptionContract, spot float64, dte int, r float64, overwrite bool) []domain.OptionContract {
	if dte <= 0 {
		return chain
	}
	return EnrichChainGreeksWithTime(chain, spot, float64(dte)/365.0, r, overwrite)
}

// EnrichChainGreeksWithTime computes local Black-Scholes IV and Greeks across an option chain using tYears.
// When overwrite is true, all contracts are recomputed from raw quotes; otherwise only missing Greeks are filled.
func EnrichChainGreeksWithTime(chain []domain.OptionContract, spot, tYears, r float64, overwrite bool) []domain.OptionContract {
	if len(chain) == 0 || spot <= 0 || tYears <= 0 {
		return chain
	}
	if r <= 0 {
		r = DefaultRiskFreeRate
	}
	disc := math.Exp(-r * tYears)
	sqrtT := math.Sqrt(tYears)
	lastIV := 0.30
	out := make([]domain.OptionContract, len(chain))
	for i, c := range chain {
		if overwrite || (c.Greeks.Delta == 0 && c.Greeks.MidIV == 0) {
			g := computeContractGreeksFast(c, spot, tYears, r, disc, sqrtT, lastIV)
			if g.MidIV > 0 {
				lastIV = g.MidIV
			}
			c.Greeks = g
			out[i] = c
		} else {
			out[i] = c
		}
	}
	return out
}

// ProbAbove returns the risk-neutral Black-Scholes probability P(S_T > target) at expiration.
func ProbAbove(spot, target, t, r, sigma float64) float64 {
	if target <= 0 {
		return 1.0
	}
	if spot <= 0 {
		return 0.0
	}
	if t <= 0 || sigma <= 0 {
		if spot > target {
			return 1.0
		}
		return 0.0
	}
	d2 := (math.Log(spot/target) + (r-0.5*sigma*sigma)*t) / (sigma * math.Sqrt(t))
	return clampUnit(normCDF(d2))
}

// ComputeCandidatePOP estimates the expiration Probability of Profit (POP) in [0, 1]
// using Black-Scholes lognormal probabilities around the strategy's breakeven(s).
func ComputeCandidatePOP(strategy StrategyType, legs []Leg, spot, costBasis, netCredit, tYears, r float64) float64 {
	if r <= 0 {
		r = DefaultRiskFreeRate
	}

	shortIV := func(optType string) float64 {
		for _, l := range legs {
			if strings.EqualFold(l.Action, "sell") && strings.EqualFold(l.OptionType, optType) && l.IV > 0 {
				return l.IV
			}
		}
		for _, l := range legs {
			if strings.EqualFold(l.Action, "sell") && l.IV > 0 {
				return l.IV
			}
		}
		return 0.30
	}

	shortLeg := func(optType string) (Leg, bool) {
		for _, l := range legs {
			if strings.EqualFold(l.Action, "sell") && strings.EqualFold(l.OptionType, optType) {
				return l, true
			}
		}
		return Leg{}, false
	}

	switch strategy {
	case StrategyCSP, StrategyBullPutSpread:
		sp, ok := shortLeg("put")
		if !ok {
			return 0
		}
		be := sp.Strike - netCredit
		return clampUnit(ProbAbove(spot, be, tYears, r, shortIV("put")))

	case StrategyCC:
		cb := costBasis
		if cb <= 0 {
			cb = spot
		}
		be := cb - netCredit
		return clampUnit(ProbAbove(spot, be, tYears, r, shortIV("call")))

	case StrategyBearCallSpread:
		sc, ok := shortLeg("call")
		if !ok {
			return 0
		}
		be := sc.Strike + netCredit
		return clampUnit(1.0 - ProbAbove(spot, be, tYears, r, shortIV("call")))

	case StrategyIronCondor:
		sp, okPut := shortLeg("put")
		sc, okCall := shortLeg("call")
		if !okPut || !okCall {
			return 0
		}
		bePut := sp.Strike - netCredit
		beCall := sc.Strike + netCredit
		pLossBelow := 1.0 - ProbAbove(spot, bePut, tYears, r, shortIV("put"))
		pLossAbove := ProbAbove(spot, beCall, tYears, r, shortIV("call"))
		return clampUnit(1.0 - pLossBelow - pLossAbove)

	default:
		return 0
	}
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
