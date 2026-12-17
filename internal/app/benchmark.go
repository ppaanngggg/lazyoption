package app

import (
	"math"
	"strings"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
)

const (
	// DefaultBenchmarkSymbol is the default market benchmark used for Beta/Alpha calculation.
	DefaultBenchmarkSymbol = "SPY"
	// benchmarkStressThreshold defines a benchmark stress day (<= -1.0% single-day return).
	benchmarkStressThreshold = -0.01
)

// BenchmarkMetrics summarizes strategy or portfolio performance relative to a market benchmark
// computed strictly offline from locally cached daily underlying bars.
type BenchmarkMetrics struct {
	Symbol                string   `json:"symbol"`
	Available             bool     `json:"available"`
	OverlapDays           int      `json:"overlap_days"`
	TotalReturnPct        *float64 `json:"total_return_pct,omitempty"`
	AnnualizedReturnPct   *float64 `json:"annualized_return_pct,omitempty"`
	ExcessReturnPct       *float64 `json:"excess_return_pct,omitempty"`
	Beta                  *float64 `json:"beta,omitempty"`
	DownsideBeta          *float64 `json:"downside_beta,omitempty"`
	AlphaPct              *float64 `json:"alpha_pct,omitempty"`
	Correlation           *float64 `json:"correlation,omitempty"`
	StressDayCount        int      `json:"stress_day_count"`
	StressDayAvgReturnPct *float64 `json:"stress_day_avg_return_pct,omitempty"`
	StressDayBenchAvgPct  *float64 `json:"stress_day_bench_avg_pct,omitempty"`
}

type benchmarkSeries struct {
	symbol   string
	dailyRet map[string]float64
	cumPct   map[string]float64
}

func normalizeBenchmarkSymbol(sym string) string {
	s := strings.ToUpper(strings.TrimSpace(sym))
	if s == "" {
		return DefaultBenchmarkSymbol
	}
	return s
}

func floatPtr(v float64) *float64 {
	return &v
}

func roundTo(v float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// loadBenchmarkSeries reads local cached underlying 1-minute bars for symbol across sorted dates
// and derives daily simple returns and cumulative returns (%) aligned to those trading dates.
func (s *Service) loadBenchmarkSeries(symbol string, dates []string) benchmarkSeries {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	res := benchmarkSeries{
		symbol:   sym,
		dailyRet: make(map[string]float64),
		cumPct:   make(map[string]float64),
	}
	if sym == "" || len(dates) == 0 {
		return res
	}
	cs, err := s.openCacheStore()
	if err != nil || cs == nil {
		return res
	}

	var officialCloseByDate map[string]float64
	if series, scale, ok := domain.SettlementCloseMapping(sym); ok {
		if rows, rErr := cs.ReadIndexDailyCloses(series); rErr == nil && len(rows) > 0 {
			officialCloseByDate = make(map[string]float64, len(rows))
			for _, r := range rows {
				if r.Date != "" && r.Close > 0 {
					officialCloseByDate[r.Date] = marketdata.ScaleIndexClose(r.Close, scale)
				}
			}
		}
	}

	var basePrice float64
	var prevClose float64
	for _, d := range dates {
		if !cs.HasUnderlying(sym, d) {
			continue
		}
		bars, err := cs.ReadUnderlyingBars(sym, d)
		if err != nil || len(bars) == 0 {
			continue
		}
		if officialClose := officialCloseByDate[d]; officialClose > 0 {
			bars = marketdata.CalibrateIndexClosingBar(d, bars, officialClose)
		}
		openPx, closePx := extractSessionOpenClose(bars)
		if closePx <= 0 {
			continue
		}
		if basePrice <= 0 {
			if openPx > 0 {
				basePrice = openPx
				res.dailyRet[d] = (closePx - openPx) / openPx
			} else {
				basePrice = closePx
				res.dailyRet[d] = 0
			}
			res.cumPct[d] = ((closePx - basePrice) / basePrice) * 100.0
			prevClose = closePx
			continue
		}
		if prevClose > 0 {
			res.dailyRet[d] = (closePx - prevClose) / prevClose
		}
		res.cumPct[d] = ((closePx - basePrice) / basePrice) * 100.0
		prevClose = closePx
	}
	return res
}

func extractSessionOpenClose(bars []marketdata.UnderlyingBar) (float64, float64) {
	if len(bars) == 0 {
		return 0, 0
	}
	firstIdx := 0
	lastIdx := 0
	for i := 1; i < len(bars); i++ {
		if bars[i].TsNs < bars[firstIdx].TsNs {
			firstIdx = i
		}
		if bars[i].TsNs > bars[lastIdx].TsNs {
			lastIdx = i
		}
	}
	return bars[firstIdx].Open, bars[lastIdx].Close
}

// computeBenchmarkMetrics calculates Beta, Downside Beta, annualized Jensen's Alpha,
// correlation, benchmark return, excess return, and stress-day performance over overlapping dates.
func computeBenchmarkMetrics(
	dailyRet map[string]float64,
	dates []string,
	strategyTotalReturnPct float64,
	bench benchmarkSeries,
) BenchmarkMetrics {
	out := BenchmarkMetrics{
		Symbol: bench.symbol,
	}
	if bench.symbol == "" || len(dates) == 0 || len(bench.dailyRet) == 0 {
		return out
	}

	xs := make([]float64, 0, len(dates)) // benchmark daily returns
	ys := make([]float64, 0, len(dates)) // strategy/portfolio daily returns
	downX := make([]float64, 0)
	downY := make([]float64, 0)
	var stressSumY, stressSumX float64
	stressCount := 0

	for _, d := range dates {
		rb, okB := bench.dailyRet[d]
		rp, okP := dailyRet[d]
		if !okB || !okP {
			continue
		}
		xs = append(xs, rb)
		ys = append(ys, rp)
		if rb < 0 {
			downX = append(downX, rb)
			downY = append(downY, rp)
		}
		if rb <= benchmarkStressThreshold {
			stressCount++
			stressSumY += rp
			stressSumX += rb
		}
	}

	n := len(xs)
	out.OverlapDays = n
	out.StressDayCount = stressCount
	if n < 2 {
		return out
	}
	out.Available = true

	// Compound benchmark total & annualized return across overlapping days.
	benchEq := 1.0
	var sumX, sumY float64
	for i := 0; i < n; i++ {
		benchEq *= (1.0 + xs[i])
		sumX += xs[i]
		sumY += ys[i]
	}
	benchTotalPct := (benchEq - 1.0) * 100.0
	out.TotalReturnPct = floatPtr(roundTo(benchTotalPct, 2))
	out.ExcessReturnPct = floatPtr(roundTo(strategyTotalReturnPct-benchTotalPct, 2))

	years := float64(n) / 252.0
	if years > 0 && benchEq > 0 {
		benchAnnPct := (math.Pow(benchEq, 1.0/years) - 1.0) * 100.0
		out.AnnualizedReturnPct = floatPtr(roundTo(benchAnnPct, 2))
	}

	meanX := sumX / float64(n)
	meanY := sumY / float64(n)
	var cov, varX, varY float64
	for i := 0; i < n; i++ {
		dx := xs[i] - meanX
		dy := ys[i] - meanY
		cov += dx * dy
		varX += dx * dx
		varY += dy * dy
	}

	if varX > 1e-15 {
		beta := cov / varX
		out.Beta = floatPtr(roundTo(beta, 3))
		// Annualized daily Jensen's Alpha (rf = 0, consistent with Sharpe computation).
		alphaAnnPct := (meanY - beta*meanX) * 252.0 * 100.0
		out.AlphaPct = floatPtr(roundTo(alphaAnnPct, 2))
	}
	denom := math.Sqrt(varX * varY)
	if denom > 1e-15 {
		corr := cov / denom
		if corr > 1 {
			corr = 1
		} else if corr < -1 {
			corr = -1
		}
		out.Correlation = floatPtr(roundTo(corr, 3))
	}

	// Downside Beta on days where benchmark return < 0.
	if len(downX) >= 2 {
		var dSumX, dSumY float64
		for i := range downX {
			dSumX += downX[i]
			dSumY += downY[i]
		}
		dMeanX := dSumX / float64(len(downX))
		dMeanY := dSumY / float64(len(downX))
		var dCov, dVarX float64
		for i := range downX {
			dx := downX[i] - dMeanX
			dy := downY[i] - dMeanY
			dCov += dx * dy
			dVarX += dx * dx
		}
		if dVarX > 1e-15 {
			out.DownsideBeta = floatPtr(roundTo(dCov/dVarX, 3))
		}
	}

	if stressCount > 0 {
		out.StressDayAvgReturnPct = floatPtr(roundTo((stressSumY/float64(stressCount))*100.0, 2))
		out.StressDayBenchAvgPct = floatPtr(roundTo((stressSumX/float64(stressCount))*100.0, 2))
	}

	return out
}
